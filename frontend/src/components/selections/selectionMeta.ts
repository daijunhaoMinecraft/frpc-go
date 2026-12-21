import type {
  RuleStrategy,
  SelectionExcludeReason,
  SelectionProbe,
  SelectionRecord,
} from '../../api/types'

const STRATEGY_LABELS: Record<string, string> = {
  random: '随机选择',
  speed: '连接速度',
  availability: '节点可用性（旧版）',
}

export function getSelectionStrategyLabel(strategy: RuleStrategy | string): string {
  return STRATEGY_LABELS[strategy] ?? strategy
}

export function getSelectionSpeedProbeLabel(probe: string | undefined): string {
  return probe === 'ping' ? 'Ping' : 'TCPing'
}

const EXCLUDE_LABELS: Record<SelectionExcludeReason, string> = {
  protocol: '协议不支持',
  port_range: '端口不在范围',
  port_busy: '端口已被占用',
  offline: '离线或满载',
  dns_target: '无 DNS 目标',
  unreachable: '探测全部失败',
  create_failed: '创建失败',
  liveness_failed: '存活检测失败',
}

export function getSelectionExcludeLabel(reason: SelectionExcludeReason): string {
  return EXCLUDE_LABELS[reason] ?? reason
}

const ROUND_NUMERALS = ['一', '二', '三', '四', '五', '六', '七', '八', '九', '十']

/** 表格列头：第一次测试、第二次测试……超过十轮时退回阿拉伯数字。 */
export function getRoundHeader(roundIndex: number): string {
  const numeral = ROUND_NUMERALS[roundIndex]
  return numeral ? `第${numeral}次测试` : `第 ${roundIndex + 1} 次测试`
}

/** 成功完成的测试延迟（毫秒）；-1 表示该轮失败，0 毫秒也是有效延迟。 */
export function getSuccessfulLatencies(probe: SelectionProbe): number[] {
  return (probe.latenciesMs ?? []).filter((value) => value >= 0)
}

/** 中位数延迟；全部轮次都失败时返回 null。 */
export function getProbeMedian(probe: SelectionProbe): number | null {
  const values = getSuccessfulLatencies(probe)
  if (values.length === 0) {
    return null
  }
  const sorted = [...values].sort((first, second) => first - second)
  const middle = Math.floor(sorted.length / 2)
  if (sorted.length % 2 === 1) {
    return sorted[middle]
  }
  return Math.round((sorted[middle - 1] + sorted[middle]) / 2)
}

export function formatLatency(value: number | undefined): string {
  if (value === undefined) {
    return '—'
  }
  if (value < 0) {
    return '超时'
  }
  return `${value} ms`
}

export function formatProbeMedian(probe: SelectionProbe): string {
  const median = getProbeMedian(probe)
  return median === null ? '—' : `${median} ms`
}

export interface ProbeGroup {
  key: string
  summary: SelectionProbe
  accounts: SelectionProbe[]
  excludedAccounts: number
}

const providerNames: Record<string, string> = {
  openfrp: 'OpenFrp', sakurafrp: 'SakuraFrp', loliafrp: 'LoliaFrp',
}

/** 按服务商和节点 ID 合并。旧记录无法确定服务商时保留独立账户，避免合并跨服务商同号节点。 */
export function groupProbes(probes: SelectionProbe[]): ProbeGroup[] {
  const groups = new Map<string, SelectionProbe[]>()
  for (const probe of probes) {
    const key = JSON.stringify([probe.providerKind || probe.providerId, probe.nodeId])
    const group = groups.get(key)
    if (group) group.push(probe)
    else groups.set(key, [probe])
  }
  return Array.from(groups, ([key, accounts]) => {
    const eligible = accounts.filter((item) => !item.excluded)
    const candidates = eligible.length ? eligible : accounts
    const chosen = accounts.find((item) => item.chosen)
    const best = chosen ?? candidates.reduce((a, b) =>
      (getProbeMedian(a) ?? Infinity) <= (getProbeMedian(b) ?? Infinity) ? a : b)
    const kind = best.providerKind ?? ''
    const summary = accounts.length === 1 ? best : {
      ...best,
      providerName: providerNames[kind] ?? kind,
      premium: accounts.some((item) => item.premium),
    }
    return { key, accounts, summary, excludedAccounts: accounts.length - eligible.length }
  })
}

export function probeStats(groups: ProbeGroup[]) {
  return {
    total: groups.length,
    tested: groups.filter(({ accounts }) => accounts.some((item) => getProbeMedian(item) !== null)).length,
    excluded: groups.filter(({ summary }) => Boolean(summary.excluded)).length,
  }
}

export type ProbeOutcome = 'chosen' | 'excluded' | 'available' | 'timeout' | 'untested'

export function getProbeOutcome(probe: SelectionProbe, random = false): ProbeOutcome {
  if (probe.chosen) {
    return 'chosen'
  }
  if (probe.excluded) {
    return 'excluded'
  }
  if (random) {
    return 'available'
  }
  const latencies = probe.latenciesMs ?? []
  if (latencies.length === 0) {
    return 'untested'
  }
  return getSuccessfulLatencies(probe).length > 0 ? 'available' : 'timeout'
}

/** 轮次列数：正常情况下等于 record.rounds，数据异常时按最长延迟数组兜底。 */
export function getRoundCount(record: SelectionRecord): number {
  if (record.strategy === 'random') {
    return 0
  }
  const longest = record.probes.reduce(
    (max, probe) => Math.max(max, probe.latenciesMs?.length ?? 0),
    0,
  )
  return Math.max(record.rounds, longest, 1)
}

type SortDirection = 'ascending' | 'descending'

export interface SortState {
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
function compareProbes(
  first: SelectionProbe,
  second: SelectionProbe,
  sort: SortState,
  random: boolean,
): number {
  const direction = sort.direction === 'ascending' ? 1 : -1

  if (sort.key === 'outcome') {
    const firstRank = OUTCOME_RANK[getProbeOutcome(first, random)] ?? 5
    const secondRank = OUTCOME_RANK[getProbeOutcome(second, random)] ?? 5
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

export function defaultProbeSort(random: boolean): SortState | null {
  return random ? null : { key: 'median', direction: 'ascending' }
}

/** 节点与展开的账户使用相同排序，任何排序方向都保留末尾的排除分组。 */
export function sortProbeGroups(groups: ProbeGroup[], sort: SortState | null, random: boolean): ProbeGroup[] {
  const order = sort ?? defaultProbeSort(random)
  const compare = (a: SelectionProbe, b: SelectionProbe) => {
    const excluded = Number(Boolean(a.excluded)) - Number(Boolean(b.excluded))
    if (excluded || !order) return excluded
    return compareProbes(a, b, order, random)
  }
  return groups
    .map((group) => group.accounts.length > 1
      ? { ...group, accounts: [...group.accounts].sort(compare) }
      : group)
    .sort((a, b) => compare(a.summary, b.summary))
}
