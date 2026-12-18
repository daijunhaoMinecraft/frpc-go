package provider

import (
	"context"

	"frpc-go/internal/model"
)

// Adapter 是一个 frp 服务商适配器。HTTP 层只依赖这组通用能力，
// 具体服务商（OpenFrp、后续其他服务商）在 internal/openfrp 或新包中实现。
type Adapter interface {
	Kind() string
	Name() string
	AuthMethods() []AuthMethod
	Capabilities() Capabilities

	Login(ctx context.Context, authType string, credentials map[string]string) (model.Provider, error)
	BeginAuth(ctx context.Context, method string, credentials map[string]string) (AuthChallenge, error)
	PollAuth(ctx context.Context, requestID string) (AuthResult, error)
	CancelAuth(requestID string)

	Tunnels(ctx context.Context, providerID string) ([]Tunnel, error)
	Nodes(ctx context.Context, providerID string) ([]Node, error)

	StartProcess(ctx context.Context, providerID string, tunnelIDs []string, options ProcessStartOptions) (ProcessStatus, error)
	StopProcess(providerID string) error
	ProcessStatus() ProcessStatus
	Logs(query LogQuery) LogPage
	ClearLogs()
}

// TunnelProvisioner 由支持创建和删除远程隧道的适配器实现。
// EnsureTunnel 根据本地隧道生成的稳定名称查找已创建的资源，允许安全重试。
type TunnelProvisioner interface {
	EnsureTunnel(ctx context.Context, accountID string, spec TunnelSpec) (Tunnel, error)
	RemoveTunnel(ctx context.Context, accountID string, spec TunnelSpec, remoteID string) error
}

// RemoteTunnelDeleter 由支持按远端 ID 删除服务商原有隧道的适配器实现。
// 与 RemoveTunnel 不同，它不要求本地保存过受管名称。
type RemoteTunnelDeleter interface {
	DeleteTunnel(ctx context.Context, accountID, remoteID string) error
}

// AccountInformer 由能够读取账户详细资料的适配器实现。
// 资料用于「服务商账户」页展示用户组、实名状态、流量与带宽限制等实时信息。
type AccountInformer interface {
	AccountDetail(ctx context.Context, providerID string) (AccountDetail, error)
}

// TrafficHistoryProvider 由能够读取账户流量历史的适配器实现。
// days 是期望的天数，服务商可以返回更少的数据点。
type TrafficHistoryProvider interface {
	TrafficHistory(ctx context.Context, providerID string, days int) (AccountTrafficHistory, error)
}

type ClientManager interface {
	ClientStatus() ClientRuntime
	InstallClient(context.Context) (ClientRuntime, error)
	RemoveClient() error
}

type ConfigProvider interface {
	BuildConfig(context.Context, string, []string) (string, string, error)
}

// ConfigStartProvider 允许同时实现 ConfigProvider 和参数启动的服务商
// 选择当前进程的启动方式。未实现该接口时，保留原有行为并使用配置文件启动，
// 便于后续接入只提供配置文件的 frp 服务商。
type ConfigStartProvider interface {
	UseConfigFile() bool
}

// ConfigFlagProvider 允许服务商指定其 frpc 接受的配置文件参数。
type ConfigFlagProvider interface {
	ConfigFlag() string
}

// PerTunnelProcessProvider 由按隧道分别启动 frpc 进程的适配器实现。
// 每个进程只承载一条隧道，其 stdout/stderr 可直接作为该隧道的完整日志。
type PerTunnelProcessProvider interface {
	UseProcessPerTunnel() bool
}

// TunnelProcessStopper 由按隧道独立启动进程的适配器实现，用于只停止指定隧道，
// 保留同组其他正在运行的隧道进程。
type TunnelProcessStopper interface {
	StopTunnels(providerID string, tunnelIDs []string) error
}

// ProcessLister 由能够同时承载多个独立 frpc 进程的适配器实现。
// 返回每个子进程的状态，供管理器在多个账户、原有隧道与受管隧道并存时准确定位进程。
type ProcessLister interface {
	Processes() []ProcessStatus
}
