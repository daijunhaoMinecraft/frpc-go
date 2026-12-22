import { useState } from 'react'

import { AppUpdateDialog } from './components/settings/AppUpdateDialog'
import { useAppUpdate } from './hooks/useAppUpdate'
import { Sidebar } from './components/Sidebar'
import { useAppNavigation } from './hooks/useAppNavigation'
import type { AppView } from './navigation'
import { DashboardPage } from './pages/DashboardPage'
import { DnsRecordsPage } from './pages/DnsRecordsPage'
import { DomainsPage } from './pages/DomainsPage'
import { FrpManagementPage } from './pages/FrpManagementPage'
import { LogsPage } from './pages/LogsPage'
import { NotificationsPage } from './pages/NotificationsPage'
import { ProvidersPage } from './pages/ProvidersPage'
import { RulesPage } from './pages/RulesPage'
import { SelectionsPage } from './pages/SelectionsPage'
import { ServiceStatusPage } from './pages/ServiceStatusPage'
import { SettingsPage } from './pages/SettingsPage'
import { TunnelPage } from './pages/TunnelPage'
import './styles/app-shell.css'

function App() {
  const update = useAppUpdate()
  const { view, navigate } = useAppNavigation()
  // 已访问过的页面保持挂载，切换导航时只隐藏，回到页面时保留滚动位置、表单和已加载数据。
  const [mountedViews, setMountedViews] = useState<ReadonlySet<AppView>>(
    () => new Set<AppView>([view]),
  )

  if (!mountedViews.has(view)) {
    setMountedViews(new Set(mountedViews).add(view))
  }

  const isActive = (key: AppView) => view === key
  const isMounted = (key: AppView) => mountedViews.has(key)

  return (
    <div className="app-shell">
      <AppUpdateDialog update={update} />
      <Sidebar active={view} onNavigate={navigate} />

      <div className="app-main">
        <main className="app-content">
          {isMounted('dashboard') && (
            <div className="app-page" hidden={!isActive('dashboard')}>
              <DashboardPage
                active={isActive('dashboard')}
                onOpenProviders={() => navigate('providers')}
                onOpenTunnels={() => navigate('tunnels')}
              />
            </div>
          )}
          {isMounted('tunnels') && (
            <div className="app-page" hidden={!isActive('tunnels')}>
              <TunnelPage
                active={isActive('tunnels')}
                onOpenLogs={() => navigate('logs')}
                onOpenProviders={() => navigate('providers')}
                onOpenRules={() => navigate('rules')}
              />
            </div>
          )}
          {isMounted('rules') && (
            <div className="app-page" hidden={!isActive('rules')}>
              <RulesPage active={isActive('rules')} />
            </div>
          )}
          {isMounted('selections') && (
            <div className="app-page" hidden={!isActive('selections')}>
              <SelectionsPage active={isActive('selections')} />
            </div>
          )}
          {isMounted('status') && (
            <div className="app-page" hidden={!isActive('status')}>
              <ServiceStatusPage
                active={isActive('status')}
                onOpenTunnels={() => navigate('tunnels')}
              />
            </div>
          )}
          {isMounted('providers') && (
            <div className="app-page" hidden={!isActive('providers')}>
              <ProvidersPage active={isActive('providers')} />
            </div>
          )}
          {isMounted('frp') && (
            <div className="app-page" hidden={!isActive('frp')}>
              <FrpManagementPage active={isActive('frp')} />
            </div>
          )}
          {isMounted('domains') && (
            <div className="app-page" hidden={!isActive('domains')}>
              <DomainsPage active={isActive('domains')} />
            </div>
          )}
          {isMounted('records') && (
            <div className="app-page" hidden={!isActive('records')}>
              <DnsRecordsPage
                active={isActive('records')}
                onOpenDomains={() => navigate('domains')}
              />
            </div>
          )}
          {isMounted('notifications') && (
            <div className="app-page" hidden={!isActive('notifications')}>
              <NotificationsPage active={isActive('notifications')} />
            </div>
          )}
          {isMounted('logs') && (
            <div className="app-page" hidden={!isActive('logs')}>
              <LogsPage />
            </div>
          )}
          {isMounted('settings') && (
            <div className="app-page" hidden={!isActive('settings')}>
              <SettingsPage update={update} />
            </div>
          )}
        </main>
      </div>
    </div>
  )
}

export default App
