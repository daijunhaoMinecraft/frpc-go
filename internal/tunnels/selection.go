package tunnels

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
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
	host          string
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

// selectionOptions 控制单次优选的附加排除条件（例如存活检测失败时排除当前节点）。
type selectionOptions struct {
	restart             bool
	excludeAccountID    string
	excludeProviderID   string
	excludeProviderKind string
	excludeNodeID       string
	excludeReason       string
}

// selectionPlan 保存一次优选的探测结果和按中位数排序后的候选组。
type selectionPlan struct {
	record     model.SelectionRecord
	candidates []*candidate
	groups     []candidateGroup
	manual     bool
}

// selectNode 按规则筛选候选节点，校验隧道要求并按节点选择方式选出最终节点。
// 每次尝试都会保存一条优选记录，并按渠道订阅情况推送通知；记录与推送失败不影响节点选择。
func (s *Service) selectNode(ctx context.Context, tunnel model.Tunnel, rule model.Rule, requireComplete bool, domain model.Domain) (provider.NodeWithProvider, error) {
	defer s.progress.clear()
	plan, err := s.prepareSelection(ctx, tunnel, rule, requireComplete, domain, selectionOptions{})
	if err != nil {
		return provider.NodeWithProvider{}, err
	}
	chosen := plan.groups[0].candidates[0]
	s.finishSelection(ctx, plan, chosen)
	return chosen.node, nil
}

// prepareSelection 收集候选、执行要求校验，并按随机或连接速度方式生成创建顺序。
func (s *Service) prepareSelection(ctx context.Context, tunnel model.Tunnel, rule model.Rule, requireComplete bool, domain model.Domain, opts selectionOptions) (selectionPlan, error) {
	fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	strategy := selectionStrategy(rule.Strategy)
	rounds := 0
	speedProbe := ""
	if strategy == model.RuleStrategySpeed {
		rounds = rule.EffectivePingCount()
		speedProbe = rule.EffectiveSpeedProbe()
	}
	record := model.SelectionRecord{
		TunnelID:   tunnel.ID,
		TunnelName: tunnel.Name,
		RuleID:     rule.ID,
		RuleName:   rule.Name,
		Strategy:   strategy,
		SpeedProbe: speedProbe,
		Rounds:     rounds,
		Probes:     []model.SelectionProbe{},
	}
	manual := tunnel.EffectiveNodeMode() == model.NodeModeManual
	if !manual {
		s.progress.publish("collecting", record, nil)
	}
	fail := func(pool candidatePool, err error) (selectionPlan, error) {
		if !manual {
			s.failSelection(ctx, record, pool.candidates, err)
		}
		return selectionPlan{record: record, candidates: pool.candidates, manual: manual}, err
	}

	pool, err := s.collectCandidatesExcept(fetchCtx, tunnel, rule, opts.excludeAccountID)
	if err != nil {
		return fail(pool, err)
	}

	missingDNSTarget := s.applyRequirements(fetchCtx, tunnel, domain, pool.candidates)
	if opts.excludeNodeID != "" {
		reason := strings.TrimSpace(opts.excludeReason)
		if reason == "" {
			reason = "存活检测失败，已自动排除当前节点"
		}
		for _, entry := range pool.candidates {
			if entry.excluded != "" {
				continue
			}
			sameAccountNode := entry.node.ProviderID == opts.excludeProviderID && entry.node.ID == opts.excludeNodeID
			samePhysicalNode := opts.excludeProviderKind != "" && entry.node.ProviderKind == opts.excludeProviderKind && entry.node.ID == opts.excludeNodeID
			if sameAccountNode || samePhysicalNode {
				entry.excluded = model.ExcludeLivenessFailed
				entry.excludeReason = reason
			}
		}
	}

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
			return fail(pool, &provider.ValidationError{Message: "账户剩余流量不超过阈值，已暂停使用：" + strings.Join(pool.trafficBlocked, "、")})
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

	if strategy == model.RuleStrategyRandom {
		groups, err := randomCandidateGroups(pool.candidates)
		if err != nil {
			return fail(pool, err)
		}
		prioritizePremium(groups, s.store.Settings().PreferPremiumNodes)
		return selectionPlan{record: record, candidates: pool.candidates, groups: groups}, nil
	}

	s.progress.publish("probing", record, pool.candidates)
	probeCandidates(ctx, pool.candidates, rounds, speedProbe, s.progress.measured)
	if err := ctx.Err(); err != nil {
		return fail(pool, err)
	}

	markUnreachable(pool.candidates, speedProbe)
	groups, err := rankCandidateGroups(tunnel, record.Strategy, pool.candidates)
	if err != nil {
		return fail(pool, err)
	}
	prioritizePremium(groups, s.store.Settings().PreferPremiumNodes)
	return selectionPlan{record: record, candidates: pool.candidates, groups: groups}, nil
}

// 保持各档内的随机或测速顺序，普通节点留作高级节点创建失败后的候选。
func prioritizePremium(groups []candidateGroup, enabled bool) {
	if !enabled {
		return
	}
	isPremium := func(g candidateGroup) bool {
		return slices.ContainsFunc(g.candidates, func(c *candidate) bool { return c.node.Premium })
	}
	slices.SortStableFunc(groups, func(a, b candidateGroup) int {
		if isPremium(a) == isPremium(b) {
			return 0
		}
		if isPremium(a) {
			return -1
		}
		return 1
	})
}

// collectCandidates 按规则、跟随端口的账户节点锁定和账户能力收集候选节点。
// 返回的节点只经过账户与规则筛选，协议、在线状态、端口等隧道要求由 applyRequirements 逐项校验。
func (s *Service) collectCandidates(ctx context.Context, tunnel model.Tunnel, rule model.Rule) (candidatePool, error) {
	return s.collectCandidatesExcept(ctx, tunnel, rule, "")
}

func (s *Service) collectCandidatesExcept(ctx context.Context, tunnel model.Tunnel, rule model.Rule, excludedAccount string) (candidatePool, error) {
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
			rule.NodeSelector != nil && !rule.NodeSelector.IncludesProvider(account.ID) {
			continue
		}
		if account.ID == excludedAccount {
			pool.trafficBlocked = append(pool.trafficBlocked, account.Name)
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
			return pool, &provider.ValidationError{Message: fmt.Sprintf("账户 %s 剩余流量 %d MiB 不超过阈值 %d MiB，无法使用所选节点", account.Name, left, threshold)}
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
			return pool, &provider.ValidationError{Message: fmt.Sprintf("跟随目标隧道所属账户 %s 剩余流量 %d MiB 不超过阈值 %d MiB，请先重新启动目标隧道", account.Name, left, threshold)}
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

// newCandidate 组装候选节点，并记录可用于 Ping/TCPing 探测的公开主机与地址。
func newCandidate(node provider.NodeWithProvider) *candidate {
	entry := &candidate{node: node}
	if usableHost(node.Hostname) {
		entry.host = node.Hostname
	}
	port, err := strconv.Atoi(node.Port)
	if err == nil && port > 0 && port <= 65535 && entry.host != "" {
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

// probeCandidates 将同一物理节点上相同的探测目标合并，分别保留账户的创建资格和失败原因。
func probeCandidates(ctx context.Context, candidates []*candidate, rounds int, probeType string, measured func([]int, int)) {
	budget := max(selectionProbeBudget, time.Duration(rounds)*selectionRoundTimeout+time.Second)
	probeCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	type probeKey struct{ physical, target string }
	targets := make(map[probeKey][]int)
	for i, entry := range candidates {
		target := entry.address
		if probeType == model.RuleSpeedProbePing {
			target = entry.host
		}
		if entry.excluded != "" || target == "" {
			continue
		}
		key := probeKey{physicalNodeKey(entry), target}
		targets[key] = append(targets[key], i)
		entry.latencies = make([]int, rounds)
		for n := range entry.latencies {
			entry.latencies[n] = -1
		}
	}
	for round := 0; round < rounds && probeCtx.Err() == nil; round++ {
		roundCtx, cancelRound := context.WithTimeout(probeCtx, selectionRoundTimeout)
		slots := make(chan struct{}, selectionProbeWorkers)
		var workers sync.WaitGroup
		for key, indices := range targets {
			workers.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				latency := measureNode(roundCtx, key.target, probeType)
				for _, index := range indices {
					candidates[index].latencies[round] = latency
				}
				measured(indices, latency)
			})
		}
		workers.Wait()
		cancelRound()
	}
}

func measureNode(ctx context.Context, target, probeType string) int {
	if ctx.Err() != nil {
		return -1
	}
	if probeType == model.RuleSpeedProbePing {
		latency, err := probePing(ctx, target)
		if err != nil {
			return -1
		}
		return latency
	}
	dialer := net.Dialer{Timeout: selectionDialTimeout}
	started := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return -1
	}
	latency := time.Since(started).Milliseconds()
	_ = conn.Close()
	return max(0, int(latency))
}

// randomCandidateGroups 按物理节点分组并随机打乱节点组和组内账户顺序。
// 同一物理节点的不同账户仍保持在同一组内，以便创建失败时先换账户再换节点。
func randomCandidateGroups(candidates []*candidate) ([]candidateGroup, error) {
	byNode := make(map[string]int, len(candidates))
	groups := make([]candidateGroup, 0, len(candidates))
	for _, entry := range candidates {
		if entry.excluded != "" {
			continue
		}
		key := physicalNodeKey(entry)
		if index, ok := byNode[key]; ok {
			groups[index].candidates = append(groups[index].candidates, entry)
			continue
		}
		byNode[key] = len(groups)
		groups = append(groups, candidateGroup{
			key:        key,
			order:      len(groups),
			median:     noLatencyRank,
			candidates: []*candidate{entry},
		})
	}
	if len(groups) == 0 {
		return nil, &provider.UpstreamError{Message: "没有可用于随机选择的候选节点"}
	}
	for index := len(groups) - 1; index > 0; index-- {
		swap := rand.IntN(index + 1)
		groups[index], groups[swap] = groups[swap], groups[index]
	}
	for index := range groups {
		group := &groups[index]
		for left := len(group.candidates) - 1; left > 0; left-- {
			swap := rand.IntN(left + 1)
			group.candidates[left], group.candidates[swap] = group.candidates[swap], group.candidates[left]
		}
	}
	return groups, nil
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
// 速度策略保留 15ms 内不切换的当前节点；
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
		return nil, &provider.UpstreamError{Message: "候选节点的延迟探测均未成功"}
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
func markUnreachable(candidates []*candidate, probeType string) {
	label := "TCPing"
	if probeType == model.RuleSpeedProbePing {
		label = "Ping"
	}
	for _, entry := range candidates {
		if entry.excluded != "" || len(entry.latencies) == 0 {
			continue
		}
		if medianLatency(entry.latencies) >= 0 {
			continue
		}
		entry.excluded = model.ExcludeUnreachable
		entry.excludeReason = fmt.Sprintf("%d 轮 %s 探测均未成功", len(entry.latencies), label)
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
			ProviderKind:  entry.node.ProviderKind,
			Premium:       entry.node.Premium,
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
	if s.trafficSelection != nil {
		*s.trafficSelection = saved
		return
	}
	if ctx.Err() != nil {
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

// selectionStrategy 返回写入优选记录的节点选择方式，空值按连接速度处理。
func selectionStrategy(strategy string) string {
	if strategy == model.RuleStrategyRandom {
		return model.RuleStrategyRandom
	}
	return model.RuleStrategySpeed
}

// noCandidateError 汇总端口与存活检测排除原因，给出可读的失败提示。
// 仅离线或协议不满足时沿用原有文案，避免改变既有提示。
func noCandidateError(candidates []*candidate) error {
	const message = "规则中没有在线、有余量且支持此协议的节点"
	if summary := portExclusionSummary(candidates); summary != "" {
		return &provider.ValidationError{Message: message + "（" + summary + "）"}
	}
	for _, entry := range candidates {
		if entry.excluded == model.ExcludeLivenessFailed {
			return &provider.ValidationError{Message: "存活检测失败并排除当前节点后，没有其他可用候选节点"}
		}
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
