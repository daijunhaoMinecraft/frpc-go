export const intervalUnits = { s: '秒', m: '分钟', h: '小时' }
export const weekdayNames = ['周一', '周二', '周三', '周四', '周五', '周六', '周日']
export const DEFAULT_RULE_CRON = '0 0 5 * * *'
export const DEFAULT_LIVENESS_CRON = '@every 1m'

export interface LivenessInterval {
  amount: string
  unit: keyof typeof intervalUnits
}

export interface RuleSchedule {
  mode: 'interval' | 'daily' | 'weekly' | 'monthly' | 'custom'
  amount: string
  unit: keyof typeof intervalUnits
  time: string
  weekdays: number[]
  monthDay: number
  custom: string
  original?: { cron: string; preset: string }
}

const descriptors = new Map([
  ['@hourly', '0 0 * * * *'],
  ['@daily', '0 0 0 * * *'],
  ['@weekly', '0 0 0 * * 0'],
  ['@monthly', '0 0 0 1 * *'],
])

function presetCron(schedule: RuleSchedule): string {
  if (schedule.mode === 'custom') return schedule.custom.trim()
  if (schedule.mode === 'interval') return `@every ${schedule.amount}${schedule.unit}`

  const [hour, minute] = schedule.time.split(':').map(Number)
  const day = schedule.mode === 'monthly' ? schedule.monthDay : '*'
  const week = schedule.mode === 'weekly' ? schedule.weekdays.join(',') : '*'
  return `0 ${minute} ${hour} ${day} * ${week}`
}

export function scheduleCron(schedule: RuleSchedule): string {
  const cron = presetCron(schedule)
  if (schedule.mode === 'custom') return cron
  // 整点触发的旧规则与滚动间隔的起点不同。仅改名称、节点等字段时保留原式。
  return schedule.original?.preset === cron ? schedule.original.cron : cron
}

function readPreset(cron: string): Partial<RuleSchedule> {
  const interval = /^@every\s+(\d+)([smh])$/.exec(cron)
  if (interval) return { mode: 'interval', amount: interval[1], unit: interval[2] as RuleSchedule['unit'] }

  const expression = descriptors.get(cron) ?? cron.replace(/\s+/g, ' ')
  const hourly = /^0 0 \*(?:\/(\d+))? \* \* \*$/.exec(expression)
  if (hourly && 24 % Number(hourly[1] ?? 1) === 0) {
    return { mode: 'interval', amount: hourly[1] ?? '1', unit: 'h' }
  }

  const calendar = /^0 ([0-5]?\d) ([01]?\d|2[0-3]) (\*|\d{1,2}) \* (\*|[0-7](?:,[0-7])*)$/
    .exec(expression)
  if (calendar) {
    const [, minute, hour, day, week] = calendar
    const time = `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`
    if (day === '*' && week === '*') return { mode: 'daily', time }
    if (day === '*') {
      const days = week.split(',').map((day) => Number(day) || 7)
      return { mode: 'weekly', time, weekdays: [...new Set(days)].sort() }
    }
    if (week === '*' && Number(day) >= 1 && Number(day) <= 31) {
      return { mode: 'monthly', time, monthDay: Number(day) }
    }
  }
  return { mode: 'custom', custom: cron }
}

export function parseSchedule(cron = DEFAULT_RULE_CRON): RuleSchedule {
  const normalized = cron.trim() || DEFAULT_RULE_CRON
  const value: RuleSchedule = {
    mode: 'daily',
    amount: '6',
    unit: 'h',
    time: '05:00',
    weekdays: [1],
    monthDay: 1,
    custom: '',
    ...readPreset(normalized),
  }
  const preset = presetCron(value)
  if (preset !== normalized) value.original = { cron: normalized, preset }
  return value
}

export function scheduleError(value: RuleSchedule): string | undefined {
  if (value.mode === 'interval') {
    const amount = Number(value.amount)
    if (!/^\d+$/.test(value.amount) || !Number.isSafeInteger(amount) || amount < 1) {
      return '请输入正整数间隔'
    }
    if (value.unit === 's' && amount < 30) return '间隔至少为 30 秒'
    return
  }
  if (value.mode === 'custom') {
    const cron = value.custom.trim()
    if (!cron) return '请输入计划'
    if (!cron.startsWith('@') && cron.split(/\s+/).length !== 6) {
      return 'Cron 需要六段，依次为秒、分、时、日、月、周'
    }
    return
  }
  if (!value.time) return '请选择执行时间'
  if (value.mode === 'weekly' && value.weekdays.length === 0) return '请至少选择一周中的一天'
}

export function formatSchedule(cron: string): string {
  const value = parseSchedule(cron)
  switch (value.mode) {
    case 'interval':
      return `每 ${value.amount} ${intervalUnits[value.unit]}`
    case 'daily':
      return `每天 ${value.time}`
    case 'weekly':
      return `每${value.weekdays.map((day) => weekdayNames[day - 1]).join('、')} ${value.time}`
    case 'monthly':
      return `每月 ${value.monthDay} 日 ${value.time}`
    case 'custom':
      return value.custom
  }
}

export function parseLivenessInterval(cron = DEFAULT_LIVENESS_CRON): LivenessInterval {
  const match = /^@every\s+(\d+)([smh])$/.exec(cron.trim())
  if (match) {
    return { amount: match[1], unit: match[2] as LivenessInterval['unit'] }
  }
  return { amount: '1', unit: 'm' }
}

export function livenessIntervalCron(value: LivenessInterval): string {
  return `@every ${value.amount}${value.unit}`
}

export function livenessIntervalError(value: LivenessInterval): string | undefined {
  const amount = Number(value.amount)
  if (!/^\d+$/.test(value.amount) || !Number.isSafeInteger(amount) || amount < 1) {
    return '请输入正整数检测间隔'
  }
  if (value.unit === 's' && amount < 30) return '存活检测间隔至少为 30 秒'
}
