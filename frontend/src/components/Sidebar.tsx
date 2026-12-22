import { useEffect, useState } from 'react'
import { Button, OverlayDrawer } from '@fluentui/react-components'
import {
  SignOutRegular, PeopleRegular, AlertRegular, AppsRegular, ArrowRoutingRegular, BranchRegular, ChartMultipleRegular,
  CloudRegular, DesktopArrowDownRegular, DismissRegular, GlobeRegular, GlobeSearchRegular, NavigationRegular,
  HeartPulseRegular, SettingsRegular, TextBulletListSquareRegular,
} from '@fluentui/react-icons'

import type { AppView } from '../navigation'

const PAGES = {
  dashboard: { label: '仪表盘', icon: AppsRegular },
  tunnels: { label: '隧道管理', icon: ArrowRoutingRegular },
  rules: { label: '规则管理', icon: BranchRegular },
  status: { label: '服务状态', icon: HeartPulseRegular },
  selections: { label: '优选结果', icon: ChartMultipleRegular },
  providers: { label: '服务商账户', icon: CloudRegular },
  frp: { label: 'frpc 依赖下载', icon: DesktopArrowDownRegular },
  domains: { label: '域名管理', icon: GlobeRegular },
  records: { label: '解析记录', icon: GlobeSearchRegular },
  notifications: { label: '推送渠道', icon: AlertRegular },
  logs: { label: '日志', icon: TextBulletListSquareRegular },
  users: { label: '控制台账户', icon: PeopleRegular },
  settings: { label: '设置', icon: SettingsRegular },
}

const GROUPS = [
  { label: '工作区', pages: ['dashboard', 'tunnels', 'rules', 'status', 'selections'] },
  { label: '资源管理', pages: ['providers', 'frp', 'domains', 'records'] },
  { label: '系统', pages: ['notifications', 'logs', 'users'] },
] as const

function Brand() {
  return (
    <div className="app-brand">
      <img src="/favicon.svg" alt="" width="38" height="38" />
      <span><strong>frpc</strong> 控制台</span>
    </div>
  )
}

interface SidebarProps {
  username: string
  allowed: AppView[]
  onLogout: () => void
  active: AppView
  onNavigate: (key: AppView) => void
}

export function Sidebar({ active, onNavigate, username, allowed, onLogout }: SidebarProps) {
  const [open, setOpen] = useState(false)

  useEffect(() => {
    document.title = `${PAGES[active].label} · frpc 控制台`
  }, [active])

  const navItem = (key: AppView) => {
    const { icon: Icon, label } = PAGES[key]
    return (
      <button
        type="button"
        className="app-nav-item"
        aria-current={key === active ? 'page' : undefined}
        aria-label={label}
        title={label}
        onClick={() => {
          setOpen(false)
          onNavigate(key)
        }}
      >
        <Icon aria-hidden="true" />
        <span>{label}</span>
      </button>
    )
  }

  const navigation = (
    <nav className="app-nav" aria-label="主导航">
      <div className="app-nav-groups">
        {GROUPS.filter(({ pages }) => pages.some((key) => allowed.includes(key))).map(({ label, pages }) => (
          <section key={label} aria-label={label}>
            <h2>{label}</h2>
            {pages.filter((key) => allowed.includes(key)).map((page) => <div key={page}>{navItem(page)}</div>)}
          </section>
        ))}
      </div>
      <div className="app-nav-footer">
        {allowed.includes('settings') && navItem('settings')}
        <button type="button" className="app-nav-item" onClick={onLogout} aria-label="退出登录" title={`退出登录 · ${username}`}>
          <SignOutRegular /><span className="logout-label">退出 · {username}</span>
        </button>
      </div>
    </nav>
  )

  return (
    <>
      <aside className="app-sidebar">
        <Brand />
        {navigation}
      </aside>
      <div className="app-mobile-bar">
        <Brand />
        <Button appearance="subtle" aria-label="打开导航" aria-expanded={open}
          icon={<NavigationRegular />} onClick={() => setOpen(true)} />
      </div>
      <OverlayDrawer position="start" aria-label="网站导航" open={open}
        onOpenChange={(_, data) => setOpen(data.open)} className="app-drawer">
        <div className="app-drawer-heading">
          <Brand />
          <Button appearance="subtle" aria-label="关闭导航" icon={<DismissRegular />}
            onClick={() => setOpen(false)} />
        </div>
        {navigation}
      </OverlayDrawer>
    </>
  )
}
