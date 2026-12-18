import type {
  RuleStrategy,
  SelectionExcludeReason,
  SelectionProbe,
  SelectionRecord,
} from '../../api/types'

const STRATEGY_LABELS: Record<RuleStrategy, string> = {
  availability: '节点可用性',
  speed: '连接速度',
}

export function getSelectionStrategyLabel(strategy: RuleStrategy): string {
  return STRATEGY_LABELS[strategy] ?? strategy
}

const EXCLUDE_LABELS: Record<SelectionExcludeReason, string> = {
  protocol: '协议不支持',
  port_range: '端口不在范围',
  port_busy: '端口已被占用',
  offline: '离线或满载',
  dns_target: '无 DNS 目标',
  unreachable: '探测全部失败',
  create_failed: '创建失败',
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

/** 成功完成的测试延迟（毫秒）；-1 等非正数表示该轮失败。 */
export function getSuccessfulLatencies(probe: SelectionProbe): number[] {
  return (probe.latenciesMs ?? []).filter((value) => value > 0)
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

export type ProbeOutcome = 'chosen' | 'excluded' | 'available' | 'timeout' | 'untested'

export function getProbeOutcome(probe: SelectionProbe): ProbeOutcome {
  if (probe.chosen) {
    return 'chosen'
  }
  if (probe.excluded) {
    return 'excluded'
  }
  const latencies = probe.latenciesMs ?? []
  if (latencies.length === 0) {
    return 'untested'
  }
  return getSuccessfulLatencies(probe).length > 0 ? 'available' : 'timeout'
}

/** 轮次列数：正常情况下等于 record.rounds，数据异常时按最长延迟数组兜底。 */
export function getRoundCount(record: SelectionRecord): number {
  const longest = record.probes.reduce(
    (max, probe) => Math.max(max, probe.latenciesMs?.length ?? 0),
    0,
  )
  return Math.max(record.rounds, longest, 1)
}
