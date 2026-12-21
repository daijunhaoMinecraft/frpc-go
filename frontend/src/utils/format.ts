const mibFormatter = new Intl.NumberFormat('zh-CN')

/** 把服务商返回的 MiB 流量格式化为便于阅读的 MiB 或 GB（1 GB = 1024 MiB）。 */
export function formatTrafficMiB(value: number): string {
  if (!Number.isFinite(value) || value < 0) {
    return '—'
  }
  if (value < 1024) {
    return `${mibFormatter.format(value)} MiB`
  }
  const gib = value / 1024
  const digits = gib >= 100 ? 0 : gib >= 10 ? 1 : 2
  return `${gib.toFixed(digits)} GB`
}

const byteUnits = ['B', 'KiB', 'MiB', 'GiB', 'TiB']

/** 把字节数格式化为 B/KiB/MiB/GiB，用于流量历史等精确数据。 */
export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value < 0) {
    return '—'
  }
  let scaled = value
  let unit = 0
  while (scaled >= 1024 && unit < byteUnits.length - 1) {
    scaled /= 1024
    unit += 1
  }
  const digits = scaled >= 100 ? 0 : scaled >= 10 ? 1 : unit === 0 ? 0 : 2
  return `${scaled.toFixed(digits)} ${byteUnits[unit]}`
}

/** 把字节/秒格式化为实时速率，例如 1.25 MiB/s。 */
export function formatRate(bytesPerSecond: number): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond < 0) {
    return '—'
  }
  return `${formatBytes(bytesPerSecond)}/s`
}
