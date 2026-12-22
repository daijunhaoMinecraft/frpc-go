import { useState } from 'react'

import {
  Button,
  MessageBar,
  MessageBarBody,
  Spinner,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { CloudRegular } from '@fluentui/react-icons'

import { api } from '../api/client'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { DashboardLivePanel } from '../components/dashboard/DashboardLivePanel'
import { ProviderTrafficOverviewPanel } from '../components/providers/ProviderTrafficOverviewPanel'
import { useRemoteData } from '../hooks/useRemoteData'

const useStyles = makeStyles({
  page: {
    display: 'grid',
    gap: tokens.spacingVerticalL,
  },
  errorRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
  },
  emptyActions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'center',
    gap: tokens.spacingHorizontalS,
  },
})

// 概览窗口固定为 7 天：SakuraFrp 的流量历史接口只提供最近 7 天。
const TRAFFIC_OVERVIEW_DAYS = 7
const loadTrafficOverview = () => api.providers.trafficOverview(TRAFFIC_OVERVIEW_DAYS)

interface DashboardPageProps {
  active: boolean
  onOpenProviders?: () => void
  onOpenTunnels?: () => void
}

/** 仪表盘：汇总各服务商账户的流量趋势、隧道连接数与用户实时速率。 */
export function DashboardPage({ active, onOpenProviders, onOpenTunnels }: DashboardPageProps) {
  const classes = useStyles()
  const accounts = useRemoteData(api.options.providers)
  const overview = useRemoteData(loadTrafficOverview)
  const [liveRefreshKey, setLiveRefreshKey] = useState(0)
  const list = accounts.data ?? []

  const refresh = () => {
    accounts.reload()
    overview.reload()
    setLiveRefreshKey((current) => current + 1)
  }

  return (
    <section className={classes.page}>
      <PageHeader
        title="仪表盘"
        description="查看服务商账户的流量使用与最近 7 天趋势，以及隧道连接数和用户实时速率。"
      />

      {accounts.error ? (
        <div className={classes.errorRow}>
          <MessageBar intent="error">
            <MessageBarBody>{accounts.error}</MessageBarBody>
          </MessageBar>
          <Button size="small" onClick={accounts.reload}>重试</Button>
        </div>
      ) : null}

      {!accounts.data && accounts.loading ? (
        <Spinner label="正在读取服务商账户" />
      ) : accounts.error && !accounts.data ? null : list.length === 0 ? (
        <EmptyState
          icon={<CloudRegular />}
          title="还没有服务商账户"
          description="添加服务商账户后，这里会显示今日流量和最近 7 天的流量趋势。"
          action={
            <div className={classes.emptyActions}>
              {onOpenProviders && <Button appearance="primary" onClick={onOpenProviders}>去添加账户</Button>}
              <Button appearance="secondary" onClick={refresh}>刷新</Button>
            </div>
          }
        />
      ) : (
        <>
          <ProviderTrafficOverviewPanel
            accounts={list}
            overview={overview.data}
            loading={overview.loading}
            error={overview.error}
            onRefresh={refresh}
          />
          <DashboardLivePanel
            active={active}
            refreshKey={liveRefreshKey}
            onOpenTunnels={onOpenTunnels}
          />
        </>
      )}
    </section>
  )
}
