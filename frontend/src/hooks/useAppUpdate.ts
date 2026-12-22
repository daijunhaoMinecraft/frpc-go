import { useEffect, useRef, useState } from 'react'

import { api, getErrorMessage } from '../api/client'
import type { AppUpdateStatus } from '../api/types'
import { shouldPrompt } from './updatePrompt'

export type AppUpdate = ReturnType<typeof useAppUpdate>

export function useAppUpdate(enabled: boolean) {
  const [status, setStatus] = useState<AppUpdateStatus>()
  const [dismissed, setDismissed] = useState('')
  const [manual, setManual] = useState(false)
  const [checking, setChecking] = useState(false)
  const [pending, setPending] = useState(false)
  const [failure, setFailure] = useState('')
  const [offline, setOffline] = useState('')
  const firstVersion = useRef('')
  const installing = status?.phase === 'installing' || status?.phase === 'restarting'
  const busy = pending || installing || status?.phase === 'checking'
  const delay = offline ? 5000 : !status?.checkedAt || busy ? 1500 : 30000

  useEffect(() => {
    if (!enabled || pending) return
    let active = true
    let timer: number
    async function poll() {
      try {
        const next = await api.update.status()
        if (!active) return
        firstVersion.current ||= next.current
        if (firstVersion.current !== next.current) {
          window.location.reload()
          return
        }
        if (next.phase === 'idle' && !next.available) setManual(false)
        setStatus(next)
        setOffline('')
      } catch (err) {
        if (active) setOffline(getErrorMessage(err))
      }
      if (active) timer = window.setTimeout(poll, delay)
    }
    void poll()
    return () => { active = false; window.clearTimeout(timer) }
  }, [delay, pending, enabled])

  async function run(action: () => Promise<AppUpdateStatus>) {
    if (busy) return
    setPending(true)
    setFailure('')
    try {
      setStatus(await action())
    } catch (err) {
      setFailure(getErrorMessage(err))
    } finally {
      setPending(false)
    }
  }

  async function check() {
    setChecking(true)
    await run(async () => {
      const next = await api.update.check()
      setManual(true)
      setDismissed('')
      return next
    })
    setChecking(false)
  }

  function toggle(enabled: boolean) {
    if (!status) return
    void run(async () => {
      const saved = await api.settings.setAutoUpdate(enabled)
      return { ...status, autoUpdate: saved.autoUpdate }
    })
  }

  function close() {
    setDismissed(status?.latest ?? '')
    setManual(false)
    setFailure('')
  }

  return {
    status, busy, installing, check, toggle, close,
    error: failure || (installing && offline ? '正在等待控制台重新连接。若长时间未恢复，请检查服务日志。' : offline) || status?.error,
    open: !checking && shouldPrompt(status, dismissed, manual),
    show: () => { setDismissed(''); setManual(true) },
    install: () => {
      const version = status?.latest
      if (version) void run(() => api.update.install(version))
    },
  }
}
