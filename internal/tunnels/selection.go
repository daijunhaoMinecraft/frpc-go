package tunnels

import (
	"cmp"
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
)

const (
	// selectionDialTimeout 是单次 TCP 连接探测的超时时间。
	selectionDialTimeout = 1500 * time.Millisecond
	// selectionRoundTimeout 是一轮探测的总超时时间。
	selectionRoundTimeout = 2 * time.Second
	// selectionProbeWorkers 是一轮探测的并发上限。
	selectionProbeWorkers = 24
	// selectionProbeBudget 是多轮探测的整体时间预算。
	selectionProbeBudget = 10 * time.Second
	// selectionCurrentToleranceMs 是速度策略下优先保留当前节点时允许的延迟差。
	selectionCurrentToleranceMs = 15
	// noLatencyRank 让没有有效延迟的兜底候选排在所有已测通节点之后。
	noLatencyRank = int(^uint(0) >> 1)
)

// nodeKey 用账户 ID 与节点 ID 唯一标识一个节点。
type nodeKey struct{ accountID, nodeID string }

// candidate 是本次优选的一个候选节点，以及它的探测结果与排除原因。
type candidate struct {
	node          provider.NodeWithProvider
	address       string
	latencies     []int // 按轮次排列的毫秒延迟；-1 表示该轮失败，未被测试时为 nil
	excluded      string
	excludeReason string
}

// candidatePool 是按账户与规则筛选出的候选节点集合。
type candidatePool struct {
	candidates          []*candidate
	trafficBlocked      []string
	hasClient           bool
	listErr             error
	optimizationSkipped bool
}

// candidateGroup 是同一物理节点在不同账户下的候选，按优先级排列。
type candidateGroup struct {
	key        string
	order      int
	median     int
	candidates []*candidate
}

// selectionPlan 保存一次优选的探测结果和按中位数排序后的候选组。
type selectionPlan struct {
	record     model.SelectionRecord
	candidates []*candidate
	groups     []candidateGroup
	manual     bool
}

// selectNode 按规则筛选候选节点，校验隧道要求并执行多轮 TCP 延迟探测后选出最终节点。
// 每次尝试都会保存一条优选记录，并按渠道订阅情况推送通知；记录与推送失败不影响节点选择。
func (s *Service) selectNode(ctx context.Context, tunnel model.Tunnel, rule model.Rule, requireComplete bool, domain model.Domain) (provider.NodeWithProvider, error) {
	plan, err := s.prepareSelection(ctx, tunnel, rule, requireComplete, domain)
	if err != nil {
		return provider.NodeWithProvider{}, err
	}
	chosen := plan.groups[0].candidates[0]
	s.finishSelection(ctx, plan, chosen)
	return chosen.node, nil
}

// prepareSelection 收集候选、执行要求校验和多轮 TCP 探测，并按中位数生成创建顺序。
func (s *Service) prepareSelection(ctx context.Context, tunnel model.Tunnel, rule model.Rule, requireComplete bool, domain model.Domain) (selectionPlan, error) {
	fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	rounds := rule.EffectivePingCount()
	record := model.SelectionRecord{
		TunnelID:   tunnel.ID,
		TunnelName: tunnel.Name,
		RuleID:     rule.ID,
		RuleName:   rule.Name,
		Strategy:   selectionStrategy(rule.Strategy),
		Rounds:     rounds,
		Probes:     []model.SelectionProbe{},
	}
	manual := tunnel.EffectiveNodeMode() == model.NodeModeManual
	fail := func(pool candidatePool, err error) (selectionPlan, error) {
		if !manual {
			s.failSelection(ctx, record, pool.candidates, err)
		}
		return selectionPlan{record: record, candidates: pool.candidates, manual: manual}, err
	}

	pool, err := s.collectCandidates(fetchCtx, tunnel, rule)
	if err != nil {
		return fail(pool, err)
	}

	missingDNSTarget := s.applyRequirements(fetchCtx, tunnel, domain, pool.candidates)

	// 运行中复查时，候选账户读取失败会延后本次调度，沿用原有语义。
	if pool.listErr != nil && (requireComplete || countViable(pool.candidates) == 0) {
		return fail(pool, pool.listErr)
	}
	if countViable(pool.candidates) == 0 {
		if manual {
			reason := "所选节点当前不可用"
			if len(pool.candidates) > 0 && strings.TrimSpace(pool.candidates[0].excludeReason) != "" {
				reason = pool.candidates[0].excludeReason
			}
			return fail(pool, &provider.ValidationError{Message: "普通创建无法使用所选节点：" + reason})
		}
		if len(pool.candidates) == 0 && len(pool.trafficBlocked) > 0 {
			return fail(pool, &provider.ValidationError{Message: "账户剩余流量低于阈值，已暂停使用：" + strings.Join(pool.trafficBlocked, "、")})
		}
		if !pool.hasClient {
			return fail(pool, &provider.ConflictError{Message: "没有可用的服务商账户或适用于当前系统的 frpc"})
		}
		if missingDNSTarget {
			return fail(pool, &provider.ValidationError{Message: "候选节点缺少该服务商支持的公开 DNS 目标，请更换规则或关闭该域名的自动同步"})
		}
		if pool.optimizationSkipped && len(pool.candidates) == 0 {
			return selectionPlan{record: record, candidates: pool.candidates, manual: manual},
				&provider.ValidationError{Message: "当前规则没有支持节点优选的服务商节点，请改用普通创建（选择节点）"}
		}
		if tunnel.EffectiveNodeMode() == model.NodeModeMatch {
			return fail(pool, followedNodeCandidateError(pool.candidates))
		}
		return fail(pool, noCandidateError(pool.candidates))
	}
	if err := ctx.Err(); err != nil {
		return fail(pool, err)
	}
	if manual {
		chosen := viableCandidate(pool.candidates)
		return selectionPlan{
			record:     record,
			candidates: pool.candidates,
			manual:     true,
			groups: []candidateGroup{{
				key:        physicalNodeKey(chosen),
				order:      0,
				median:     noLatencyRank,
				candidates: []*candidate{chosen},
			}},
		}, nil
	}

	probeCandidates(ctx, pool.candidates, rounds)
	if err := ctx.Err(); err != nil {
		return fail(pool, err)
	}

	markUnreachable(pool.candidates, nil)
	groups, err := rankCandidateGroups(tunnel, record.Strategy, pool.candidates)
	if err != nil {
		return fail(pool, err)
	}
	return selectionPlan{record: record, candidates: pool.candidates, groups: groups}, nil
}

// collectCandidates 按规则、跟随端口的账户节点锁定和账户能力收集候选节点。
// 返回的节点只经过账户与规则筛选，协议、在线状态、端口等隧道要求由 applyRequirements 逐项校验。
func (s *Service) collectCandidates(ctx context.Context, tunnel model.Tunnel, rule model.Rule) (candidatePool, error) {
	switch tunnel.EffectiveNodeMode() {
	case model.NodeModeMatch:
		return s.collectFollowedNodeCandidate(ctx, tunnel)
	case model.NodeModeManual:
		return s.collectManualNodeCandidate(ctx, tunnel)
	}
	var pool candidatePool

	accounts := make(map[string]bool)
	manualNodes := make(map[nodeKey]bool)
	for _, node := range rule.Nodes {
		accounts[node.ProviderID] = true
		manualNodes[nodeKey{node.ProviderID, node.NodeID}] = true
	}
	matches := func(node provider.NodeWithProvider) bool {
		return manualNodes[nodeKey{node.ProviderID, node.ID}]
	}
	if rule.NodeSelector != nil {
		var err error
		matches, err = rules.NodeMatcher(*rule.NodeSelector)
		if err != nil {
			return pool, err
		}
	}
	threshold := s.store.Settings().TrafficThresholdMiB

	for _, account := range s.store.Providers() {
		if rule.ID != "" && rule.NodeSelector == nil && !accounts[account.ID] ||
			rule.NodeSelector != nil && rule.NodeSelector.ProviderID != "" && rule.NodeSelector.ProviderID != account.ID {
			continue
		}
		if !s.providers.CanProvisionTunnel(account.ID) {
			continue
		}
		pool.hasClient = true
		if !s.providers.CanOptimizeNodes(account.ID) {
			pool.optimizationSkipped = true
			continue
		}
		if threshold > 0 {
			if low, left := s.accountBelowTrafficThreshold(ctx, account, threshold); low {
				pool.trafficBlocked = append(pool.trafficBlocked, fmt.Sprintf("%s（剩余 %d MiB）", account.Name, left))
				continue
			}
		}
		nodes, err := s.providers.Nodes(ctx, account.ID)
		if err != nil {
			pool.listErr = err
			continue
		}
		for _, node := range nodes {
			if node.ID == "" {
				continue
			}
			entry := provider.NodeWithProvider{ProviderID: account.ID, ProviderName: account.Name, ProviderKind: account.Kind, Node: node}
			if rule.ID != "" && !matches(entry) {
				continue
			}
			pool.candidates = append(pool.candidates, newCandidate(entry))
		}
	}

	slices.SortStableFunc(pool.candidates, func(a, b *candidate) int {
		if a.node.ProviderID != b.node.ProviderID {
			return strings.Compare(a.node.ProviderID, b.node.ProviderID)
		}
		return strings.Compare(a.node.ID, b.node.ID)
	})
	return pool, nil
}

// collectManualNodeCandidate 返回普通创建时明确选择的单个节点，不读取或排序其他节点。
func (s *Service) collectManualNodeCandidate(ctx context.Context, tunnel model.Tunnel) (candidatePool, error) {
	var pool candidatePool
	if strings.TrimSpace(tunnel.ProviderID) == "" || strings.TrimSpace(tunnel.NodeID) == "" {
		return pool, &provider.ValidationError{Message: "请为普通创建选择服务商账户和节点"}
	}
	account, ok := s.store.ProviderByID(tunnel.ProviderID)
	if !ok {
		return pool, &provider.ValidationError{Message: "普通创建所选服务商账户不存在，请重新选择节点"}
	}
	pool.hasClient = true
	if !s.providers.CanProvisionTunnel(account.ID) {
		return pool, &provider.ValidationError{Message: "普通创建所选服务商账户不可用"}
	}
	if threshold := s.store.Settings().TrafficThresholdMiB; threshold > 0 {
		if low, left := s.accountBelowTrafficThreshold(ctx, account, threshold); low {
			return pool, &provider.ValidationError{Message: fmt.Sprintf("账户 %s 剩余流量 %d MiB 低于阈值 %d MiB，无法使用所选节点", account.Name, left, threshold)}
		}
	}
	nodes, err := s.providers.Nodes(ctx, account.ID)
	if err != nil {
		pool.listErr = err
		return pool, err
	}
	for _, node := range nodes {
		if node.ID != tunnel.NodeID {
			continue
		}
		pool.candidates = append(pool.candidates, newCandidate(provider.NodeWithProvider{
			ProviderID:   account.ID,
			ProviderName: account.Name,
			ProviderKind: account.Kind,
			Node:         node,
		}))
		return pool, nil
	}
	return pool, &provider.ValidationError{Message: "普通创建所选节点不存在或当前不可用"}
}

// collectFollowedNodeCandidate 只返回指定隧道当前绑定的节点；
// 目标不可用时返回错误，不回退到调度规则的其他候选节点。
func (s *Service) collectFollowedNodeCandidate(ctx context.Context, tunnel model.Tunnel) (candidatePool, error) {
	var pool candidatePool
	target, ok := s.store.TunnelByID(tunnel.MatchTunnelID)
	if !ok || target.ID == tunnel.ID {
		return pool, &provider.ValidationError{Message: "没有可用的指定隧道，已跳过启动"}
	}
	if target.UsesFollowedNode() {
		return pool, &provider.ValidationError{Message: "跟随目标隧道已跟随其他隧道节点或端口，请重新选择"}
	}
	if model.FollowTargetConflict(tunnel, target) {
		return pool, &provider.ValidationError{Message: "跟随目标与当前隧道的协议、外网端口和节点相同，请选择其他隧道"}
	}
	if target.ProviderID == "" || target.NodeID == "" {
		return pool, &provider.ValidationError{Message: "跟随目标隧道尚未绑定节点，请先启动目标隧道"}
	}
	account, ok := s.store.ProviderByID(target.ProviderID)
	if !ok {
		return pool, &provider.ValidationError{Message: "跟随目标隧道所属账户不存在，请重新添加账户"}
	}
	if !s.providers.CanProvisionTunnel(account.ID) {
		return pool, &provider.ValidationError{Message: "跟随目标隧道所属账户不可用"}
	}
	if threshold := s.store.Settings().TrafficThresholdMiB; threshold > 0 {
		if low, left := s.accountBelowTrafficThreshold(ctx, account, threshold); low {
			return pool, &provider.ValidationError{Message: fmt.Sprintf("跟随目标隧道所属账户 %s 剩余流量 %d MiB 低于阈值 %d MiB，请先重新启动目标隧道", account.Name, left, threshold)}
		}
	}
	pool.hasClient = true
	nodes, err := s.providers.Nodes(ctx, account.ID)
	if err != nil {
		return pool, err
	}
	for _, node := range nodes {
		if node.ID != target.NodeID {
			continue
		}
		entry := provider.NodeWithProvider{
			ProviderID:   account.ID,
			ProviderName: account.Name,
			ProviderKind: account.Kind,
			Node:         node,
		}
		pool.candidates = append(pool.candidates, newCandidate(entry))
		return pool, nil
	}
	return pool, &provider.ValidationError{Message: "跟随目标隧道的节点已不可用，已跳过启动"}
}

// newCandidate 组装候选节点，并记录可用于 TCP 探测的公开地址。
func newCandidate(node provider.NodeWithProvider) *candidate {
	entry := &candidate{node: node}
	port, err := strconv.Atoi(node.Port)
	if err == nil && port > 0 && port <= 65535 && usableHost(node.Hostname) {
		entry.address = net.JoinHostPort(node.Hostname, node.Port)
	}
	return entry
}

// countViable 统计通过隧道要求的候选节点数量。
func countViable(candidates []*candidate) int {
	count := 0
	for _, entry := range candidates {
		if entry.excluded == "" {
			count++
		}
	}
	return count
}

func viableCandidate(candidates []*candidate) *candidate {
	for _, entry := range candidates {
		if entry.excluded == "" {
			return entry
		}
	}
	return nil
}

// probeCandidates 对通过隧道要求且拥有公开地址的候选节点执行指定轮数的 TCP 连接探测。
// 未被测试或测试失败的轮次保留 -1，保证每个被测候选的 LatenciesMs 长度总是 rounds。
func probeCandidates(ctx context.Context, candidates []*candidate, rounds int) {
	budget := selectionProbeBudget
	if needed := time.Duration(rounds)*selectionRoundTimeout + time.Second; needed > budget {
		budget = needed
	}
	probeCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	testable := make([]*candidate, 0, len(candidates))
	for _, entry := range candidates {
		if entry.excluded != "" || entry.address == "" {
			continue
		}
		entry.latencies = make([]int, rounds)
		for round := range entry.latencies {
			entry.latencies[round] = -1
		}
		testable = append(testable, entry)
	}
	if len(testable) == 0 {
		return
	}
	for round := 0; round < rounds; round++ {
		if probeCtx.Err() != nil {
			return
		}
		probeRound(probeCtx, testable, round)
	}
}

// probeRound 并发执行一轮 TCP 探测，并发上限为 selectionProbeWorkers。
func probeRound(ctx context.Context, testable []*candidate, round int) {
	roundCtx, cancel := context.WithTimeout(ctx, selectionRoundTimeout)
	defer cancel()

	semaphore := make(chan struct{}, selectionProbeWorkers)
	var workers sync.WaitGroup
	for _, entry := range testable {
		workers.Add(1)
		go func(entry *candidate) {
			defer workers.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			if roundCtx.Err() != nil {
				return
			}
			dialer := net.Dialer{Timeout: selectionDialTimeout}
			started := time.Now()
			conn, err := dialer.DialContext(roundCtx, "tcp", entry.address)
			if err != nil {
				return
			}
			latency := time.Since(started).Milliseconds()
			_ = conn.Close()
			if latency < 0 {
				latency = 0
			}
			entry.latencies[round] = int(latency)
		}(entry)
	}
	workers.Wait()
}

// chooseCandidate 返回按策略排序后的第一个候选，保留给只需要选点结果的调用方。
func chooseCandidate(tunnel model.Tunnel, strategy string, candidates []*candidate) (*candidate, error) {
	groups, err := rankCandidateGroups(tunnel, strategy, candidates)
	if err != nil {
		return nil, err
	}
	return groups[0].candidates[0], nil
}

// rankCandidateGroups 按节点中位数从低到高排列候选节点，同一物理节点的候选账户
// 排在同一组内，便于创建失败时先换账户、仍失败再换下一个节点。
// 速度策略保留 15ms 内不切换的当前节点；可用性策略保留当前节点；
// 当前节点不可用或探测全部失败时按中位数和原始顺序兜底。
func rankCandidateGroups(tunnel model.Tunnel, strategy string, candidates []*candidate) ([]candidateGroup, error) {
	reachable := false
	for _, entry := range candidates {
		if entry.excluded == "" && medianLatency(entry.latencies) >= 0 {
			reachable = true
			break
		}
	}

	usable := make([]*candidate, 0, len(candidates))
	for _, entry := range candidates {
		if entry.excluded != "" {
			continue
		}
		if reachable {
			if medianLatency(entry.latencies) >= 0 {
				usable = append(usable, entry)
			}
			continue
		}
		// 部分服务商仅对特定账户公开连接地址，此时使用在线状态兜底。
		if entry.address == "" && len(entry.latencies) == 0 {
			usable = append(usable, entry)
		}
	}
	if len(usable) == 0 {
		return nil, &provider.UpstreamError{Message: "候选节点的 TCP 连接探测均未成功"}
	}

	byNode := make(map[string]int, len(usable))
	groups := make([]candidateGroup, 0, len(usable))
	for _, entry := range usable {
		key := physicalNodeKey(entry)
		rank := latencyRank(entry.latencies)
		if index, ok := byNode[key]; ok {
			groups[index].candidates = append(groups[index].candidates, entry)
			if rank < groups[index].median {
				groups[index].median = rank
			}
			continue
		}
		byNode[key] = len(groups)
		groups = append(groups, candidateGroup{
			key:        key,
			order:      len(groups),
			median:     rank,
			candidates: []*candidate{entry},
		})
	}
	for index := range groups {
		slices.SortStableFunc(groups[index].candidates, func(first, second *candidate) int {
			return cmp.Compare(latencyRank(first.latencies), latencyRank(second.latencies))
		})
	}
	slices.SortStableFunc(groups, func(first, second candidateGroup) int {
		if first.median != second.median {
			return cmp.Compare(first.median, second.median)
		}
		return cmp.Compare(first.order, second.order)
	})
	return preferCurrentCandidate(tunnel, strategy, reachable, candidates, groups), nil
}

func preferCurrentCandidate(tunnel model.Tunnel, strategy string, reachable bool, candidates []*candidate, groups []candidateGroup) []candidateGroup {
	current := -1
	for index, entry := range candidates {
		if entry.node.ProviderID == tunnel.ProviderID && entry.node.ID == tunnel.NodeID {
			current = index
			break
		}
	}
	if current < 0 || len(groups) == 0 {
		return groups
	}
	entry := candidates[current]
	median := medianLatency(entry.latencies)
	if reachable {
		if entry.excluded != "" || median < 0 {
			return groups
		}
		if strategy == model.RuleStrategySpeed && median > groups[0].median+selectionCurrentToleranceMs {
			return groups
		}
	} else if entry.excluded != "" || entry.address != "" || len(entry.latencies) != 0 {
		return groups
	}

	key := physicalNodeKey(entry)
	groupIndex := -1
	for index := range groups {
		if groups[index].key == key {
			groupIndex = index
			break
		}
	}
	if groupIndex < 0 {
		return groups
	}
	if groupIndex > 0 {
		group := groups[groupIndex]
		groups = slices.Delete(groups, groupIndex, groupIndex+1)
		groups = slices.Insert(groups, 0, group)
	}
	for index, candidate := range groups[0].candidates {
		if candidate != entry {
			continue
		}
		groups[0].candidates = slices.Delete(groups[0].candidates, index, index+1)
		groups[0].candidates = slices.Insert(groups[0].candidates, 0, entry)
		break
	}
	return groups
}

func latencyRank(latencies []int) int {
	median := medianLatency(latencies)
	if median < 0 {
		return noLatencyRank
	}
	return median
}

func physicalNodeKey(entry *candidate) string {
	if entry.node.ProviderKind != "" && entry.node.ID != "" {
		return entry.node.ProviderKind + "\x00" + entry.node.ID
	}
	if entry.address != "" {
		return "addr\x00" + entry.address
	}
	return "node\x00" + entry.node.ID
}

// markUnreachable 把所有参与探测但没有任何一轮成功的候选标记为不可达，便于优选记录展示原因。
func markUnreachable(candidates []*candidate, chosen *candidate) {
	for _, entry := range candidates {
		if entry == chosen || entry.excluded != "" || len(entry.latencies) == 0 {
			continue
		}
		if medianLatency(entry.latencies) >= 0 {
			continue
		}
		entry.excluded = model.ExcludeUnreachable
		entry.excludeReason = fmt.Sprintf("%d 轮 TCP 连接探测均未成功", len(entry.latencies))
	}
}

// medianLatency 返回候选节点成功轮次的中位数，-1 表示没有任何一轮成功。
func medianLatency(latencies []int) int {
	successes := make([]int, 0, len(latencies))
	for _, latency := range latencies {
		if latency >= 0 {
			successes = append(successes, latency)
		}
	}
	if len(successes) == 0 {
		return -1
	}
	slices.Sort(successes)
	middle := len(successes) / 2
	if len(successes)%2 == 1 {
		return successes[middle]
	}
	return (successes[middle-1] + successes[middle]) / 2
}

// buildProbes 把候选节点转换为优选记录中的探针条目。
func buildProbes(candidates []*candidate, chosen *candidate) []model.SelectionProbe {
	probes := make([]model.SelectionProbe, 0, len(candidates))
	for _, entry := range candidates {
		probe := model.SelectionProbe{
			ProviderID:    entry.node.ProviderID,
			ProviderName:  entry.node.ProviderName,
			NodeID:        entry.node.ID,
			NodeName:      entry.node.Name,
			Address:       entry.address,
			Excluded:      entry.excluded,
			ExcludeReason: entry.excludeReason,
			Chosen:        chosen != nil && chosen == entry,
		}
		if len(entry.latencies) > 0 {
			probe.LatenciesMs = append([]int(nil), entry.latencies...)
		}
		probes = append(probes, probe)
	}
	return probes
}

// selectionFailure 记录失败原因并保存优选记录，然后返回原始错误。
func (s *Service) selectionFailure(ctx context.Context, record model.SelectionRecord, candidates []*candidate, err error) (provider.NodeWithProvider, error) {
	s.failSelection(ctx, record, candidates, err)
	return provider.NodeWithProvider{}, err
}

func (s *Service) failSelection(ctx context.Context, record model.SelectionRecord, candidates []*candidate, err error) {
	record.Error = err.Error()
	record.Probes = buildProbes(candidates, nil)
	s.saveSelection(ctx, record)
}

func (s *Service) finishSelection(ctx context.Context, plan selectionPlan, chosen *candidate) {
	if plan.manual {
		return
	}
	plan.record.ChosenNodeID = chosen.node.ID
	plan.record.ChosenName = chosen.node.Name
	plan.record.Probes = buildProbes(plan.candidates, chosen)
	s.saveSelection(ctx, plan.record)
}

// saveSelection 持久化一次优选记录，并在保存成功后向订阅 node_selected 的渠道推送通知。
// 保存与推送失败只写日志，不影响节点选择结果；至少一个渠道推送成功才把 Notified 置为 true。
func (s *Service) saveSelection(ctx context.Context, record model.SelectionRecord) {
	if record.Probes == nil {
		record.Probes = []model.SelectionProbe{}
	}
	saved, err := s.store.SaveSelection(record)
	if err != nil {
		s.logger.Printf("保存节点优选记录失败: %v", err)
		return
	}
	if s.suppressSelectionNotify || ctx.Err() != nil {
		return
	}
	notifyCtx, cancel := context.WithTimeout(ctx, selectionNotifyTimeout)
	defer cancel()
	title, description := selectionNotification(saved)
	if s.notifyEvent(notifyCtx, model.NotifyEventNodeSelected, title, description) == 0 {
		return
	}
	saved.Notified = true
	if _, err := s.store.SaveSelection(saved); err != nil {
		s.logger.Printf("更新节点优选记录的推送状态失败: %v", err)
	}
}

// selectionStrategy 返回写入优选记录的检测策略，空值按可用性策略处理。
func selectionStrategy(strategy string) string {
	if strategy == "" {
		return model.RuleStrategyAvailability
	}
	return strategy
}

// noCandidateError 汇总端口相关的排除原因，给出可读的失败提示。
// 仅离线或协议不满足时沿用原有文案，避免改变既有提示。
func noCandidateError(candidates []*candidate) error {
	const message = "规则中没有在线、有余量且支持此协议的节点"
	if summary := portExclusionSummary(candidates); summary != "" {
		return &provider.ValidationError{Message: message + "（" + summary + "）"}
	}
	return &provider.ValidationError{Message: message}
}

func followedNodeCandidateError(candidates []*candidate) error {
	for _, entry := range candidates {
		if entry.excludeReason != "" {
			return &provider.ValidationError{Message: "跟随的节点不可用：" + entry.excludeReason}
		}
	}
	return &provider.ValidationError{Message: "跟随的节点不可用，已跳过启动"}
}

// portExclusionSummary 汇总固定端口相关的排除原因。
func portExclusionSummary(candidates []*candidate) string {
	portRange, portBusy := 0, 0
	for _, entry := range candidates {
		switch entry.excluded {
		case model.ExcludePortRange:
			portRange++
		case model.ExcludePortBusy:
			portBusy++
		}
	}
	parts := make([]string, 0, 2)
	if portRange > 0 {
		parts = append(parts, fmt.Sprintf("%d 个节点固定公网端口不在允许范围", portRange))
	}
	if portBusy > 0 {
		parts = append(parts, fmt.Sprintf("%d 个节点固定公网端口已被占用", portBusy))
	}
	return strings.Join(parts, "、")
}

// usableHost 判断节点主机名是否可能是可连接的公开地址。
func usableHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if host == "" {
		return false
	}
	return strings.IndexFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-')
	}) < 0
}
