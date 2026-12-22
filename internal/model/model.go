package model

import (
	"slices"
	"strings"
	"time"

	"frpc-go/internal/schedule"
)

type Settings struct {
	AutoUpdate              bool   `json:"autoUpdate"`
	GitHubDownloadMode      string `json:"githubDownloadMode"`
	GitHubDownloadSource    string `json:"githubDownloadSource"`
	PreferPremiumNodes      bool   `json:"preferPremiumNodes"`
	Theme                   string `json:"theme,omitempty"`
	StartupPattern          string `json:"startupPattern"`
	TrafficThresholdMiB     int64  `json:"trafficThresholdMiB"`
	DNSCheckServer          string `json:"dnsCheckServer"`
	DNSCheckIntervalSeconds int    `json:"dnsCheckIntervalSeconds"`
	ServerChanEnabled       bool   `json:"serverChanEnabled"`
	ServerChanConfigured    bool   `json:"serverChanConfigured"`
}

type UpdateSettingsRequest struct {
	AutoUpdate              *bool   `json:"autoUpdate"`
	GitHubDownloadMode      *string `json:"githubDownloadMode"`
	GitHubDownloadSource    *string `json:"githubDownloadSource"`
	PreferPremiumNodes      *bool   `json:"preferPremiumNodes"`
	Theme                   *string `json:"theme"`
	StartupPattern          *string `json:"startupPattern"`
	TrafficThresholdMiB     *int64  `json:"trafficThresholdMiB"`
	DNSCheckServer          *string `json:"dnsCheckServer"`
	DNSCheckIntervalSeconds *int    `json:"dnsCheckIntervalSeconds"`
	ServerChanEnabled       *bool   `json:"serverChanEnabled"`
	ServerChanSendKey       *string `json:"serverChanSendKey"`
}

// DefaultStartupPattern 识别 OpenFrp、SakuraFrp 与 LoliaFrp 的隧道启动成功日志。
// LoliaFRP-CLI 的中文输出顺序为「成功启动隧道」，与其他客户端的「启动成功」不同。
const DefaultStartupPattern = `(?i)(?:^|[\s\]】:：])(?:启动成功|成功启动隧道|隧道启动成功|代理启动成功)|\b(?:start proxy success(?:fully)?|proxy started successfully|successfully start(?:ed)? proxy)\b`

// ProviderLimit 是账户摘要里的一项配额，例如带宽限速或隧道数量。
// Value 保留服务商给出的数值与单位，前端只负责展示。
type ProviderLimit struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Provider 描述一个承载隧道的 frps 提供商账户。
// OpenFrp 账户登录成功后由后端写入，ID 会作为规则节点池的 providerId。
type Provider struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Endpoint      string `json:"endpoint"`
	Region        string `json:"region"`
	Clients       int    `json:"clients"`
	LatencyMs     *int   `json:"latencyMs"`
	Status        string `json:"status"`
	AccountID     int    `json:"accountId,omitempty"`
	AccountName   string `json:"accountName,omitempty"`
	Email         string `json:"email,omitempty"`
	Traffic       int64  `json:"traffic,omitempty"`
	TrafficLimit  int64  `json:"trafficLimit,omitempty"`
	Used          int    `json:"used,omitempty"`
	Proxies       int    `json:"proxies,omitempty"`
	FriendlyGroup string `json:"friendlyGroup,omitempty"`
	RealName      bool   `json:"realName,omitempty"`
	// RealNameStatus 是服务商返回的实名状态文案，例如「已实名」「认证中」。
	RealNameStatus string `json:"realNameStatus,omitempty"`
	// Limits 保存服务商给出的带宽、限速与隧道数量配额，供账户列表直接展示。
	Limits []ProviderLimit `json:"limits,omitempty"`
}

// Domain 是由 DNS 服务商托管的区域或站点配置。
// 凭据储存在 records.secret 中，不会出现在 API 响应或前端存储。
type Domain struct {
	ID         string    `json:"id"`
	Provider   string    `json:"provider"`
	Name       string    `json:"name"`
	ZoneID     string    `json:"zoneId,omitempty"`
	AutoSwitch bool      `json:"autoSwitch"`
	DNSProxied bool      `json:"dnsProxied"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
}

type DNSCredentials struct {
	ID     string `json:"id"`
	Secret string `json:"secret"`
}

// CreateDomainRequest 是 POST /api/domains 的请求体。
type CreateDomainRequest struct {
	Provider         string `json:"provider"`
	Name             string `json:"name"`
	ZoneID           string `json:"zoneId"`
	CredentialID     string `json:"credentialId"`
	CredentialSecret string `json:"credentialSecret"`
	APIToken         string `json:"apiToken"`
	AutoSwitch       *bool  `json:"autoSwitch"`
	DNSProxied       bool   `json:"dnsProxied"`
}

type UpdateDomainRequest struct {
	ZoneID           *string `json:"zoneId"`
	CredentialID     *string `json:"credentialId"`
	CredentialSecret *string `json:"credentialSecret"`
	APIToken         *string `json:"apiToken"`
	AutoSwitch       *bool   `json:"autoSwitch"`
	DNSProxied       *bool   `json:"dnsProxied"`
}

// 规则支持的节点选择方式。
const (
	RuleStrategyRandom = "random"
	RuleStrategySpeed  = "speed"

	RuleSpeedProbeTCPing  = "tcping"
	RuleSpeedProbePing    = "ping"
	DefaultRuleSpeedProbe = RuleSpeedProbeTCPing

	DefaultRulePingCount = 3
	MinRulePingCount     = 1
	MaxRulePingCount     = 10

	DefaultRuleCron          = "0 0 5 * * *"
	DefaultLivenessCheckCron = "@every 1m"
)

// 服务状态中隧道测活与运行状态的分类。
const (
	MonitorStatusReachable   = "reachable"
	MonitorStatusUnreachable = "unreachable"
	MonitorStatusPending     = "pending"
	MonitorStatusNotRunning  = "not_running"
	MonitorStatusStarting    = "starting"
	MonitorStatusNotDeployed = "not_deployed"
	MonitorStatusRunning     = "running"
	MonitorStatusUnprobeable = "unprobeable"
)

// ServiceCheck 是一次隧道 TCPing 测活记录。
type ServiceCheck struct {
	Time      time.Time `json:"time"`
	Up        bool      `json:"up"`
	LatencyMs *int      `json:"latencyMs,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// ServiceDNSCheck 只反映域名解析是否已生效，不参与 TCPing 可用率或自动切换。
type ServiceDNSCheck struct {
	Hostname  string    `json:"hostname"`
	Target    string    `json:"target,omitempty"`
	Server    string    `json:"server"`
	Proxied   bool      `json:"proxied,omitempty"`
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	Synced    bool      `json:"synced"`
	Message   string    `json:"message,omitempty"`
	// 节点地址不可见时，仅在本次部署内复用上一次成功解析的 IP。
	ResolvedIP string `json:"-"`
}

// ServiceTunnelMonitor 是「服务状态」页展示的一条隧道测活与运行状态。
type ServiceTunnelMonitor struct {
	TunnelID         string           `json:"tunnelId"`
	TunnelName       string           `json:"tunnelName"`
	Protocol         string           `json:"protocol"`
	ProviderID       string           `json:"providerId,omitempty"`
	ProviderName     string           `json:"providerName,omitempty"`
	NodeName         string           `json:"nodeName,omitempty"`
	RemoteAddress    string           `json:"remoteAddress,omitempty"`
	ProbeAddress     string           `json:"probeAddress,omitempty"`
	DNSCheck         *ServiceDNSCheck `json:"dnsCheck,omitempty"`
	RuleID           string           `json:"ruleId,omitempty"`
	RuleName         string           `json:"ruleName,omitempty"`
	IntervalCron     string           `json:"intervalCron"`
	LivenessTrigger  bool             `json:"livenessTrigger,omitempty"`
	Status           string           `json:"status"`
	StatusMessage    string           `json:"statusMessage,omitempty"`
	ProbingSupported bool             `json:"probingSupported"`
	LatencyMs        *int             `json:"latencyMs,omitempty"`
	AverageLatencyMs *int             `json:"averageLatencyMs,omitempty"`
	LastCheckedAt    *time.Time       `json:"lastCheckedAt,omitempty"`
	LastError        string           `json:"lastError,omitempty"`
	UptimePercent    float64          `json:"uptimePercent"`
	Checks           []ServiceCheck   `json:"checks"`
}

// ServiceStatus 是 GET /api/service-status 的响应。
type ServiceStatus struct {
	UpdatedAt               time.Time              `json:"updatedAt"`
	DNSCheckIntervalSeconds int                    `json:"dnsCheckIntervalSeconds"`
	Monitors                []ServiceTunnelMonitor `json:"monitors"`
	Total                   int                    `json:"total"`
	Reachable               int                    `json:"reachable"`
	Unreachable             int                    `json:"unreachable"`
	Pending                 int                    `json:"pending"`
	UptimePercent           float64                `json:"uptimePercent"`
}

// ServiceTunnelMonitorKey 唯一标识一条隧道的测活历史。
func ServiceTunnelMonitorKey(tunnelID string) string {
	return "tunnel|" + tunnelID
}

// RuleNode 是规则节点池中的一项。节点 ID 使用字符串，兼容不同服务商。
type RuleNode struct {
	ProviderKind string `json:"providerKind,omitempty"`
	ProviderID   string `json:"providerId"`
	ProviderName string `json:"providerName"`
	NodeID       string `json:"nodeId"`
	NodeName     string `json:"nodeName"`
	Hostname     string `json:"hostname,omitempty"`
	Port         string `json:"port,omitempty"`
}

// RuleNodeSelector 描述自动刷新节点池时使用的条件。
// 账户、地区和正则至少选择一种；同时填写的条件都必须满足。
type RuleNodeSelector struct {
	ProviderIDs []string `json:"providerIds,omitempty"`
	Pattern     string   `json:"pattern"`
	Regions     []string `json:"regions,omitempty"`
	ProviderID  string   `json:"providerId,omitempty"`
	OnlineOnly  bool     `json:"onlineOnly,omitempty"`
	// TitlePattern 按节点标题（服务商给出的 comments/标题）过滤，空值不限。
	TitlePattern string `json:"titlePattern,omitempty"`
	// DescriptionPattern 按节点简介（description）过滤，空值不限。
	DescriptionPattern string `json:"descriptionPattern,omitempty"`
}

// ProviderIDs 优先，兼容旧规则的单账户 providerId。
func (s RuleNodeSelector) IncludesProvider(id string) bool {
	if len(s.ProviderIDs) != 0 {
		return slices.Contains(s.ProviderIDs, id)
	}
	return s.ProviderID == "" || s.ProviderID == id
}

// 优选过程中节点被排除的原因。
const (
	ExcludeProtocol       = "protocol"        // 不支持隧道协议
	ExcludePortRange      = "port_range"      // 固定公网端口不在节点允许范围
	ExcludePortBusy       = "port_busy"       // 固定公网端口已被其他隧道占用
	ExcludeOffline        = "offline"         // 离线或满载
	ExcludeDNSTarget      = "dns_target"      // 没有公开的 DNS 目标
	ExcludeUnreachable    = "unreachable"     // TCP 探测全部失败
	ExcludeCreateFailed   = "create_failed"   // 远端隧道创建失败
	ExcludeLivenessFailed = "liveness_failed" // 存活检测失败
)

// SelectionProbe 是某个候选节点在一次优选中的测试结果。
// LatenciesMs 按测试轮次排列，-1 表示该轮超时或失败。
type SelectionProbe struct {
	ProviderKind  string `json:"providerKind,omitempty"`
	Premium       bool   `json:"premium,omitempty"`
	ProviderID    string `json:"providerId"`
	ProviderName  string `json:"providerName"`
	NodeID        string `json:"nodeId"`
	NodeName      string `json:"nodeName"`
	Address       string `json:"address,omitempty"`
	LatenciesMs   []int  `json:"latenciesMs,omitempty"`
	Excluded      string `json:"excluded,omitempty"`
	ExcludeReason string `json:"excludeReason,omitempty"`
	Chosen        bool   `json:"chosen"`
}

// SelectionRecord 是一次节点优选的完整记录，供「优选结果」页展示。
type SelectionRecord struct {
	ID           string           `json:"id"`
	TunnelID     string           `json:"tunnelId"`
	TunnelName   string           `json:"tunnelName"`
	RuleID       string           `json:"ruleId,omitempty"`
	RuleName     string           `json:"ruleName,omitempty"`
	Strategy     string           `json:"strategy"`
	SpeedProbe   string           `json:"speedProbe,omitempty"`
	Rounds       int              `json:"rounds"`
	Probes       []SelectionProbe `json:"probes"`
	ChosenNodeID string           `json:"chosenNodeId,omitempty"`
	ChosenName   string           `json:"chosenName,omitempty"`
	Error        string           `json:"error,omitempty"`
	Notified     bool             `json:"notified"`
	CreatedAt    time.Time        `json:"createdAt"`
}

// SelectionSummary 是「优选结果」左侧时间列表使用的一条摘要，
// 不包含每个候选节点的完整延迟数据。
type SelectionSummary struct {
	ID           string    `json:"id"`
	TunnelID     string    `json:"tunnelId"`
	TunnelName   string    `json:"tunnelName"`
	RuleID       string    `json:"ruleId,omitempty"`
	RuleName     string    `json:"ruleName,omitempty"`
	Strategy     string    `json:"strategy"`
	SpeedProbe   string    `json:"speedProbe,omitempty"`
	Rounds       int       `json:"rounds"`
	ProbeCount   int       `json:"probeCount"`
	ChosenNodeID string    `json:"chosenNodeId,omitempty"`
	ChosenName   string    `json:"chosenName,omitempty"`
	Error        string    `json:"error,omitempty"`
	Notified     bool      `json:"notified"`
	CreatedAt    time.Time `json:"createdAt"`
}

// 推送渠道支持的事件。渠道只接收已订阅事件的通知。
const (
	NotifyEventTunnelReady  = "tunnel_ready"
	NotifyEventNodeSelected = "node_selected"
)

// 当前支持的推送渠道类型。
const (
	// NotificationKindServerChan 使用 Server 酱 Max v1 接口，沿用原渠道标识。
	NotificationKindServerChan = "serverchan"
	// NotificationKindPushPlus 使用 PushPlus（推送加）的 token 推送到微信。
	NotificationKindPushPlus = "pushplus"
)

// NotificationKindInfo 描述一种推送渠道类型，供前端渲染类型选择、密钥标签和说明。
type NotificationKindInfo struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// SecretLabel 是该渠道密钥的展示名称，例如 Server 酱的 SendKey 或 PushPlus 的 Token。
	SecretLabel string `json:"secretLabel"`
	Description string `json:"description"`
}

// NotificationChannel 是一个推送渠道。SendKey / Token 等密钥不出现在响应中。
type NotificationChannel struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"` // serverchan 或 pushplus
	Name           string `json:"name"`
	Enabled        bool   `json:"enabled"`
	Configured     bool   `json:"configured"`
	NeedsMigration bool   `json:"needsMigration,omitempty"`
	// Events 订阅的事件：tunnel_ready、node_selected。
	Events    []string  `json:"events"`
	CreatedAt time.Time `json:"createdAt"`
}

// CreateNotificationChannelRequest 是 POST /api/notification-channels 的请求体。
type CreateNotificationChannelRequest struct {
	Kind    string   `json:"kind"`
	Name    string   `json:"name"`
	SendKey string   `json:"sendKey"`
	Enabled *bool    `json:"enabled"`
	Events  []string `json:"events,omitempty"`
}

// UpdateNotificationChannelRequest 是 PATCH /api/notification-channels/:id 的请求体。
// SendKey 非空替换密钥，空字符串移除密钥；其他字段为 nil 时保持原值。
type UpdateNotificationChannelRequest struct {
	Name    *string   `json:"name"`
	SendKey *string   `json:"sendKey"`
	Enabled *bool     `json:"enabled"`
	Events  *[]string `json:"events,omitempty"`
}

// Rule 是穿透隧道的节点调度规则。
type Rule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ScheduleEnabled 控制是否启用定时触发重新优选。
	ScheduleEnabled bool `json:"scheduleEnabled"`
	// Cron 是定时触发计划（6 段，含秒，或 @every 等描述符）。
	Cron string `json:"cron"`
	// IntervalHours 仅用于读取旧数据，加载时转换为 Cron 后清零。
	IntervalHours int `json:"intervalHours,omitempty"`
	// LivenessEnabled 控制是否开启存活检测并在失败时自动重新优选（排除当前节点）。
	LivenessEnabled bool `json:"livenessEnabled"`
	// LivenessCron 是存活检测间隔计划（如 @every 1m）。
	LivenessCron string `json:"livenessCron,omitempty"`
	Strategy     string `json:"strategy"`
	// SpeedProbe 是连接速度选择的探测方式：tcping（默认）或 ping。
	SpeedProbe string `json:"speedProbe"`
	// PingCount 是每次优选对每个候选节点执行的 TCPing（TCP 连接探测）轮数。
	PingCount        int               `json:"pingCount"`
	Nodes            []RuleNode        `json:"nodes"`
	NodeSelector     *RuleNodeSelector `json:"nodeSelector,omitempty"`
	NodesRefreshedAt *time.Time        `json:"nodesRefreshedAt,omitempty"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        *time.Time        `json:"updatedAt,omitempty"`
}

// EffectivePingCount 返回规则实际使用的探测轮数；旧数据缺少该字段时使用默认值。
func (r Rule) EffectivePingCount() int {
	if r.PingCount < MinRulePingCount || r.PingCount > MaxRulePingCount {
		return DefaultRulePingCount
	}
	return r.PingCount
}

// EffectiveSpeedProbe 返回速度选择实际使用的探测方式，缺省或非法值按 tcping 处理。
func (r Rule) EffectiveSpeedProbe() string {
	if strings.EqualFold(strings.TrimSpace(r.SpeedProbe), RuleSpeedProbePing) {
		return RuleSpeedProbePing
	}
	return RuleSpeedProbeTCPing
}

func (r Rule) Plan() schedule.Plan {
	if !r.ScheduleEnabled || strings.TrimSpace(r.Cron) == "" {
		return schedule.Plan{}
	}
	start := r.CreatedAt
	if r.UpdatedAt != nil {
		start = *r.UpdatedAt
	}
	return schedule.Plan{Cron: r.Cron, Start: start}
}

// LivenessPlan 返回存活检测的调度计划；未启用或计划为空时返回零值。
func (r Rule) LivenessPlan() schedule.Plan {
	if !r.LivenessEnabled || strings.TrimSpace(r.LivenessCron) == "" {
		return schedule.Plan{}
	}
	start := r.CreatedAt
	if r.UpdatedAt != nil {
		start = *r.UpdatedAt
	}
	return schedule.Plan{Cron: r.LivenessCron, Start: start}
}

// RefreshPlan 返回自动匹配规则更新候选节点池的计划；关闭定时触发时回退为每 6 小时刷新一次。
func (r Rule) RefreshPlan() schedule.Plan {
	if r.ScheduleEnabled && strings.TrimSpace(r.Cron) != "" {
		return r.Plan()
	}
	start := r.CreatedAt
	if r.UpdatedAt != nil {
		start = *r.UpdatedAt
	}
	return schedule.Plan{Cron: "@every 6h", Start: start}
}

// CreateRuleRequest 是 POST /api/rules 的请求体。
type CreateRuleRequest struct {
	Name            string            `json:"name"`
	ScheduleEnabled *bool             `json:"scheduleEnabled,omitempty"`
	Cron            string            `json:"cron"`
	LivenessEnabled *bool             `json:"livenessEnabled,omitempty"`
	LivenessCron    string            `json:"livenessCron,omitempty"`
	Strategy        string            `json:"strategy"`
	SpeedProbe      string            `json:"speedProbe"`
	PingCount       int               `json:"pingCount"`
	Nodes           []RuleNode        `json:"nodes"`
	NodeSelector    *RuleNodeSelector `json:"nodeSelector,omitempty"`
}

// UpdateRuleRequest 是 PUT /api/rules/:id 的请求体，字段与创建一致（整体替换）。
type UpdateRuleRequest = CreateRuleRequest

// TunnelOptions 保存服务商特有的隧道创建选项。
// 同一字段在对应服务商不适用时保持零值并忽略。
type TunnelOptions struct {
	// OpenFrp 选项。
	AutoTLS     string `json:"autoTls,omitempty"`
	Custom      string `json:"custom,omitempty"`
	DataEncrypt bool   `json:"dataEncrypt,omitempty"`
	DataGzip    bool   `json:"dataGzip,omitempty"`
	ForceHTTPS  bool   `json:"forceHttps,omitempty"`

	// SakuraFrp 选项。
	AutoHTTPS        string `json:"autoHttps,omitempty"`
	AutoHTTPSMode    string `json:"autoHttpsMode,omitempty"`
	AutoHTTPSPolicy  string `json:"autoHttpsPolicy,omitempty"`
	AccessPassword   string `json:"accessPassword,omitempty"`
	SakuraForceHTTPS int    `json:"sakuraForceHttps,omitempty"`
	SakuraMuxProfile string `json:"sakuraMuxProfile,omitempty"`
	SakuraMuxKey     string `json:"sakuraMuxKey,omitempty"`
	Extra            string `json:"extra,omitempty"`
}

// Tunnel 是一条穿透配置。
// 节点可由调度规则决定、直接选择普通创建的节点，或跟随指定隧道。
type Tunnel struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Description     string        `json:"description"`
	Protocol        string        `json:"protocol"`
	ProxyProtocol   bool          `json:"proxyProtocol"`
	Options         TunnelOptions `json:"options,omitempty"`
	RuleID          string        `json:"ruleId,omitempty"`
	RuleName        string        `json:"ruleName,omitempty"`
	LocalIP         string        `json:"localIp"`
	LocalPort       int           `json:"localPort"`
	NodeMode        string        `json:"nodeMode,omitempty"`
	RemotePort      int           `json:"remotePort,omitempty"`
	RemotePortMode  string        `json:"remotePortMode,omitempty"`
	FixedRemotePort int           `json:"fixedRemotePort,omitempty"`
	MatchTunnelID   string        `json:"matchTunnelId,omitempty"`
	DomainID        string        `json:"domainId,omitempty"`
	DomainName      string        `json:"domainName,omitempty"`
	Hostname        string        `json:"hostname,omitempty"`
	Status          string        `json:"status"`
	ProviderID      string        `json:"providerId,omitempty"`
	ProviderName    string        `json:"providerName,omitempty"`
	NodeID          string        `json:"nodeId,omitempty"`
	NodeName        string        `json:"nodeName,omitempty"`
	// NodeHostname 缓存部署时的节点地址，HTTP/HTTPS 测活可直接连接此地址。
	NodeHostname  string `json:"nodeHostname,omitempty"`
	RemoteID      string `json:"remoteId,omitempty"`
	RemoteName    string `json:"remoteName,omitempty"`
	RemoteAddress string `json:"remoteAddress,omitempty"`
	LastError     string `json:"lastError,omitempty"`
	// AutoStart 是用户保存的「程序启动时自动启动」偏好。
	AutoStart bool `json:"autoStart"`
	// Recovering 是运行时状态：当前隧道是否为等待恢复的活动隧道。
	Recovering bool      `json:"recovering,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
}

// CreateTunnelRequest 是 POST /api/tunnels 的请求体。
type CreateTunnelRequest struct {
	RuleIDProvided  bool          `json:"-"` // PUT 省略 ruleId 时保留原绑定，显式空字符串解除绑定。
	Name            string        `json:"name"`
	Description     string        `json:"description"`
	Protocol        string        `json:"protocol"`
	RuleID          string        `json:"ruleId"`
	LocalIP         string        `json:"localIp"`
	LocalPort       int           `json:"localPort"`
	NodeMode        string        `json:"nodeMode"`
	ProviderID      string        `json:"providerId"`
	ProviderName    string        `json:"providerName"`
	NodeID          string        `json:"nodeId"`
	NodeName        string        `json:"nodeName"`
	RemotePortMode  string        `json:"remotePortMode"`
	FixedRemotePort int           `json:"fixedRemotePort"`
	MatchTunnelID   string        `json:"matchTunnelId"`
	DomainID        string        `json:"domainId"`
	Subdomain       string        `json:"subdomain"`
	Hostname        string        `json:"hostname"`
	DomainName      string        `json:"domainName"`
	ProxyProtocol   bool          `json:"proxyProtocol"`
	Options         TunnelOptions `json:"options"`
	AutoStart       *bool         `json:"autoStart,omitempty"`
}

const (
	RemotePortAuto  = "auto"
	RemotePortFixed = "fixed"
	RemotePortMatch = "match"

	NodeModeSchedule = "schedule"
	NodeModeMatch    = "match"
	NodeModeManual   = "manual"
)

type EditTunnelRequest = CreateTunnelRequest

// EffectiveNodeMode 返回隧道的实际节点来源。
// 外网端口跟随指定隧道时，部署分组必须与目标处于同一节点，因此也按指定节点处理。
func (t Tunnel) EffectiveNodeMode() string {
	if t.NodeMode == NodeModeMatch || t.RemotePortMode == RemotePortMatch {
		return NodeModeMatch
	}
	if t.NodeMode == NodeModeManual {
		return NodeModeManual
	}
	return NodeModeSchedule
}

// UsesFollowedNode 判断隧道是否依赖另一条隧道提供节点或端口，
// 这类隧道不能再作为其他隧道的跟随目标，避免链式或循环依赖。
func (t Tunnel) UsesFollowedNode() bool {
	return t.EffectiveNodeMode() == NodeModeMatch
}

// KnownRemotePort 返回已经确定或配置的公网端口，供跟随目标冲突判断使用。
func (t Tunnel) KnownRemotePort() int {
	if t.RemotePort > 0 {
		return t.RemotePort
	}
	if t.RemotePortMode == RemotePortFixed && t.FixedRemotePort > 0 {
		return t.FixedRemotePort
	}
	return 0
}

// FollowTargetConflict 判断当前隧道跟随 target 后是否会与 target 构成
// 相同的「协议 + 外网端口 + 节点」组合。相同组合无法同时部署，也不能作为目标选择。
func FollowTargetConflict(current, target Tunnel) bool {
	if current.Protocol != target.Protocol {
		return false
	}
	// 外网端口跟随 target 时会完整复用 target 的端口与节点，同协议必定冲突。
	if current.RemotePortMode == RemotePortMatch {
		return true
	}
	if current.Protocol != "tcp" && current.Protocol != "udp" {
		return false
	}
	if current.RemotePortMode != RemotePortFixed || current.FixedRemotePort <= 0 {
		return false
	}
	targetPort := target.KnownRemotePort()
	return targetPort > 0 && current.FixedRemotePort == targetPort
}

// UpdateTunnelRequest 是 PATCH /api/tunnels/:id 的请求体。
// RuleID 为空字符串表示解除规则绑定。
type UpdateTunnelRequest struct {
	RuleID string `json:"ruleId"`
}

// CreateProviderRequest 是 POST /api/providers 的请求体。
// 不同服务商通过 authType + credentials 表达自己的登录参数。
type CreateProviderRequest struct {
	Provider    string            `json:"provider"`
	AuthType    string            `json:"authType"`
	Credentials map[string]string `json:"credentials"`
}

// CreateProviderAuthRequest 是 POST /api/provider-auth-requests 的请求体。
type CreateProviderAuthRequest struct {
	Provider    string            `json:"provider"`
	Method      string            `json:"method"`
	Credentials map[string]string `json:"credentials,omitempty"`
}

// StartProcessRequest 是 POST /api/process 的请求体。
// TunnelIDs 使用字符串，兼容不同服务商的隧道 ID 类型。
type StartProcessRequest struct {
	ProviderID string   `json:"providerId"`
	TunnelIDs  []string `json:"tunnelIds"`
}

// BatchTunnelsRequest 是批量启停受管隧道的请求体。
type BatchTunnelsRequest struct {
	IDs []string `json:"ids"`
}

// BatchProviderTunnelsRequest 是批量启停服务商原有隧道的请求体。
type BatchProviderTunnelsRequest struct {
	TunnelIDs []string `json:"tunnelIds"`
}
