import { useState } from 'react'

import {
  Button,
  MessageBar,
  MessageBarBody,
  Spinner,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { ArrowClockwiseRegular } from '@fluentui/react-icons'

import type {
  ProviderOption,
  ProviderTrafficOverview,
  ProviderTrafficOverviewAccount,
} from '../../api/types'
import { formatDateTime } from '../../utils/date'
import { formatBytes } from '../../utils/format'
import { trafficSeriesColor } from './trafficChart'
import { TrafficTrendChart } from './TrafficTrendChart'

/** 账户展示名：服务商在前、账户名在后，避免不同服务商出现同名账户时难以区分。 */
function accountLabel(account: ProviderTrafficOverviewAccount): string {
  const kind = account.kindName?.trim() || account.kind
  return `${kind} · ${account.providerName}`
}

const useStyles = makeStyles({
  panel: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
    minWidth: 0,
    padding: `${tokens.spacingVerticalL} ${tokens.spacingHorizontalL}`,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  header: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
  },
  heading: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    gap: tokens.spacingHorizontalS,
  },
  hint: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  stats: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))',
    gap: tokens.spacingHorizontalM,
  },
  stat: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  statLabel: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  statValue: {
    color: tokens.colorNeutralForeground1,
    fontSize: tokens.fontSizeBase500,
    fontWeight: tokens.fontWeightSemibold,
    lineHeight: tokens.lineHeightBase500,
    overflowWrap: 'anywhere',
  },
  filters: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  swatch: {
    display: 'inline-block',
    flex: '0 0 auto',
    width: '10px',
    height: '10px',
    borderRadius: '50%',
    boxShadow: `0 0 0 1px ${tokens.colorNeutralStroke1}`,
  },
  center: {
    display: 'flex',
    justifyContent: 'center',
    padding: `${tokens.spacingVerticalXL} 0`,
  },
})

interface ProviderTrafficOverviewPanelProps {
  accounts: ProviderOption[]
  overview: ProviderTrafficOverview | null
  loading: boolean
  error: string | null
  onRefresh: () => void
}

/**
 * 服务商账户流量概览：今日已用、窗口合计与每日折线趋势。
 * 每个账户一条折线，默认全部显示，点击账户按钮可以隐藏或重新显示该账户。
 */
export function ProviderTrafficOverviewPanel({
  accounts,
  overview,
  loading,
  error,
  onRefresh,
}: ProviderTrafficOverviewPanelProps) {
  const classes = useStyles()
  const [hiddenIds, setHiddenIds] = useState<string[]>([])

  const overviewById = new Map(
    (overview?.accounts ?? []).map((account) => [account.providerId, account]),
  )
  // 颜色按账户在列表中的位置固定分配，隐藏或显示其他账户时不会变色。
  const colorByProvider = new Map(
    accounts.map((account, index) => [account.id, trafficSeriesColor(index)]),
  )
  const days = overview?.days ?? 7
  const failed = (overview?.accounts ?? []).filter((account) => account.error)
  const dataAccounts = (overview?.accounts ?? []).filter(
    (account) => account.points.length > 0,
  )
  const visibleAccounts = dataAccounts.filter(
    (account) => !hiddenIds.includes(account.providerId),
  )
  const series = visibleAccounts.map((account) => ({
    id: account.providerId,
    label: accountLabel(account),
    color: colorByProvider.get(account.providerId) ?? trafficSeriesColor(0),
    points: account.points,
  }))
  const todayBytes = visibleAccounts.reduce(
    (current, account) => current + account.todayBytes,
    0,
  )
  const totalBytes = visibleAccounts.reduce(
    (current, account) => current + account.totalBytes,
    0,
  )

  const toggleAccount = (providerId: string) => {
    setHiddenIds((current) =>
      current.includes(providerId)
        ? current.filter((id) => id !== providerId)
        : [...current, providerId],
    )
  }

  return (
    <section className={classes.panel} aria-label="流量概览">
      <div className={classes.header}>
        <div className={classes.heading}>
          <Text size={400} weight="semibold">流量概览</Text>
          <Text className={classes.hint}>
            {overview
              ? `最近 ${days} 天 · 更新于 ${formatDateTime(overview.fetchedAt)}`
              : loading
                ? '正在读取各账户流量…'
                : ''}
          </Text>
        </div>
        <Button
          size="small"
          appearance="subtle"
          icon={<ArrowClockwiseRegular aria-hidden="true" />}
          disabled={loading}
          onClick={onRefresh}
        >
          刷新
        </Button>
      </div>

      {error ? (
        <MessageBar intent="error">
          <MessageBarBody>{error}</MessageBarBody>
        </MessageBar>
      ) : null}
      {failed.length > 0 ? (
        <MessageBar intent="warning">
          <MessageBarBody>
            {failed.map((account) => accountLabel(account)).join('、')} 的流量读取失败，
            趋势和合计只统计读取成功的账户。
          </MessageBarBody>
        </MessageBar>
      ) : null}

      {!overview && loading ? (
        <div className={classes.center}>
          <Spinner label="正在读取账户流量" />
        </div>
      ) : overview ? (
        <>
          <div className={classes.stats}>
            <div className={classes.stat}>
              <Text className={classes.statLabel}>今日已用</Text>
              <Text className={classes.statValue}>{formatBytes(todayBytes)}</Text>
            </div>
            <div className={classes.stat}>
              <Text className={classes.statLabel}>最近 {days} 天合计</Text>
              <Text className={classes.statValue}>{formatBytes(totalBytes)}</Text>
            </div>
            <div className={classes.stat}>
              <Text className={classes.statLabel}>显示账户</Text>
              <Text className={classes.statValue}>
                {visibleAccounts.length} / {dataAccounts.length}
              </Text>
            </div>
          </div>

          <div className={classes.filters} role="group" aria-label="选择要显示的账户">
            <Button
              size="small"
              appearance="subtle"
              disabled={hiddenIds.length === 0}
              onClick={() => setHiddenIds([])}
            >
              全部显示
            </Button>
            {accounts.map((account) => {
              const entry = overviewById.get(account.id)
              const label = entry ? accountLabel(entry) : account.accountName || account.name
              const hasData = (entry?.points.length ?? 0) > 0
              const visible = hasData && !hiddenIds.includes(account.id)
              return (
                <Button
                  key={account.id}
                  size="small"
                  appearance={visible ? 'primary' : 'outline'}
                  icon={
                    <span
                      className={classes.swatch}
                      style={{ backgroundColor: colorByProvider.get(account.id) }}
                      aria-hidden="true"
                    />
                  }
                  aria-pressed={visible}
                  disabled={!hasData}
                  title={hasData ? label : `${label}（流量读取失败）`}
                  onClick={() => toggleAccount(account.id)}
                >
                  {label}
                </Button>
              )
            })}
          </div>

          <TrafficTrendChart series={series} />
        </>
      ) : null}
    </section>
  )
}
