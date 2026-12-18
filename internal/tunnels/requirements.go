package tunnels

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"

	"frpc-go/internal/dns"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

// requirementChecker 校验候选节点是否满足当前隧道的节点级要求。
// 候选节点不满足要求时返回排除码与中文原因，写入优选记录而不是静默丢弃。
type requirementChecker struct {
	tunnel         model.Tunnel
	domain         model.Domain
	requiredPort   int
	localTunnels   []model.Tunnel
	groupRemoteIDs map[string]bool
	remote         *remoteTunnelCache
}

// applyRequirements 逐个校验候选节点，返回是否存在因缺少 DNS 目标而被排除的候选。
func (s *Service) applyRequirements(ctx context.Context, tunnel model.Tunnel, domain model.Domain, candidates []*candidate) bool {
	checker := s.newRequirementChecker(ctx, tunnel, domain)
	missingDNSTarget := false
	for _, entry := range candidates {
		entry.excluded, entry.excludeReason = checker.check(entry.node)
		if entry.excluded == model.ExcludeDNSTarget {
			missingDNSTarget = true
		}
	}
	return missingDNSTarget
}

func (s *Service) newRequirementChecker(ctx context.Context, tunnel model.Tunnel, domain model.Domain) *requirementChecker {
	localTunnels := s.store.Tunnels()
	return &requirementChecker{
		tunnel:         tunnel,
		domain:         domain,
		requiredPort:   requiredRemotePort(tunnel),
		localTunnels:   localTunnels,
		groupRemoteIDs: portGroupRemoteIDs(tunnel, localTunnels),
		remote:         newRemoteTunnelCache(ctx, s.providers, s.logger),
	}
}

// check 返回节点被排除的代码与中文原因；节点满足全部要求时返回空字符串。
func (c *requirementChecker) check(node provider.NodeWithProvider) (string, string) {
	if node.Status != "online" {
		return model.ExcludeOffline, "节点离线"
	}
	if node.Loaded && !c.keepLoadedBinding(node) {
		return model.ExcludeOffline, "节点已满载"
	}
	if !slices.Contains(node.Protocols, c.tunnel.Protocol) {
		return model.ExcludeProtocol, fmt.Sprintf("节点不支持 %s 协议", c.tunnel.Protocol)
	}
	if c.requiredPort > 0 {
		if first, last, ok := parsePortRange(node.PortRange); ok && (c.requiredPort < first || c.requiredPort > last) {
			return model.ExcludePortRange, fmt.Sprintf("固定公网端口 %d 不在节点允许范围 %s 内", c.requiredPort, portRangeLabel(first, last))
		}
		if reason, busy := c.portBusy(node); busy {
			return model.ExcludePortBusy, reason
		}
	}
	if c.domain.AutoSwitch && !dns.HasTarget(c.domain.Provider, c.tunnel.Hostname, node.Hostname) {
		if c.domain.Provider == "esa" {
			return model.ExcludeDNSTarget, "阿里云 ESA 需要公开的 IPv4 地址或主机名"
		}
		return model.ExcludeDNSTarget, "节点没有可用于 DNS 的公开地址"
	}
	return "", ""
}

// keepLoadedBinding 保留原有语义：已绑定的当前节点即使满载也允许继续使用。
func (c *requirementChecker) keepLoadedBinding(node provider.NodeWithProvider) bool {
	return c.tunnel.RemoteID != "" && node.ProviderID == c.tunnel.ProviderID && node.ID == c.tunnel.NodeID
}

// portBusy 判断固定公网端口是否已被其他隧道占用。
// 同一「跟随端口」组共享节点与端口是设计预期，不视为占用。
func (c *requirementChecker) portBusy(node provider.NodeWithProvider) (string, bool) {
	for _, other := range c.localTunnels {
		if other.ID == c.tunnel.ID || samePortGroup(c.tunnel, other) {
			continue
		}
		if other.ProviderID == node.ProviderID && other.NodeID == node.ID && other.KnownRemotePort() == c.requiredPort &&
			other.Protocol == c.tunnel.Protocol {
			return fmt.Sprintf("固定公网端口 %d 已被本地隧道「%s」占用", c.requiredPort, tunnelLabel(other)), true
		}
	}
	for _, remote := range c.remote.list(node.ProviderID) {
		if remote.ID != "" && (remote.ID == c.tunnel.RemoteID || c.groupRemoteIDs[remote.ID]) {
			continue
		}
		if remote.RemotePort == c.requiredPort && remote.Node == node.Name &&
			(remote.Type == "" || strings.EqualFold(remote.Type, c.tunnel.Protocol)) {
			name := remote.Name
			if name == "" {
				name = remote.ID
			}
			return fmt.Sprintf("固定公网端口 %d 已被隧道「%s」占用", c.requiredPort, name), true
		}
	}
	return "", false
}

// samePortGroup 判断两条本地隧道是否属于同一个「跟随端口」组。
// 同组隧道共享公网端口是预期行为，不应互相判定为端口占用。
func samePortGroup(tunnel, other model.Tunnel) bool {
	if other.ID == tunnel.ID {
		return true
	}
	if tunnel.RemotePortMode != model.RemotePortMatch && other.RemotePortMode != model.RemotePortMatch {
		return false
	}
	if tunnel.RemotePortMode == model.RemotePortMatch && tunnel.MatchTunnelID != "" &&
		(other.ID == tunnel.MatchTunnelID || other.RemotePortMode == model.RemotePortMatch && other.MatchTunnelID == tunnel.MatchTunnelID) {
		return true
	}
	return other.RemotePortMode == model.RemotePortMatch && other.MatchTunnelID != "" && other.MatchTunnelID == tunnel.ID
}

// portGroupRemoteIDs 返回同组隧道已知的远程隧道 ID，用于在端口占用检查中跳过组内隧道。
func portGroupRemoteIDs(tunnel model.Tunnel, tunnels []model.Tunnel) map[string]bool {
	ids := make(map[string]bool)
	if tunnel.RemoteID != "" {
		ids[tunnel.RemoteID] = true
	}
	for _, other := range tunnels {
		if other.ID == tunnel.ID || other.RemoteID == "" || !samePortGroup(tunnel, other) {
			continue
		}
		ids[other.RemoteID] = true
	}
	return ids
}

func tunnelLabel(tunnel model.Tunnel) string {
	if tunnel.Name != "" {
		return tunnel.Name
	}
	return tunnel.ID
}

// requiredRemotePort 返回本次优选需要校验占用的固定公网端口，0 表示没有固定端口。
func requiredRemotePort(tunnel model.Tunnel) int {
	if tunnel.Protocol != "tcp" && tunnel.Protocol != "udp" {
		return 0
	}
	switch tunnel.RemotePortMode {
	case model.RemotePortFixed:
		if tunnel.FixedRemotePort > 0 {
			return tunnel.FixedRemotePort
		}
	case model.RemotePortMatch:
		if tunnel.RemotePort > 0 {
			return tunnel.RemotePort
		}
	}
	return 0
}

// parsePortRange 解析服务商节点允许的公网端口范围。
// 支持「20000-30000」「20000,30000」和单个端口；空值或格式无法识别时返回 ok=false，
// 由调用方按允许处理，避免因服务商格式差异误杀节点。
func parsePortRange(raw string) (first, last int, ok bool) {
	return provider.ParsePortRange(raw)
}

func portRangeLabel(first, last int) string {
	if first == last {
		return strconv.Itoa(first)
	}
	return strconv.Itoa(first) + "-" + strconv.Itoa(last)
}

// remoteTunnelCache 按账户缓存远程隧道列表，避免固定端口占用检查重复请求服务商 API。
type remoteTunnelCache struct {
	ctx     context.Context
	manager *provider.Manager
	logger  *log.Logger
	entries map[string][]provider.Tunnel
}

func newRemoteTunnelCache(ctx context.Context, manager *provider.Manager, logger *log.Logger) *remoteTunnelCache {
	return &remoteTunnelCache{
		ctx:     ctx,
		manager: manager,
		logger:  logger,
		entries: make(map[string][]provider.Tunnel),
	}
}

// list 读取账户的远程隧道。读取失败只写日志并按空列表处理，不把读取错误误判为端口占用。
func (c *remoteTunnelCache) list(providerID string) []provider.Tunnel {
	if tunnels, ok := c.entries[providerID]; ok {
		return tunnels
	}
	tunnels, err := c.manager.Tunnels(c.ctx, providerID)
	if err != nil {
		c.logger.Printf("读取服务商账户 %s 的远程隧道失败，跳过端口占用检查: %v", providerID, err)
		tunnels = nil
	}
	c.entries[providerID] = tunnels
	return tunnels
}
