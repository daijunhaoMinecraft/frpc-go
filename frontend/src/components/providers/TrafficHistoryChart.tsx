import { useMemo, useState } from 'react'
import type { MouseEvent as ReactMouseEvent } from 'react'

import { Text, makeStyles, tokens } from '@fluentui/react-components'
import { DeclarativeChart } from '@fluentui/react-charts'

import type { ProviderTrafficPoint } from '../../api/types'
import { formatBytes } from '../../utils/format'
import { shortTrafficDate, trafficAxisTicks } from './trafficChart'
import '../../styles/charts.css'

const useStyles = makeStyles({
  root: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
    minWidth: 0,
  },
  chart: {
    position: 'relative',
    height: '168px',
    minWidth: 0,
  },
  tooltip: {
    position: 'absolute',
    zIndex: 1,
    display: 'flex',
    alignItems: 'baseline',
    gap: '6px',
    padding: '2px 8px',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground1,
    boxShadow: tokens.shadow8,
    color: tokens.colorNeutralForeground1,
    fontSize: tokens.fontSizeBase200,
    lineHeight: tokens.lineHeightBase200,
    whiteSpace: 'nowrap',
    pointerEvents: 'none',
    transform: 'translate(-50%, calc(-100% - 6px))',
  },
  tooltipDate: {
    color: tokens.colorNeutralForeground3,
  },
  tooltipValue: {
    fontWeight: tokens.fontWeightSemibold,
  },
  summary: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    gap: '2px 12px',
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
  },
  empty: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
    padding: `${tokens.spacingVerticalL} 0`,
  },
})

interface HoverState {
  point: ProviderTrafficPoint
  left: number
  top: number
}

interface TrafficHistoryChartProps {
  points: ProviderTrafficPoint[]
}

/**
 * 每日流量消耗柱状图。使用 Fluent UI 的 DeclarativeChart（Plotly schema），
 * 鼠标悬浮时用自绘的小提示显示当天日期和精确流量。
 */
export function TrafficHistoryChart({ points }: TrafficHistoryChartProps) {
  const classes = useStyles()
  const [hover, setHover] = useState<HoverState | null>(null)

  const chartSchema = useMemo(() => {
    const ticks = trafficAxisTicks(points)
    return {
      plotlySchema: {
        data: [
          {
            type: 'bar',
            name: '已用流量',
            x: points.map((point) => point.date),
            y: points.map((point) => point.usedBytes),
          },
        ],
        layout: {
          height: 168,
          margin: { l: 8, r: 8, t: 8, b: 8 },
          showlegend: false,
          bargap: 0.3,
          xaxis: {
            type: 'category',
            tickvals: ticks.values,
            ticktext: ticks.labels,
          },
          // y 轴是字节数，用缩写显示刻度；悬浮提示使用精确的可读单位。
          yaxis: {
            tickformat: '.3~s',
            rangemode: 'tozero',
          },
        },
      },
    }
  }, [points])

  const total = points.reduce((current, point) => current + point.usedBytes, 0)

  if (points.length === 0 || total === 0) {
    return <Text className={classes.empty}>最近 {points.length} 天没有流量记录。</Text>
  }

  const visiblePoints = points.filter((point) => point.usedBytes > 0)
  const peak = points.reduce(
    (current, point) => (point.usedBytes > current.usedBytes ? point : current),
    points[0],
  )

  function findPoint(bar: Element, index: number): ProviderTrafficPoint | undefined {
    const byIndex = visiblePoints[index]
    if (byIndex) {
      return byIndex
    }
    const label = bar.getAttribute('aria-label') ?? ''
    return points.find((point) => label.includes(shortTrafficDate(point.date)))
  }

  const handleMouseOver = (event: ReactMouseEvent<HTMLDivElement>) => {
    const bar = (event.target as Element).closest('rect[role="option"]')
    if (!bar) {
      return
    }
    const container = event.currentTarget
    const bars = Array.from(container.querySelectorAll('rect[role="option"]'))
    const point = findPoint(bar, bars.indexOf(bar))
    if (!point) {
      return
    }
    const containerRect = container.getBoundingClientRect()
    const barRect = bar.getBoundingClientRect()
    const left = Math.min(
      Math.max(barRect.left + barRect.width / 2 - containerRect.left, 64),
      containerRect.width - 64,
    )
    setHover({ point, left, top: barRect.top - containerRect.top })
  }

  const handleMouseOut = (event: ReactMouseEvent<HTMLDivElement>) => {
    const next = event.relatedTarget as Node | null
    if (!next || !event.currentTarget.contains(next)) {
      setHover(null)
    }
  }

  return (
    <div className={classes.root}>
      <div
        className={`${classes.chart} traffic-history-chart`}
        onMouseOver={handleMouseOver}
        onMouseOut={handleMouseOut}
      >
        <DeclarativeChart chartSchema={chartSchema} />
        {hover ? (
          <div className={classes.tooltip} style={{ left: hover.left, top: hover.top }} role="status">
            <span className={classes.tooltipDate}>{hover.point.date}</span>
            <span className={classes.tooltipValue}>{formatBytes(hover.point.usedBytes)}</span>
          </div>
        ) : null}
      </div>
      <div className={classes.summary}>
        <span>合计 {formatBytes(total)}</span>
        <span>
          峰值 {shortTrafficDate(peak.date)} · {formatBytes(peak.usedBytes)}
        </span>
        <span>{points.length} 天</span>
      </div>
    </div>
  )
}
