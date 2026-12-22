import type { AppUpdateStatus } from '../api/types'

export function shouldPrompt(status: AppUpdateStatus | undefined, dismissed: string, manual: boolean) {
  if (!status?.available || !status.latest || status.phase === 'checking') return false
  return manual || (!status.autoUpdate && dismissed !== status.latest)
}
