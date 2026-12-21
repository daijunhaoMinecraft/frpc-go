package tunnels

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const (
	defaultRandomPortFirst = 10240
	defaultRandomPortLast  = 65535
	randomPortFetchTimeout = 12 * time.Second
)

type portRange struct {
	first int
	last  int
}

// RandomRemotePort 根据协议、绑定规则、手动选择的节点或指定隧道节点以及账户当前占用的端口，
// 选择一个满足节点开放端口范围的随机公网端口。
func (s *Service) RandomRemotePort(ctx context.Context, protocol, tunnelID, ruleID, nodeMode, providerID, nodeID, matchTunnelID string) (int, error) {
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	if protocol != "tcp" && protocol != "udp" {
		return 0, &provider.ValidationError{Message: "只有 TCP 和 UDP 隧道可以随机分配外网端口"}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	var tunnel model.Tunnel
	tunnelID = strings.TrimSpace(tunnelID)
	nodeMode = strings.ToLower(strings.TrimSpace(nodeMode))
	explicitNodeMode := nodeMode
	providerID = strings.TrimSpace(providerID)
	nodeID = strings.TrimSpace(nodeID)
	matchTunnelID = strings.TrimSpace(matchTunnelID)
	if tunnelID != "" {
		if existing, ok := s.store.TunnelByID(tunnelID); ok {
			tunnel = existing
			if strings.TrimSpace(ruleID) == "" && explicitNodeMode == "" {
				ruleID = existing.RuleID
			}
			if explicitNodeMode == "" {
				nodeMode = existing.EffectiveNodeMode()
			}
			if nodeMode == model.NodeModeManual {
				if providerID == "" {
					providerID = existing.ProviderID
				}
				if nodeID == "" {
					nodeID = existing.NodeID
				}
			}
			if matchTunnelID == "" {
				matchTunnelID = existing.MatchTunnelID
			}
		}
	}
	ruleID = strings.TrimSpace(ruleID)
	if nodeMode == "" {
		nodeMode = model.NodeModeSchedule
	}
	if explicitNodeMode == "" && tunnel.RemotePortMode == model.RemotePortMatch {
		nodeMode = model.NodeModeMatch
	}
	if nodeMode != model.NodeModeSchedule && nodeMode != model.NodeModeMatch && nodeMode != model.NodeModeManual {
		return 0, &provider.ValidationError{Message: "节点选择方式无效"}
	}

	if nodeMode == model.NodeModeMatch {
		return s.randomPortOnFollowedNode(ctx, protocol, tunnel, matchTunnelID)
	}
	if nodeMode == model.NodeModeManual {
		return s.randomPortOnSelectedNode(ctx, protocol, providerID, nodeID, "普通创建所选节点")
	}

	var nodes []provider.NodeWithProvider
	if ruleID != "" {
		if rule, ok := s.store.RuleByID(ruleID); ok {
			if tunnel.ID == "" {
				tunnel.ID = "__random_port__"
			}
			tunnel.NodeMode, tunnel.RemotePortMode = model.NodeModeSchedule, model.RemotePortAuto
			if pool, err := s.collectCandidates(ctx, tunnel, rule); err == nil {
				for _, entry := range pool.candidates {
					nodes = append(nodes, entry.node)
				}
			}
		}
	}
	if ruleID != "" && len(nodes) == 0 {
		return 0, &provider.ValidationError{Message: "所选规则没有可用节点，无法生成随机端口"}
	}
	if len(nodes) == 0 {
		if all, err := s.providers.AllNodes(ctx); err == nil {
			nodes = all
		}
	}
	optimizableNodes := make([]provider.NodeWithProvider, 0, len(nodes))
	for _, entry := range nodes {
		if s.providers.CanOptimizeNodes(entry.ProviderID) {
			optimizableNodes = append(optimizableNodes, entry)
		}
	}
	if len(nodes) > 0 && len(optimizableNodes) == 0 {
		return 0, &provider.ValidationError{Message: "当前没有支持节点优选的服务商节点，请改用普通创建（选择节点）"}
	}
	nodes = optimizableNodes

	ranges := make([]portRange, 0, len(nodes))
	accountIDs := make([]string, 0, len(nodes))
	seenAccounts := make(map[string]bool)
	for _, entry := range nodes {
		node := entry.Node
		if node.Status != "online" || node.Loaded || !slices.Contains(node.Protocols, protocol) {
			continue
		}
		ranges = append(ranges, nodeAllowedPortRange(entry))
		if !seenAccounts[entry.ProviderID] {
			seenAccounts[entry.ProviderID] = true
			accountIDs = append(accountIDs, entry.ProviderID)
		}
	}
	if len(ranges) == 0 {
		ranges = []portRange{{first: defaultRandomPortFirst, last: defaultRandomPortLast}}
	}
	if len(accountIDs) == 0 {
		for _, account := range s.store.Providers() {
			accountIDs = append(accountIDs, account.ID)
		}
	}

	used := s.occupiedRemotePorts(ctx, protocol, accountIDs)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return pickCoveredPort(ranges, used)
}

func (s *Service) randomPortOnFollowedNode(ctx context.Context, protocol string, tunnel model.Tunnel, matchTunnelID string) (int, error) {
	target, ok := s.store.TunnelByID(matchTunnelID)
	if !ok || target.ID == tunnel.ID {
		return 0, &provider.ValidationError{Message: "没有可用的指定隧道，无法生成随机端口"}
	}
	if target.UsesFollowedNode() {
		return 0, &provider.ValidationError{Message: "跟随目标隧道已跟随其他隧道节点或端口，请重新选择"}
	}
	if target.ProviderID == "" || target.NodeID == "" {
		return 0, &provider.ValidationError{Message: "跟随目标隧道尚未绑定节点，请先启动目标隧道"}
	}
	return s.randomPortOnSelectedNode(ctx, protocol, target.ProviderID, target.NodeID, "跟随目标隧道")
}

func (s *Service) randomPortOnSelectedNode(ctx context.Context, protocol, providerID, nodeID, label string) (int, error) {
	providerID = strings.TrimSpace(providerID)
	nodeID = strings.TrimSpace(nodeID)
	if providerID == "" || nodeID == "" {
		return 0, &provider.ValidationError{Message: fmt.Sprintf("请先选择%s的节点", label)}
	}
	account, ok := s.store.ProviderByID(providerID)
	if !ok {
		return 0, &provider.ValidationError{Message: fmt.Sprintf("%s所属账户不存在，请重新选择", label)}
	}
	nodes, err := s.providers.Nodes(ctx, account.ID)
	if err != nil {
		return 0, err
	}
	var entry provider.NodeWithProvider
	found := false
	for _, node := range nodes {
		if node.ID != nodeID {
			continue
		}
		entry = provider.NodeWithProvider{
			ProviderID:   account.ID,
			ProviderName: account.Name,
			ProviderKind: account.Kind,
			Node:         node,
		}
		found = true
		break
	}
	if !found {
		return 0, &provider.ValidationError{Message: fmt.Sprintf("%s的节点已不可用", label)}
	}
	if entry.Status != "online" || entry.Loaded || !slices.Contains(entry.Protocols, protocol) {
		return 0, &provider.ValidationError{Message: fmt.Sprintf("%s的节点当前不支持所选协议或不可用", label)}
	}
	used := s.occupiedRemotePorts(ctx, protocol, []string{account.ID})
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return pickCoveredPort([]portRange{nodeAllowedPortRange(entry)}, used)
}

func nodeAllowedPortRange(entry provider.NodeWithProvider) portRange {
	if first, last, ok := provider.ParsePortRange(entry.PortRange); ok {
		return portRange{first: first, last: last}
	}
	switch entry.ProviderKind {
	case "openfrp":
		return portRange{first: 1024, last: 65535}
	default:
		return portRange{first: defaultRandomPortFirst, last: defaultRandomPortLast}
	}
}

// occupiedRemotePorts 汇总同协议本地隧道保留的公网端口和所选账户同协议远程隧道已使用的端口。
// TCP 与 UDP 的端口空间相互独立，另一协议占用同一端口号不影响当前协议。
func (s *Service) occupiedRemotePorts(ctx context.Context, protocol string, accountIDs []string) map[int]bool {
	used := make(map[int]bool)
	for _, tunnel := range s.store.Tunnels() {
		if tunnel.Protocol != protocol {
			continue
		}
		if tunnel.RemotePort > 0 {
			used[tunnel.RemotePort] = true
		}
		if tunnel.RemotePortMode == model.RemotePortFixed && tunnel.FixedRemotePort > 0 {
			used[tunnel.FixedRemotePort] = true
		}
	}

	fetchCtx, cancel := context.WithTimeout(ctx, randomPortFetchTimeout)
	defer cancel()
	var mu sync.Mutex
	var workers sync.WaitGroup
	for _, accountID := range accountIDs {
		workers.Add(1)
		go func(accountID string) {
			defer workers.Done()
			tunnels, err := s.providers.Tunnels(fetchCtx, accountID)
			if err != nil {
				s.logger.Printf("随机端口读取账户 %s 的远程隧道失败: %v", accountID, err)
				return
			}
			mu.Lock()
			for _, tunnel := range tunnels {
				if tunnel.RemotePort > 0 && (tunnel.Type == "" || strings.EqualFold(tunnel.Type, protocol)) {
					used[tunnel.RemotePort] = true
				}
			}
			mu.Unlock()
		}(accountID)
	}
	workers.Wait()
	return used
}

// pickCoveredPort 在未被占用的端口中选择覆盖候选节点数最多的随机端口，
// 让返回结果尽量对更多候选节点都合法。
func pickCoveredPort(ranges []portRange, used map[int]bool) (int, error) {
	const maxPort = 65535
	diff := make([]int, maxPort+2)
	for _, item := range ranges {
		first, last := max(item.first, 1), min(item.last, maxPort)
		if first > last {
			continue
		}
		diff[first]++
		diff[last+1]--
	}

	coverage, bestCoverage := 0, 0
	for port := 1; port <= maxPort; port++ {
		coverage += diff[port]
		if coverage > bestCoverage && !used[port] {
			bestCoverage = coverage
		}
	}
	if bestCoverage == 0 {
		return 0, &provider.ValidationError{Message: "没有可用的随机公网端口，请更换节点或手动指定端口"}
	}

	coverage, count := 0, 0
	for port := 1; port <= maxPort; port++ {
		coverage += diff[port]
		if coverage == bestCoverage && !used[port] {
			count++
		}
	}
	target := rand.IntN(count)
	coverage = 0
	for port := 1; port <= maxPort; port++ {
		coverage += diff[port]
		if coverage != bestCoverage || used[port] {
			continue
		}
		if target == 0 {
			return port, nil
		}
		target--
	}
	return 0, &provider.ValidationError{Message: "没有可用的随机公网端口，请更换节点或手动指定端口"}
}
