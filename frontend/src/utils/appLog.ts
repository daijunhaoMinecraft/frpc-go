import { useSyncExternalStore } from 'react'

export type AppLogLevel = 'info' | 'warn' | 'error'

export interface AppLogEntry {
  id: number
  time: string
  level: AppLogLevel
  source: string
  text: string
}

const MAX_ENTRIES = 1000
let entries: AppLogEntry[] = []
let nextId = 1
const listeners = new Set<() => void>()

function emit() {
  for (const listener of listeners) listener()
}

/** 记录一条前端日志（请求、操作结果、运行时错误）。只保存在内存中。 */
export function appLog(level: AppLogLevel, source: string, text: string) {
  const entry: AppLogEntry = { id: nextId++, time: new Date().toISOString(), level, source, text }
  entries = [...entries, entry].slice(-MAX_ENTRIES)
  emit()
}

export function clearAppLogs() {
  entries = []
  emit()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useAppLogs(): AppLogEntry[] {
  return useSyncExternalStore(subscribe, () => entries)
}

if (typeof window !== 'undefined') {
  window.addEventListener('error', (event) => {
    appLog('error', 'runtime', event.message || String(event.error))
  })
  window.addEventListener('unhandledrejection', (event) => {
    const reason = event.reason instanceof Error ? event.reason.message : String(event.reason)
    appLog('error', 'promise', `未处理的 Promise 拒绝：${reason}`)
  })
  appLog('info', 'app', '前端已加载')
}
