import { useEffect } from 'react'

import { api } from '../../api/client'
import type { ProcessRun, RemoteTunnel, Tunnel } from '../../api/types'
import { subscribeProcessStatus } from '../../utils/processStatusEvents'
import { useAppNotify } from './appNotification'

const pollInterval = 1200
const remoteCacheTTL = 30000

function runKey(providerID: string, tunnelID: string): string {
  return `${providerID}\u0000${tunnelID}`
}

function splitRunKey(key: string): [string, string] {
  const separator = key.indexOf('\u0000')
  if (separator < 0) {
    return [key, '']
  }
  return [key.slice(0, separator), key.slice(separator + 1)]
}

/**
 * 全局监听受管隧道与原有隧道的进程状态。
 * 只在首次快照之后报告状态变化，避免刷新页面时把已经在线的隧道重复提示一遍。
 */
export function TunnelStatusNotifier() {
  const notify = useAppNotify()

  useEffect(() => {
    let cancelled = false
    let timer: number | undefined
    let initialized = false

    const managedStatuses = new Map<string, string>()
    const managedErrors = new Map<string, string>()
    const runStates = new Map<string, string>()
    let managedProcessKeys = new Set<string>()
    const remoteCache = new Map<string, Map<string, RemoteTunnel>>()
    const remoteLoadedAt = new Map<string, number>()
    const remoteLoads = new Map<string, Promise<Map<string, RemoteTunnel>>>()

    function applyRunSnapshot(
      runs: ProcessRun[],
      managedProcessKeys: Set<string>,
      lastError: string,
      reportChanges: boolean,
    ) {
      const nextRunStates = new Map<string, string>()
      observeRuns(runs, nextRunStates, managedProcessKeys, (providerID, tunnelID) => {
        if (reportChanges) {
          void notifyExistingReady(providerID, tunnelID)
        }
      })
      if (reportChanges && lastError.trim()) {
        for (const [key, state] of runStates) {
          if (nextRunStates.has(key) || managedProcessKeys.has(key) || state !== 'starting') {
            continue
          }
          const [providerID, tunnelID] = splitRunKey(key)
          if (providerID && tunnelID) {
            void notifyExistingFailure(providerID, tunnelID, lastError)
          }
        }
      }
      runStates.clear()
      for (const [key, state] of nextRunStates) {
        runStates.set(key, state)
      }
    }

    async function loadRemoteTunnels(providerID: string, force = false): Promise<Map<string, RemoteTunnel>> {
      const cached = remoteCache.get(providerID)
      const loadedAt = remoteLoadedAt.get(providerID) ?? 0
      if (!force && cached && Date.now() - loadedAt < remoteCacheTTL) {
        return cached
      }
      const pending = remoteLoads.get(providerID)
      if (pending) {
        return pending
      }
      const loading = api.providers.tunnels(providerID).then((list) => {
        const mapped = new Map(list.map((tunnel) => [tunnel.id, tunnel]))
        remoteCache.set(providerID, mapped)
        remoteLoadedAt.set(providerID, Date.now())
        return mapped
      }).finally(() => {
        remoteLoads.delete(providerID)
      })
      remoteLoads.set(providerID, loading)
      return loading
    }

    async function remoteTunnelInfo(providerID: string, tunnelID: string): Promise<RemoteTunnel | undefined> {
      try {
        const tunnels = await loadRemoteTunnels(providerID)
        const cached = tunnels.get(tunnelID)
        if (cached) {
          return cached
        }
        const refreshed = await loadRemoteTunnels(providerID, true)
        return refreshed.get(tunnelID)
      } catch {
        return undefined
      }
    }

    function notifyManagedReady(tunnel: Tunnel) {
      const address = tunnel.remoteAddress || tunnel.hostname || undefined
      notify({
        intent: 'success',
        title: `受管隧道「${tunnel.name}」启动成功`,
        message: address ? '隧道已连接，可以通过以下公网地址访问。' : '隧道进程已进入运行状态。',
        address,
        dedupeKey: `managed-ready:${tunnel.id}:${address ?? ''}`,
      })
    }

    function notifyManagedFailure(tunnel: Tunnel, message: string, wasRunning = false) {
      notify({
        intent: 'error',
        title: wasRunning ? `受管隧道「${tunnel.name}」已断开` : `受管隧道「${tunnel.name}」启动失败`,
        message,
        dedupeKey: wasRunning ? `managed-stopped:${tunnel.id}:${message}` : `managed-failed:${tunnel.id}:${message}`,
        timeout: 12000,
      })
    }

    async function notifyExistingReady(providerID: string, tunnelID: string) {
      const tunnel = await remoteTunnelInfo(providerID, tunnelID)
      if (cancelled) {
        return
      }
      const name = tunnel?.displayName?.trim() || tunnel?.name || tunnelID
      const address = tunnel?.remoteAddress || undefined
      notify({
        intent: 'success',
        title: `原有隧道「${name}」启动成功`,
        message: address ? '隧道已连接，可以通过以下公网地址访问。' : '隧道进程已进入运行状态。',
        address,
        dedupeKey: `existing-ready:${providerID}:${tunnelID}:${address ?? ''}`,
      })
    }

    async function notifyExistingFailure(providerID: string, tunnelID: string, detail: string) {
      const tunnel = await remoteTunnelInfo(providerID, tunnelID)
      if (cancelled) {
        return
      }
      const name = tunnel?.displayName?.trim() || tunnel?.name || tunnelID
      const message = detail.trim() || 'frpc 进程在启动确认前退出，请查看隧道日志。'
      notify({
        intent: 'error',
        title: `原有隧道「${name}」启动失败`,
        message,
        dedupeKey: `existing-failed:${providerID}:${tunnelID}:${message}`,
        timeout: 12000,
      })
    }

    async function poll() {
      try {
        const [tunnels, process] = await Promise.all([
          api.tunnels.list(),
          api.process.get(),
        ])
        if (cancelled) {
          return
        }

        const nextManagedProcessKeys = new Set<string>()
        for (const tunnel of tunnels) {
          if (tunnel.providerId && tunnel.remoteId) {
            nextManagedProcessKeys.add(runKey(tunnel.providerId, tunnel.remoteId))
          }
        }
        managedProcessKeys = nextManagedProcessKeys

        if (!initialized) {
          for (const tunnel of tunnels) {
            managedStatuses.set(tunnel.id, tunnel.status)
            managedErrors.set(tunnel.id, tunnel.lastError?.trim() ?? '')
          }
          applyRunSnapshot(process.runs ?? [], managedProcessKeys, '', false)
          initialized = true
          return
        }

        const currentManagedIDs = new Set<string>()
        for (const tunnel of tunnels) {
          currentManagedIDs.add(tunnel.id)
          const previousStatus = managedStatuses.get(tunnel.id)
          const previousError = managedErrors.get(tunnel.id) ?? ''
          const currentError = tunnel.lastError?.trim() ?? ''
          if (previousStatus !== 'running' && tunnel.status === 'running') {
            notifyManagedReady(tunnel)
          }
          if (
            currentError &&
            currentError !== previousError &&
            tunnel.status !== 'running' &&
            tunnel.status !== 'starting'
          ) {
            notifyManagedFailure(tunnel, currentError, previousStatus === 'running')
          }
          managedStatuses.set(tunnel.id, tunnel.status)
          managedErrors.set(tunnel.id, currentError)
        }
        for (const id of managedStatuses.keys()) {
          if (!currentManagedIDs.has(id)) {
            managedStatuses.delete(id)
            managedErrors.delete(id)
          }
        }

        applyRunSnapshot(process.runs ?? [], managedProcessKeys, process.lastError ?? '', true)
      } catch {
        // 网络短暂波动时不发出误报，下一轮继续轮询。
      } finally {
        if (!cancelled) {
          timer = window.setTimeout(() => void poll(), pollInterval)
        }
      }
    }

    const unsubscribe = subscribeProcessStatus((status) => {
      if (cancelled || !initialized || status.runs === undefined) {
        return
      }
      applyRunSnapshot(status.runs, managedProcessKeys, status.lastError ?? '', true)
    })

    void poll()
    return () => {
      cancelled = true
      window.clearTimeout(timer)
      unsubscribe()
    }
  }, [notify])

  return null
}

function observeRuns(
  runs: ProcessRun[],
  states: Map<string, string>,
  managedProcessKeys: Set<string>,
  onReady: (providerID: string, tunnelID: string) => void,
) {
  for (const run of runs) {
    for (const tunnelID of run.tunnelIds) {
      const key = runKey(run.providerId, tunnelID)
      const previousState = states.get(key)
      states.set(key, run.state)
      if (
        !managedProcessKeys.has(key) &&
        previousState !== 'running' &&
        run.state === 'running'
      ) {
        onReady(run.providerId, tunnelID)
      }
    }
  }
}
