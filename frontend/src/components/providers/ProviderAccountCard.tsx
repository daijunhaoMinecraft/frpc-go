import {
  Badge,
  Button,
  Text,
  Tooltip,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { DeleteRegular } from '@fluentui/react-icons'

import type { FrpProvider, ProviderAccountLimit, ProviderTrafficOverviewAccount } from '../../api/types'
import { formatBytes, formatTrafficMiB } from '../../utils/format'
import { TrafficMeter } from './TrafficMeter'
import { TrafficSparkline } from './TrafficSparkline'

const useStyles = makeStyles({
  card: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
    minWidth: 0,
    padding: `${tokens.spacingVerticalL} ${tokens.spacingHorizontalL}`,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
    boxShadow: tokens.shadow2,
    transitionProperty: 'box-shadow, border',
    transitionDuration: tokens.durationNormal,
    ':hover': {
      border: `1px solid ${tokens.colorNeutralStroke1}`,
      boxShadow: tokens.shadow8,
    },
  },
  header: {
    display: 'flex',
    alignItems: 'flex-start',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
    minWidth: 0,
  },
  identity: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
  },
  kind: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  name: {
    margin: 0,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  meta: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
    minWidth: 0,
  },
  metaText: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  usage: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    minWidth: 0,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  usageHeader: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalXS,
  },
  usageLabel: {
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
    fontWeight: tokens.fontWeightSemibold,
  },
  usageToday: {
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
    whiteSpace: 'nowrap',
  },
  trend: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
  },
  trendNote: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  limits: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fit, minmax(96px, 1fr))',
    gap: `${tokens.spacingVerticalXS} ${tokens.spacingHorizontalM}`,
    margin: 0,
  },
  limit: {
    display: 'flex',
    flexDirection: 'column',
    gap: '1px',
    minWidth: 0,
  },
  limitLabel: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  limitValue: {
    margin: 0,
    color: tokens.colorNeutralForeground1,
    fontSize: tokens.fontSizeBase200,
    fontWeight: tokens.fontWeightSemibold,
    overflowWrap: 'anywhere',
  },
  trafficNote: {
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
  },
  actions: {
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
    marginTop: 'auto',
  },
})

interface ProviderAccountCardProps {
  provider: FrpProvider
  kindName: string
  /** 概览接口返回的该账户每日流量，用于卡片上的迷你趋势图。 */
  trend?: ProviderTrafficOverviewAccount
  onOpen: () => void
  onRequestDelete: () => void
}

/** 服务商账户卡片：账户信息在上，用量与限速居中，流量趋势在底部。 */
export function ProviderAccountCard({
  provider,
  kindName,
  trend,
  onOpen,
  onRequestDelete,
}: ProviderAccountCardProps) {
  const classes = useStyles()
  const accountName = provider.accountName || provider.name
  const traffic = provider.traffic
  const trafficLimit = provider.trafficLimit
  const showMeter =
    traffic !== undefined && trafficLimit !== undefined && trafficLimit > 0
  const realNameText = provider.realNameStatus ?? (provider.realName ? '已实名' : '未实名')
  const limits = provider.limits ?? []
  // 后端摘要刷新前没有 limits 时，仍用摘要里的隧道计数补一条，避免旧数据不显示用量。
  const tunnelLimit: ProviderAccountLimit[] =
    (provider.proxies ?? 0) > 0 && !limits.some((limit) => limit.label.includes('隧道'))
      ? [{ label: '隧道数量', value: `${provider.used ?? 0} / ${provider.proxies} 条` }]
      : []
  const usageLimits = [...limits, ...tunnelLimit]
  const trendPoints = trend?.points ?? []
  const hasTrend = trendPoints.length > 0 && trend !== undefined
  const hasUsage = traffic !== undefined || usageLimits.length > 0 || hasTrend

  return (
    <li className={classes.card}>
      <div className={classes.header}>
        <div className={classes.identity}>
          <Text className={classes.kind} title={kindName}>{kindName}</Text>
          <Text as="h2" size={400} weight="semibold" className={classes.name} title={accountName}>
            {accountName}
          </Text>
        </div>
        <Badge appearance="tint" color={provider.realName ? 'success' : 'warning'}>
          {realNameText}
        </Badge>
      </div>

      {provider.friendlyGroup || provider.accountId ? (
        <div className={classes.meta}>
          {provider.friendlyGroup ? (
            <Badge appearance="outline" color="informative">{provider.friendlyGroup}</Badge>
          ) : null}
          {provider.accountId ? (
            <Text className={classes.metaText}>#{provider.accountId}</Text>
          ) : null}
        </div>
      ) : null}

      {hasUsage ? (
        <div className={classes.usage}>
          <div className={classes.usageHeader}>
            <Text className={classes.usageLabel}>使用情况</Text>
            {hasTrend && trend ? (
              <Text className={classes.usageToday}>今日 {formatBytes(trend.todayBytes)}</Text>
            ) : null}
          </div>
          {showMeter && traffic !== undefined && trafficLimit !== undefined ? (
            <TrafficMeter leftMiB={traffic} limitMiB={trafficLimit} />
          ) : traffic !== undefined ? (
            <Text className={classes.trafficNote}>
              剩余流量 {formatTrafficMiB(traffic)}
            </Text>
          ) : null}
          {usageLimits.length > 0 ? (
            <dl className={classes.limits}>
              {usageLimits.map((limit) => (
                <div className={classes.limit} key={limit.label}>
                  <dt className={classes.limitLabel}>{limit.label}</dt>
                  <dd className={classes.limitValue}>{limit.value}</dd>
                </div>
              ))}
            </dl>
          ) : null}
          {hasTrend && trend ? (
            <div className={classes.trend}>
              <TrafficSparkline
                points={trend.points}
                label={`${accountName} 近 ${trend.points.length} 天每日流量`}
              />
              <Text className={classes.trendNote}>
                近 {trend.points.length} 天合计 {formatBytes(trend.totalBytes)}
              </Text>
            </div>
          ) : null}
        </div>
      ) : null}

      <div className={classes.actions}>
        <Button appearance="secondary" onClick={onOpen}>查看详情</Button>
        <Tooltip content="删除账户" relationship="description">
          <Button
            appearance="subtle"
            icon={<DeleteRegular />}
            aria-label={`删除账户 ${accountName}`}
            onClick={onRequestDelete}
          />
        </Tooltip>
      </div>
    </li>
  )
}
