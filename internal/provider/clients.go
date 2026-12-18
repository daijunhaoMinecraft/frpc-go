package provider

import (
	"context"
	"time"
)

// ClientProgress 描述正在进行的 frpc 下载。Phase: resolving / downloading / extracting。
type ClientProgress struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total,omitempty"`
	Source     string `json:"source,omitempty"`
}

// ClientRelease 是服务商当前发布的 frpc 版本与下载地址。
type ClientRelease struct {
	Kind            string    `json:"kind"`
	Name            string    `json:"name"`
	Installed       bool      `json:"installed"`
	CurrentVersion  string    `json:"currentVersion,omitempty"`
	LatestVersion   string    `json:"latestVersion"`
	FileName        string    `json:"fileName"`
	URLs            []string  `json:"urls"`
	Size            int64     `json:"size,omitempty"`
	UpdateAvailable bool      `json:"updateAvailable"`
	CheckedAt       time.Time `json:"checkedAt"`
}

// ClientUpdater 是可选能力：查询最新版本并原地更新 frpc。
type ClientUpdater interface {
	CheckClientRelease(context.Context) (ClientRelease, error)
	UpdateClient(context.Context) (ClientRuntime, error)
}

func (m *Manager) Clients() []ClientRuntime {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]ClientRuntime, 0, len(m.adapters))
	for _, adapter := range m.adapters {
		if client, ok := adapter.(ClientManager); ok {
			info := client.ClientStatus()
			info.Kind, info.Name = adapter.Kind(), adapter.Name()
			result = append(result, info)
		}
	}
	return result
}

func (m *Manager) InstallClient(ctx context.Context, kind string) (ClientRuntime, error) {
	if !m.processMu.TryLock() {
		return ClientRuntime{}, &ConflictError{Message: "frpc 正在操作中，请稍后重试"}
	}
	defer m.processMu.Unlock()
	adapter, client, err := m.clientManager(kind)
	if err != nil {
		return ClientRuntime{}, err
	}
	if _, err := client.InstallClient(ctx); err != nil {
		return ClientRuntime{}, err
	}
	info := client.ClientStatus()
	info.Kind, info.Name = adapter.Kind(), adapter.Name()
	return info, nil
}

// CheckClientRelease 只读查询，不占用进程锁，下载进行中也可调用。
func (m *Manager) CheckClientRelease(ctx context.Context, kind string) (ClientRelease, error) {
	adapter, updater, err := m.clientUpdater(kind)
	if err != nil {
		return ClientRelease{}, err
	}
	release, err := updater.CheckClientRelease(ctx)
	if err != nil {
		return ClientRelease{}, err
	}
	release.Kind, release.Name = adapter.Kind(), adapter.Name()
	return release, nil
}

func (m *Manager) UpdateClient(ctx context.Context, kind string) (ClientRuntime, error) {
	if !m.processMu.TryLock() {
		return ClientRuntime{}, &ConflictError{Message: "frpc 正在操作中，请稍后重试"}
	}
	defer m.processMu.Unlock()
	adapter, updater, err := m.clientUpdater(kind)
	if err != nil {
		return ClientRuntime{}, err
	}
	info, err := updater.UpdateClient(ctx)
	if err != nil {
		return ClientRuntime{}, err
	}
	info.Kind, info.Name = adapter.Kind(), adapter.Name()
	return info, nil
}

func (m *Manager) RemoveClient(kind string) error {
	if !m.processMu.TryLock() {
		return &ConflictError{Message: "frpc 正在操作中，请稍后重试"}
	}
	defer m.processMu.Unlock()
	_, client, err := m.clientManager(kind)
	if err != nil {
		return err
	}
	return client.RemoveClient()
}

func (m *Manager) clientManager(kind string) (Adapter, ClientManager, error) {
	adapter, ok := m.adapterForKind(kind)
	if !ok {
		return nil, nil, &NotFoundError{Message: "服务商不存在"}
	}
	client, ok := adapter.(ClientManager)
	if !ok {
		return nil, nil, &ValidationError{Message: "该服务商暂不支持管理客户端"}
	}
	return adapter, client, nil
}

func (m *Manager) clientUpdater(kind string) (Adapter, ClientUpdater, error) {
	adapter, _, err := m.clientManager(kind)
	if err != nil {
		return nil, nil, err
	}
	updater, ok := adapter.(ClientUpdater)
	if !ok {
		return nil, nil, &ValidationError{Message: "该服务商暂不支持检查客户端更新"}
	}
	return adapter, updater, nil
}
