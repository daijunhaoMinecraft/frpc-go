import type { RuleNode, RuleSpeedProbe, RuleStrategy } from '../../api/types'

export function groupRuleNodes(nodes: RuleNode[]) {
  const groups = new Map<string, RuleNode[]>()
  for (const node of nodes) {
    const key = JSON.stringify([node.providerKind || node.providerId, node.nodeId])
    const group = groups.get(key)
    if (group) group.push(node)
    else groups.set(key, [node])
  }
  return [...groups.values()]
}

interface RuleStrategyOption {
  value: RuleStrategy
  label: string
  description: string
}

export const RULE_STRATEGY_OPTIONS: RuleStrategyOption[] = [
  {
    value: 'random',
    label: '随机选择',
    description: '不执行延迟探测，随机打乱候选节点顺序',
  },
  {
    value: 'speed',
    label: '连接速度',
    description: '按探测延迟中位数优先选择较快的节点',
  },
]

interface RuleSpeedProbeOption {
  value: RuleSpeedProbe
  label: string
  description: string
}

export const RULE_SPEED_PROBE_OPTIONS: RuleSpeedProbeOption[] = [
  {
    value: 'tcping',
    label: 'TCPing',
    description: '连接节点公开端口，兼容禁 Ping 节点',
  },
  {
    value: 'ping',
    label: 'Ping',
    description: '使用 ICMP Ping 测量耗时',
  },
]

export function getRuleStrategyLabel(strategy: RuleStrategy): string {
  return (
    RULE_STRATEGY_OPTIONS.find((option) => option.value === strategy)?.label ??
    strategy
  )
}

export function getSpeedProbeLabel(probe: RuleSpeedProbe | undefined): string {
  return RULE_SPEED_PROBE_OPTIONS.find((option) => option.value === probe)?.label ?? 'TCPing'
}

export const DEFAULT_RULE_PING_COUNT = 3
export const MIN_RULE_PING_COUNT = 1
export const MAX_RULE_PING_COUNT = 10

export function validateRulePingCount(value: string): string | undefined {
  if (!/^\d+$/.test(value.trim())) {
    return `请输入 ${MIN_RULE_PING_COUNT}-${MAX_RULE_PING_COUNT} 之间的整数`
  }
  const count = Number(value)
  if (count < MIN_RULE_PING_COUNT || count > MAX_RULE_PING_COUNT) {
    return `探测次数必须在 ${MIN_RULE_PING_COUNT}-${MAX_RULE_PING_COUNT} 之间`
  }
  return undefined
}

