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

	mu               sync.Mutex
	progress         selectionProgress
	plan             schedule.Plan
	nextCheck        time.Time
	recoverAfter     time.Time
	recheckNow       bool
	trafficSelection *model.SelectionRecord // 流量切换只发一次通知，并记录推送结果。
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
		s.recheckNow = true
		s.nextCheck = time.Time{}
		s.recoverAfter = time.Time{}
	}
	return withProcessStatus(tunnel, s.providers.ProcessStatus(), s.store.ActiveTunnelID()), nil
}

// SetAutoStart 保存隧道是否在程序启动时自动启动；不改变当前运行状态或恢复意图。
func (s *Service) SetAutoStart(id string, enabled bool) (model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.store.TunnelByID(id); !ok {
		return model.Tunnel{}, &store.NotFoundError{Message: "穿透不存在"}
	}
	tunnel, err := s.store.SetTunnelAutoStart(id, enabled)
	if err != nil {
		return tunnel, err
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
	next, err := s.store.ValidateTunnelUpdate(id, req)
	if err != nil {
		return tunnel, err
	}
	activeID := s.store.ActiveTunnelID()
	restart := activeID == id || next.Protocol == "http" || next.Protocol == "https"
	// 编辑后需要启动时，先检查部署组冲突，避免拆掉旧隧道后才发现无法启动。
	if restart && activeID != "" && activeID != id && activeID != tunnelFollowTargetID(next) {
		return tunnel, &provider.ConflictError{Message: "请先停止正在运行或等待恢复的隧道"}
	}
	if s.providers.IsLocalTunnelRunning(id) {
		if err := s.providers.StopTunnel(id); err != nil {
			return tunnel, err
		}
	} else if tunnel.RemoteID != "" && s.providers.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID) {
		if err := s.providers.StopTunnelProcess(tunnel.ProviderID, []string{tunnel.RemoteID}); err != nil {
			return tunnel, err
		}
	}
	if tunnel.RemoteID != "" || tunnel.RemoteName != "" {
		if err := s.providers.RemoveTunnel(ctx, tunnel); err != nil {
			return tunnel, err
		}
	}
	if !strings.EqualFold(tunnel.Hostname, next.Hostname) {
		if err := s.removeTunnelDNS(ctx, tunnel); err != nil {
			return tunnel, err
		}
	}
	updated, err := s.store.UpdateTunnel(id, req)
	if err != nil {
		return tunnel, err
	}
	if !restart {
		return updated, nil
	}
	s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	return s.startLocked(ctx, updated)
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
		s.recheckNow = true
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
	if tunnel.Status == "running" || tunnel.Status == "starting" {
		return tunnel, nil
	}
	return s.startLocked(ctx, tunnel)
}

// startLocked 供手动启动和编辑后的重建共用，调用方已持有 s.mu。
func (s *Service) startLocked(ctx context.Context, tunnel model.Tunnel) (model.Tunnel, error) {
	id := tunnel.ID
	status := s.providers.ProcessStatus()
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

// Restart 通过组长重启当前部署或重新优选，保留恢复意图和已启动的跟随成员。
func (s *Service) Restart(ctx context.Context, id string, reselect bool) (model.Tunnel, error) {
	if !s.mu.TryLock() {
		return model.Tunnel{}, &provider.ConflictError{Message: "隧道正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	item, ok := s.Get(id)
	if !ok {
		return item, &store.NotFoundError{Message: "隧道不存在"}
	}
	leaderID, err := s.resolveTunnelLeader(id)
	if err != nil {
		return item, err
	}
	leader, ok := s.store.TunnelByID(leaderID)
	if !ok || s.store.ActiveTunnelID() != leaderID || !s.providers.IsTunnelProcessRunning(item.ProviderID, item.RemoteID) {
		return item, &provider.ConflictError{Message: "请先启动需要重启的受管隧道"}
	}
	if reselect {
		if leader.EffectiveNodeMode() != model.NodeModeSchedule {
			return item, &store.ValidationError{Message: "固定节点不支持重新优选"}
		}
		_, err = s.deployWithOptions(ctx, leader, nil, selectionOptions{restart: true})
	} else {
		pattern, compileErr := regexp.Compile(s.store.Settings().StartupPattern)
		if compileErr != nil {
			return item, compileErr
		}
		group := []model.Tunnel{leader}
		for _, member := range s.tunnelGroup(leader) {
			if member.ID != leaderID && s.providers.IsTunnelProcessRunning(member.ProviderID, member.RemoteID) {
				group = append(group, member)
			}
		}
		restartErr := s.providers.RestartBound(ctx, group, pattern, s.notifyReady)
		err = restartErr
		if restartErr != nil {
			s.recoverAfter = time.Now().Add(retryDelay)
		}
		for _, member := range group {
			member.Status, member.LastError = "running", ""
			if restartErr != nil {
				member.Status, member.LastError = "stopped", restartErr.Error()
			}
			err = errors.Join(err, s.store.SaveTunnelRuntime(member))
		}
	}
	updated, _ := s.Get(id)
	return updated, err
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
		s.recheckNow = false
		s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	}
	if belongsToProcess || activeID == id {
		for _, member := range group {
			if member.ID == id {
				continue
			}
			member.Status, member.LastError = "stopped", ""
			_ = s.store.SaveTunnelRuntime(member)
		}
	}
	tunnel.Status, tunnel.LastError, tunnel.Recovering = "stopped", "", false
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
	s.startAutoStartTunnels(ctx)
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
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

// startAutoStartTunnels 在程序启动时启动标记了自启动的受管隧道。
// 受管隧道同一时间只能运行一个部署组，因此选择第一个自启动组启动并记录其余组的跳过原因。
func (s *Service) startAutoStartTunnels(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	if err := s.store.ResetTunnelRuntimeStatuses(); err != nil {
		s.logger.Printf("复位隧道运行状态失败: %v", err)
	}
	autoStart := make([]model.Tunnel, 0)
	for _, tunnel := range s.store.Tunnels() {
		if tunnel.AutoStart {
			autoStart = append(autoStart, tunnel)
		}
	}
	if len(autoStart) == 0 {
		s.clearStaleRecoveryAtStartup()
		return
	}

	groups := make(map[string][]string)
	order := make([]string, 0)
	names := make(map[string]string)
	for _, tunnel := range autoStart {
		leader, err := s.resolveTunnelLeader(tunnel.ID)
		if err != nil {
			s.logger.Printf("自启动跳过隧道 %s: %v", tunnel.Name, err)
			continue
		}
		if _, exists := groups[leader]; !exists {
			order = append(order, leader)
			names[leader] = tunnel.Name
		}
		groups[leader] = append(groups[leader], tunnel.ID)
	}
	if len(order) == 0 {
		s.clearStaleRecoveryAtStartup()
		return
	}
	for _, leader := range order[1:] {
		s.logger.Printf("自启动跳过隧道组 %s：同一时间只能运行一个受管部署组", names[leader])
	}
	if _, err := s.StartMany(ctx, groups[order[0]]); err != nil {
		s.logger.Printf("自启动隧道组 %s 失败: %v", names[order[0]], err)
	}
}

func (s *Service) clearStaleRecoveryAtStartup() {
	if s.store.ActiveTunnelID() == "" {
		return
	}
	s.mu.Lock()
	_ = s.cancelIdleRecoveryLocked(s.providers.ProcessStatus())
	s.mu.Unlock()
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

// HandleLivenessFailure 在运行中隧道存活检测失败时重新优选节点，并自动排除当前节点。
func (s *Service) HandleLivenessFailure(ctx context.Context, tunnelID, reason string) {
	if ctx.Err() != nil || !s.mu.TryLock() {
		return
	}
	defer s.mu.Unlock()

	activeID := s.store.ActiveTunnelID()
	if activeID == "" {
		return
	}
	leaderID, err := s.resolveTunnelLeader(tunnelID)
	if err != nil || leaderID != activeID {
		return
	}
	if !s.providers.ProcessStatus().Running {
		return
	}
	tunnel, exists := s.store.TunnelByID(tunnelID)
	if !exists {
		return
	}
	leader, exists := s.store.TunnelByID(leaderID)
	if !exists || leader.EffectiveNodeMode() != model.NodeModeSchedule || leader.ProviderID == "" || leader.NodeID == "" {
		return
	}
	ruleID := tunnel.RuleID
	if ruleID == "" {
		ruleID = leader.RuleID
	}
	rule, ok := s.store.RuleByID(ruleID)
	if !ok || !rule.LivenessEnabled {
		return
	}
	providerKind := ""
	if account, ok := s.store.ProviderByID(leader.ProviderID); ok {
		providerKind = account.Kind
	}
	excludeReason := "存活检测失败，已自动排除当前节点"
	if trimmed := strings.TrimSpace(reason); trimmed != "" {
		excludeReason += "（" + trimmed + "）"
	}
	s.logger.Printf("隧道 %s 存活检测失败（%s），触发重新优选并排除当前节点 %s", tunnel.Name, reason, leader.NodeName)
	if _, err := s.deployWithOptions(ctx, leader, nil, selectionOptions{
		excludeProviderID:   leader.ProviderID,
		excludeProviderKind: providerKind,
		excludeNodeID:       leader.NodeID,
		excludeReason:       excludeReason,
	}); err != nil && ctx.Err() == nil {
		s.logger.Printf("隧道 %s 存活检测切换节点失败: %v", leader.Name, err)
	}
}

func (s *Service) checkDue(ruleID string, now time.Time) bool {
	if s.recheckNow {
		return true
	}
	rule, exists := s.store.RuleByID(ruleID)
	if exists && !rule.ScheduleEnabled {
		s.plan = schedule.Plan{}
		s.nextCheck = time.Time{}
		return false
	}
	plan := schedule.Plan{Cron: "0 0 */6 * * *"}
	if exists {
		plan = rule.Plan()
	}
	// 运行中编辑规则时，从保存时刻按新计划计算，避免继续等待旧计划。
	if plan != s.plan {
		s.plan = plan
		anchor := plan.Start
		if anchor.IsZero() {
			anchor = now
		}
		s.nextCheck = plan.Next(anchor)
	}
	if s.nextCheck.IsZero() {
		return false
	}
	return !now.Before(s.nextCheck)
}

func (s *Service) deploy(ctx context.Context, tunnel model.Tunnel) (model.Tunnel, error) {
	return s.deployWithOptions(ctx, tunnel, nil, selectionOptions{})
}

func (s *Service) deployWithMembers(ctx context.Context, tunnel model.Tunnel, selected map[string]bool) (model.Tunnel, error) {
	return s.deployWithOptions(ctx, tunnel, selected, selectionOptions{})
}

func (s *Service) deployWithOptions(ctx context.Context, tunnel model.Tunnel, selected map[string]bool, opts selectionOptions) (model.Tunnel, error) {
	defer s.progress.clear()
	s.recheckNow = false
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
	tunnel, err := s.deployOnNode(ctx, tunnel, rule, managedRunning, selected, opts)
	s.plan = rule.Plan()
	s.recoverAfter = time.Now().Add(retryDelay)
	if err != nil {
		tunnel.LastError = err.Error()
		s.nextCheck = s.recoverAfter
	} else {
		tunnel.LastError = ""
		now := time.Now()
		if exists && !rule.ScheduleEnabled {
			s.plan = schedule.Plan{}
			s.nextCheck = time.Time{}
		} else {
			s.nextCheck = s.plan.Next(now)
			if s.nextCheck.IsZero() && !exists {
				s.nextCheck = schedule.Plan{Cron: "0 0 */6 * * *"}.Next(now)
			}
		}
	}
	err = errors.Join(err, s.store.SaveTunnelRuntime(tunnel))
	return withProcessStatus(tunnel, s.providers.ProcessStatus(), s.store.ActiveTunnelID()), err
}

func (s *Service) deployOnNode(ctx context.Context, tunnel model.Tunnel, rule model.Rule, running bool, selected map[string]bool, opts selectionOptions) (model.Tunnel, error) {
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
	plan, err := s.prepareSelection(ctx, tunnel, rule, running, domain, opts)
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
			if !plan.manual {
				s.progress.publish("deploying", plan.record, plan.candidates)
			}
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

			if !deployedGroup && opts.restart && tunnel.ProviderID == node.ProviderID && tunnel.NodeID == node.ID &&
				s.providers.IsTunnelProcessRunning(tunnel.ProviderID, tunnel.RemoteID) {
				if syncDNS != nil {
					deployErr = syncDNS(ctx)
				}
				if deployErr == nil {
					if node.Hostname != "" && tunnel.Hostname != "" {
						tunnel.NodeHostname = node.Hostname
					}
					deployErr = s.providers.RestartBound(ctx, []model.Tunnel{tunnel}, pattern, s.notifyReady)
				}
			} else if !deployedGroup {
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
	s.recheckNow = false
	s.nextCheck, s.recoverAfter = time.Time{}, time.Time{}
	if tunnel, ok := s.store.TunnelByID(activeID); ok {
		for _, member := range s.tunnelGroup(tunnel) {
			member.Status, member.LastError = "stopped", ""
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
	tunnel.Recovering = tunnel.ID == activeID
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
			if tunnel.Recovering && tunnel.LastError == "" && status.LastError != "" {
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
