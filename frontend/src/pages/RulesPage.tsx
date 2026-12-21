import { useState } from 'react'

import {
  Badge,
  Button,
  Card,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Spinner,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  AddRegular,
  ArrowClockwiseRegular,
  BranchRegular,
  DeleteRegular,
  EditRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { FrpcRule, RuleStrategy } from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { AddRuleDialog } from '../components/rules/AddRuleDialog'
import {
  DEFAULT_RULE_PING_COUNT,
  groupRuleNodes,
  getRuleStrategyLabel,
  getSpeedProbeLabel,
} from '../components/rules/ruleMeta'
import { formatSchedule } from '../components/rules/ruleSchedule'

function formatRuleTriggers(rule: FrpcRule): string[] {
  const items: string[] = []
  if (rule.scheduleEnabled && rule.cron) {
    items.push(`定时 · ${formatSchedule(rule.cron)}`)
  }
  if (rule.livenessEnabled && rule.livenessCron) {
    items.push(`存活检测 · ${formatSchedule(rule.livenessCron)}`)
  }
  return items.length > 0 ? items : ['仅手动触发']
}
import { useRemoteData } from '../hooks/useRemoteData'
import { formatDateTime } from '../utils/date'

const STRATEGY_COLORS: Record<RuleStrategy, 'success' | 'informative'> = {
  random: 'informative',
  speed: 'success',
}

const useStyles = makeStyles({
  page: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalL,
  },
  cards: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 408px), 1fr))',
    gap: tokens.spacingHorizontalL,
    alignItems: 'stretch',
  },
  card: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalL,
    padding: tokens.spacingHorizontalXL,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    boxShadow: 'none',
    borderRadius: '14px',
    minWidth: 0,
  },
  titleRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
    minWidth: 0,
  },
  ruleName: {
    margin: 0,
    minWidth: 0,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  stats: {
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 1fr) 19% 19%',
    gap: tokens.spacingHorizontalS,
    margin: 0,
  },
  stat: {
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: 0,
    padding: tokens.spacingHorizontalS,
    backgroundColor: tokens.colorNeutralBackground2,
    borderRadius: tokens.borderRadiusLarge,
  },
  statLabel: {
    color: tokens.colorNeutralForeground3,
    whiteSpace: 'nowrap',
  },
  statValue: {
    margin: 0,
    fontVariantNumeric: 'tabular-nums',
    overflowWrap: 'anywhere',
  },
  section: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
    minWidth: 0,
  },
  sectionTitle: {
    color: tokens.colorNeutralForeground2,
  },
  selector: {
    display: 'grid',
    gridTemplateColumns: 'auto minmax(0, 1fr)',
    columnGap: tokens.spacingHorizontalM,
    rowGap: tokens.spacingVerticalXXS,
    margin: 0,
    fontSize: tokens.fontSizeBase200,
  },
  selectorKey: {
    color: tokens.colorNeutralForeground3,
    whiteSpace: 'nowrap',
  },
  selectorValue: {
    margin: 0,
    overflowWrap: 'anywhere',
  },
  code: {
    fontFamily: 'ui-monospace, Consolas, monospace',
    fontSize: tokens.fontSizeBase200,
    padding: '0 4px',
    backgroundColor: tokens.colorNeutralBackground3,
    borderRadius: tokens.borderRadiusSmall,
  },
  badges: {
    display: 'flex',
    flexWrap: 'wrap',
    gap: tokens.spacingHorizontalXS,
    '& .fui-Badge': { maxWidth: '100%', whiteSpace: 'normal', overflowWrap: 'anywhere', height: 'auto' },
  },
  muted: {
    color: tokens.colorNeutralForeground3,
  },
  footer: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
    marginTop: 'auto',
    paddingTop: tokens.spacingVerticalS,
    borderTop: `1px solid ${tokens.colorNeutralStroke2}`,
  },
  cardActions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  footnote: {
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'flex-end',
    color: tokens.colorNeutralForeground3,
    fontVariantNumeric: 'tabular-nums',
  },
  center: {
    display: 'flex',
    justifyContent: 'center',
    padding: `${tokens.spacingVerticalXXL} 0`,
  },
  errorRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
  },
  errorBar: {
    flex: '1 1 320px',
  },
})

interface RulesPageProps {
  active: boolean
}

export function RulesPage({ active }: RulesPageProps) {
  const classes = useStyles()
  const { data, error, loading, reload, setData } = useRemoteData(api.rules.list)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<FrpcRule | null>(null)
  const [deleting, setDeleting] = useState<Record<string, boolean>>({})
  const [refreshing, setRefreshing] = useState<Record<string, boolean>>({})
  const [refreshErrors, setRefreshErrors] = useState<Record<string, string | undefined>>({})

  // 离开页面时收起弹窗，隐藏中的缓存页不保留模态层。
  if (!active && (dialogOpen || editing)) {
    setDialogOpen(false)
    setEditing(null)
  }

  const rules = data ?? []
  const canCreate = Boolean(data)

  const closeDialog = () => {
    setDialogOpen(false)
    setEditing(null)
  }

  const handleSaved = (saved: FrpcRule) => {
    setData((current) => editing
      ? current?.map((item) => item.id === saved.id ? saved : item) ?? null
      : [saved, ...(current ?? [])],
    )
    closeDialog()
  }

  const deleteRule = async (rule: FrpcRule) => {
    if (!window.confirm(`确定删除规则「${rule.name}」？使用该规则的隧道会自动解除绑定。`)) {
      return
    }
    setDeleting((current) => ({ ...current, [rule.id]: true }))
    setRefreshErrors((current) => ({ ...current, [rule.id]: undefined }))
    try {
      await api.rules.remove(rule.id)
      setData((current) => current?.filter((item) => item.id !== rule.id) ?? null)
    } catch (error) {
      setRefreshErrors((current) => ({ ...current, [rule.id]: getErrorMessage(error) }))
    } finally {
      setDeleting((current) => ({ ...current, [rule.id]: false }))
    }
  }

  const refreshNodes = async (rule: FrpcRule) => {
    setRefreshing((current) => ({ ...current, [rule.id]: true }))
    setRefreshErrors((current) => ({ ...current, [rule.id]: undefined }))
    try {
      const updated = await api.rules.refreshNodes(rule.id)
      setData((current) =>
        current?.map((item) => (item.id === updated.id ? updated : item)) ?? null,
      )
    } catch (error) {
      setRefreshErrors((current) => ({ ...current, [rule.id]: getErrorMessage(error) }))
    } finally {
      setRefreshing((current) => ({ ...current, [rule.id]: false }))
    }
  }

  return (
    <section className={classes.page}>
      <PageHeader
        title="规则管理"
        actions={
          <Button
            appearance="primary"
            icon={<AddRegular aria-hidden="true" />}
            disabled={!canCreate}
            onClick={() => setDialogOpen(true)}
          >
            新建规则
          </Button>
        }
      />

      {error ? (
        <div className={classes.errorRow}>
          <MessageBar intent="error" className={classes.errorBar}>
            <MessageBarBody>
              <MessageBarTitle>规则数据加载失败</MessageBarTitle>
              {error}
            </MessageBarBody>
          </MessageBar>
          <Button
            appearance="secondary"
            icon={<ArrowClockwiseRegular aria-hidden="true" />}
            onClick={reload}
          >
            重试
          </Button>
        </div>
      ) : null}

      {loading && !data ? (
        <div className={classes.center}>
          <Spinner label="正在读取调度规则..." />
        </div>
      ) : !data ? null : rules.length === 0 ? (
        <EmptyState
          icon={<BranchRegular aria-hidden="true" />}
          title="还没有调度规则"
          description="新建规则后，可为隧道指定候选节点、节点选择方式和更新检测计划。"
        />
      ) : (
        <div className={classes.cards}>
          {rules.map((rule) => {
            const groups = groupRuleNodes(rule.nodes)
            const scopedIds = rule.nodeSelector?.providerIds ??
              (rule.nodeSelector?.providerId ? [rule.nodeSelector.providerId] : [])
            const providerCount = new Set(
              rule.nodes.map((node) => node.providerId),
            ).size
            return (
              <Card key={rule.id} className={classes.card}>
                <div className={classes.titleRow}>
                  <Text as="h2" weight="semibold" size={400} className={classes.ruleName} title={rule.name}>
                    {rule.name}
                  </Text>
                  <Badge appearance="outline" color={STRATEGY_COLORS[rule.strategy]}>
                    {getRuleStrategyLabel(rule.strategy)}
                  </Badge>
                  <Badge appearance="tint" color={rule.nodeSelector ? 'brand' : 'informative'}>
                    {rule.nodeSelector ? '自动匹配' : '手动选择'}
                  </Badge>
                  {rule.strategy === 'speed' ? (
                    <Badge appearance="outline" color="informative">
                      {getSpeedProbeLabel(rule.speedProbe)} {rule.pingCount || DEFAULT_RULE_PING_COUNT} 次
                    </Badge>
                  ) : null}
                </div>

                <dl className={classes.stats}>
                  <div className={classes.stat}>
                    <dt>
                      <Text size={200} className={classes.statLabel}>
                        触发选项
                      </Text>
                    </dt>
                    <dd className={classes.statValue}>
                      {formatRuleTriggers(rule).map((label) => (
                        <div key={label}>
                          <Text size={300} weight="semibold">{label}</Text>
                        </div>
                      ))}
                    </dd>
                  </div>
                  <div className={classes.stat}>
                    <dt><Text size={200} className={classes.statLabel}>节点</Text></dt>
                    <dd className={classes.statValue}><Text size={300} weight="semibold">{groups.length}</Text></dd>
                  </div>
                  <div className={classes.stat}>
                    <dt><Text size={200} className={classes.statLabel}>账户</Text></dt>
                    <dd className={classes.statValue}><Text size={300} weight="semibold">{providerCount}</Text></dd>
                  </div>
                </dl>

                {rule.nodeSelector ? (
                  <div className={classes.section}>
                    <Text size={200} weight="semibold" className={classes.sectionTitle}>匹配条件</Text>
                    <dl className={classes.selector}>
                      <dt className={classes.selectorKey}>地区</dt>
                      <dd className={classes.selectorValue}>
                        {rule.nodeSelector.regions?.length ? rule.nodeSelector.regions.join('、') : '全部'}
                      </dd>
                      <dt className={classes.selectorKey}>服务商</dt>
                      <dd className={classes.selectorValue}>
                        {scopedIds.length ? scopedIds.map((id) => rule.nodes.find((node) => node.providerId === id)?.providerName ?? id).join('、') : '全部账户'}
                        {rule.nodeSelector.onlineOnly ? ' · 仅在线节点' : ''}
                      </dd>
                      <dt className={classes.selectorKey}>名称正则</dt>
                      <dd className={classes.selectorValue}>
                        {rule.nodeSelector.pattern ? <code className={classes.code}>{rule.nodeSelector.pattern}</code> : '不限'}
                      </dd>
                      {rule.nodeSelector.titlePattern ? (
                        <>
                          <dt className={classes.selectorKey}>标题正则</dt>
                          <dd className={classes.selectorValue}><code className={classes.code}>{rule.nodeSelector.titlePattern}</code></dd>
                        </>
                      ) : null}
                      {rule.nodeSelector.descriptionPattern ? (
                        <>
                          <dt className={classes.selectorKey}>简介正则</dt>
                          <dd className={classes.selectorValue}><code className={classes.code}>{rule.nodeSelector.descriptionPattern}</code></dd>
                        </>
                      ) : null}
                    </dl>
                  </div>
                ) : null}

                <div className={classes.section}>
                  <Text size={200} weight="semibold" className={classes.sectionTitle}>当前节点池</Text>
                  <div className={classes.badges}>
                    {groups.slice(0, 8).map((group) => (
                      <Badge
                        key={`${group[0].providerId}:${group[0].nodeId}`}
                        appearance="outline"
                        color="informative"
                      >
                        {group.map((node) => node.providerName).join('、')} · {group[0].nodeName}
                      </Badge>
                    ))}
                    {groups.length > 8 ? (
                      <Badge appearance="outline" color="informative">
                        +{groups.length - 8}
                      </Badge>
                    ) : null}
                    {rule.nodes.length === 0 ? (
                      <Text size={200} className={classes.muted}>当前无匹配节点</Text>
                    ) : null}
                  </div>
                </div>

                {refreshErrors[rule.id] ? (
                  <MessageBar intent="error">
                    <MessageBarBody>{refreshErrors[rule.id]}</MessageBarBody>
                  </MessageBar>
                ) : null}

                <div className={classes.footer}>
                  <div className={classes.cardActions}>
                    <Button
                      size="small"
                      appearance="secondary"
                      icon={<EditRegular aria-hidden="true" />}
                      disabled={deleting[rule.id] || refreshing[rule.id]}
                      onClick={() => setEditing(rule)}
                    >
                      编辑
                    </Button>
                    <Button
                      size="small"
                      appearance="subtle"
                      icon={<DeleteRegular aria-hidden="true" />}
                      disabled={deleting[rule.id] || refreshing[rule.id]}
                      onClick={() => void deleteRule(rule)}
                    >
                      {deleting[rule.id] ? '正在删除…' : '删除'}
                    </Button>
                    {rule.nodeSelector ? (
                      <Button
                        size="small"
                        appearance="secondary"
                        icon={<ArrowClockwiseRegular aria-hidden="true" />}
                        disabled={refreshing[rule.id] || deleting[rule.id]}
                        onClick={() => void refreshNodes(rule)}
                      >
                        {refreshing[rule.id] ? '正在刷新…' : '刷新节点'}
                      </Button>
                    ) : null}
                  </div>
                  <div className={classes.footnote}>
                    {rule.nodeSelector && rule.nodesRefreshedAt ? (
                      <Text size={200} aria-live="polite">
                        节点更新于 {formatDateTime(rule.nodesRefreshedAt)}
                      </Text>
                    ) : null}
                    <Text size={200}>
                      {rule.updatedAt
                        ? `修改于 ${formatDateTime(rule.updatedAt)}`
                        : `创建于 ${formatDateTime(rule.createdAt)}`}
                    </Text>
                  </div>
                </div>
              </Card>
            )
          })}
        </div>
      )}

      {active && (dialogOpen || editing) && data ? (
        <AddRuleDialog
          key={editing?.id ?? 'new'}
          rule={editing ?? undefined}
          onClose={closeDialog}
          onSaved={handleSaved}
        />
      ) : null}
    </section>
  )
}
