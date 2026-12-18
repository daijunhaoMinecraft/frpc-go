import { Input, Select, Text, ToggleButton, makeStyles, tokens } from '@fluentui/react-components'

import { intervalUnits, scheduleCron, scheduleError, weekdayNames } from './ruleSchedule'
import type { RuleSchedule } from './ruleSchedule'

const useStyles = makeStyles({
  field: {
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 1fr)',
    gap: tokens.spacingVerticalS,
  },
  row: {
    display: 'flex',
    flexWrap: 'wrap',
    gap: tokens.spacingHorizontalS,
    '& .fui-Input, & select': { height: '36px', borderRadius: '8px' },
  },
  mode: { flex: '1 1 128px', minWidth: 0 },
  options: {
    flex: '2 1 214px',
    display: 'flex',
    minWidth: 0,
    gap: tokens.spacingHorizontalS,
  },
  input: { flex: '1 1 0', minWidth: 0 },
  suffix: { flex: '0 0 90px' },
  weekdays: {
    display: 'grid',
    gridTemplateColumns: 'repeat(7, minmax(0, 1fr))',
    gap: tokens.spacingHorizontalXS,
  },
  weekday: {
    minWidth: 0,
    height: '36px',
    padding: 0,
    borderRadius: '8px',
    whiteSpace: 'nowrap',
    '&[aria-pressed="true"]': {
      color: tokens.colorNeutralForegroundOnBrand,
      backgroundColor: tokens.colorBrandBackground,
      border: `1px solid ${tokens.colorBrandBackground}`,
    },
  },
  hint: { color: tokens.colorNeutralForeground3 },
  error: { color: tokens.colorPaletteRedForeground1 },
})

interface RuleScheduleFieldProps {
  value: RuleSchedule
  onChange: (value: RuleSchedule) => void
  disabled: boolean
  error?: string
}

function scheduleHint(value: RuleSchedule) {
  if (value.mode === 'custom') return '秒 分 时 日 月 周，按服务器本地时间执行，最短间隔 30 秒。'
  if (value.mode === 'interval') {
    if (value.unit === 's') return '最短间隔 30 秒。'
    if (!scheduleCron(value).startsWith('@every')) return '从服务器本地时间零点起，按整点执行。'
    return
  }
  if (value.mode === 'monthly' && value.monthDay > 28) {
    return '按服务器本地时间执行，跳过没有该日期的月份。'
  }
  return '按服务器本地时间执行。'
}

export function RuleScheduleField({ value, onChange, disabled, error }: RuleScheduleFieldProps) {
  const classes = useStyles()
  const hint = scheduleHint(value)
  const update = (changes: Partial<RuleSchedule>) => onChange({ ...value, ...changes })

  function changeMode(mode: RuleSchedule['mode']) {
    if (mode === 'custom' && !value.custom && !scheduleError(value)) {
      update({ mode, custom: scheduleCron(value) })
    } else {
      update({ mode })
    }
  }

  function changeUnit(unit: RuleSchedule['unit']) {
    const amount = unit === 's' && Number(value.amount) < 30 ? '30' : value.amount
    update({ unit, amount })
  }

  return (
    <div className={classes.field}>
      <div className={classes.row}>
        <Select
          aria-label="计划类型"
          className={classes.mode}
          disabled={disabled}
          value={value.mode}
          onChange={(_, data) => changeMode(data.value as RuleSchedule['mode'])}
        >
          <option value="interval">固定间隔</option>
          <option value="daily">每天</option>
          <option value="weekly">每周</option>
          <option value="monthly">每月</option>
          <option value="custom">自定义 Cron</option>
        </Select>
        <div className={classes.options}>
          {value.mode === 'interval' && (
            <>
              <Input
                aria-label="检测间隔"
                aria-invalid={Boolean(error)}
                type="number"
                min={value.unit === 's' ? 30 : 1}
                contentBefore="每"
                className={classes.input}
                value={value.amount}
                disabled={disabled}
                onChange={(_, data) => update({ amount: data.value })}
              />
              <Select
                aria-label="间隔单位"
                className={classes.suffix}
                value={value.unit}
                disabled={disabled}
                onChange={(_, data) => changeUnit(data.value as RuleSchedule['unit'])}
              >
                {Object.entries(intervalUnits).map(([unit, label]) => (
                  <option key={unit} value={unit}>{label}</option>
                ))}
              </Select>
            </>
          )}
          {value.mode === 'custom' && (
            <Input
              aria-label="Cron 表达式"
              aria-invalid={Boolean(error)}
              className={classes.input}
              placeholder="0 30 8 * * 1-5"
              value={value.custom}
              disabled={disabled}
              spellCheck={false}
              onChange={(_, data) => update({ custom: data.value })}
            />
          )}
          {value.mode === 'monthly' && (
            <Select
              aria-label="每月日期"
              className={classes.suffix}
              value={value.monthDay}
              disabled={disabled}
              onChange={(_, data) => update({ monthDay: Number(data.value) })}
            >
              {Array.from({ length: 31 }, (_, index) => (
                <option key={index} value={index + 1}>{index + 1} 日</option>
              ))}
            </Select>
          )}
          {value.mode !== 'interval' && value.mode !== 'custom' && (
            <Input
              aria-label="执行时间"
              aria-invalid={Boolean(error && !value.time)}
              type="time"
              className={classes.input}
              value={value.time}
              disabled={disabled}
              onChange={(_, data) => update({ time: data.value })}
            />
          )}
        </div>
      </div>
      {value.mode === 'weekly' && (
        <div className={classes.weekdays} role="group" aria-label="执行日，可多选">
          {weekdayNames.map((label, index) => {
            const day = index + 1
            const checked = value.weekdays.includes(day)
            return (
              <ToggleButton
                key={day}
                type="button"
                className={classes.weekday}
                checked={checked}
                disabled={disabled}
                onClick={() => update({
                  weekdays: checked
                    ? value.weekdays.filter((item) => item !== day)
                    : [...value.weekdays, day].sort(),
                })}
              >
                {label}
              </ToggleButton>
            )
          })}
        </div>
      )}
      {error ? (
        <Text role="alert" className={classes.error} size={200}>{error}</Text>
      ) : hint && (
        <Text className={classes.hint} size={200}>{hint}</Text>
      )}
    </div>
  )
}
