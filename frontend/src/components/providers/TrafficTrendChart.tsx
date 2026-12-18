import { useCallback, useMemo, useRef, useState } from 'react'
import type { MouseEvent as ReactMouseEvent } from 'react'

import { Text, makeStyles, tokens } from '@fluentui/react-components'

import type { ProviderTrafficPoint } from '../../api/types'
import { formatBytes } from '../../utils/format'
import { shortTrafficDate } from './trafficChart'

const HEIGHT = 240
const MARGIN = { top: 16, right: 16, bottom: 30, left: 64 }

const useStyles = makeStyles({
  root: {
    position: 'relative',
    width: '100%',
    minWidth: 0,
    minHeight: `${HEIGHT}px`,
  },
  svg: {
    display: 'block',
    width: '100%',
  },
  grid: {
    stroke: tokens.colorNeutralStroke3,
    strokeWidth: '1px',
  },
  axisLabel: {
    fill: tokens.colorNeutralForeground3,
    fontSize: '11px',
  },
  line: {
    fill: 'none',
    strokeWidth: '2px',
    strokeLinecap: 'round',
    strokeLinejoin: 'round',
  },
  guide: {
    stroke: tokens.colorNeutralStroke1,
    strokeWidth: '1px',
    strokeDasharray: '4 4',
  },
  point: {
    stroke: tokens.colorNeutralBackground1,
    strokeWidth: '2px',
  },
  tooltip: {
    position: 'absolute',
    zIndex: 1,
    display: 'flex',
    flexDirection: 'column',
    gap: '2px',
    minWidth: '200px',
    maxWidth: 'min(300px, calc(100% - 8px))',
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground1,
    boxShadow: tokens.shadow8,
    color: tokens.colorNeutralForeground1,
    fontSize: tokens.fontSizeBase200,
    lineHeight: tokens.lineHeightBase200,
    pointerEvents: 'none',
  },
  tooltipDate: {
    color: tokens.colorNeutralForeground3,
  },
  tooltipRow: {
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalM,
  },
  tooltipLabel: {
    display: 'flex',
    alignItems: 'center',
    gap: '6px',
    minWidth: 0,
    overflow: 'hidden',
  },
  tooltipLabelText: {
    minWidth: 0,
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
  },
  tooltipValue: {
    whiteSpace: 'nowrap',
    fontWeight: tokens.fontWeightSemibold,
  },
  tooltipTotal: {
    display: 'flex',
    alignItems: 'baseline',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalM,
    marginTop: '2px',
    paddingTop: '4px',
    borderTop: `1px solid ${tokens.colorNeutralStroke3}`,
    color: tokens.colorNeutralForeground2,
  },
  swatch: {
    flex: '0 0 auto',
    width: '8px',
    height: '8px',
    borderRadius: '50%',
  },
  empty: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
    padding: `${tokens.spacingVerticalXL} 0`,
  },
  summary: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    gap: '2px 12px',
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
  },
})

/** 把 YYYY-MM-DD 转成本地零点的时间戳，避免按 UTC 解析导致跨时区偏一天。 */
function localDateTimestamp(date: string): number {
  const [year, month, day] = date.split('-').map(Number)
  if (!year || !month || !day) {
    return Number.NaN
  }
  return new Date(year, month - 1, day).getTime()
}

/** 把最大值向上取整到 1/2/5 × 10^n，让 Y 轴刻度更整齐。 */
function niceMax(value: number): number {
  if (!Number.isFinite(value) || value <= 0) {
    return 1
  }
  const exponent = Math.floor(Math.log10(value))
  const magnitude = 10 ** exponent
  const normalized = value / magnitude
  const step = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10
  return step * magnitude
}

interface ChartPoint {
  date: string
  value: number
  t: number
}

export interface TrafficTrendSeries {
  id: string
  /** 服务商 + 账户名，例如「OpenFrp · daijunhao」。 */
  label: string
  /** 折线颜色，与账户筛选按钮上的色点一致。 */
  color: string
  points: ProviderTrafficPoint[]
}

interface TrafficTrendChartProps {
  /** 当前显示的所有账户序列，每个账户一条折线。 */
  series: TrafficTrendSeries[]
}

/**
 * 多账户每日流量折线图。每个账户一条折线，悬浮时显示竖向标记线，
 * 提示框按账户列出当天流量（带服务商名称），并给出当前显示账户的合计。
 */
export function TrafficTrendChart({ series }: TrafficTrendChartProps) {
  const classes = useStyles()
  const [width, setWidth] = useState(0)
  const observerRef = useRef<ResizeObserver | null>(null)
  const [hoverIndex, setHoverIndex] = useState<number | null>(null)

  const measureRef = useCallback((element: HTMLDivElement | null) => {
    observerRef.current?.disconnect()
    observerRef.current = null
    if (!element) {
      return
    }
    setWidth(element.getBoundingClientRect().width)
    const observer = new ResizeObserver((entries) => {
      setWidth(entries[0]?.contentRect.width ?? 0)
    })
    observer.observe(element)
    observerRef.current = observer
  }, [])

  const layout = useMemo(() => {
    if (width <= 0) {
      return null
    }
    const prepared = series
      .map((item) => {
        const points = item.points
          .map((point) => ({
            date: point.date,
            value: Math.max(0, point.usedBytes),
            t: localDateTimestamp(point.date),
          }))
          .filter((point): point is ChartPoint => Number.isFinite(point.t))
          .sort((left, right) => left.t - right.t)
        return { ...item, points }
      })
      .filter((item) => item.points.length > 0)
    if (prepared.length === 0) {
      return null
    }

    const dateTimes = new Map<string, number>()
    for (const item of prepared) {
      for (const point of item.points) {
        dateTimes.set(point.date, point.t)
      }
    }
    const dates = Array.from(dateTimes, ([date, t]) => ({ date, t })).sort(
      (left, right) => left.t - right.t,
    )

    const plotLeft = MARGIN.left
    const plotRight = Math.max(plotLeft + 10, width - MARGIN.right)
    const plotTop = MARGIN.top
    const plotBottom = HEIGHT - MARGIN.bottom
    const plotWidth = plotRight - plotLeft
    const plotHeight = plotBottom - plotTop
    const start = dates[0].t
    const span = Math.max(dates[dates.length - 1].t - start, 1)
    const maxValue = Math.max(
      ...prepared.flatMap((item) => item.points.map((point) => point.value)),
      1,
    )
    const yMax = niceMax(maxValue)
    const xFor = (t: number) =>
      dates.length === 1
        ? plotLeft + plotWidth / 2
        : plotLeft + ((t - start) / span) * plotWidth
    const yFor = (value: number) =>
      plotBottom - (Math.min(value, yMax) / yMax) * plotHeight

    const lines = prepared.map((item) => ({
      id: item.id,
      color: item.color,
      path: item.points
        .map(
          (point, index) =>
            `${index === 0 ? 'M' : 'L'} ${xFor(point.t).toFixed(1)} ${yFor(point.value).toFixed(1)}`,
        )
        .join(' '),
      single: item.points[0],
    }))

    const combined = dates.map((entry) => {
      const value = prepared.reduce((current, item) => {
        const point = item.points.find((candidate) => candidate.date === entry.date)
        return current + (point?.value ?? 0)
      }, 0)
      return { date: entry.date, value, t: entry.t }
    })

    const yTicks = [0, 0.25, 0.5, 0.75, 1].map((ratio) => ({
      value: yMax * ratio,
      y: yFor(yMax * ratio),
    }))
    const maxTicks = width > 640 ? 6 : width > 420 ? 5 : 4
    const step = Math.max(1, Math.ceil(dates.length / maxTicks))
    const xTicks = dates.filter(
      (_, index) => index % step === 0 || index === dates.length - 1,
    )

    return {
      dates,
      combined,
      lines,
      plotLeft,
      plotRight,
      plotTop,
      plotBottom,
      plotWidth,
      start,
      span,
      xFor,
      yFor,
      yTicks,
      xTicks,
    }
  }, [series, width])

  const hovered =
    layout && hoverIndex !== null && hoverIndex < layout.dates.length
      ? layout.dates[hoverIndex]
      : null

  const tooltipRows = useMemo(() => {
    if (!hovered) {
      return []
    }
    return series
      .map((item) => {
        const point = item.points.find((candidate) => candidate.date === hovered.date)
        return point
          ? { id: item.id, label: item.label, color: item.color, value: point.usedBytes }
          : null
      })
      .filter(
        (row): row is { id: string; label: string; color: string; value: number } =>
          row !== null,
      )
      .sort((left, right) => right.value - left.value)
  }, [hovered, series])

  const total = series.reduce(
    (current, item) =>
      current + item.points.reduce((sum, point) => sum + point.usedBytes, 0),
    0,
  )

  if (width === 0) {
    return <div className={classes.root} ref={measureRef} />
  }
  if (series.length === 0) {
    return (
      <Text className={classes.empty}>
        已隐藏全部账户，点击上方账户即可重新显示趋势。
      </Text>
    )
  }
  if (!layout) {
    return <Text className={classes.empty}>没有流量记录。</Text>
  }
  if (layout.combined.every((entry) => entry.value === 0)) {
    return (
      <Text className={classes.empty}>
        最近 {layout.dates.length} 天没有流量记录。
      </Text>
    )
  }

  const peak = layout.combined.reduce(
    (current, entry) => (entry.value > current.value ? entry : current),
    layout.combined[0],
  )
  const hoveredTotal = tooltipRows.reduce((current, row) => current + row.value, 0)
  const hoverX = hovered ? layout.xFor(hovered.t) : 0
  const hoveredValues = hovered
    ? series
        .map((item) => {
          const point = item.points.find((candidate) => candidate.date === hovered.date)
          return point
            ? { id: item.id, color: item.color, y: layout.yFor(point.usedBytes) }
            : null
        })
        .filter((entry): entry is { id: string; color: string; y: number } => entry !== null)
    : []
  const hoverY = hoveredValues.length > 0 ? hoveredValues[0].y : layout.plotTop
  const placeAbove = hoverY > 130
  const tooltipStyle = {
    left: Math.max(4, Math.min(hoverX - 130, width - 300)),
    top: placeAbove ? hoverY - 12 : hoverY + 16,
    transform: placeAbove ? 'translateY(-100%)' : undefined,
  }

  const handleMouseMove = (event: ReactMouseEvent<SVGSVGElement>) => {
    if (!layout) {
      return
    }
    const rect = event.currentTarget.getBoundingClientRect()
    const position = event.clientX - rect.left
    if (position < layout.plotLeft || position > layout.plotRight) {
      setHoverIndex(null)
      return
    }
    const ratio = (position - layout.plotLeft) / layout.plotWidth
    const target =
      layout.dates.length === 1 ? layout.dates[0].t : layout.start + ratio * layout.span
    let nearest = 0
    for (let index = 1; index < layout.dates.length; index += 1) {
      if (
        Math.abs(layout.dates[index].t - target) <
        Math.abs(layout.dates[nearest].t - target)
      ) {
        nearest = index
      }
    }
    setHoverIndex(nearest)
  }

  return (
    <div className={classes.root} ref={measureRef}>
      <svg
        className={classes.svg}
        width={width}
        height={HEIGHT}
        role="img"
        aria-label={`最近 ${layout.dates.length} 天每日流量趋势，共 ${series.length} 个账户`}
        onMouseMove={handleMouseMove}
        onMouseLeave={() => setHoverIndex(null)}
      >
        {layout.yTicks.map((tick) => (
          <g key={tick.value}>
            <line
              className={classes.grid}
              x1={layout.plotLeft}
              x2={layout.plotRight}
              y1={tick.y}
              y2={tick.y}
            />
            <text
              className={classes.axisLabel}
              x={layout.plotLeft - 8}
              y={tick.y + 4}
              textAnchor="end"
            >
              {formatBytes(tick.value)}
            </text>
          </g>
        ))}
        {layout.xTicks.map((tick) => (
          <text
            key={tick.date}
            className={classes.axisLabel}
            x={layout.xFor(tick.t)}
            y={HEIGHT - 8}
            textAnchor="middle"
          >
            {shortTrafficDate(tick.date)}
          </text>
        ))}
        {layout.lines.map((line) => (
          <path
            key={line.id}
            className={classes.line}
            d={line.path}
            style={{ stroke: line.color }}
          />
        ))}
        {layout.dates.length === 1
          ? layout.lines.map((line) =>
              line.single ? (
                <circle
                  key={line.id}
                  className={classes.point}
                  cx={layout.xFor(line.single.t)}
                  cy={layout.yFor(line.single.value)}
                  r={4}
                  style={{ fill: line.color }}
                />
              ) : null,
            )
          : null}
        {hovered ? (
          <g>
            <line
              className={classes.guide}
              x1={hoverX}
              x2={hoverX}
              y1={layout.plotTop}
              y2={layout.plotBottom}
            />
            {hoveredValues.map((entry) => (
              <circle
                key={entry.id}
                className={classes.point}
                cx={hoverX}
                cy={entry.y}
                r={4}
                style={{ fill: entry.color }}
              />
            ))}
          </g>
        ) : null}
      </svg>

      {hovered ? (
        <div className={classes.tooltip} style={tooltipStyle} role="status">
          <span className={classes.tooltipDate}>{hovered.date}</span>
          {tooltipRows.map((row) => (
            <div className={classes.tooltipRow} key={row.id}>
              <span className={classes.tooltipLabel} title={row.label}>
                <span className={classes.swatch} style={{ backgroundColor: row.color }} />
                <span className={classes.tooltipLabelText}>{row.label}</span>
              </span>
              <span className={classes.tooltipValue}>{formatBytes(row.value)}</span>
            </div>
          ))}
          {tooltipRows.length > 1 ? (
            <div className={classes.tooltipTotal}>
              <span>合计</span>
              <span>{formatBytes(hoveredTotal)}</span>
            </div>
          ) : null}
        </div>
      ) : null}

      <div className={classes.summary}>
        <span>{series.length} 个账户</span>
        <span>合计 {formatBytes(total)}</span>
        <span>
          峰值 {shortTrafficDate(peak.date)} · {formatBytes(peak.value)}
        </span>
        <span>{layout.dates.length} 天</span>
      </div>
    </div>
  )
}
