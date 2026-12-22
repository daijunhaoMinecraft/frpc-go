export type ProviderKind = string

export type ProviderStatus = 'online' | 'offline'

// 跨作用域选择器只获取业务需要的引用字段。
export type ProviderOption = Pick<FrpProvider, 'id' | 'name' | 'kind' | 'accountName'>
export type DomainOption = Pick<FrpcDomain, 'id' | 'name' | 'autoSwitch' | 'dnsProxied' | 'provider'>
export type TunnelOption = Pick<Tunnel, 'id' | 'name' | 'domainId' | 'providerName' | 'nodeName' | 'remoteId' | 'remoteName'>
export type RemoteOption = Pick<RemoteTunnel, 'id' | 'name' | 'displayName' | 'node'>
export interface RuleOption {
  id: string
  name: string
  nodes: Pick<RuleNode, 'providerId' | 'providerKind'>[]
  nodeSelector?: Pick<RuleNodeSelector, 'providerIds' | 'providerId'>
}

export interface LoginCaptcha {
  id: string
  image: string
  expiresIn: number
}

export interface LoginRisk {
  ip: string
  reason: string
  lastFailure: string
  failures: number
  blockedUntil: string
  releasedAt: string
}

export interface LoginSecurity {
  limit: number
  windowMinutes: number
  blockMinutes: number
  now: string
  records: LoginRisk[]
}

export interface ConsoleUser {
  id: string
  username: string
  admin: boolean
  disabled: boolean
  scopes: string[]
}

export type UserInput = Omit<ConsoleUser, 'id'> & { password?: string }
export interface Session { setup?: boolean; user?: ConsoleUser }

export interface FrpProvider {
  id: string
  name: string
  kind: ProviderKind
  endpoint: string
  region: string
  clients: number
  latencyMs: number | null
  status: ProviderStatus
  accountId?: number
  accountName?: string
  email?: string
  traffic?: number
  trafficLimit?: number
  used?: number
  proxies?: number
  friendlyGroup?: string
  realName?: boolean
  realNameStatus?: string
  /** 服务商给出的带宽、限速与隧道数量配额，由账户摘要直接提供。 */
  limits?: ProviderAccountLimit[]
}

export interface ProviderAccountLimit {
  label: string
  value: string
}

export interface ProviderAccountTraffic {
  leftMiB?: number
  todayMiB?: number
  limitMiB?: number
}

export interface ProviderTrafficPoint {
  date: string
  usedBytes: number
}

export interface ProviderTrafficHistory {
  providerId: string
  kind: ProviderKind
  granularity: string
  unit: string
  points: ProviderTrafficPoint[]
  fetchedAt: string
}

/** 单个账户在概览窗口内的每日流量，日期统一为 YYYY-MM-DD。 */
export interface ProviderTrafficOverviewAccount {
  providerId: string
  providerName: string
  kind: ProviderKind
  /** 服务商显示名称，例如 OpenFrp、SakuraFrp。 */
  kindName?: string
  points: ProviderTrafficPoint[]
  todayBytes: number
  totalBytes: number
  /** 读取该账户流量失败时的提示，其他账户不受影响。 */
  error?: string
}

/** GET /api/traffic-overview：所有账户的每日流量汇总。 */
export interface ProviderTrafficOverview {
  days: number
  points: ProviderTrafficPoint[]
  todayBytes: number
  totalBytes: number
  accounts: ProviderTrafficOverviewAccount[]
  fetchedAt: string
}

/** 仪表盘实时面板中的一条隧道连接信息。 */
export interface DashboardTunnel {
  id: string
  name: string
  protocol: TunnelProtocol
  localIp: string
  localPort: number
  providerId?: string
  providerName?: string
  nodeName?: string
  remoteAddress?: string
  status: string
  running: boolean
  connections: number
  connectionsSupported: boolean
  connectionsError?: string
}

/** 仪表盘中一个服务商账户（用户）的 frpc 进程实时速率。 */
export interface DashboardAccount {
  providerId: string
  providerName: string
  kind: string
  kindName?: string
  processCount: number
  running: boolean
  /** frpc 进程 I/O 折算后的双向总速率（字节/秒）；无运行进程或尚未采样时省略。 */
  rateBytesPerSec?: number
}

/** GET /api/dashboard/live：每隧道连接数与每用户 frpc 进程实时速率。 */
export interface DashboardLive {
  updatedAt: string
  tunnels: DashboardTunnel[]
  accounts: DashboardAccount[]
  runningTunnels: number
  totalConnections: number
  totalRateBytesPerSec?: number
}

/** 服务商账户的实时详细资料，用于账户详情页展示流量和带宽限制。 */
export interface ProviderAccountDetail {
  providerId: string
  kind: ProviderKind
  accountId?: number
  username?: string
  email?: string
  group?: string
  groupLevel?: number
  groupExpires?: string
  realName: boolean
  realNameStatus?: string
  registeredAt?: string
  traffic?: ProviderAccountTraffic
  limits?: ProviderAccountLimit[]
  fetchedAt: string
}

export interface ProviderAuthField {
  name: string
  label: string
  placeholder?: string
  secret?: boolean
  required?: boolean
}

export interface ProviderAuthMethod {
  id: string
  label: string
  type: 'remote' | 'credentials'
  description?: string
  fields?: ProviderAuthField[]
}

export interface ProviderCapabilities {
  nodes: boolean
  nodeOptimization?: boolean
  tunnels: boolean
  process: boolean
}

export interface ProviderCatalogItem {
  kind: string
  name: string
  authMethods: ProviderAuthMethod[]
  capabilities: ProviderCapabilities
}

export interface ProviderAuthAction {
  type: string
  url?: string
  message?: string
}

export interface ProviderAuthChallenge {
  requestId: string
  expiresAt: string
  action: ProviderAuthAction
}

export interface ProviderAuthResult {
  status: 'pending' | 'authorized'
  requestId: string
  expiresAt: string
  provider?: FrpProvider
}

export interface SystemInfo {
  os: string
  osName: string
  arch: string
  platform: string
}

export interface LocalPort {
  protocol: 'tcp' | 'udp'
  address: string
  port: number
  pid?: number
  process?: string
}

export interface ClientRuntime {
  kind: string
  name: string
  binaryName: string
  version?: string
  supported: boolean
  installed: boolean
  running: boolean
  /** 当前已安装版本实际使用的下载地址。 */
  downloadUrl?: string
  /** 下载或更新进行中时存在。 */
  progress?: ClientProgress
}

export type ClientProgressPhase = 'resolving' | 'downloading' | 'extracting'

export interface ClientProgress {
  phase: ClientProgressPhase
  downloaded: number
  total?: number
  source?: string
}

/** GET /api/clients/:kind/release：服务商最新 frpc 版本与下载地址。 */
export interface ClientRelease {
  kind: string
  name: string
  installed: boolean
  currentVersion?: string
  latestVersion: string
  fileName: string
  urls: string[]
  size?: number
  updateAvailable: boolean
  checkedAt: string
}

export interface ProviderNode {
  premium?: boolean
  id: string
  name: string
  hostname: string
  port: string
  region: string
  status: string
  bandwidth: string
  loaded: boolean
  needRealName: boolean
  protocols: string[]
  comments?: string
  description?: string
}

export interface RemoteTunnel {
  id: string
  name: string
  displayName?: string
  type: string
  localAddress: string
  remoteAddress: string
  node: string
  online: boolean
  enabled: boolean
}

export type ProcessState = 'stopped' | 'starting' | 'running' | 'exited'

export interface ProcessRun {
  providerId: string
  pid?: number
  state: ProcessState
  tunnelIds: string[]
}

export interface ProcessStatus {
  state: ProcessState
  running: boolean
  pid?: number
  providerId?: string
  providerName?: string
  tunnelIds: string[]
  startedAt?: string
  stoppedAt?: string
  exitCode?: number
  lastError?: string
  platform?: string
  clientReady: boolean
  clientVersion?: string
  /** 每条独立 frpc 进程的状态；支持原有隧道与受管隧道同时运行。 */
  runs?: ProcessRun[]
}

export interface ProcessLogEntry {
  seq: number
  time: string
  stream: 'stdout' | 'stderr' | 'system'
  text: string
}

export interface ProcessLogPage {
  entries: ProcessLogEntry[]
  nextCursor: number
  dropped: boolean
  source?: string
  /** 以远端隧道名为键的日志缓冲条数，空字符串表示系统 / 通用日志。 */
  counts?: Record<string, number>
}

export type DomainProvider = 'cloudflare' | 'aliyun' | 'tencent' | 'huawei' | 'dnspod' | 'esa'

export type DomainStatus = 'configured'

export interface FrpcDomain {
  id: string
  provider: DomainProvider
  name: string
  zoneId?: string
  autoSwitch: boolean
  dnsProxied: boolean
  status: DomainStatus
  createdAt: string
}

export interface DomainZone {
  id: string
  name: string
}

export interface DomainCredentials {
  apiToken?: string
  credentialId?: string
  credentialSecret?: string
}

export interface CreateDomainInput extends DomainCredentials {
  provider: DomainProvider
  name: string
  zoneId: string
  autoSwitch: boolean
  dnsProxied: boolean
}

export type UpdateDomainInput = Omit<CreateDomainInput, 'provider' | 'name'>

/** 权限检查单项状态：通过、需处理、已跳过、未确认。 */
export type DomainPermissionStatus = 'ok' | 'failed' | 'skipped' | 'unknown'

export interface DomainPermissionCheck {
  id: string
  label: string
  status: DomainPermissionStatus
  message?: string
}

/** POST /api/domains/verify 的响应，逐项说明 DNS 同步权限。 */
export interface DomainPermissionReport {
  domainId?: string
  zoneId?: string
  zoneName?: string
  ok: boolean
  checks: DomainPermissionCheck[]
  checkedAt: string
}

export interface VerifyDomainInput extends DomainCredentials {
  provider?: DomainProvider
  domainId?: string
  name?: string
  zoneId?: string
}

/** 服务商上的一条解析记录。managed 表示由 HTTP/HTTPS 隧道自动同步创建。 */
export interface DnsRecord {
  id: string
  domainId: string
  name: string
  type: string
  content: string
  proxied: boolean
  managed: boolean
  /** 仅单值的 A、AAAA、CNAME 记录支持在界面编辑。 */
  editable: boolean
}

/** 新增或编辑手动解析记录。name 可填 @、相对主机记录或完整域名。 */
export interface SaveDnsRecordInput {
  name: string
  type: string
  content: string
  proxied: boolean
}

export interface ProviderNodeWithProvider extends ProviderNode {
  providerId: string
  providerName: string
  providerKind: string
}

export interface RuleNode {
  providerKind?: string
  providerId: string
  providerName: string
  nodeId: string
  nodeName: string
  hostname?: string
  port?: string
}

export type RuleStrategy = 'random' | 'speed'

export type RuleSpeedProbe = 'ping' | 'tcping'

/** 自动匹配条件：地区与名称/标题/简介正则至少填写一项，同时填写时需同时满足。 */
export interface RuleNodeSelector {
  providerIds?: string[]
  pattern: string
  /** 按节点标题（服务商给出的 comments/标题）过滤，空值不限。 */
  titlePattern?: string
  /** 按节点简介（description）过滤，空值不限。 */
  descriptionPattern?: string
  regions?: string[]
  providerId?: string
  onlineOnly: boolean
}

/** 节点正则预览的输入项。key 由前端生成，用于把匹配结果映射回节点。 */
export interface RuleNodePreviewNode {
  key: string
  name: string
  comments?: string
  description?: string
}

export interface RuleNodePreviewInput {
  pattern?: string
  titlePattern?: string
  descriptionPattern?: string
  nodes: RuleNodePreviewNode[]
}

export interface RuleNodePreviewResult {
  matched: string[]
}

export interface FrpcRule {
  id: string
  name: string
  scheduleEnabled: boolean
  cron: string
  livenessEnabled: boolean
  livenessCron?: string
  strategy: RuleStrategy
  speedProbe: RuleSpeedProbe
  pingCount: number
  nodes: RuleNode[]
  nodeSelector?: RuleNodeSelector
  nodesRefreshedAt?: string
  createdAt: string
  updatedAt?: string
}

export type CreateRuleInput = {
  name: string
  scheduleEnabled: boolean
  cron: string
  livenessEnabled: boolean
  livenessCron?: string
  strategy: RuleStrategy
  speedProbe: RuleSpeedProbe
  pingCount: number
} & ({ nodes: RuleNode[]; nodeSelector?: never } | { nodeSelector: RuleNodeSelector; nodes?: never })

/** PUT /api/rules/:id 整体替换规则，字段与创建一致。 */
export type UpdateRuleInput = CreateRuleInput

export type TunnelProtocol = 'tcp' | 'udp' | 'http' | 'https'

export type TunnelStatus = 'created' | 'starting' | 'running' | 'stopped'

export type TunnelNodeMode = 'manual' | 'schedule' | 'match'

/** 服务商特有的隧道创建选项；不适用的字段由对应服务商忽略。 */
export interface TunnelOptions {
  autoTls?: string
  custom?: string
  dataEncrypt?: boolean
  dataGzip?: boolean
  forceHttps?: boolean
  autoHttps?: string
  autoHttpsMode?: '' | 'http' | 'passthrough' | 'https'
  autoHttpsPolicy?: '' | 'loose' | 'exist' | 'strict'
  accessPassword?: string
  sakuraForceHttps?: number
  sakuraMuxProfile?: string
  sakuraMuxKey?: string
  extra?: string
}

export interface AppUpdateStatus {
  manualReason?: string
  current: string
  latest?: string
  notes?: string
  available: boolean
  autoUpdate: boolean
  phase: 'idle' | 'checking' | 'installing' | 'restarting'
  error?: string
  checkedAt?: string
}

export interface Settings {
  autoUpdate: boolean
  githubDownloadMode: 'direct' | 'mirror'
  githubDownloadSource: string
  preferPremiumNodes: boolean
  theme?: 'system' | 'light' | 'dark'
  startupPattern: string
  trafficThresholdMiB: number
  dnsCheckServer: string
  dnsCheckIntervalSeconds: number
  serverChanEnabled: boolean
  serverChanConfigured: boolean
}

export interface Tunnel {
  id: string
  name: string
  description: string
  protocol: TunnelProtocol
  ruleId?: string
  ruleName?: string
  localIp: string
  localPort: number
  nodeMode?: TunnelNodeMode
  remotePort?: number
  remotePortMode?: 'auto' | 'fixed' | 'match'
  fixedRemotePort?: number
  matchTunnelId?: string
  domainId?: string
  domainName?: string
  hostname?: string
  proxyProtocol: boolean
  options?: TunnelOptions
  status: TunnelStatus
  providerId?: string
  providerName?: string
  nodeId?: string
  nodeName?: string
  /** 服务商上的远端隧道 ID 与名称；日志接口按进程承载的隧道名查询完整输出。 */
  remoteId?: string
  remoteName?: string
  remoteAddress?: string
  lastError?: string
  /** 是否在程序启动时自动启动此隧道。 */
  autoStart: boolean
  /** 当前是否为本软件记录的等待恢复活动隧道（运行时派生字段）。 */
  recovering?: boolean
  createdAt: string
}

export interface CreateTunnelInput {
  name: string
  description: string
  protocol: TunnelProtocol
  /** 空字符串表示自动选择，编辑时省略则保留原规则。 */
  ruleId?: string
  localIp: string
  localPort: number
  nodeMode?: TunnelNodeMode
  providerId?: string
  providerName?: string
  nodeId?: string
  nodeName?: string
  remotePortMode?: 'auto' | 'fixed' | 'match'
  fixedRemotePort?: number
  matchTunnelId?: string
  domainId?: string
  subdomain?: string
  hostname?: string
  proxyProtocol: boolean
  options?: TunnelOptions
  autoStart?: boolean
}

export type UpdateTunnelInput = CreateTunnelInput

/** 隧道内网端口的实时连接数，来自本机 netstat 的已建立连接统计。 */
export interface TunnelConnections {
  port: number
  protocol: string
  /** 当前连接到内网端口的已建立连接数。 */
  count: number
  /** 该协议或平台无法统计连接数时为 false。 */
  supported: boolean
  error?: string
  fetchedAt: string
}

/** 按当前绑定生成的 frpc 配置文件，密钥已脱敏。 */
export interface TunnelConfig {
  /** toml 或 ini；生成失败时为空。 */
  format?: string
  content?: string
  /** 无法生成时的原因，例如隧道还没有部署到服务商。 */
  error?: string
  fetchedAt: string
}

/** 隧道所属服务商账户的流量。服务商只提供账户级流量，不提供按隧道拆分。 */
export interface TunnelTraffic {
  providerId?: string
  providerName?: string
  kind?: string
  group?: string
  todayMiB?: number
  leftMiB?: number
  limitMiB?: number
  error?: string
  fetchedAt: string
}

/** GET /api/tunnels/:id/detail：「隧道管理」详情抽屉的数据。 */
export interface TunnelDetail {
  tunnel: Tunnel
  process: ProcessStatus
  /** 当前运行的 frpc 是否正在承载这条隧道。 */
  managed: boolean
  connections: TunnelConnections
  config: TunnelConfig
  traffic: TunnelTraffic
  /** 该隧道最近的优选记录摘要，最多 5 条。 */
  selections: SelectionSummary[]
}

/** 优选过程中节点被排除的原因代码。 */
export type SelectionExcludeReason =
  | 'protocol'
  | 'port_range'
  | 'port_busy'
  | 'offline'
  | 'dns_target'
  | 'unreachable'
  | 'create_failed'
  | 'liveness_failed'

/** 某个候选节点在一次优选中的测试结果。latenciesMs 中 -1 表示该轮失败。 */
export interface SelectionProbe {
  providerKind?: string
  premium?: boolean
  providerId: string
  providerName: string
  nodeId: string
  nodeName: string
  address?: string
  latenciesMs?: number[]
  excluded?: SelectionExcludeReason
  excludeReason?: string
  chosen: boolean
}

/** GET /api/selections 的摘要，用于「优选结果」左侧时间列表。 */
export interface SelectionSummary {
  id: string
  tunnelId: string
  tunnelName: string
  ruleId?: string
  ruleName?: string
  strategy: RuleStrategy
  speedProbe?: RuleSpeedProbe
  rounds: number
  probeCount: number
  chosenNodeId?: string
  chosenName?: string
  error?: string
  notified: boolean
  createdAt: string
}

/** GET /api/selections/:id：一次完整优选记录，包含各轮延迟。 */
export interface SelectionRecord {
  id: string
  tunnelId: string
  tunnelName: string
  ruleId?: string
  ruleName?: string
  strategy: RuleStrategy
  speedProbe?: RuleSpeedProbe
  rounds: number
  probes: SelectionProbe[]
  chosenNodeId?: string
  chosenName?: string
  error?: string
  notified: boolean
  createdAt: string
}

export interface SelectionProgress {
  version: number
  stage: '' | 'collecting' | 'probing' | 'deploying'
  record: SelectionRecord | null
}

export type ServiceMonitorStatus =
  | 'reachable'
  | 'unreachable'
  | 'pending'
  | 'not_running'
  | 'starting'
  | 'not_deployed'
  | 'running'
  | 'unprobeable'

/** 一次隧道 TCPing 测活记录。 */
export interface ServiceCheck {
  time: string
  up: boolean
  latencyMs?: number
  error?: string
}

/** 「服务状态」页中的一条隧道监控对象。checks 按时间从旧到新排列。 */
export interface ServiceTunnelMonitor {
  tunnelId: string
  tunnelName: string
  protocol: TunnelProtocol
  providerId?: string
  providerName?: string
  nodeName?: string
  remoteAddress?: string
  probeAddress?: string
  dnsCheck?: {
    hostname: string
    target?: string
    server: string
    proxied?: boolean
    checkedAt?: string
    synced: boolean
    message?: string
  }
  ruleId?: string
  ruleName?: string
  intervalCron: string
  livenessTrigger?: boolean
  status: ServiceMonitorStatus
  statusMessage?: string
  probingSupported: boolean
  latencyMs?: number
  averageLatencyMs?: number
  lastCheckedAt?: string
  lastError?: string
  uptimePercent: number
  checks: ServiceCheck[]
}

/** GET /api/service-status：所有本软件隧道的运行状态与测活汇总。 */
export interface ServiceStatus {
  updatedAt: string
  dnsCheckIntervalSeconds: number
  monitors: ServiceTunnelMonitor[]
  total: number
  reachable: number
  unreachable: number
  pending: number
  uptimePercent: number
}

/** 推送渠道订阅的事件。 */
export type NotificationEvent = 'tunnel_ready' | 'node_selected'

/** 推送渠道类型：Server 酱 Max或 PushPlus 推送加。 */
export type NotificationKind = 'serverchan' | 'pushplus'

/** 渠道类型描述，由 GET /api/notification-kinds 返回。 */
export interface NotificationKindInfo {
  kind: NotificationKind
  name: string
  /** 渠道密钥的展示名称，例如 SendKey 或 Token。 */
  secretLabel: string
  description: string
}

/** 推送渠道。SendKey / Token 不会出现在响应中，只返回是否已配置。 */
export interface NotificationChannel {
  id: string
  kind: NotificationKind
  name: string
  enabled: boolean
  configured: boolean
  needsMigration?: boolean
  events: NotificationEvent[]
  createdAt: string
}

export interface CreateNotificationChannelInput {
  kind: NotificationKind
  name: string
  sendKey: string
  enabled?: boolean
  events?: NotificationEvent[]
}

export interface UpdateNotificationChannelInput {
  name?: string
  /** 非空替换密钥，空字符串移除密钥。 */
  sendKey?: string
  enabled?: boolean
  events?: NotificationEvent[]
}
