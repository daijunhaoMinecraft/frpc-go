package tunnels

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/dns"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/schedule"
	"frpc-go/internal/store"
)

const (
	checkInterval = time.Second
	retryDelay    = time.Minute
	actionTimeout = 4 * time.Minute
)

type Service struct {
	store     *store.Store
	providers *provider.Manager
	logger    *log.Logger

	mu                      sync.Mutex
	plan                    schedule.Plan
	nextCheck               time.Time
	recoverAfter            time.Time
	suppressSelectionNotify bool
}

func New(data *store.Store, providers *provider.Manager, logger *log.Logger) *Service {
	return &Service{store: data, providers: providers, logger: logger}
}

func (s *Service) List() []model.Tunnel {
	tunnels := s.store.Tunnels()
	status := s.providers.ProcessStatus()
	activeID := s.store.ActiveTunnelID()
	for i := range tunnels {
		tunnels[i] = withProcessStatus(tunnels[i], status, activeID)
	}
	return tunnels
}

func (s *Service) Get(id string) (model.Tunnel, bool) {
	tunnel, exists := s.store.TunnelByID(id)
	if !exists {
		return tunnel, false
	}
	return withProcessStatus(tunnel, s.providers.ProcessStatus(), s.store.ActiveTunnelID()), true
}

func (s *Service) AssignRule(id, ruleID string) (model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tunnel, err := s.store.AssignTunnelRule(id, ruleID)
	if err != nil {
		return tunnel, err
	}
	if s.store.ActiveTunnelID() == id {
		s.nextCheck = time.Time{}
		s.recoverAfter = time.Time{}
	}
	return withProcessStatus(tunnel, s.providers.ProcessStatus(), s.store.ActiveTunnelID()), nil
}

func (s *Service) Update(ctx context.Context, id string, req model.EditTunnelRequest) (model.Tunnel, error) {
	if !s.mu.TryLock() {
		return model.Tunnel{}, &provider.ConflictError{Message: "隧道正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	tunnel, exists := s.store.TunnelByID(id)
	if !exists {
		return model.Tunnel{}, &store.NotFoundError{Message: "隧道不存在"}
	}
	if _, err := s.store.ValidateTunnelUpdate(id, req); err != nil {
		return tunnel, err
	}
	active := s.store.ActiveTunnelID() == id
	if s.providers.IsLocalTunnelRunning(id) {
		if err := s.providers.StopTunnel(id); err != nil {
			return tunnel, err
		}
	}
	if tunnel.RemoteID != "" || tunnel.RemoteName != "" {
		if err := s.providers.RemoveTunnel(ctx, tunnel); err != nil {
			return tunnel, err
		}
	}
	updated, err := s.store.UpdateTunnel(id, req)
	if err != nil {
		return tunnel, err
	}
	if !active {
		return updated, nil
	}
	s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	return s.deploy(ctx, updated)
}

func (s *Service) UpdateDomain(id string, req model.UpdateDomainRequest) (model.Domain, error) {
	if !s.mu.TryLock() {
		return model.Domain{}, &provider.ConflictError{Message: "隧道正在更新，请稍后保存域名设置"}
	}
	defer s.mu.Unlock()
	domain, err := s.store.UpdateDomain(id, req)
	if err != nil {
		return domain, err
	}
	if tunnel, ok := s.store.TunnelByID(s.store.ActiveTunnelID()); ok && tunnel.DomainID == id {
		s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	}
	return domain, nil
}

func (s *Service) Start(ctx context.Context, id string) (model.Tunnel, error) {
	if !s.mu.TryLock() {
		return model.Tunnel{}, &provider.ConflictError{Message: "穿透正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	tunnel, exists := s.Get(id)
	if !exists {
		return tunnel, &store.NotFoundError{Message: "穿透不存在"}
	}
	status := s.providers.ProcessStatus()
	if tunnel.Status == "running" || tunnel.Status == "starting" {
		return tunnel, nil
	}
	activeID := s.store.ActiveTunnelID()
	followID := tunnelFollowTargetID(tunnel)
	groupStart := followID != "" && (activeID == followID || activeID == id)
	if activeID != "" && activeID != id && !groupStart {
		if status.Running && status.LocalTunnelID != "" {
			return tunnel, &provider.ConflictError{Message: "请先停止正在运行或等待恢复的隧道"}
		}
		if err := s.cancelIdleRecoveryLocked(status); err != nil {
			return tunnel, err
		}
		activeID = ""
	}
	leaderID := id
	if followID != "" {
		leaderID = followID
	}
	if activeID != leaderID {
		if err := s.store.SetActiveTunnelID(leaderID); err != nil {
			return tunnel, err
		}
	}
	// 目标隧道尚未绑定节点时先按它自己的规则启动一次，随后当前隧道再跟随其绑定节点一起部署。
	if followID != "" {
		if target, ok := s.store.TunnelByID(followID); ok && (target.ProviderID == "" || target.NodeID == "") {
			if _, err := s.deploy(ctx, target); err != nil {
				return tunnel, err
			}
		}
	}
	return s.deploy(ctx, tunnel)
}

// StartMany 一次启动同一节点跟随组内的多条受管隧道。
// 当前后端同一时间只运行一个受管部署组，因此跨组多选会直接拒绝，避免只启动一部分。
func (s *Service) StartMany(ctx context.Context, ids []string) ([]model.Tunnel, error) {
	if !s.mu.TryLock() {
		return nil, &provider.ConflictError{Message: "穿透正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	ids = normalizeTunnelIDs(ids)
	if len(ids) == 0 {
		return nil, &provider.ValidationError{Message: "请选择要启动的隧道"}
	}
	selected := make(map[string]bool, len(ids))
	selectedTunnels := make(map[string]model.Tunnel, len(ids))
	leaders := make(map[string]struct{})
	leaderID := ""
	for _, id := range ids {
		tunnel, ok := s.store.TunnelByID(id)
		if !ok {
			return nil, &store.NotFoundError{Message: "穿透不存在"}
		}
		leader, err := s.resolveTunnelLeader(id)
		if err != nil {
			return nil, err
		}
		selected[id] = true
		selectedTunnels[id] = tunnel
		leaders[leader] = struct{}{}
		leaderID = leader
	}
	if len(leaders) > 1 {
		return nil, &provider.ValidationError{Message: "一次只能启动同一节点跟随组内的隧道，请只选择同一组内的隧道"}
	}
	status := s.providers.ProcessStatus()
	allRunning := status.Running
	if allRunning {
		for _, id := range ids {
			current, _ := s.Get(id)
			if current.Status != "running" && current.Status != "starting" {
				allRunning = false
				break
			}
		}
	}
	if allRunning {
		return s.selectedTunnels(ids), nil
	}

	activeID := s.store.ActiveTunnelID()
	activeLeader := ""
	if activeID != "" {
		if leader, err := s.resolveTunnelLeader(activeID); err == nil {
			activeLeader = leader
		} else {
			activeLeader = activeID
		}
	}
	if activeLeader != "" && activeLeader != leaderID {
		if status.Running && status.LocalTunnelID != "" {
			return nil, &provider.ConflictError{Message: "请先停止正在运行或等待恢复的隧道"}
		}
		if err := s.cancelIdleRecoveryLocked(status); err != nil {
			return nil, err
		}
		activeID = ""
	}
	if activeID != leaderID {
		if err := s.store.SetActiveTunnelID(leaderID); err != nil {
			return nil, err
		}
	}

	leaderTunnel, ok := s.store.TunnelByID(leaderID)
	if !ok {
		return nil, &store.NotFoundError{Message: "跟随目标隧道不存在"}
	}
	deployMain := leaderTunnel
	if !selected[leaderID] {
		// 只选中了跟随成员：目标节点已绑定时直接复用目标节点，避免重新执行目标规则。
		if leaderTunnel.ProviderID != "" && leaderTunnel.NodeID != "" {
			deployMain = selectedTunnels[ids[0]]
		}
	}
	if _, err := s.deployWithMembers(ctx, deployMain, selected); err != nil {
		return s.selectedTunnels(ids), err
	}
	return s.selectedTunnels(ids), nil
}

// StopMany 停止选中的受管隧道；停止组内任一成员会停止整个部署组，并清除恢复意图。
func (s *Service) StopMany(ids []string) ([]model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids = normalizeTunnelIDs(ids)
	if len(ids) == 0 {
		return nil, &provider.ValidationError{Message: "请选择要停止的隧道"}
	}
	var failures []error
	for _, id := range ids {
		if _, err := s.stop(id); err != nil {
			failures = append(failures, err)
		}
	}
	return s.selectedTunnels(ids), errors.Join(failures...)
}

func (s *Service) selectedTunnels(ids []string) []model.Tunnel {
	result := make([]model.Tunnel, 0, len(ids))
	for _, id := range ids {
		if tunnel, ok := s.Get(id); ok {
			result = append(result, tunnel)
		}
	}
	return result
}

// resolveTunnelLeader 返回隧道所属部署组的组长 ID，同时检查跟随目标存在且不是循环/链式跟随。
func (s *Service) resolveTunnelLeader(id string) (string, error) {
	seen := map[string]bool{}
	currentID := id
	for {
		if seen[currentID] {
			return "", &store.ValidationError{Message: "节点跟随隧道存在循环引用，请重新选择跟随目标"}
		}
		seen[currentID] = true
		tunnel, ok := s.store.TunnelByID(currentID)
		if !ok {
			return "", &store.ValidationError{Message: "跟随目标隧道不存在，请重新选择跟随目标"}
		}
		if tunnel.EffectiveNodeMode() != model.NodeModeMatch || tunnel.MatchTunnelID == "" {
			return currentID, nil
		}
		currentID = tunnel.MatchTunnelID
	}
}

func normalizeTunnelIDs(ids []string) []string {
	result := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, id)
	}
	return result
}

func (s *Service) Stop(id string) (model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stop(id)
}

func (s *Service) stop(id string) (model.Tunnel, error) {
	tunnel, exists := s.Get(id)
	if !exists {
		return tunnel, &store.NotFoundError{Message: "穿透不存在"}
	}
	belongsToProcess := s.providers.IsLocalTunnelRunning(id) ||
		tunnel.RemoteID != "" && s.providers.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID)
	group := s.tunnelGroup(tunnel)
	groupIDs := make(map[string]bool, len(group))
	for _, member := range group {
		groupIDs[member.ID] = true
	}
	if belongsToProcess {
		runningByProvider := make(map[string][]string)
		for _, member := range group {
			if member.RemoteID == "" || !s.providers.IsTunnelProcessRunning(member.ProviderID, member.RemoteID) {
				continue
			}
			runningByProvider[member.ProviderID] = append(runningByProvider[member.ProviderID], member.RemoteID)
		}
		for providerID, tunnelIDs := range runningByProvider {
			if err := s.providers.StopTunnelProcess(providerID, tunnelIDs); err != nil {
				return tunnel, err
			}
		}
	}
	if err := s.providers.StopTunnel(id); err != nil {
		return tunnel, err
	}
	activeID := s.store.ActiveTunnelID()
	clearActive := activeID == id || belongsToProcess || activeID != "" && groupIDs[activeID] && belongsToProcess
	if clearActive {
		if activeID != "" && (activeID == id || groupIDs[activeID]) {
			if err := s.store.SetActiveTunnelID(""); err != nil {
				return tunnel, err
			}
		}
		s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	}
	if belongsToProcess || activeID == id {
		for _, member := range group {
			if member.ID == id {
				continue
			}
			member.Status, member.LastError, member.AutoStart = "stopped", "", false
			_ = s.store.SaveTunnelRuntime(member)
		}
	}
	tunnel.Status, tunnel.LastError = "stopped", ""
	tunnel.AutoStart = false
	return tunnel, s.store.SaveTunnelRuntime(tunnel)
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if !s.mu.TryLock() {
		return &provider.ConflictError{Message: "隧道正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	tunnel, err := s.stop(id)
	if err != nil {
		return err
	}
	if err := s.providers.RemoveTunnel(ctx, tunnel); err != nil {
		return err
	}
	if err := s.removeTunnelDNS(ctx, tunnel); err != nil {
		return err
	}
	return s.store.DeleteTunnel(id)
}

func (s *Service) removeTunnelDNS(ctx context.Context, tunnel model.Tunnel) error {
	if tunnel.Protocol != "http" && tunnel.Protocol != "https" {
		return nil
	}
	if tunnel.DomainID == "" || strings.TrimSpace(tunnel.Hostname) == "" {
		return nil
	}
	for _, other := range s.store.Tunnels() {
		if other.ID != tunnel.ID && strings.EqualFold(strings.TrimSpace(other.Hostname), strings.TrimSpace(tunnel.Hostname)) {
			return nil
		}
	}
	domain, credentials, exists := s.store.DomainDNSConfig(tunnel.DomainID)
	if !exists {
		return nil
	}
	cleanupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return dns.RemoveManagedRecord(cleanupCtx, domain, credentials, tunnel.Hostname)
}

func (s *Service) StartProviderProcess(ctx context.Context, providerID string, tunnelIDs []string) (provider.ProcessStatus, error) {
	if !s.mu.TryLock() {
		return provider.ProcessStatus{}, &provider.ConflictError{Message: "隧道正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	status := s.providers.ProcessStatus()
	if err := s.cancelIdleRecoveryLocked(status); err != nil {
		return provider.ProcessStatus{}, err
	}
	if activeID := s.store.ActiveTunnelID(); activeID != "" {
		tunnel, _ := s.store.TunnelByID(activeID)
		if s.providers.IsLocalTunnelRunning(activeID) || s.providers.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID) {
			return provider.ProcessStatus{}, &provider.ConflictError{Message: "请先停止正在运行或等待恢复的隧道"}
		}
	}
	pattern, err := regexp.Compile(s.store.Settings().StartupPattern)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	return s.providers.StartProcess(ctx, providerID, tunnelIDs, provider.ProcessStartOptions{ReadyPattern: pattern})
}

func (s *Service) StopProviderProcess(providerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	status := s.providers.ProcessStatus()
	if id := s.store.ActiveTunnelID(); id != "" {
		tunnel, _ := s.store.TunnelByID(id)
		if tunnel.ProviderID == providerID || status.ProviderID == providerID && status.LocalTunnelID == id {
			_, err := s.stop(id)
			if err != nil {
				return err
			}
		}
	}
	return s.providers.StopProcess(providerID)
}

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	s.checkActiveTunnel(ctx)
	var nextTrafficCheck time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.checkActiveTunnel(ctx)
			if nextTrafficCheck.IsZero() || !now.Before(nextTrafficCheck) {
				nextTrafficCheck = now.Add(trafficCheckInterval)
				s.checkTrafficThreshold(ctx)
			}
		}
	}
}

func (s *Service) checkActiveTunnel(ctx context.Context) {
	if ctx.Err() != nil || !s.mu.TryLock() {
		return
	}
	defer s.mu.Unlock()
	id := s.store.ActiveTunnelID()
	if id == "" {
		return
	}
	status := s.providers.ProcessStatus()
	if status.LocalTunnelID != "" && status.LocalTunnelID != id ||
		!status.Running && time.Now().Before(s.recoverAfter) {
		return
	}
	tunnel, exists := s.store.TunnelByID(id)
	if !exists || status.Running && !s.checkDue(tunnel.RuleID, time.Now()) {
		return
	}
	if _, err := s.deploy(ctx, tunnel); err != nil && ctx.Err() == nil {
		s.logger.Printf("穿透 %s 自动优选失败: %v", tunnel.ID, err)
	}
}

func (s *Service) checkDue(ruleID string, now time.Time) bool {
	if s.nextCheck.IsZero() {
		return true
	}
	// 运行中编辑规则时，从保存时刻按新计划计算，避免继续等待旧计划。
	if plan := s.store.RulePlan(ruleID); plan != s.plan {
		s.plan = plan
		s.nextCheck = plan.Next(plan.Start)
	}
	return !now.Before(s.nextCheck)
}

func (s *Service) deploy(ctx context.Context, tunnel model.Tunnel) (model.Tunnel, error) {
	return s.deployWithMembers(ctx, tunnel, nil)
}

func (s *Service) deployWithMembers(ctx context.Context, tunnel model.Tunnel, selected map[string]bool) (model.Tunnel, error) {
	rule, exists := s.store.RuleByID(tunnel.RuleID)
	if !exists {
		rule = model.Rule{Strategy: model.RuleStrategySpeed}
	}
	if tunnel.RemotePortMode == "" {
		tunnel.RemotePortMode = model.RemotePortAuto
	}
	if tunnel.NodeMode == "" {
		tunnel.NodeMode = model.NodeModeSchedule
	}
	if tunnel.RemotePortMode == model.RemotePortMatch {
		tunnel.NodeMode = model.NodeModeMatch
	}
	if tunnel.RemotePortMode == model.RemotePortFixed {
		tunnel.RemotePort = tunnel.FixedRemotePort
	}
	status := s.providers.ProcessStatus()
	managedRunning := status.LocalTunnelID != "" ||
		tunnel.RemoteID != "" && s.providers.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID)
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	tunnel.Status = "stopped"
	if managedRunning {
		tunnel.Status = "running"
	}
	tunnel, err := s.deployOnNode(ctx, tunnel, rule, managedRunning, selected)
	s.plan = rule.Plan()
	s.recoverAfter = time.Now().Add(retryDelay)
	if err != nil {
		tunnel.LastError = err.Error()
		s.nextCheck = s.recoverAfter
	} else {
		tunnel.LastError = ""
		now := time.Now()
		s.nextCheck = s.plan.Next(now)
		if s.nextCheck.IsZero() {
			s.nextCheck = schedule.Plan{Cron: "0 0 */6 * * *"}.Next(now)
		}
	}
	err = errors.Join(err, s.store.SaveTunnelRuntime(tunnel))
	return withProcessStatus(tunnel, s.providers.ProcessStatus(), s.store.ActiveTunnelID()), err
}

func (s *Service) deployOnNode(ctx context.Context, tunnel model.Tunnel, rule model.Rule, running bool, selected map[string]bool) (model.Tunnel, error) {
	var followedTarget *model.Tunnel
	if tunnel.EffectiveNodeMode() == model.NodeModeMatch {
		target, ok := s.store.TunnelByID(tunnel.MatchTunnelID)
		if !ok || target.ID == tunnel.ID {
			return tunnel, &store.ValidationError{Message: "没有可用的指定隧道，已跳过启动"}
		}
		if target.UsesFollowedNode() {
			return tunnel, &store.ValidationError{Message: "跟随目标隧道已跟随其他隧道节点或端口，请重新选择"}
		}
		if model.FollowTargetConflict(tunnel, target) {
			return tunnel, &store.ValidationError{Message: "跟随目标与当前隧道的协议、外网端口和节点相同，请选择其他隧道"}
		}
		if tunnel.RemotePortMode == model.RemotePortMatch {
			tunnel.RemotePort = target.RemotePort
		}
		if target.ProviderID == "" || target.NodeID == "" {
			return tunnel, &store.ValidationError{Message: "跟随目标隧道尚未绑定节点，请先启动目标隧道"}
		}
		normalized := normalizeGroupLeader(target)
		followedTarget = &normalized
	}
	pattern, err := regexp.Compile(s.store.Settings().StartupPattern)
	if err != nil {
		return tunnel, err
	}
	var domain model.Domain
	var credentials model.DNSCredentials
	if tunnel.Protocol == "http" || tunnel.Protocol == "https" {
		var exists bool
		domain, credentials, exists = s.store.DomainDNSConfig(tunnel.DomainID)
		if !exists {
			return tunnel, &store.ValidationError{Message: "该隧道绑定的域名不存在"}
		}
	}
	plan, err := s.prepareSelection(ctx, tunnel, rule, running, domain)
	if err != nil {
		return tunnel, err
	}

	attempts := 0
	var lastProvisionErr error
	exhaustedAccounts := make(map[string]struct{})
attemptLoop:
	for _, group := range plan.groups {
		for _, entry := range group.candidates {
			if ctx.Err() != nil {
				break attemptLoop
			}
			if _, exhausted := exhaustedAccounts[entry.node.ProviderID]; exhausted {
				continue
			}
			node := entry.node
			var syncDNS func(context.Context) error
			if domain.AutoSwitch {
				syncDNS, err = dns.Prepare(ctx, domain, credentials, tunnel.DomainName, tunnel.Hostname, node.Hostname)
				if err != nil {
					s.finishSelection(ctx, plan, entry)
					return tunnel, err
				}
			}
			attempts++

			var deployErr error
			deployedGroup := false
			groupTunnels := s.deploymentGroup(tunnel, followedTarget, selected)
			if len(groupTunnels) > 1 {
				deployedGroup = true
				syncDNSMap := make(map[string]func(context.Context) error, len(groupTunnels))
				if syncDNS != nil {
					syncDNSMap[tunnel.ID] = syncDNS
				}
				for _, member := range groupTunnels {
					if member.ID == tunnel.ID {
						continue
					}
					memberSync, prepareErr := s.prepareMemberDNSSync(ctx, member, node.Hostname)
					if prepareErr != nil {
						s.finishSelection(ctx, plan, entry)
						return tunnel, prepareErr
					}
					if memberSync != nil {
						syncDNSMap[member.ID] = memberSync
					}
				}
				updated, err := s.providers.DeployTunnelGroup(ctx, groupTunnels, node, s.store.SaveTunnelRuntime, syncDNSMap, pattern, s.notifyReady)
				for _, item := range updated {
					if item.ID == tunnel.ID {
						tunnel = item
						break
					}
				}
				deployErr = err
			}

			if !deployedGroup {
				updated, err := s.providers.DeployTunnel(ctx, tunnel, node, s.store.SaveTunnelRuntime, syncDNS, pattern, s.notifyReady)
				tunnel = updated
				deployErr = err
			}
			if deployErr == nil {
				s.finishSelection(ctx, plan, entry)
				return tunnel, nil
			}
			if !isProvisionFailure(deployErr) {
				s.finishSelection(ctx, plan, entry)
				return tunnel, deployErr
			}
			markCreateFailed(entry, deployErr)
			lastProvisionErr = deployErr
			if ctx.Err() != nil {
				break attemptLoop
			}
			if isTunnelLimitFailure(deployErr) {
				exhaustedAccounts[node.ProviderID] = struct{}{}
				skipAccountCandidates(plan.groups, node.ProviderID, entry)
				if !hasRemainingAccountCandidate(plan.groups, exhaustedAccounts) {
					s.logger.Printf("节点 %s（账户 %s）已达到隧道数量上限，没有其他可用账号，跳过剩余全部节点: %v", node.Name, entry.node.ProviderName, deployErr)
					break attemptLoop
				}
				s.logger.Printf("节点 %s（账户 %s）已达到隧道数量上限，跳过该账号并尝试下一个账号: %v", node.Name, entry.node.ProviderName, deployErr)
				continue
			}
			s.logger.Printf("节点 %s（账户 %s）创建远端隧道失败，尝试下一个候选: %v", node.Name, entry.node.ProviderName, deployErr)
		}
	}

	var failure error
	switch {
	case ctx.Err() != nil:
		failure = ctx.Err()
	case lastProvisionErr != nil && attempts <= 1:
		failure = lastProvisionErr
	case lastProvisionErr != nil:
		failure = fmt.Errorf("候选节点均创建远端隧道失败（已尝试 %d 个）：%w", attempts, lastProvisionErr)
	default:
		failure = &provider.UpstreamError{Message: "没有可部署的候选节点"}
	}
	if !plan.manual {
		s.failSelection(ctx, plan.record, plan.candidates, failure)
	}
	return tunnel, failure
}

// tunnelFollowTargetID 返回节点跟随隧道所绑定的目标隧道 ID。
func tunnelFollowTargetID(tunnel model.Tunnel) string {
	if tunnel.EffectiveNodeMode() == model.NodeModeMatch {
		return tunnel.MatchTunnelID
	}
	return ""
}

func normalizeGroupLeader(target model.Tunnel) model.Tunnel {
	if target.RemotePortMode == "" {
		target.RemotePortMode = model.RemotePortAuto
	}
	if target.RemotePortMode == model.RemotePortFixed {
		target.RemotePort = target.FixedRemotePort
	}
	return target
}

// tunnelGroup 返回隧道所属的跟随组（目标隧道及所有跟随它的隧道）。
func (s *Service) tunnelGroup(tunnel model.Tunnel) []model.Tunnel {
	leaderID := tunnel.ID
	if tunnel.EffectiveNodeMode() == model.NodeModeMatch && tunnel.MatchTunnelID != "" {
		leaderID = tunnel.MatchTunnelID
	}
	all := s.store.Tunnels()
	group := make([]model.Tunnel, 0, len(all))
	for _, item := range all {
		if item.ID == leaderID || item.EffectiveNodeMode() == model.NodeModeMatch && item.MatchTunnelID == leaderID {
			group = append(group, item)
		}
	}
	if len(group) == 0 {
		return []model.Tunnel{tunnel}
	}
	return group
}

// deploymentGroup 构造本次一起部署的隧道列表，第一条始终是提供节点的目标隧道。
// 除本次启动的隧道外，也带上仍然处于运行状态的同组隧道，避免重新部署时把它们意外停掉。
func (s *Service) deploymentGroup(main model.Tunnel, followedTarget *model.Tunnel, selected map[string]bool) []model.Tunnel {
	all := s.store.Tunnels()
	if followedTarget != nil {
		leader := normalizeGroupLeader(*followedTarget)
		members := []model.Tunnel{leader}
		seen := map[string]bool{leader.ID: true}
		if !seen[main.ID] {
			members = append(members, main)
			seen[main.ID] = true
		}
		for _, item := range all {
			if seen[item.ID] || item.EffectiveNodeMode() != model.NodeModeMatch || item.MatchTunnelID != leader.ID || item.Status != "running" && !selected[item.ID] {
				continue
			}
			members = append(members, item)
			seen[item.ID] = true
		}
		return members
	}
	leader := normalizeGroupLeader(main)
	members := []model.Tunnel{leader}
	seen := map[string]bool{leader.ID: true}
	for _, item := range all {
		if seen[item.ID] || item.EffectiveNodeMode() != model.NodeModeMatch || item.MatchTunnelID != leader.ID || item.Status != "running" && !selected[item.ID] {
			continue
		}
		members = append(members, item)
		seen[item.ID] = true
	}
	return members
}

// cancelIdleRecoveryLocked 在受管 frpc 并未实际运行时清除等待恢复意图。
// 等待恢复不应阻塞手动启动其他隧道；运行中的受管进程仍保持原有的互斥限制。
func (s *Service) cancelIdleRecoveryLocked(status provider.ProcessStatus) error {
	activeID := s.store.ActiveTunnelID()
	if activeID == "" {
		return nil
	}
	if status.Running && status.LocalTunnelID != "" {
		return nil
	}
	if err := s.store.SetActiveTunnelID(""); err != nil {
		return err
	}
	s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	if tunnel, ok := s.store.TunnelByID(activeID); ok {
		for _, member := range s.tunnelGroup(tunnel) {
			member.Status, member.LastError, member.AutoStart = "stopped", "", false
			_ = s.store.SaveTunnelRuntime(member)
		}
	}
	return nil
}

func (s *Service) prepareMemberDNSSync(ctx context.Context, tunnel model.Tunnel, nodeHostname string) (func(context.Context) error, error) {
	if tunnel.Protocol != "http" && tunnel.Protocol != "https" {
		return nil, nil
	}
	domain, credentials, exists := s.store.DomainDNSConfig(tunnel.DomainID)
	if !exists {
		return nil, &store.ValidationError{Message: "该隧道绑定的域名不存在"}
	}
	if !domain.AutoSwitch {
		return nil, nil
	}
	return dns.Prepare(ctx, domain, credentials, tunnel.DomainName, tunnel.Hostname, nodeHostname)
}

func isProvisionFailure(err error) bool {
	var target *provider.ProvisionError
	return errors.As(err, &target)
}

func isTunnelLimitFailure(err error) bool {
	var target *provider.TunnelLimitError
	return errors.As(err, &target)
}

// skipAccountCandidates 把已达到隧道数量上限的账号下尚未尝试的候选标记为已排除，
// 避免后续节点继续使用该账号，也让优选记录能够解释跳过原因。
func skipAccountCandidates(groups []candidateGroup, accountID string, attempted *candidate) {
	const reason = "账号隧道数量已达上限，已跳过该账号的其余节点"
	for _, group := range groups {
		for _, entry := range group.candidates {
			if entry == attempted || entry.node.ProviderID != accountID || entry.excluded != "" {
				continue
			}
			entry.excluded = model.ExcludeCreateFailed
			entry.excludeReason = reason
		}
	}
}

// hasRemainingAccountCandidate 判断是否还有未耗尽账号的可尝试候选。
func hasRemainingAccountCandidate(groups []candidateGroup, exhaustedAccounts map[string]struct{}) bool {
	for _, group := range groups {
		for _, entry := range group.candidates {
			if entry.excluded != "" {
				continue
			}
			if _, exhausted := exhaustedAccounts[entry.node.ProviderID]; exhausted {
				continue
			}
			return true
		}
	}
	return false
}

func markCreateFailed(entry *candidate, err error) {
	entry.excluded = model.ExcludeCreateFailed
	entry.excludeReason = err.Error()
}

func (s *Service) notifyReady(tunnel model.Tunnel) {
	description := fmt.Sprintf("隧道：%s\n\n服务商账户：%s\n\n节点：%s", tunnel.Name, tunnel.ProviderName, tunnel.NodeName)
	if tunnel.RemoteAddress != "" {
		description += "\n\n公网入口：" + tunnel.RemoteAddress
	}
	s.notifyEvent(context.Background(), model.NotifyEventTunnelReady, "隧道启动成功", description)
}

func withProcessStatus(tunnel model.Tunnel, status provider.ProcessStatus, activeID string) model.Tunnel {
	tunnel.AutoStart = tunnel.ID == activeID
	member := processCarriesTunnel(status, tunnel)
	if member {
		if status.Running {
			tunnel.Status = "running"
			if status.State == provider.ProcessStarting {
				tunnel.Status = "starting"
				if tunnel.LastError == "" {
					tunnel.LastError = status.LastError
				}
			}
		} else {
			tunnel.Status = "stopped"
			if tunnel.AutoStart && tunnel.LastError == "" && status.LastError != "" {
				tunnel.LastError = fmt.Sprintf("frpc 进程退出：%s", status.LastError)
			}
		}
	} else if tunnel.Status == "running" || tunnel.Status == "starting" {
		tunnel.Status = "stopped"
	}
	return tunnel
}

func processCarriesTunnel(status provider.ProcessStatus, tunnel model.Tunnel) bool {
	if status.LocalTunnelID == tunnel.ID {
		return true
	}
	if !status.Running || tunnel.RemoteID == "" {
		return false
	}
	if len(status.Runs) > 0 {
		for _, run := range status.Runs {
			if run.ProviderID == tunnel.ProviderID && slices.Contains(run.TunnelIDs, tunnel.RemoteID) {
				return true
			}
		}
		return false
	}
	return status.ProviderID == tunnel.ProviderID && slices.Contains(status.TunnelIDs, tunnel.RemoteID)
}
