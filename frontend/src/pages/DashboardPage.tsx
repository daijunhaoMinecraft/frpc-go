import { useState } from 'react'

import {
  Button,
  Card,
  MessageBar,
  MessageBarBody,
  Spinner,
  Text,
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
  guide: {
    display: 'grid',
    gap: tokens.spacingVerticalM,
    padding: tokens.spacingHorizontalL,
  },
  guideHeading: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalM,
  },
  guideTitle: {
    display: 'grid',
    gap: tokens.spacingVerticalXS,
  },
  guideSteps: {
    display: 'grid',
    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
    gap: tokens.spacingHorizontalM,
    '@media (max-width: 680px)': { gridTemplateColumns: 'minmax(0, 1fr)' },
  },
  guideStep: {
    display: 'flex',
    alignItems: 'flex-start',
    gap: tokens.spacingHorizontalM,
    minWidth: 0,
    padding: tokens.spacingHorizontalM,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  guideNumber: {
    display: 'grid',
    flex: '0 0 28px',
    width: '28px',
    height: '28px',
    placeItems: 'center',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: '50%',
    color: tokens.colorBrandForeground1,
    fontWeight: tokens.fontWeightSemibold,
  },
  guideStepContent: {
    display: 'grid',
    gap: tokens.spacingVerticalXS,
    minWidth: 0,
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
  const [guideVisible, setGuideVisible] = useState(() => {
    try {
      return localStorage.getItem('frpc-go.dashboard-guide-seen') !== 'true'
    } catch {
      return false
    }
  })
  const list = accounts.data ?? []

  const dismissGuide = () => {
    try {
      localStorage.setItem('frpc-go.dashboard-guide-seen', 'true')
    } catch {
      // The guide remains dismissible for this session when browser storage is unavailable.
    }
    setGuideVisible(false)
  }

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

      {guideVisible ? (
        <Card className={classes.guide}>
          <div className={classes.guideHeading}>
            <div className={classes.guideTitle}>
              <Text size={500} weight="semibold">快速开始</Text>
              <Text size={300} color="secondary">按下面两步连接服务商，并创建第一条隧道。</Text>
            </div>
            <Button appearance="subtle" onClick={dismissGuide}>关闭引导</Button>
          </div>
          <div className={classes.guideSteps}>
            <div className={classes.guideStep}>
              <span className={classes.guideNumber}>1</span>
              <div className={classes.guideStepContent}>
                <Text weight="semibold">添加服务商账户</Text>
                <Text size={200} color="secondary">连接 OpenFrp、SakuraFrp 或 LoliaFrp 账户，导入可用节点。</Text>
                {onOpenProviders ? <Button size="small" appearance="secondary" onClick={onOpenProviders}>添加服务商</Button> : null}
              </div>
            </div>
            <div className={classes.guideStep}>
              <span className={classes.guideNumber}>2</span>
              <div className={classes.guideStepContent}>
                <Text weight="semibold">创建第一条隧道</Text>
                <Text size={200} color="secondary">选择节点或调度规则，再填写本机地址和公网端口。</Text>
                {onOpenTunnels ? <Button size="small" appearance="secondary" onClick={onOpenTunnels}>创建隧道</Button> : null}
              </div>
            </div>
          </div>
        </Card>
      ) : null}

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
