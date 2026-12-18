import type { ProviderTrafficPoint } from '../../api/types'

/**
 * 账户趋势线的颜色。使用 Fluent 主题的调色板变量，
 * 明暗主题下都能保持可读性；同一账户按索引固定取色，切换显示时不会变色。
 */
const TRAFFIC_SERIES_COLORS = [
  'var(--colorBrandForeground1)',
  'var(--colorPaletteDarkOrangeForeground2)',
  'var(--colorPaletteGreenForeground2)',
  'var(--colorPalettePurpleForeground2)',
  'var(--colorPaletteTealForeground2)',
  'var(--colorPaletteMarigoldForeground2)',
  'var(--colorPaletteCranberryForeground2)',
  'var(--colorPaletteSteelForeground2)',
]

export function trafficSeriesColor(index: number): string {
  return TRAFFIC_SERIES_COLORS[index % TRAFFIC_SERIES_COLORS.length]
}

/** 图表横轴使用 MM-DD，完整日期保留后 5 位。 */
export function shortTrafficDate(date: string): string {
  return date.length >= 10 ? date.slice(5) : date
}

/** 生成稀疏的横轴刻度，避免日期标签挤在一起。 */
export function trafficAxisTicks(
  points: ProviderTrafficPoint[],
  maxTicks = 6,
): { values: string[]; labels: string[] } {
  if (points.length === 0) {
    return { values: [], labels: [] }
  }
  const step = Math.max(1, Math.ceil(points.length / maxTicks))
  const values: string[] = []
  const labels: string[] = []
  for (let index = 0; index < points.length; index += step) {
    values.push(points[index].date)
    labels.push(shortTrafficDate(points[index].date))
  }
  const last = points[points.length - 1]
  if (values[values.length - 1] !== last.date) {
    values.push(last.date)
    labels.push(shortTrafficDate(last.date))
  }
  return { values, labels }
}
