package tunnels

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

// ExistingRemoteTunnels 返回账户在服务商上原有的隧道，排除本软件创建并留下的
// 随机名称隧道及本地仍保留绑定的隧道。
func (s *Service) ExistingRemoteTunnels(ctx context.Context, providerID string) ([]provider.Tunnel, error) {
	remote, err := s.providers.Tunnels(ctx, providerID)
	if err != nil {
		return nil, err
	}
	local := s.store.Tunnels()
	result := make([]provider.Tunnel, 0, len(remote))
	for _, tunnel := range remote {
		if tunnel.Managed || boundToLocalTunnel(tunnel, providerID, local) {
			continue
		}
		result = append(result, tunnel)
	}
	return result, nil
}

func boundToLocalTunnel(remote provider.Tunnel, providerID string, local []model.Tunnel) bool {
	for _, tunnel := range local {
		if tunnel.RemoteName != "" && tunnel.RemoteName == remote.Name {
			return true
		}
		if tunnel.ProviderID == providerID && tunnel.RemoteID != "" && tunnel.RemoteID == remote.ID {
			return true
		}
	}
	return false
}

func (s *Service) StartExistingRemoteTunnel(ctx context.Context, providerID, tunnelID string) (provider.ProcessStatus, error) {
	tunnelID = strings.TrimSpace(tunnelID)
	if tunnelID == "" {
		return provider.ProcessStatus{}, &provider.ValidationError{Message: "隧道 ID 为必填项"}
	}
	return s.StartExistingRemoteTunnels(ctx, providerID, []string{tunnelID})
}

// StartExistingRemoteTunnels 启动一组服务商原有隧道。
// 原有隧道与受管隧道使用独立 frpc 子进程，可以同时运行；只为尚未运行的隧道追加进程。
func (s *Service) StartExistingRemoteTunnels(ctx context.Context, providerID string, tunnelIDs []string) (provider.ProcessStatus, error) {
	if !s.mu.TryLock() {
		return provider.ProcessStatus{}, &provider.ConflictError{Message: "隧道正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	if _, ok := s.store.ProviderByID(providerID); !ok {
		return provider.ProcessStatus{}, &provider.NotFoundError{Message: "提供商账户不存在"}
	}
	ids := normalizeTunnelIDs(tunnelIDs)
	if len(ids) == 0 {
		return provider.ProcessStatus{}, &provider.ValidationError{Message: "请选择要启动的原有隧道"}
	}
	existing, err := s.ExistingRemoteTunnels(ctx, providerID)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	byID := make(map[string]provider.Tunnel, len(existing))
	for _, tunnel := range existing {
		byID[tunnel.ID] = tunnel
	}
	for _, id := range ids {
		if _, ok := byID[id]; !ok {
			return provider.ProcessStatus{}, &provider.NotFoundError{Message: "原有隧道不存在或由本软件管理"}
		}
	}

	status := s.providers.ProcessStatus()
	if err := s.cancelIdleRecoveryLocked(status); err != nil {
		return provider.ProcessStatus{}, err
	}

	runIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if !s.providers.IsTunnelProcessRunning(providerID, id) {
			runIDs = append(runIDs, id)
		}
	}
	if len(runIDs) == 0 {
		return s.providers.ProcessStatus(), nil
	}

	pattern, err := regexp.Compile(s.store.Settings().StartupPattern)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	logTunnels := make([]provider.LogTunnel, 0, len(runIDs))
	for _, id := range runIDs {
		name := id
		if tunnel, ok := byID[id]; ok {
			name = tunnel.Name
		}
		logTunnels = append(logTunnels, provider.LogTunnel{ID: id, Name: name})
	}
	return s.providers.StartProcess(ctx, providerID, runIDs, provider.ProcessStartOptions{
		ReadyPattern: pattern,
		LogTunnels:   logTunnels,
	})
}

func (s *Service) StopExistingRemoteTunnel(providerID, tunnelID string) (provider.ProcessStatus, error) {
	tunnelID = strings.TrimSpace(tunnelID)
	if tunnelID == "" {
		return provider.ProcessStatus{}, &provider.ValidationError{Message: "隧道 ID 为必填项"}
	}
	return s.StopExistingRemoteTunnels(providerID, []string{tunnelID})
}

func (s *Service) StopExistingRemoteTunnels(providerID string, tunnelIDs []string) (provider.ProcessStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.store.ProviderByID(providerID); !ok {
		return provider.ProcessStatus{}, &provider.NotFoundError{Message: "提供商账户不存在"}
	}
	ids := normalizeTunnelIDs(tunnelIDs)
	if len(ids) == 0 {
		return provider.ProcessStatus{}, &provider.ValidationError{Message: "请选择要停止的原有隧道"}
	}
	running := make([]string, 0, len(ids))
	for _, id := range ids {
		if s.providers.IsTunnelProcessRunning(providerID, id) {
			running = append(running, id)
		}
	}
	if len(running) == 0 {
		return s.providers.ProcessStatus(), nil
	}
	if err := s.providers.StopTunnelProcess(providerID, running); err != nil {
		return s.providers.ProcessStatus(), err
	}
	return s.providers.ProcessStatus(), nil
}

func (s *Service) DeleteExistingRemoteTunnel(ctx context.Context, providerID, tunnelID string) error {
	if !s.mu.TryLock() {
		return &provider.ConflictError{Message: "隧道正在更新，请稍后重试"}
	}
	defer s.mu.Unlock()
	tunnelID = strings.TrimSpace(tunnelID)
	if tunnelID == "" {
		return &provider.ValidationError{Message: "隧道 ID 为必填项"}
	}
	existing, err := s.ExistingRemoteTunnels(ctx, providerID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(existing, func(tunnel provider.Tunnel) bool { return tunnel.ID == tunnelID }) {
		return &provider.NotFoundError{Message: "原有隧道不存在或由本软件管理"}
	}
	if s.providers.IsTunnelProcessRunning(providerID, tunnelID) {
		if err := s.providers.StopTunnelProcess(providerID, []string{tunnelID}); err != nil {
			return err
		}
	}
	return s.providers.DeleteRemoteTunnel(ctx, providerID, tunnelID)
}
