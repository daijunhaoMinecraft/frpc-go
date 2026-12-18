import type { RuleStrategy } from '../../api/types'

interface RuleStrategyOption {
  value: RuleStrategy
  label: string
  description: string
}

export const RULE_STRATEGY_OPTIONS: RuleStrategyOption[] = [
  {
    value: 'availability',
    label: '节点可用性',
    description: '当前节点不可用时再切换',
  },
  {
    value: 'speed',
    label: '连接速度',
    description: '优先选择连接延迟低的节点',
  },
]

export function getRuleStrategyLabel(strategy: RuleStrategy): string {
  return (
    RULE_STRATEGY_OPTIONS.find((option) => option.value === strategy)?.label ??
    strategy
  )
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
    return `Ping 次数必须在 ${MIN_RULE_PING_COUNT}-${MAX_RULE_PING_COUNT} 之间`
  }
  return undefined
}

