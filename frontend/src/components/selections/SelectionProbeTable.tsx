import { useMemo, useState } from 'react'

import {
  Badge,
  Button,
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
import {
  formatLatency,
  formatProbeMedian,
  getProbeMedian,
  getProbeOutcome,
  getRoundCount,
  getRoundHeader,
  getSelectionExcludeLabel,
} from './selectionMeta'

const useStyles = makeStyles({
  panel: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
    minWidth: 0,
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

type SortDirection = 'ascending' | 'descending'

interface SortState {
  key: string
  direction: SortDirection
}

/** 节点名、服务商、地址等文本列按中文习惯比较，数字后缀按数值排序（香港-2 在 香港-10 之前）。 */
const COLLATOR = new Intl.Collator('zh-Hans-CN', { numeric: true, sensitivity: 'base' })

/** 结果说明列的排序权重：最终使用排最前，被排除排最后。 */
const OUTCOME_RANK: Record<string, number> = {
  chosen: 0,
  available: 1,
  timeout: 2,
  untested: 3,
  excluded: 4,
}

/** 文本列的排序取值。 */
function textValue(probe: SelectionProbe, key: string): string {
  switch (key) {
    case 'node':
      return probe.nodeName ?? ''
    case 'provider':
      return probe.providerName ?? ''
    case 'address':
      return probe.address ?? ''
    default:
      return ''
  }
}

/** 数值列的排序取值：中位数，或某一轮的延迟；没有有效延迟时返回 null。 */
function numberValue(probe: SelectionProbe, key: string): number | null {
  if (key === 'median') {
    return getProbeMedian(probe)
  }
  const match = /^round:(\d+)$/.exec(key)
  if (!match) {
    return null
  }
  const value = probe.latenciesMs?.[Number(match[1])]
  return value !== undefined && value >= 0 ? value : null
}

/**
 * 候选节点排序比较：数值升序即延迟从低到高。
 * 空文本与无有效延迟（超时、未测试、被排除）的节点无论升降序都排在最后。
 */
function compareProbes(first: SelectionProbe, second: SelectionProbe, sort: SortState): number {
  const direction = sort.direction === 'ascending' ? 1 : -1

  if (sort.key === 'outcome') {
    const firstRank = OUTCOME_RANK[getProbeOutcome(first)] ?? 5
    const secondRank = OUTCOME_RANK[getProbeOutcome(second)] ?? 5
    return firstRank === secondRank ? 0 : (firstRank - secondRank) * direction
  }

  if (sort.key === 'node' || sort.key === 'provider' || sort.key === 'address') {
    const firstText = textValue(first, sort.key)
    const secondText = textValue(second, sort.key)
    if (!firstText || !secondText) {
      return firstText === secondText ? 0 : firstText ? -1 : 1
    }
    return COLLATOR.compare(firstText, secondText) * direction
  }

  const firstValue = numberValue(first, sort.key)
  const secondValue = numberValue(second, sort.key)
  if (firstValue === null || secondValue === null) {
    return firstValue === secondValue ? 0 : firstValue === null ? 1 : -1
  }
  return (firstValue - secondValue) * direction
}

interface SelectionProbeTableProps {
  record: SelectionRecord
}

/**
 * 一次优选的候选节点延迟表。
 *
 * 无论记录是否绑定规则，表格始终展示本次参与优选的全部候选节点：
 * 正则/手动勾选出来的节点池，加上被隧道要求排除、探测超时或未测到的节点，
 * 这样同一批候选里的节点（例如香港-4 与香港-5）可以直接对比延迟。
 * 点击任意表头可按该列排序，再次点击切换升序/降序。
 */
export function SelectionProbeTable({ record }: SelectionProbeTableProps) {
  const classes = useStyles()
  const [sort, setSort] = useState<SortState | null>(null)
  const rounds = getRoundCount(record)
  const totalCount = record.probes.length
  const testedCount = record.probes.filter(
    (probe) => (probe.latenciesMs?.length ?? 0) > 0,
  ).length
  const excludedCount = record.probes.filter((probe) => Boolean(probe.excluded)).length
  const ruleName = record.ruleName?.trim() ?? ''
  const ruleBound = Boolean(record.ruleId || ruleName)

  // 未排序时保持后端返回的原始顺序（按账户与节点 ID 排序）。
  const probes = useMemo(() => {
    if (!sort) {
      return record.probes
    }
    return [...record.probes].sort((first, second) => compareProbes(first, second, sort))
  }, [record.probes, sort])

  const toggleSort = (key: string) => {
    setSort((current) =>
      current?.key === key
        ? {
            key,
            direction: current.direction === 'ascending' ? 'descending' : 'ascending',
          }
        : { key, direction: 'ascending' },
    )
  }

  return (
    <section className={classes.panel} aria-label="候选节点测试结果">
      <div className={classes.heading}>
        <Text as="h3" size={400} weight="semibold">
          候选节点延迟
        </Text>
        <span className={classes.headingBadges}>
          <Badge appearance="tint" color="brand">
            {totalCount} 个候选
          </Badge>
          <Badge appearance="outline" color="informative">
            {rounds} 轮测试
          </Badge>
          <Badge appearance="outline" color="success">
            测通 {testedCount}
          </Badge>
          {excludedCount > 0 ? (
            <Badge appearance="outline" color="danger">
              排除 {excludedCount}
            </Badge>
          ) : null}
        </span>
        {sort ? (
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

      <Text size={100} className={classes.note}>
        {ruleBound
          ? `展示规则「${ruleName || '未命名规则'}」选中的 ${totalCount} 个候选节点，包含不符合隧道要求、探测失败或创建失败的节点。`
          : `该记录未绑定候选规则，候选来自全部账户的可用节点；下面列出本次一起参与测试的全部 ${totalCount} 个节点。`}
      </Text>

      {totalCount === 0 ? (
        <Text size={200} className={classes.note}>
          本次优选没有候选节点的测试数据。
        </Text>
      ) : (
        <div
          className="selections-table-wrap"
          role="region"
          aria-label="候选节点延迟表格"
          tabIndex={0}
        >
          <table className="selections-table">
            <caption>候选节点在各轮测试中的延迟与最终选择结果，点击表头可按该列排序</caption>
            <thead>
              <tr>
                <SortableHeader label="节点" sortKey="node" sort={sort} onSort={toggleSort} />
                <SortableHeader
                  label="服务商"
                  sortKey="provider"
                  sort={sort}
                  onSort={toggleSort}
                />
                <SortableHeader label="地址" sortKey="address" sort={sort} onSort={toggleSort} />
                {Array.from({ length: rounds }, (_, index) => (
                  <SortableHeader
                    key={index}
                    label={getRoundHeader(index)}
                    sortKey={`round:${index}`}
                    numeric
                    sort={sort}
                    onSort={toggleSort}
                  />
                ))}
                <SortableHeader
                  label="中位数"
                  sortKey="median"
                  numeric
                  sort={sort}
                  onSort={toggleSort}
                />
                <SortableHeader
                  label="结果说明"
                  sortKey="outcome"
                  sort={sort}
                  onSort={toggleSort}
                />
              </tr>
            </thead>
            <tbody>
              {probes.map((probe) => (
                <ProbeRow
                  key={`${probe.providerId}:${probe.nodeId}`}
                  probe={probe}
                  rounds={rounds}
                />
              ))}
            </tbody>
          </table>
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
  probe: SelectionProbe
  rounds: number
}

function ProbeRow({ probe, rounds }: ProbeRowProps) {
  const outcome = getProbeOutcome(probe)
  const chosen = outcome === 'chosen'
  const excluded = outcome === 'excluded'
  const latencies = probe.latenciesMs ?? []
  const rowClass = [
    'selections-probe-row',
    chosen ? 'is-chosen' : '',
    excluded ? 'is-excluded' : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <tr className={rowClass}>
      <th scope="row" className="selections-probe-node">
        <span className="selections-probe-node-name">
          {chosen ? (
            <CheckmarkCircleRegular aria-hidden="true" className="selections-probe-chosen-icon" />
          ) : null}
          {probe.nodeName}
        </span>
      </th>
      <td>{probe.providerName}</td>
      <td className="selections-mono">{probe.address ?? '—'}</td>
      {Array.from({ length: rounds }, (_, index) => {
        const value = latencies[index]
        const failed = value !== undefined && value < 0
        return (
          <td key={index} className={failed ? 'selections-num is-timeout' : 'selections-num'}>
            {formatLatency(value)}
          </td>
        )
      })}
      <td className="selections-num selections-median">{formatProbeMedian(probe)}</td>
      <td className="selections-outcome">
        <ProbeOutcomeCell probe={probe} />
      </td>
    </tr>
  )
}

function ProbeOutcomeCell({ probe }: { probe: SelectionProbe }) {
  const classes = useStyles()
  const outcome = getProbeOutcome(probe)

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
