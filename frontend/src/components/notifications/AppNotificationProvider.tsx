import { useCallback, useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Button, Text } from '@fluentui/react-components'
import {
  CheckmarkCircleRegular,
  CheckmarkRegular,
  CopyRegular,
  DismissRegular,
  ErrorCircleRegular,
  InfoRegular,
  WarningRegular,
} from '@fluentui/react-icons'

import '../../styles/notifications.css'
import { NotificationContext } from './appNotification'
import type { AppNotificationInput, AppNotificationIntent, Notify } from './appNotification'

interface DisplayedNotification extends AppNotificationInput {
  id: number
  timeout: number
}

function defaultTimeout(intent: AppNotificationIntent): number {
  switch (intent) {
    case 'error':
    case 'warning':
      return 10000
    case 'success':
      return 9000
    default:
      return 6000
  }
}

export function AppNotificationProvider({ children }: { children: ReactNode }) {
  const [notifications, setNotifications] = useState<DisplayedNotification[]>([])
  const nextID = useRef(1)
  const timers = useRef(new Map<number, number>())
  const recent = useRef(new Map<string, number>())

  const dismiss = useCallback((id: number) => {
    const timer = timers.current.get(id)
    if (timer !== undefined) {
      window.clearTimeout(timer)
      timers.current.delete(id)
    }
    setNotifications((current) => current.filter((item) => item.id !== id))
  }, [])

  const notify = useCallback<Notify>((input) => {
    const now = Date.now()
    const dedupeKey = input.dedupeKey ?? [input.intent, input.title, input.message ?? '', input.address ?? ''].join('|')
    const previous = recent.current.get(dedupeKey)
    if (previous !== undefined && now - previous < 6000) {
      return
    }
    recent.current.set(dedupeKey, now)
    for (const [key, timestamp] of recent.current) {
      if (now - timestamp > 60000) {
        recent.current.delete(key)
      }
    }

    const id = nextID.current++
    const timeout = input.timeout ?? defaultTimeout(input.intent)
    setNotifications((current) => [
      ...current.slice(-3),
      {
        ...input,
        id,
        timeout,
      },
    ])
    const timer = window.setTimeout(() => dismiss(id), timeout)
    timers.current.set(id, timer)
  }, [dismiss])

  useEffect(() => () => {
    for (const timer of timers.current.values()) {
      window.clearTimeout(timer)
    }
    timers.current.clear()
  }, [])

  return (
    <NotificationContext.Provider value={notify}>
      {children}
      <div className="app-notification-viewport" role="region" aria-label="系统通知">
        {notifications.map((item) => (
          <NotificationToast key={item.id} item={item} onDismiss={() => dismiss(item.id)} />
        ))}
      </div>
    </NotificationContext.Provider>
  )
}

function NotificationIcon({ intent }: { intent: AppNotificationIntent }) {
  switch (intent) {
    case 'success':
      return <CheckmarkCircleRegular aria-hidden="true" />
    case 'error':
      return <ErrorCircleRegular aria-hidden="true" />
    case 'warning':
      return <WarningRegular aria-hidden="true" />
    default:
      return <InfoRegular aria-hidden="true" />
  }
}

function NotificationToast({ item, onDismiss }: {
  item: DisplayedNotification
  onDismiss: () => void
}) {
  const [copied, setCopied] = useState(false)
  const copyTimer = useRef<number | undefined>(undefined)

  useEffect(() => () => window.clearTimeout(copyTimer.current), [])

  async function copyAddress() {
    if (!item.address) {
      return
    }
    try {
      await navigator.clipboard.writeText(item.address)
      setCopied(true)
      window.clearTimeout(copyTimer.current)
      copyTimer.current = window.setTimeout(() => setCopied(false), 1800)
    } catch {
      setCopied(false)
    }
  }

  return (
    <div
      className={`app-notification app-notification-${item.intent}`}
      role={item.intent === 'error' ? 'alert' : 'status'}
    >
      <span className="app-notification-icon">
        <NotificationIcon intent={item.intent} />
      </span>
      <div className="app-notification-content">
        <Text as="span" weight="semibold" className="app-notification-title">
          {item.title}
        </Text>
        {item.message && (
          <Text as="span" size={200} className="app-notification-message">
            {item.message}
          </Text>
        )}
        {item.address && (
          <div className="app-notification-address">
            <span className="app-notification-address-label">公网地址</span>
            <code>{item.address}</code>
            <Button
              appearance="subtle"
              size="small"
              className="app-notification-copy"
              icon={copied ? <CheckmarkRegular aria-hidden="true" /> : <CopyRegular aria-hidden="true" />}
              aria-label={copied ? '已复制公网地址' : '复制公网地址'}
              title={copied ? '已复制' : '复制公网地址'}
              onClick={() => void copyAddress()}
            />
          </div>
        )}
      </div>
      <Button
        appearance="subtle"
        size="small"
        className="app-notification-dismiss"
        icon={<DismissRegular aria-hidden="true" />}
        aria-label="关闭通知"
        title="关闭"
        onClick={onDismiss}
      />
    </div>
  )
}
