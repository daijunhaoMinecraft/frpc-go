import { ProgressBar, Text, makeStyles, tokens } from '@fluentui/react-components'

import { formatTrafficMiB } from '../../utils/format'

const useStyles = makeStyles({
  root: {
    display: 'flex',
    flexDirection: 'column',
    gap: '4px',
    minWidth: 0,
    width: '100%',
    maxWidth: '420px',
  },
  caption: {
    color: tokens.colorNeutralForeground2,
    overflowWrap: 'anywhere',
  },
})

function formatPercent(percent: number): string {
  const digits = percent >= 10 ? 0 : percent >= 1 ? 1 : 2
  return `${percent.toFixed(digits)}%`
}

interface TrafficMeterProps {
  leftMiB: number
  limitMiB: number
  compact?: boolean
}

/** 账户流量进度：进度条和文案都按剩余流量占上限的比例展示，与服务商面板一致。 */
export function TrafficMeter({
  leftMiB,
  limitMiB,
  compact = false,
}: TrafficMeterProps) {
  const classes = useStyles()
  const left = Math.max(0, leftMiB)
  const limit = Math.max(0, limitMiB)
  const percent = limit > 0 ? Math.min(100, (left / limit) * 100) : 0
  const color = percent <= 10 ? 'error' : percent <= 30 ? 'warning' : 'brand'

  return (
    <div className={classes.root}>
      <ProgressBar
        value={Math.min(left, limit)}
        max={limit}
        color={color}
        thickness="medium"
        aria-label={`流量剩余 ${formatPercent(percent)}`}
      />
      <Text size={compact ? 100 : 200} className={classes.caption}>
        剩余 {formatTrafficMiB(left)} / {formatTrafficMiB(limit)}（{formatPercent(percent)}）
      </Text>
    </div>
  )
}
