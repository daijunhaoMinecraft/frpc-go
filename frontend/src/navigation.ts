export type NavKey =
  | 'dashboard'
  | 'tunnels'
  | 'rules'
  | 'status'
  | 'selections'
  | 'providers'
  | 'frp'
  | 'domains'
  | 'records'
  | 'notifications'
  | 'logs'
  | 'users'

export type AppView = NavKey | 'settings'

export const DEFAULT_VIEW: AppView = 'tunnels'

/** 每个页面在地址栏中的路径，刷新或直链访问时按路径恢复页面。 */
export const VIEW_PATHS: Record<AppView, string> = {
  dashboard: '/dashboard',
  tunnels: '/tunnels',
  rules: '/rules',
  status: '/status',
  selections: '/selections',
  providers: '/providers',
  frp: '/frp',
  domains: '/domains',
  records: '/records',
  notifications: '/notifications',
  logs: '/logs',
  users: '/users',
  settings: '/settings',
}

export function accessibleViews(user: { admin: boolean; scopes: string[] }): AppView[] {
  return (Object.keys(VIEW_PATHS) as AppView[]).filter(
    key => user.admin || (key !== 'users' && user.scopes.includes(key)),
  )
}

const VIEW_BY_PATH = new Map<string, AppView>(
  (Object.entries(VIEW_PATHS) as [AppView, string][]).map(([view, path]) => [path, view]),
)

export function pathForView(view: AppView): string {
  return VIEW_PATHS[view]
}

/** 从地址栏路径解析页面，根路径和未知路径返回 null。 */
export function viewFromPath(pathname: string): AppView | null {
  const normalized = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname
  return VIEW_BY_PATH.get(normalized) ?? null
}
