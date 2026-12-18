import { makeStyles, tokens } from '@fluentui/react-components'

import type { ProviderTrafficPoint } from '../../api/types'

const useStyles = makeStyles({
  sparkline: {
    display: 'block',
    width: '100%',
    height: '38px',
    overflow: 'visible',
  },
  area: {
    fill: tokens.colorBrandBackground2,
    stroke: 'none',
  },
  line: {
    fill: 'none',
    stroke: tokens.colorBrandForeground1,
    strokeWidth: '1.6px',
    strokeLinecap: 'round',
    strokeLinejoin: 'round',
  },
})

const WIDTH = 100
const HEIGHT = 32
const PAD = 2

interface TrafficSparklineProps {
  points: ProviderTrafficPoint[]
  /** 无障碍名称，例如「daijunhao 近 7 天每日流量」。 */
  label: string
}

/** 卡片内的迷你流量趋势图：只保留折线与填充，不画坐标轴。 */
export function TrafficSparkline({ points, label }: TrafficSparklineProps) {
  const classes = useStyles()
  if (points.length === 0) {
    return null
  }

  const values = points.map((point) => Math.max(0, point.usedBytes))
  const max = Math.max(...values, 1)
  const step = values.length > 1 ? (WIDTH - PAD * 2) / (values.length - 1) : 0
  const coordinates = values.map((value, index) => {
    const x = PAD + index * step
    const y = HEIGHT - PAD - (value / max) * (HEIGHT - PAD * 2)
    return { x, y }
  })
  // 只有一天数据时补一个横向端点，避免折线退化成看不见的竖线。
  if (coordinates.length === 1) {
    coordinates.push({ x: WIDTH - PAD, y: coordinates[0].y })
  }
  const line = coordinates
    .map((point, index) => `${index === 0 ? 'M' : 'L'} ${point.x.toFixed(2)} ${point.y.toFixed(2)}`)
    .join(' ')
  const first = coordinates[0]
  const last = coordinates[coordinates.length - 1]
  const area = `${line} L ${last.x.toFixed(2)} ${HEIGHT} L ${first.x.toFixed(2)} ${HEIGHT} Z`

  return (
    <svg
      className={classes.sparkline}
      viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
      preserveAspectRatio="none"
      role="img"
      aria-label={label}
    >
      <path className={classes.area} d={area} />
      <path className={classes.line} d={line} vectorEffect="non-scaling-stroke" />
    </svg>
  )
}
