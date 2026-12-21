import { useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'

import {
  Badge,
  Button,
  Select,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  ArrowSortRegular,
  CheckmarkCircleRegular,
  ChevronDownRegular,
  ChevronUpRegular,
} from '@fluentui/react-icons'

import type { SelectionProbe, SelectionRecord } from '../../api/types'
import type { ProbeGroup, SortState } from './selectionMeta'
import {
  formatLatency,
  formatProbeMedian,
  defaultProbeSort,
  getProbeOutcome,
  getRoundCount,
  getRoundHeader,
  getSelectionExcludeLabel,
  groupProbes,
  probeStats,
  sortProbeGroups,
} from './selectionMeta'

const useStyles = makeStyles({
  panel: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    minWidth: 0,
    minHeight: 0,
    margin: 0,
    padding: `${tokens.spacingVerticalL} ${tokens.spacingHorizontalL}`,
    backgroundColor: tokens.colorNeutralBackground1,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusXLarge,
  },
  heading: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  headingBadges: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  note: {
    color: tokens.colorNeutralForeground3,
  },
  outcome: {
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'flex-start',
    gap: '2px',
    minWidth: 0,
  },
  explanation: {
    maxWidth: '26ch',
    color: tokens.colorNeutralForeground3,
    whiteSpace: 'normal',
    overflowWrap: 'anywhere',
  },
})

interface SelectionProbeTableProps {
  record: SelectionRecord
  probing?: boolean
  live?: boolean
}

/**
 * 一次优选的候选节点延迟表。
 *
 * 无论记录是否绑定规则，表格始终展示本次参与优选的全部候选节点：
 * 正则/手动勾选出来的节点池，加上被隧道要求排除、探测超时或未测到的节点，
 * 这样同一批候选里的节点（例如香港-4 与香港-5）可以直接对比延迟。
 * 点击任意表头可按该列排序，再次点击切换升序/降序。
 */
export function SelectionProbeTable({ record, probing = false, live = false }: SelectionProbeTableProps) {
  const classes = useStyles()
  const [sort, setSort] = useState<SortState | null>(null)
  const rounds = getRoundCount(record)
  const panel = useRef<HTMLElement>(null)
  const [width, setWidth] = useState(0)
  useEffect(() => {
    if (!panel.current) return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    observer.observe(panel.current)
    return () => observer.disconnect()
  }, [])
  // 根据实际面板宽度和轮数切换布局，弹窗和分栏页面不能只判断视口宽度。
  const compact = width < Math.max(800, 630 + rounds * 105)
  const probed = record.strategy !== 'random' && rounds > 0
  const random = record.strategy === 'random'
  const [showExcluded, setShowExcluded] = useState(false)
  const groups = useMemo(() => groupProbes(record.probes), [record.probes])
  const { total: totalCount, tested: testedCount, excluded: excludedCount } = probeStats(groups)
  const effectiveSort = sort ?? defaultProbeSort(random)
  const ordered = useMemo(() => sortProbeGroups(groups, sort, random), [groups, sort, random])

  const toggleSort = (key: string) => {
    setSort(
      effectiveSort?.key === key
        ? {
            key,
            direction: effectiveSort.direction === 'ascending' ? 'descending' : 'ascending',
          }
        : { key, direction: 'ascending' },
    )
  }

  const renderGroup = (group: ProbeGroup) => (
    <GroupedProbe key={group.key} group={group} compact={compact}
      rounds={rounds} probed={probed} random={random} probing={probing} />
  )
  const visible = ordered.slice(0, totalCount - excludedCount).map(renderGroup)
  const excluded = showExcluded && ordered.slice(totalCount - excludedCount).map(renderGroup)
  const disclosure = excludedCount > 0 && (
    <button className="probe-excluded-toggle" type="button" aria-expanded={showExcluded}
      onClick={() => setShowExcluded(!showExcluded)}>
      {showExcluded ? <ChevronUpRegular /> : <ChevronDownRegular />}
      {showExcluded ? '收起' : '展开'}已排除节点（{excludedCount}）
    </button>
  )

  return (
    <section ref={panel} className={classes.panel} aria-label="候选节点测试结果">
      <div className={classes.heading}>
        <Text as="h3" size={400} weight="semibold">
          {probed ? (record.speedProbe === 'ping' ? 'Ping 延迟' : 'TCPing 延迟') : '候选节点'}
        </Text>
        <span className={classes.headingBadges}>
          <Badge appearance="tint" color="brand">
            {totalCount} 个节点
          </Badge>
          {probed ? (
            <>
              <Badge appearance="outline" color="informative">
                {rounds} 轮测试
              </Badge>
              <Badge appearance="outline" color="success">
                测通 {testedCount}
              </Badge>
            </>
          ) : (
            <Badge appearance="outline" color="informative">
              随机排序
            </Badge>
          )}
          {excludedCount > 0 ? (
            <Badge appearance="outline" color="danger">
              排除 {excludedCount}
            </Badge>
          ) : null}
        </span>
        {compact && totalCount > 1 ? (
          <div className="probe-sort">
            <Select size="small" aria-label="节点排序" value={effectiveSort?.key ?? ''}
              onChange={(_, data) => setSort(data.value ? { key: data.value, direction: 'ascending' } : null)}>
              {!probed && <option value="">默认顺序</option>}
              {probed && <option value="median">中位数</option>}
              {probed && Array.from({ length: rounds }, (_, i) => (
                <option key={i} value={`round:${i}`}>第 {i + 1} 轮</option>
              ))}
              <option value="node">节点名称</option>
              <option value="provider">服务商账户</option>
              <option value="address">地址</option>
              <option value="outcome">结果</option>
            </Select>
            {effectiveSort && <Button size="small" appearance="subtle" onClick={() => toggleSort(effectiveSort.key)}
              icon={<ArrowSortRegular />}>{effectiveSort.direction === 'ascending' ? '升序' : '降序'}</Button>}
          </div>
        ) : sort ? (
          <Button
            size="small"
            appearance="subtle"
            icon={<ArrowSortRegular aria-hidden="true" />}
            onClick={() => setSort(null)}
          >
            恢复默认顺序
          </Button>
        ) : null}
      </div>

      {!live && <Text size={100} className={classes.note}>
        {random ? '随机选择不执行延迟探测。' : '默认按中位数从低到高排列。'}
        同一节点的账户可展开查看，全部账户被排除的节点收在列表末尾。
      </Text>}

      {totalCount === 0 ? (
        <Text size={200} className={classes.note}>
          本次优选没有候选节点的测试数据。
        </Text>
      ) : (
        <div
          className="selections-table-wrap"
          role="region"
          aria-label="候选节点延迟"
          tabIndex={0}
        >
          {compact ? (
            <ul className="probe-list">
              {visible}
              {disclosure && <li>{disclosure}</li>}
              {excluded}
            </ul>
          ) : <table className="selections-table">
            <caption>
              {probed
                ? '候选节点在各轮测试中的延迟与最终选择结果，点击表头可按该列排序'
                : '随机选择结果的候选节点与最终使用情况，点击表头可按该列排序'}
            </caption>
            <thead>
              <tr>
                <SortableHeader label="节点" sortKey="node" sort={effectiveSort} onSort={toggleSort} />
                <SortableHeader
                  label="服务商"
                  sortKey="provider"
                  sort={effectiveSort}
                  onSort={toggleSort}
                />
                <SortableHeader label="地址" sortKey="address" sort={effectiveSort} onSort={toggleSort} />
                {probed ? (
                  <>
                    {Array.from({ length: rounds }, (_, index) => (
                      <SortableHeader
                        key={index}
                        label={getRoundHeader(index)}
                        sortKey={`round:${index}`}
                        numeric
                        sort={effectiveSort}
                        onSort={toggleSort}
                      />
                    ))}
                    <SortableHeader
                      label="中位数"
                      sortKey="median"
                      numeric
                      sort={effectiveSort}
                      onSort={toggleSort}
                    />
                  </>
                ) : null}
                <SortableHeader
                  label="结果说明"
                  sortKey="outcome"
                  sort={effectiveSort}
                  onSort={toggleSort}
                />
              </tr>
            </thead>
            <tbody>
              {visible}
              {disclosure && <tr><td className="probe-excluded-cell" colSpan={probed ? rounds + 5 : 4}>{disclosure}</td></tr>}
              {excluded}
            </tbody>
          </table>}
        </div>
      )}
    </section>
  )
}

interface SortableHeaderProps {
  label: string
  sortKey: string
  numeric?: boolean
  sort: SortState | null
  onSort: (key: string) => void
}

/** 可排序表头：按钮承载点击与键盘操作，`aria-sort` 放在 th 上。 */
function SortableHeader({
  label,
  sortKey,
  numeric = false,
  sort,
  onSort,
}: SortableHeaderProps) {
  const direction = sort && sort.key === sortKey ? sort.direction : null
  return (
    <th
      scope="col"
      className={numeric ? 'selections-num selections-th-sort' : 'selections-th-sort'}
      aria-sort={direction ?? 'none'}
    >
      <button
        type="button"
        className={direction ? 'selections-sort is-active' : 'selections-sort'}
        onClick={() => onSort(sortKey)}
      >
        <span>{label}</span>
        {direction === 'ascending' ? (
          <ChevronUpRegular aria-hidden="true" className="selections-sort-icon" />
        ) : direction === 'descending' ? (
          <ChevronDownRegular aria-hidden="true" className="selections-sort-icon" />
        ) : (
          <ArrowSortRegular aria-hidden="true" className="selections-sort-icon" />
        )}
      </button>
    </th>
  )
}

interface ProbeRowProps {
  accountToggle?: ReactNode
  child?: boolean
  probing: boolean
  probe: SelectionProbe
  rounds: number
  probed: boolean
  random: boolean
}

function GroupedProbe({ group, compact, ...props }: Omit<ProbeRowProps, 'probe'> & { group: ProbeGroup; compact: boolean }) {
  const [expanded, setExpanded] = useState(false)
  const Row = compact ? ProbeListItem : ProbeRow
  const { accounts, summary, excludedAccounts } = group
  const multiple = accounts.length > 1
  const accountToggle = multiple && (
    <button type="button" className="probe-accounts-toggle" aria-expanded={expanded}
      aria-label={`${expanded ? '收起' : '展开'} ${summary.providerName} ${summary.nodeName} 的 ${accounts.length} 个账户`}
      onClick={() => setExpanded(!expanded)}>
      {expanded ? <ChevronUpRegular /> : <ChevronDownRegular />}
      {accounts.length} 个账户
      {excludedAccounts > 0 && excludedAccounts < accounts.length ? ` · 已排除 ${excludedAccounts}` : ''}
    </button>
  )
  return <>
    <Row {...props} probe={summary} accountToggle={accountToggle} />
    {multiple && expanded && accounts.map((item) => (
      <Row key={item.providerId} {...props} probe={item} child />
    ))}
  </>
}

function ProbeListItem({ probe, rounds, probed, random, probing, accountToggle, child }: ProbeRowProps) {
  const values = probe.latenciesMs ?? []
  const pending = probing && !probe.excluded && Boolean(probe.address) && values.length < rounds
  return (
    <li className="probe-item" data-chosen={probe.chosen} data-account={child}>
      <div className="probe-item-meta">
        <div className="probe-item-name">
          <strong>{child ? probe.providerName : probe.nodeName}</strong>
          {!child && probe.premium && <Badge appearance="tint" color="brand" size="small">高级</Badge>}
          {accountToggle}
        </div>
        <span>{child ? '服务商账户' : probe.providerName}{probe.address && <> · <code>{probe.address}</code></>}</span>
      </div>
      <div className="probe-item-result">
        {probed && values.some((ms) => ms >= 0) && <span>中位数 <strong>{formatProbeMedian(probe)}</strong></span>}
        {pending ? <Badge appearance="outline" color="brand">探测中</Badge>
          : <ProbeOutcomeCell probe={probe} random={random} />}
      </div>
      {probed && (pending || values.length > 0) && (
        <div className="probe-rounds">
          {Array.from({ length: rounds }, (_, i) => (
            <span key={i} data-failed={values[i] < 0}>
              <span>第 {i + 1} 轮</span>
              {pending && values.length === i ? '探测中' : formatLatency(values[i])}
            </span>
          ))}
        </div>
      )}
    </li>
  )
}

function ProbeRow({ probe, rounds, probed, random, probing, accountToggle, child }: ProbeRowProps) {
  const outcome = getProbeOutcome(probe, random)
  const chosen = outcome === 'chosen'
  const excluded = outcome === 'excluded'
  const latencies = probe.latenciesMs ?? []
  const pending = probing && !excluded && Boolean(probe.address) && latencies.length < rounds
  const rowClass = [
    'selections-probe-row',
    chosen ? 'is-chosen' : '',
    excluded ? 'is-excluded' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <tr className={rowClass} data-account={child}>
      <th scope="row" className="selections-probe-node">
        <span className="selections-probe-node-name">
          {chosen ? (
            <CheckmarkCircleRegular aria-hidden="true" className="selections-probe-chosen-icon" />
          ) : null}
          {child ? '账户明细' : probe.nodeName}
          {!child && probe.premium && <Badge appearance="tint" color="brand" size="small">高级</Badge>}
        </span>
      </th>
      <td>{probe.providerName}{accountToggle}</td>
      <td className="selections-mono">{probe.address ?? '—'}</td>
      {probed ? (
        <>
          {Array.from({ length: rounds }, (_, index) => {
            const value = latencies[index]
            const failed = value !== undefined && value < 0
            return (
              <td key={index} className={failed ? 'selections-num is-timeout' : 'selections-num'}>
                {pending && index === latencies.length ? '探测中' : formatLatency(value)}
              </td>
            )
          })}
          <td className="selections-num selections-median">{formatProbeMedian(probe)}</td>
        </>
      ) : null}
      <td className="selections-outcome">
        {pending ? <Badge appearance="outline" color="brand">探测中</Badge> : <ProbeOutcomeCell probe={probe} random={random} />}
      </td>
    </tr>
  )
}

function ProbeOutcomeCell({ probe, random }: { probe: SelectionProbe; random: boolean }) {
  const classes = useStyles()
  const outcome = getProbeOutcome(probe, random)

  if (outcome === 'chosen') {
    return (
      <Badge
        appearance="tint"
        color="success"
        icon={<CheckmarkCircleRegular aria-hidden="true" />}
      >
        最终使用
      </Badge>
    )
  }

  if (outcome === 'excluded') {
    return (
      <div className={classes.outcome}>
        {probe.excluded ? (
          <Badge appearance="outline" color="danger">
            {getSelectionExcludeLabel(probe.excluded)}
          </Badge>
        ) : null}
        {probe.excludeReason ? (
          <Text size={100} className={classes.explanation}>
            {probe.excludeReason}
          </Text>
        ) : null}
      </div>
    )
  }

  if (outcome === 'available') {
    return (
      <Badge appearance="outline" color="informative">
        可用
      </Badge>
    )
  }

  if (outcome === 'timeout') {
    return (
      <Badge appearance="outline" color="warning">
        测试超时
      </Badge>
    )
  }

  return (
    <Text size={200} className={classes.note}>
      未测试
    </Text>
  )
}
