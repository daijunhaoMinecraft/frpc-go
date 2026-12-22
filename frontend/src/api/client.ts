import type {
  AppUpdateStatus,
  Session, ConsoleUser, UserInput, LoginCaptcha, LoginSecurity,
  ProviderOption, DomainOption, RuleOption, TunnelOption, RemoteOption,
  ClientRelease,
  ClientRuntime,
  DomainZone,
  CreateDomainInput,
  CreateNotificationChannelInput,
  CreateRuleInput,
  CreateTunnelInput,
  DashboardLive,
  DnsRecord,
  DomainPermissionReport,
  FrpProvider,
  FrpcDomain,
  FrpcRule,
  NotificationChannel,
  NotificationKindInfo,
  ProcessLogPage,
  ProcessStatus,
  ProviderAuthChallenge,
  ProviderAuthResult,
  ProviderAccountDetail,
  ProviderTrafficHistory,
  ProviderTrafficOverview,
  ProviderCatalogItem,
  ProviderNode,
  ProviderNodeWithProvider,
  RemoteTunnel,
  RuleNodePreviewInput,
  RuleNodePreviewResult,
  SaveDnsRecordInput,
  SelectionRecord,
  SelectionSummary,
  ServiceStatus,
  Settings,
  SystemInfo,
  Tunnel,
  TunnelDetail,
  LocalPort,
  UpdateNotificationChannelInput,
  UpdateTunnelInput,
  UpdateDomainInput,
  UpdateRuleInput,
  VerifyDomainInput,
} from './types'
import type { ThemeMode } from '../theme/themeMode'
import { appLog } from '../utils/appLog'

const configuredApiBase = import.meta.env.VITE_API_BASE_URL

function resolveApiBase(): string {
  const value =
    typeof configuredApiBase === 'string' ? configuredApiBase.trim() : ''

  if (!value) {
    return '/api'
  }

  // 本机开发服务器与 API 使用同一主机名，以便携带 Strict Cookie。
  const normalized = value.replace(/^http:\/\/(localhost|127\.0\.0\.1)(?=:|\/|$)/, (match) =>
    ['localhost', '127.0.0.1'].includes(window.location.hostname) ? `http://${window.location.hostname}` : match,
  ).replace(/\/+$/, '')
  return normalized.endsWith('/api') ? normalized : `${normalized}/api`
}

// 测试阶段通过 frontend/.env 固定后端地址，默认 http://127.0.0.1:8050/api。
export const API_BASE = resolveApiBase()

interface ApiErrorBody {
  error?: {
    code?: string
    message?: string
  }
}

export class ApiRequestError extends Error {
  readonly status: number
  readonly code: string

  readonly retryAfter: number

  constructor(message: string, status: number, code: string, retryAfter = 0) {
    super(message)
    this.retryAfter = retryAfter
    this.name = 'ApiRequestError'
    this.status = status
    this.code = code
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const method = (init?.method ?? 'GET').toUpperCase()
  try {
    const result = await rawRequest<T>(path, init)
    // 只记录写操作，避免轮询请求刷屏。
    if (method !== 'GET') appLog('info', 'api', `${method} ${path} 成功`)
    return result
  } catch (error) {
    appLog('error', 'api', `${method} ${path} 失败：${getErrorMessage(error)}`)
    throw error
  }
}

async function rawRequest<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response

  try {
    response = await fetch(`${API_BASE}${path}`, {
      ...init,
      credentials: 'include',
      headers: {
        Accept: 'application/json',
        ...init?.headers,
      },
    })
  } catch {
    throw new ApiRequestError(
      `无法连接后端服务（${API_BASE}），请确认 Go 程序已启动并检查 frontend/.env。`,
      0,
      'network_error',
    )
  }

  if (!response.ok) {
    let code = 'http_error'
    let message = `请求失败（HTTP ${response.status}）`

    try {
      const body = (await response.json()) as ApiErrorBody
      if (body.error?.code) {
        code = body.error.code
      }
      if (body.error?.message) {
        message = body.error.message
      }
    } catch {
      // 非 JSON 错误响应沿用通用提示。
    }

    if (code === 'login_required') window.dispatchEvent(new Event('session-expired'))
    throw new ApiRequestError(message, response.status, code, Number(response.headers.get('Retry-After')) || 0)
  }

  if (response.status === 204) {
    return undefined as T
  }

  try {
    return (await response.json()) as T
  } catch {
    throw new ApiRequestError('后端返回了无法解析的数据。', response.status, 'invalid_response')
  }
}

function sendJSON<T>(
  method: 'POST' | 'PATCH',
  path: string,
  body: unknown,
): Promise<T> {
  return request<T>(path, {
    method,
    headers: {
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(body),
  })
}

function postJSON<T>(path: string, body: unknown): Promise<T> {
  return sendJSON('POST', path, body)
}

function patchJSON<T>(path: string, body: unknown): Promise<T> {
  return sendJSON('PATCH', path, body)
}

export function getErrorMessage(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message
  }
  return '请求失败，请稍后重试。'
}

export const api = {
  session: {
    get: () => rawRequest<Session>('/auth/session'),
    captcha: () => rawRequest<LoginCaptcha>('/auth/captcha'),
    login: (username: string, password: string, captchaId: string, captcha: string) =>
      postJSON<Session>('/auth/login', { username, password, captchaId, captcha }),
    setup: (username: string, password: string, code: string) =>
      postJSON<Session>('/auth/setup', { username, password, code }),
    logout: () => request<void>('/auth/logout', { method: 'POST' }),
  },
  security: {
    list: () => request<LoginSecurity>('/security/login-risks'),
    unban: (ip: string) => postJSON<void>('/security/unban', { ip }),
  },
  users: {
    list: () => request<ConsoleUser[]>('/users'),
    save: (input: UserInput, id?: string) => id
      ? request<ConsoleUser>(`/users/${encodeURIComponent(id)}`, {
          method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input),
        })
      : postJSON<ConsoleUser>('/users', input),
    remove: (id: string) => request<void>(`/users/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  },
  options: {
    providers: () => request<ProviderOption[]>('/options/providers'),
    domains: () => request<DomainOption[]>('/options/domains'),
    rules: () => request<RuleOption[]>('/options/rules'),
    tunnels: () => request<TunnelOption[]>('/options/tunnels'),
    remote: (id: string) => request<RemoteOption[]>(`/options/remote/${encodeURIComponent(id)}`),
  },
  update: {
    status: () => request<AppUpdateStatus>('/update'),
    check: () => postJSON<AppUpdateStatus>('/update/check', {}),
    install: (version: string) => postJSON<AppUpdateStatus>('/update/install', { version }),
  },
  settings: {
    setAutoUpdate: (autoUpdate: boolean) => patchJSON<Settings>('/settings', { autoUpdate }),
    get: () => request<Settings>('/settings'),
    setTheme: (theme: ThemeMode) => patchJSON<{ theme: ThemeMode }>('/settings', { theme }),
    setStartupPattern: (startupPattern: string) => patchJSON<Settings>('/settings', { startupPattern }),
    setScheduling: (trafficThresholdMiB: number, preferPremiumNodes: boolean) =>
      patchJSON<Settings>('/settings', { trafficThresholdMiB, preferPremiumNodes }),
    setDNSCheck: (dnsCheckServer: string, dnsCheckIntervalSeconds: number) =>
      patchJSON<Settings>('/settings', { dnsCheckServer, dnsCheckIntervalSeconds }),
    setGitHubDownload: (githubDownloadMode: Settings['githubDownloadMode'], githubDownloadSource: string) =>
      patchJSON<Settings>('/settings', { githubDownloadMode, githubDownloadSource }),
    setServerChan: (serverChanEnabled: boolean, serverChanSendKey?: string) =>
      patchJSON<Settings>('/settings', { serverChanEnabled, serverChanSendKey }),
    testNotification: () => request<void>('/settings/notifications/test', { method: 'POST' }),
  },
  localPorts: {
    list: () => request<LocalPort[]>('/local-ports'),
  },
  system: {
    get: () => request<SystemInfo>('/system'),
  },
  clients: {
    list: () => request<ClientRuntime[]>('/clients'),
    install: (kind: string) => request<ClientRuntime>(`/clients/${encodeURIComponent(kind)}`, { method: 'POST' }),
    remove: (kind: string) => request<void>(`/clients/${encodeURIComponent(kind)}`, { method: 'DELETE' }),
    release: (kind: string) => request<ClientRelease>(`/clients/${encodeURIComponent(kind)}/release`),
    update: (kind: string) =>
      request<ClientRuntime>(`/clients/${encodeURIComponent(kind)}/update`, { method: 'POST' }),
  },
  catalog: {
    list: () => request<ProviderCatalogItem[]>('/provider-catalog'),
  },
  dashboard: {
    live: () => request<DashboardLive>('/dashboard/live'),
  },
  providers: {
    list: () => request<FrpProvider[]>('/providers'),
    add: (input: {
      provider: string
      authType: string
      credentials: Record<string, string>
    }) => postJSON<FrpProvider>('/providers', input),
    remove: (id: string) =>
      request<void>(`/providers/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    profile: (id: string) =>
      request<ProviderAccountDetail>(`/providers/${encodeURIComponent(id)}/profile`),
    traffic: (id: string, days = 30) =>
      request<ProviderTrafficHistory>(
        `/providers/${encodeURIComponent(id)}/traffic?days=${days}`,
      ),
    /** 一次读取所有账户的每日流量，供账户概览和卡片趋势使用。 */
    trafficOverview: (days = 7) =>
      request<ProviderTrafficOverview>(`/traffic-overview?days=${days}`),
    tunnels: (id: string) =>
      request<RemoteTunnel[]>(`/providers/${encodeURIComponent(id)}/tunnels`),
    startTunnel: (id: string, tunnelId: string) =>
      request<ProcessStatus>(
        `/providers/${encodeURIComponent(id)}/tunnels/${encodeURIComponent(tunnelId)}/start`,
        { method: 'POST' },
      ),
    stopTunnel: (id: string, tunnelId: string) =>
      request<ProcessStatus>(
        `/providers/${encodeURIComponent(id)}/tunnels/${encodeURIComponent(tunnelId)}/stop`,
        { method: 'POST' },
      ),
      batchStartTunnels: (id: string, tunnelIds: string[]) =>
        postJSON<ProcessStatus>(
          `/providers/${encodeURIComponent(id)}/tunnels/batch/start`,
          { tunnelIds },
        ),
      batchStopTunnels: (id: string, tunnelIds: string[]) =>
        postJSON<ProcessStatus>(
          `/providers/${encodeURIComponent(id)}/tunnels/batch/stop`,
          { tunnelIds },
        ),
    deleteTunnel: (id: string, tunnelId: string) =>
      request<void>(
        `/providers/${encodeURIComponent(id)}/tunnels/${encodeURIComponent(tunnelId)}`,
        { method: 'DELETE' },
      ),
    nodes: (id: string) =>
      request<ProviderNode[]>(`/providers/${encodeURIComponent(id)}/nodes`),
  },
  nodes: {
    list: () => request<ProviderNodeWithProvider[]>('/nodes'),
  },
  auth: {
    create: (provider: string, method: string, credentials: Record<string, string> = {}) =>
      postJSON<ProviderAuthChallenge>('/provider-auth-requests', {
        provider,
        method,
        credentials,
      }),
    poll: (id: string) =>
      request<ProviderAuthResult>(
        `/provider-auth-requests/${encodeURIComponent(id)}`,
      ),
    cancel: (id: string) =>
      request<void>(`/provider-auth-requests/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      }),
  },
  process: {
    get: () => request<ProcessStatus>('/process'),
    start: (providerId: string, tunnelIds: string[]) =>
      postJSON<ProcessStatus>('/process', { providerId, tunnelIds }),
    stop: (providerId: string) =>
      request<void>(`/process?providerId=${encodeURIComponent(providerId)}`, {
        method: 'DELETE',
      }),
    logs: (after: number, options?: { tunnel?: string; general?: boolean }) => {
      const params = new URLSearchParams({ after: String(after) })
      if (options?.tunnel) params.set('tunnel', options.tunnel)
      if (options?.general) params.set('general', '1')
      return request<ProcessLogPage>(`/process/logs?${params.toString()}`)
    },
    clearLogs: () =>
      request<void>('/process/logs', { method: 'DELETE' }),
  },
  domains: {
    list: () => request<FrpcDomain[]>('/domains'),
    create: (input: CreateDomainInput) => postJSON<FrpcDomain>('/domains', input),
    update: (id: string, input: UpdateDomainInput) => patchJSON<FrpcDomain>(`/domains/${encodeURIComponent(id)}`, input),
    records: (id: string) =>
      request<DnsRecord[]>(`/domains/${encodeURIComponent(id)}/records`),
    createRecord: (id: string, input: SaveDnsRecordInput) =>
      postJSON<DnsRecord>(`/domains/${encodeURIComponent(id)}/records`, input),
    updateRecord: (id: string, recordId: string, input: SaveDnsRecordInput) =>
      request<DnsRecord>(
        `/domains/${encodeURIComponent(id)}/records/${encodeURIComponent(recordId)}`,
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(input),
        },
      ),
    removeRecord: (id: string, recordId: string) =>
      request<void>(
        `/domains/${encodeURIComponent(id)}/records/${encodeURIComponent(recordId)}`,
        { method: 'DELETE' },
      ),
    zones: (input: VerifyDomainInput) =>
      postJSON<DomainZone[]>('/domains/zones', input),
    verify: (input: VerifyDomainInput) =>
      postJSON<DomainPermissionReport>('/domains/verify', input),
    remove: (id: string) =>
      request<void>(`/domains/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  },
  rules: {
    list: () => request<FrpcRule[]>('/rules'),
    create: (input: CreateRuleInput) => postJSON<FrpcRule>('/rules', input),
    update: (id: string, input: UpdateRuleInput) =>
      request<FrpcRule>(`/rules/${encodeURIComponent(id)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(input),
      }),
    remove: (id: string) =>
      request<void>(`/rules/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    previewNodeNames: (pattern: string, names: string[]) =>
      postJSON<string[]>('/rules/node-preview', { pattern, names }),
    /** 按名称/标题/简介正则同时预览匹配结果，返回请求中 nodes[].key 的集合。 */
    previewNodes: (input: RuleNodePreviewInput) =>
      postJSON<RuleNodePreviewResult>('/rules/node-preview', input),
    refreshNodes: (id: string) =>
      request<FrpcRule>(`/rules/${encodeURIComponent(id)}/refresh-nodes`, {
        method: 'POST',
      }),
  },
  selections: {
    live: () => new EventSource(`${API_BASE}/selections/live`, { withCredentials: true }),
    list: () => request<SelectionSummary[]>('/selections'),
    get: (id: string) =>
      request<SelectionRecord>(`/selections/${encodeURIComponent(id)}`),
    remove: (id: string) =>
      request<void>(`/selections/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      }),
    clear: () => request<void>('/selections', { method: 'DELETE' }),
  },
  serviceStatus: {
    get: () => request<ServiceStatus>('/service-status'),
    refresh: (id: string, dns: boolean, node: boolean) =>
      postJSON<ServiceStatus>(`/service-status/${encodeURIComponent(id)}/refresh`, { dns, node }),
  },
  notifications: {
    kinds: () => request<NotificationKindInfo[]>('/notification-kinds'),
    list: () => request<NotificationChannel[]>('/notification-channels'),
    create: (input: CreateNotificationChannelInput) =>
      postJSON<NotificationChannel>('/notification-channels', input),
    update: (id: string, input: UpdateNotificationChannelInput) =>
      patchJSON<NotificationChannel>(
        `/notification-channels/${encodeURIComponent(id)}`,
        input,
      ),
    remove: (id: string) =>
      request<void>(`/notification-channels/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      }),
    test: (id: string) =>
      request<void>(`/notification-channels/${encodeURIComponent(id)}/test`, {
        method: 'POST',
      }),
  },
  tunnels: {
    list: () => request<Tunnel[]>('/tunnels'),
    randomPort: (input: {
      protocol: 'tcp' | 'udp'
      tunnelId?: string
      ruleId?: string
      nodeMode?: 'manual' | 'schedule' | 'match'
      providerId?: string
      nodeId?: string
      matchTunnelId?: string
    }) =>
      postJSON<{ port: number }>('/tunnels/random-port', input),
    detail: (id: string) =>
      request<TunnelDetail>(`/tunnels/${encodeURIComponent(id)}/detail`),
    remove: (id: string) => request<void>(`/tunnels/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    create: (input: CreateTunnelInput) => postJSON<Tunnel>('/tunnels', input),
    updateRule: (id: string, ruleId: string) =>
      patchJSON<Tunnel>(`/tunnels/${encodeURIComponent(id)}`, { ruleId }),
    setAutoStart: (id: string, autoStart: boolean) =>
      patchJSON<Tunnel>(`/tunnels/${encodeURIComponent(id)}/auto-start`, { autoStart }),
    update: (id: string, input: UpdateTunnelInput) =>
      request<Tunnel>(`/tunnels/${encodeURIComponent(id)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(input),
      }),
    start: (id: string) => request<Tunnel>(`/tunnels/${encodeURIComponent(id)}/start`, { method: 'POST' }),
    restart: (id: string, mode: 'current' | 'reselect') =>
      postJSON<Tunnel>(`/tunnels/${encodeURIComponent(id)}/restart`, { mode }),
    stop: (id: string) => request<Tunnel>(`/tunnels/${encodeURIComponent(id)}/stop`, { method: 'POST' }),
    batchStart: (ids: string[]) => postJSON<Tunnel[]>('/tunnels/batch/start', { ids }),
    batchStop: (ids: string[]) => postJSON<Tunnel[]>('/tunnels/batch/stop', { ids }),
  },
}
