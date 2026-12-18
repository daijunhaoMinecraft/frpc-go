import { useCallback, useState } from 'react'

import {
  Badge,
  Button,
  Checkbox,
  Combobox,
  Input,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Option,
  Spinner,
  Text,
  Tooltip,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  ArrowLeftRegular,
  ArrowClockwiseRegular,
  DeleteRegular,
  EyeOffRegular,
  EyeRegular,
} from '@fluentui/react-icons'

import { api } from '../../api/client'
import type {
  FrpProvider,
  ProviderAccountDetail,
  ProviderAccountTraffic,
  ProviderNode,
} from '../../api/types'
import { PageHeader } from '../../components/PageHeader'
import { useRemoteData } from '../../hooks/useRemoteData'
import { formatDateTime } from '../../utils/date'
import { formatTrafficMiB } from '../../utils/format'
import { TrafficHistoryChart } from './TrafficHistoryChart'
import { TrafficMeter } from './TrafficMeter'

const useStyles = makeStyles({
  page: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
  },
  summary: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    padding: '16px 20px',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  history: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    padding: '16px 20px',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  summaryHeader: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
  },
  summaryTitle: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    gap: tokens.spacingHorizontalS,
  },
  facts: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(190px, 1fr))',
    gap: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalL}`,
    margin: 0,
  },
  fact: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
  },
  factLabel: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  factValue: {
    margin: 0,
    color: tokens.colorNeutralForeground1,
    fontSize: tokens.fontSizeBase300,
    overflowWrap: 'anywhere',
  },
  traffic: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
    paddingTop: tokens.spacingVerticalS,
    borderTop: `1px solid ${tokens.colorNeutralStroke3}`,
  },
  toolbar: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalM,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  toolbarActions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  filters: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'flex-end',
    gap: tokens.spacingHorizontalM,
    padding: tokens.spacingVerticalM,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  filterItem: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: '180px',
  },
  filterLabel: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  protocolSelect: {
    minWidth: '160px',
  },
  list: {
    display: 'flex',
    flexDirection: 'column',
    maxHeight: '58vh',
    overflow: 'auto',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  row: {
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 1fr) auto',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    ':not(:last-child)': {
      borderBottom: `1px solid ${tokens.colorNeutralStroke3}`,
    },
    ':hover': {
      backgroundColor: tokens.colorNeutralBackground2,
    },
  },
  nodeInfo: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
  },
  nodeTitleRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  nodeName: {
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
    fontWeight: tokens.fontWeightSemibold,
  },
  nodeMeta: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  addressRow: {
    display: 'flex',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
    minWidth: 0,
  },
  address: {
    minWidth: 0,
    fontFamily: 'ui-monospace, Consolas, "Cascadia Mono", monospace',
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
    overflowWrap: 'anywhere',
  },
  badges: {
    display: 'flex',
    flexWrap: 'wrap',
    gap: tokens.spacingHorizontalXXS,
  },
  rowActions: {
    display: 'flex',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  empty: {
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'center',
    gap: tokens.spacingVerticalS,
    padding: `${tokens.spacingVerticalXXL} ${tokens.spacingHorizontalL}`,
  },
  center: {
    display: 'flex',
    justifyContent: 'center',
    padding: `${tokens.spacingVerticalXXL} 0`,
  },
  hint: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
})

interface ProviderDetailViewProps {
  provider: FrpProvider
  onBack: () => void
  onRequestDelete: () => void
}

/** 节点连接地址默认以掩码显示，用户点击眼睛图标后才显示，避免被随手截图或复制。 */
const NODE_ADDRESS_MASK = '••••••••••'

function nodeAddress(node: ProviderNode): string {
  const host = node.hostname?.trim()
  const port = node.port?.trim()
  if (host && port) {
    return `${host}:${port}`
  }
  return host || ''
}

function kindLabel(kind: string): string {
  switch (kind) {
    case 'openfrp':
      return 'OpenFrp'
    case 'sakurafrp':
      return 'SakuraFrp'
    case 'loliafrp':
      return 'LoliaFrp'
    default:
      return kind
  }
}

function trafficSummary(traffic?: ProviderAccountTraffic): string {
  const parts: string[] = []
  if (traffic?.leftMiB !== undefined) {
    parts.push(`剩余 ${formatTrafficMiB(traffic.leftMiB)}`)
  }
  if (traffic?.todayMiB !== undefined) {
    parts.push(`今日已用 ${formatTrafficMiB(traffic.todayMiB)}`)
  }
  return parts.length > 0 ? parts.join(' · ') : '服务商未提供'
}

function accountFacts(detail: ProviderAccountDetail): { label: string; value: string }[] {
  const facts: { label: string; value: string }[] = []
  if (detail.username) {
    const account = detail.accountId
      ? `${detail.username} · #${detail.accountId}`
      : detail.username
    facts.push({ label: '账户', value: account })
  }
  if (detail.group) {
    const group = detail.groupLevel
      ? `${detail.group}（Lv.${detail.groupLevel}）`
      : detail.group
    facts.push({ label: '用户组', value: group })
  }
  for (const limit of detail.limits ?? []) {
    facts.push({ label: limit.label, value: limit.value })
  }
  if (detail.email) {
    facts.push({ label: '邮箱', value: detail.email })
  }
  if (detail.registeredAt) {
    facts.push({ label: '注册时间', value: detail.registeredAt })
  }
  if (detail.groupExpires) {
    const expires = new Date(detail.groupExpires)
    facts.push({
      label: '用户组到期',
      value: Number.isNaN(expires.getTime())
        ? detail.groupExpires
        : expires.toLocaleDateString('zh-CN'),
    })
  }
  return facts
}

/** 服务商账户详情：账户实时资料在上，节点列表在下。 */
export function ProviderDetailView({
  provider,
  onBack,
  onRequestDelete,
}: ProviderDetailViewProps) {
  const classes = useStyles()
  const loadNodes = useCallback(
    () => api.providers.nodes(provider.id),
    [provider.id],
  )
  const loadProfile = useCallback(
    () => api.providers.profile(provider.id),
    [provider.id],
  )
  const loadTraffic = useCallback(
    () => api.providers.traffic(provider.id, 30),
    [provider.id],
  )
  const {
    data,
    error,
    loading,
    reload: reloadNodes,
  } = useRemoteData(loadNodes)
  const profile = useRemoteData(loadProfile)
  const trafficHistory = useRemoteData(loadTraffic)
  const [query, setQuery] = useState('')
  const [onlineOnly, setOnlineOnly] = useState(false)
  const [protocol, setProtocol] = useState('all')
  const [revealedIds, setRevealedIds] = useState<string[]>([])

  const nodes = data ?? []
  const detail = profile.data
  const facts = detail ? accountFacts(detail) : []
  const protocols = Array.from(
    new Set(nodes.flatMap((node) => node.protocols)),
  ).sort()
  const normalizedQuery = query.trim().toLowerCase()
  const filtered = nodes.filter((node) => {
    const haystack = `${node.name} ${node.hostname} ${node.region} ${
      node.comments ?? ''
    }`.toLowerCase()
    if (normalizedQuery && !haystack.includes(normalizedQuery)) {
      return false
    }
    if (onlineOnly && node.status !== 'online') {
      return false
    }
    if (protocol !== 'all' && !node.protocols.includes(protocol)) {
      return false
    }
    return true
  })
  const revealableNodes = filtered.filter((node) => nodeAddress(node))
  const allRevealed =
    revealableNodes.length > 0 && revealableNodes.every((node) => revealedIds.includes(node.id))

  const refresh = () => {
    void profile.reload()
    trafficHistory.reload()
    reloadNodes()
  }

  const toggleReveal = (nodeId: string) => {
    setRevealedIds((current) =>
      current.includes(nodeId) ? current.filter((id) => id !== nodeId) : [...current, nodeId],
    )
  }

  return (
    <section className={classes.page}>
      <PageHeader
        title={provider.accountName || provider.name}
        description={`${kindLabel(provider.kind)} · 账户资料与可用节点`}
        actions={
          <>
            <Button
              appearance="secondary"
              icon={<ArrowLeftRegular aria-hidden="true" />}
              onClick={onBack}
            >
              返回账户列表
            </Button>
            <Button
              appearance="secondary"
              icon={<ArrowClockwiseRegular aria-hidden="true" />}
              onClick={refresh}
            >
              刷新
            </Button>
            <Button
              appearance="secondary"
              icon={<DeleteRegular aria-hidden="true" />}
              onClick={onRequestDelete}
            >
              删除账户
            </Button>
          </>
        }
      />

      <section className={classes.summary} aria-label="账户资料">
        <div className={classes.summaryHeader}>
          <div className={classes.summaryTitle}>
            <Text weight="semibold">账户资料</Text>
            <Text size={200} className={classes.hint}>
              {profile.loading
                ? '正在从服务商读取…'
                : detail
                  ? `更新于 ${formatDateTime(detail.fetchedAt)}`
                  : ''}
            </Text>
          </div>
          {detail ? (
            <Badge appearance="tint" color={detail.realName ? 'success' : 'warning'}>
              {detail.realNameStatus ?? (detail.realName ? '已实名' : '未实名')}
            </Badge>
          ) : null}
        </div>

        {profile.error ? (
          <MessageBar intent="warning">
            <MessageBarBody>
              <MessageBarTitle>账户资料读取失败</MessageBarTitle>
              {profile.error}
            </MessageBarBody>
          </MessageBar>
        ) : null}
        {!detail && profile.loading ? <Spinner size="tiny" label="正在读取账户资料" /> : null}
        {!detail && !profile.loading && !profile.error ? (
          <Text size={200} className={classes.hint}>
            服务商未返回账户资料。
          </Text>
        ) : null}

        {facts.length > 0 ? (
          <dl className={classes.facts}>
            {facts.map((fact) => (
              <div className={classes.fact} key={fact.label}>
                <dt className={classes.factLabel}>{fact.label}</dt>
                <dd className={classes.factValue}>{fact.value}</dd>
              </div>
            ))}
          </dl>
        ) : null}

        {detail ? (
          <div className={classes.traffic}>
            <Text className={classes.factLabel}>流量</Text>
            {detail.traffic?.leftMiB !== undefined && detail.traffic.limitMiB !== undefined ? (
              <TrafficMeter leftMiB={detail.traffic.leftMiB} limitMiB={detail.traffic.limitMiB} />
            ) : (
              <Text className={classes.factValue}>{trafficSummary(detail.traffic)}</Text>
            )}
          </div>
        ) : null}
      </section>

      <section className={classes.history} aria-label="流量趋势">
        <div className={classes.summaryHeader}>
          <div className={classes.summaryTitle}>
            <Text weight="semibold">流量趋势</Text>
            <Text size={200} className={classes.hint}>
              {trafficHistory.loading
                ? '正在读取流量历史…'
                : trafficHistory.data
                  ? `最近 ${trafficHistory.data.points.length} 天 · 更新于 ${formatDateTime(trafficHistory.data.fetchedAt)}`
                  : ''}
            </Text>
          </div>
        </div>
        {trafficHistory.error ? (
          <MessageBar intent="warning">
            <MessageBarBody>
              <MessageBarTitle>流量历史读取失败</MessageBarTitle>
              {trafficHistory.error}
            </MessageBarBody>
          </MessageBar>
        ) : null}
        <TrafficHistoryChart points={trafficHistory.data?.points ?? []} />
      </section>

      <div className={classes.toolbar}>
        <div className={classes.toolbarActions}>
          <Text weight="semibold">可用节点</Text>
          <Text size={200} className={classes.hint}>
            {loading ? '正在读取…' : `共 ${nodes.length} 个`}
          </Text>
        </div>
        <div className={classes.toolbarActions}>
          <Button
            appearance="subtle"
            icon={allRevealed
              ? <EyeOffRegular aria-hidden="true" />
              : <EyeRegular aria-hidden="true" />}
            disabled={revealableNodes.length === 0}
            onClick={() =>
              setRevealedIds(allRevealed ? [] : revealableNodes.map((node) => node.id))
            }
          >
            {allRevealed ? '隐藏全部地址' : '显示全部地址'}
          </Button>
        </div>
      </div>

      <div className={classes.filters}>
        <div className={classes.filterItem}>
          <Text className={classes.filterLabel}>搜索节点</Text>
          <Input
            value={query}
            placeholder="名称、地址、区域"
            onChange={(_, data) => setQuery(data.value)}
          />
        </div>
        <div className={classes.filterItem}>
          <Text className={classes.filterLabel}>协议</Text>
          <Combobox
            className={classes.protocolSelect}
            freeform={false}
            value={protocol === 'all' ? '全部协议' : protocol.toUpperCase()}
            selectedOptions={[protocol]}
            onOptionSelect={(_, data) => {
              setProtocol(data.optionValue ?? 'all')
            }}
          >
            <Option value="all">全部协议</Option>
            {protocols.map((item) => (
              <Option key={item} value={item}>
                {item.toUpperCase()}
              </Option>
            ))}
          </Combobox>
        </div>
        <Checkbox
          checked={onlineOnly}
          label="仅在线节点"
          onChange={(_, data) => setOnlineOnly(data.checked === true)}
        />
      </div>

      {error ? (
        <MessageBar intent="error">
          <MessageBarBody>
            <MessageBarTitle>节点列表读取失败</MessageBarTitle>
            {error}
          </MessageBarBody>
        </MessageBar>
      ) : null}

      {loading && !data ? (
        <div className={classes.center}>
          <Spinner label="正在读取节点..." />
        </div>
      ) : filtered.length === 0 ? (
        <div className={classes.list}>
          <div className={classes.empty}>
            <Text weight="semibold">没有匹配的节点</Text>
            <Text size={200} className={classes.hint}>
              调整搜索、协议或在线筛选后再试。
            </Text>
          </div>
        </div>
      ) : (
        <div className={classes.list}>
          {filtered.map((node) => {
            const address = nodeAddress(node)
            const revealed = revealedIds.includes(node.id)
            return (
              <div key={node.id} className={classes.row}>
                <div className={classes.nodeInfo}>
                  <div className={classes.nodeTitleRow}>
                    <Text className={classes.nodeName}>{node.name}</Text>
                    <Badge
                      appearance="tint"
                      color={node.status === 'online' ? 'success' : 'danger'}
                    >
                      {node.status === 'online' ? '在线' : '离线'}
                    </Badge>
                    {node.loaded ? (
                      <Badge appearance="tint" color="warning">
                        满载
                      </Badge>
                    ) : null}
                  </div>
                  <Text className={classes.nodeMeta}>
                    {node.region || '未知区域'}
                    {node.bandwidth ? ` · ${node.bandwidth}` : ''}
                    {node.comments ? ` · ${node.comments}` : ''}
                  </Text>
                  {address ? (
                    <div className={classes.addressRow}>
                      <code className={classes.address}>
                        {revealed ? address : <span aria-hidden="true">{NODE_ADDRESS_MASK}</span>}
                      </code>
                      <Tooltip
                        content={revealed ? '隐藏节点地址' : '显示节点地址'}
                        relationship="description"
                      >
                        <Button
                          appearance="transparent"
                          size="small"
                          icon={revealed
                            ? <EyeOffRegular aria-hidden="true" />
                            : <EyeRegular aria-hidden="true" />}
                          aria-label={`${revealed ? '隐藏' : '显示'}节点地址 ${node.name}`}
                          onClick={() => toggleReveal(node.id)}
                        />
                      </Tooltip>
                    </div>
                  ) : null}
                </div>
                <div className={classes.rowActions}>
                  <div className={classes.badges}>
                    {node.protocols.map((item) => (
                      <Badge key={item} appearance="outline" color="informative">
                        {item.toUpperCase()}
                      </Badge>
                    ))}
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
