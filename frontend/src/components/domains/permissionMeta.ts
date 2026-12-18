import type {
  DomainPermissionReport,
  DomainPermissionStatus,
} from '../../api/types'

/** 权限检查单项状态对应的展示文案。 */
export const PERMISSION_STATUS_TEXT: Record<DomainPermissionStatus, string> = {
  ok: '通过',
  failed: '需处理',
  skipped: '已跳过',
  unknown: '未确认',
}

export interface PermissionSummary {
  label: string
  color: 'success' | 'danger' | 'warning' | 'subtle'
}

/** 根据检查结果生成卡片上的权限摘要。 */
export function summarizePermission(
  report?: DomainPermissionReport | null,
): PermissionSummary {
  if (!report) {
    return { label: '未检查', color: 'subtle' }
  }
  if (report.checks.some((check) => check.status === 'failed')) {
    return { label: '检查失败', color: 'danger' }
  }
  if (report.checks.some((check) => check.id === 'dns-read' && check.status === 'ok') &&
    report.checks.some((check) => check.id === 'dns-write' && check.status === 'unknown')) {
    return { label: '读取正常，写入待确认', color: 'warning' }
  }
  if (report.checks.some((check) => check.status === 'unknown')) {
    return { label: '部分未确认', color: 'warning' }
  }
  return { label: '权限正常', color: 'success' }
}
