package provider

import (
	"regexp"
	"runtime"
	"time"

	"frpc-go/internal/model"
)

const (
	AuthStatusPending    = "pending"
	AuthStatusAuthorized = "authorized"

	ProcessStopped  = "stopped"
	ProcessStarting = "starting"
	ProcessRunning  = "running"
	ProcessExited   = "exited"
)

// AuthField 描述登录时需要前端收集的一个字段。
type AuthField struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder,omitempty"`
	Secret      bool   `json:"secret,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// AuthMethod 描述服务商支持的一种登录方式。
// Type 为 remote 时走授权请求轮询；为 credentials 时前端提交 fields。
type AuthMethod struct {
	ID          string      `json:"id"`
	Label       string      `json:"label"`
	Type        string      `json:"type"`
	Description string      `json:"description,omitempty"`
	Fields      []AuthField `json:"fields,omitempty"`
}

// Capabilities 描述服务商适配器实现了哪些通用能力。
type Capabilities struct {
	Nodes            bool `json:"nodes"`
	NodeOptimization bool `json:"nodeOptimization"`
	Tunnels          bool `json:"tunnels"`
	Process          bool `json:"process"`
}

// CatalogItem 是 GET /api/provider-catalog 的一项。
type CatalogItem struct {
	Kind         string       `json:"kind"`
	Name         string       `json:"name"`
	AuthMethods  []AuthMethod `json:"authMethods"`
	Capabilities Capabilities `json:"capabilities"`
}

// AuthAction 告诉前端授权请求需要执行的下一步动作。
type AuthAction struct {
	Type    string `json:"type"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message,omitempty"`
}

// AccountLimit 是服务商账户的一项配额，Value 保留服务商给出的数值和单位。
// 例如带宽「1.5 Mbps」或隧道数量「3 / 10 条」，前端只负责展示。
// 与账户摘要共用同一结构，列表和详情展示的限制项保持一致。
type AccountLimit = model.ProviderLimit

// TrafficPoint 是流量历史中的一个数据点，Date 由服务商提供，
// 日粒度通常为 YYYY-MM-DD，部分服务商只返回 MM-DD。
type TrafficPoint struct {
	Date      string `json:"date"`
	UsedBytes int64  `json:"usedBytes"`
}

// AccountTrafficHistory 是账户最近一段时间的流量消耗。
// 服务商支持的粒度和范围不同，Points 按时间从旧到新排列。
type AccountTrafficHistory struct {
	ProviderID  string         `json:"providerId"`
	Kind        string         `json:"kind"`
	Granularity string         `json:"granularity"`
	Unit        string         `json:"unit"`
	Points      []TrafficPoint `json:"points"`
	FetchedAt   time.Time      `json:"fetchedAt"`
}

// AccountTraffic 是账户的流量统计，单位为 MiB。
// 服务商只提供其中一部分数据，未提供的项保持为零值或 nil。
type AccountTraffic struct {
	LeftMiB  *int64 `json:"leftMiB,omitempty"`
	TodayMiB *int64 `json:"todayMiB,omitempty"`
	LimitMiB *int64 `json:"limitMiB,omitempty"`
}

// TrafficOverviewAccount 是一个账户在统计窗口内的每日流量。
// Points 的日期统一为 YYYY-MM-DD；单个账户读取失败时 Error 非空，
// 其余账户和合计数据不受影响。
type TrafficOverviewAccount struct {
	ProviderID   string `json:"providerId"`
	ProviderName string `json:"providerName"`
	Kind         string `json:"kind"`
	// KindName 是适配器给出的服务商显示名称，例如「OpenFrp」「SakuraFrp」。
	KindName   string         `json:"kindName"`
	Points     []TrafficPoint `json:"points"`
	TodayBytes int64          `json:"todayBytes"`
	TotalBytes int64          `json:"totalBytes"`
	Error      string         `json:"error,omitempty"`
}

// TrafficOverview 汇总所有服务商账户最近 days 天的流量，
// 供「服务商账户」页的概览统计、趋势图和卡片迷你图使用。
// Points 是按日期合并后的合计值，Accounts 保留每个账户的独立序列。
type TrafficOverview struct {
	Days       int                      `json:"days"`
	Points     []TrafficPoint           `json:"points"`
	TodayBytes int64                    `json:"todayBytes"`
	TotalBytes int64                    `json:"totalBytes"`
	Accounts   []TrafficOverviewAccount `json:"accounts"`
	FetchedAt  time.Time                `json:"fetchedAt"`
}

// AccountDetail 是服务商账户的详细资料，用于「服务商账户」页展示
// 用户组、实名状态、流量和带宽限制等信息。字段来自服务商实时接口，
// 服务商没有提供的资料保持零值。
type AccountDetail struct {
	ProviderID   string     `json:"providerId"`
	Kind         string     `json:"kind"`
	AccountID    int        `json:"accountId,omitempty"`
	Username     string     `json:"username,omitempty"`
	Email        string     `json:"email,omitempty"`
	Group        string     `json:"group,omitempty"`
	GroupLevel   int        `json:"groupLevel,omitempty"`
	GroupExpires *time.Time `json:"groupExpires,omitempty"`
	RealName     bool       `json:"realName"`
	// RealNameStatus 是服务商给出的实名状态文案，例如「已实名」「认证中」。
	// 未填写时前端按 RealName 显示。
	RealNameStatus string         `json:"realNameStatus,omitempty"`
	RegisteredAt   string         `json:"registeredAt,omitempty"`
	Traffic        AccountTraffic `json:"traffic"`
	Limits         []AccountLimit `json:"limits,omitempty"`
	FetchedAt      time.Time      `json:"fetchedAt"`
}

// AuthChallenge 是 POST /api/provider-auth-requests 的响应。
type AuthChallenge struct {
	RequestID string     `json:"requestId"`
	ExpiresAt time.Time  `json:"expiresAt"`
	Action    AuthAction `json:"action"`
}

// AuthResult 是轮询服务商授权请求的响应。
type AuthResult struct {
	Status    string          `json:"status"`
	RequestID string          `json:"requestId"`
	ExpiresAt time.Time       `json:"expiresAt"`
	Provider  *model.Provider `json:"provider,omitempty"`
}

// Node 是跨服务商统一的节点展示结构。
type Node struct {
	Premium      bool     `json:"premium,omitempty"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Hostname     string   `json:"hostname"`
	Port         string   `json:"port"`
	Region       string   `json:"region"`
	Status       string   `json:"status"`
	Bandwidth    string   `json:"bandwidth"`
	Loaded       bool     `json:"loaded"`
	NeedRealName bool     `json:"needRealName"`
	Unavailable  bool     `json:"-"`
	PortRange    string   `json:"-"`
	Protocols    []string `json:"protocols"`
	Comments     string   `json:"comments,omitempty"`
	Description  string   `json:"description,omitempty"`
}

// NodeWithProvider 是跨账户节点选择的扁平结构。
type NodeWithProvider struct {
	ProviderID   string `json:"providerId"`
	ProviderName string `json:"providerName"`
	ProviderKind string `json:"providerKind"`
	Node
}

// Tunnel 是跨服务商统一的远程隧道展示结构。
type Tunnel struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DisplayName   string `json:"displayName,omitempty"`
	Type          string `json:"type"`
	LocalAddress  string `json:"localAddress"`
	RemoteAddress string `json:"remoteAddress"`
	Node          string `json:"node"`
	// 部分服务商仅在创建隧道后返回节点地址。
	NodeHostname string `json:"-"`
	Online       bool   `json:"online"`
	Enabled      bool   `json:"enabled"`
	RemotePort   int    `json:"remotePort,omitempty"`
	// Managed 表示该远端隧道由本软件创建，不对用户展示为“原有隧道”。
	Managed bool `json:"-"`
}

// TunnelSpec 是服务商创建远程隧道所需的通用配置。
type TunnelSpec struct {
	Name          string
	LegacyName    string
	LocalIP       string
	LocalPort     int
	RemotePort    int
	Protocol      string
	Hostname      string
	DomainName    string
	ProxyProtocol bool
	Options       model.TunnelOptions
	Node          Node
}

type ClientRuntime struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	BinaryName string `json:"binaryName"`
	Version    string `json:"version,omitempty"`
	Supported  bool   `json:"supported"`
	Installed  bool   `json:"installed"`
	Running    bool   `json:"running"`
	// DownloadURL 是当前已安装版本实际使用的下载地址（来自安装清单）。
	DownloadURL string `json:"downloadUrl,omitempty"`
	// Progress 在下载/更新进行中时非空，供前端显示进度条。
	Progress *ClientProgress `json:"progress,omitempty"`
}

type ProcessStartOptions struct {
	ReadyPattern *regexp.Regexp
	OnReady      func()
	// OnOutput 会在每行已脱敏的 frpc stdout/stderr 上回调，供适配器提取运行期信息；
	// 日志缓冲仍完整保留原始输出，不依赖该回调做隧道归属匹配。
	OnOutput     func(string)
	ConfigText   string
	ConfigFormat string
	// ConfigFlag 是配置文件启动参数。空值使用兼容大多数 frpc 版本的 -c。
	ConfigFlag string
	// ProxyProtocolV2 要求适配器在配置文件启动时为当前代理写入 v2 选项。
	ProxyProtocolV2 bool
	// LogTunnels 是本次进程承载的隧道 ID 与 frpc 远端隧道名。
	// 运行器把该进程的完整 stdout/stderr 写入这些隧道的日志缓冲，不解析日志内容。
	LogTunnels []LogTunnel
	// LocalTunnelIDs 是本次启动进程对应的本软件隧道 ID，用于后续按隧道精确停止。
	LocalTunnelIDs []string
}

// LogTunnel 是建立进程与隧道日志缓冲关联所需的一条隧道信息。
type LogTunnel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProcessStatus 是当前受管 frpc 进程的统一状态。
type ProcessStatus struct {
	State         string       `json:"state"`
	Running       bool         `json:"running"`
	PID           int          `json:"pid,omitempty"`
	ProviderID    string       `json:"providerId,omitempty"`
	ProviderName  string       `json:"providerName,omitempty"`
	TunnelIDs     []string     `json:"tunnelIds"`
	LocalTunnelID string       `json:"localTunnelId,omitempty"`
	StartedAt     *time.Time   `json:"startedAt,omitempty"`
	StoppedAt     *time.Time   `json:"stoppedAt,omitempty"`
	ExitCode      *int         `json:"exitCode,omitempty"`
	LastError     string       `json:"lastError,omitempty"`
	Platform      string       `json:"platform,omitempty"`
	ClientReady   bool         `json:"clientReady"`
	ClientVersion string       `json:"clientVersion,omitempty"`
	Runs          []ProcessRun `json:"runs,omitempty"`
}

// ProcessRun 是同一时刻实际运行的一条独立 frpc 进程。
// 原有隧道与受管隧道可以同时运行，因此进度状态需要保留每个进程所属账户与远端隧道。
type ProcessRun struct {
	ProviderID string     `json:"providerId"`
	PID        int        `json:"pid,omitempty"`
	State      string     `json:"state"`
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	TunnelIDs  []string   `json:"tunnelIds"`
}

// LogEntry 是进程输出或后端生命周期事件。日志不包含按输出内容推断的隧道归属。
type LogEntry struct {
	Seq    int64     `json:"seq"`
	Time   time.Time `json:"time"`
	Stream string    `json:"stream"`
	Text   string    `json:"text"`
}

// LogQuery 是 GET /api/process/logs 的查询条件。
// Tunnel 非空时返回承载该远端隧道的 frpc 进程的完整输出；General 为 true 时只返回进程生命周期等系统日志。
// 两者均为空时返回全部日志。
type LogQuery struct {
	After   int64
	Tunnel  string
	General bool
}

// LogPage 是 GET /api/process/logs 的响应。
type LogPage struct {
	Entries    []LogEntry `json:"entries"`
	NextCursor int64      `json:"nextCursor"`
	Dropped    bool       `json:"dropped"`
	Source     string     `json:"source,omitempty"`
	// Counts 以远端隧道名为键统计对应日志缓冲中的条数，空字符串表示系统 / 通用日志。
	Counts map[string]int `json:"counts"`
}

// SystemInfo 是当前后端运行平台。
type SystemInfo struct {
	OS       string `json:"os"`
	OSName   string `json:"osName"`
	Arch     string `json:"arch"`
	Platform string `json:"platform"`
}

// CurrentSystem 返回当前 Go 进程的操作系统与架构。
func CurrentSystem() SystemInfo {
	osName := runtime.GOOS
	switch runtime.GOOS {
	case "windows":
		osName = "Windows"
	case "linux":
		osName = "Linux"
	case "darwin":
		osName = "macOS"
	case "freebsd":
		osName = "FreeBSD"
	}
	return SystemInfo{
		OS:       runtime.GOOS,
		OSName:   osName,
		Arch:     runtime.GOARCH,
		Platform: runtime.GOOS + "/" + runtime.GOARCH,
	}
}
