import { createContext, useContext } from 'react'

export type AppNotificationIntent = 'success' | 'error' | 'warning' | 'info'

export interface AppNotificationInput {
  intent: AppNotificationIntent
  title: string
  message?: string
  /** 可选的公网连接地址，成功通知会显示并支持一键复制。 */
  address?: string
  timeout?: number
  /** 相同业务事件在短时间内只提示一次。 */
  dedupeKey?: string
}

export type Notify = (input: AppNotificationInput) => void

export const NotificationContext = createContext<Notify | null>(null)

export function useAppNotify(): Notify {
  const notify = useContext(NotificationContext)
  if (!notify) {
    throw new Error('useAppNotify 必须在 AppNotificationProvider 内使用')
  }
  return notify
}
