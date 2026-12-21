import { useCallback, useEffect, useRef, useState } from 'react'
import { Button, MessageBar, MessageBarBody, Spinner, makeStyles, tokens } from '@fluentui/react-components'
import { ArrowSyncRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { ClientRuntime } from '../api/types'
import { ClientCard, type ClientAction, type ReleaseState } from '../components/clients/ClientCard'
import { PageHeader } from '../components/PageHeader'
import { useRemoteData } from '../hooks/useRemoteData'

/** 自动检查更新的间隔：页面停留期间每 30 分钟重新检查一次。 */
const AUTO_CHECK_INTERVAL = 30 * 60 * 1000
/** 下载进行中时加快状态轮询，让进度条平滑更新。 */
const FAST_POLL = 500
const IDLE_POLL = 3000

const useStyles = makeStyles({
  page: { display: 'grid', gap: tokens.spacingVerticalL },
  cards: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(min(100%, 340px), 1fr))',
    gap: tokens.spacingHorizontalL,
    margin: 0,
    padding: 0,
    listStyle: 'none',
  },
})

export function FrpManagementPage({ active }: { active: boolean }) {
  const classes = useStyles()
  const { data: system } = useRemoteData(api.system.get)
  const [clients, setClients] = useState<ClientRuntime[] | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [pending, setPending] = useState<{ kind: string; action: ClientAction } | null>(null)
  const [actionErrors, setActionErrors] = useState<Record<string, string>>({})
  const [releases, setReleases] = useState<Record<string, ReleaseState>>({})
  const releaseRequests = useRef(new Map<string, number>())
  const pendingRef = useRef(pending)
  pendingRef.current = pending

  const loadClients = useCallback(async () => {
    try {
      const next = await api.clients.list()
      setClients(next)
      setLoadError(null)
      return next
    } catch (error) {
      setLoadError(getErrorMessage(error))
      return null
    }
  }, [])

  // 状态轮询：有下载进行中时 500ms，否则 3s。
  useEffect(() => {
    let active = true
    let timer: number | undefined
    async function tick() {
      const next = await loadClients()
      if (!active) return
      const busy = pendingRef.current !== null || Boolean(next?.some((item) => item.progress))
      timer = window.setTimeout(tick, busy ? FAST_POLL : IDLE_POLL)
    }
    void tick()
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [loadClients])

  const checkRelease = useCallback(async (kind: string) => {
    const request = (releaseRequests.current.get(kind) ?? 0) + 1
    releaseRequests.current.set(kind, request)
    setReleases((current) => ({ ...current, [kind]: { ...current[kind], checking: true, error: undefined } }))
    try {
      const data = await api.clients.release(kind)
      if (releaseRequests.current.get(kind) !== request) return
      setReleases((current) => ({ ...current, [kind]: { data, checking: false } }))
    } catch (error) {
      if (releaseRequests.current.get(kind) !== request) return
      setReleases((current) => ({
        ...current,
        [kind]: { checking: false, error: getErrorMessage(error) },
      }))
    }
  }, [])

  const supportedKinds = (clients ?? []).filter((item) => item.supported).map((item) => item.kind).join(',')
  const checkAll = useCallback(() => {
    for (const kind of supportedKinds.split(',').filter(Boolean)) void checkRelease(kind)
  }, [checkRelease, supportedKinds])

  // 缓存页面重新激活时也重新获取发布包地址，使设置中变更的下载源立即反映到复制链接。
  useEffect(() => {
    if (!active || !supportedKinds) return
    checkAll()
    const timer = window.setInterval(checkAll, AUTO_CHECK_INTERVAL)
    return () => window.clearInterval(timer)
  }, [active, checkAll, supportedKinds])

  async function run(client: ClientRuntime, action: ClientAction) {
    setPending({ kind: client.kind, action })
    setActionErrors((current) => {
      const next = { ...current }
      delete next[client.kind]
      return next
    })
    // 下载请求是阻塞的，先触发一次轮询让进度条尽快出现。
    window.setTimeout(() => void loadClients(), 200)
    try {
      if (action === 'install') await api.clients.install(client.kind)
      else if (action === 'update') await api.clients.update(client.kind)
      else await api.clients.remove(client.kind)
    } catch (error) {
      setActionErrors((current) => ({ ...current, [client.kind]: getErrorMessage(error) }))
    } finally {
      setPending(null)
      await loadClients()
      void checkRelease(client.kind)
    }
  }

  const anyChecking = Object.values(releases).some((item) => item.checking)
  return (
    <section className={classes.page}>
      <PageHeader
        title="frpc 依赖下载"
        description={system ? `当前平台 ${system.osName} · ${system.arch}，每 30 分钟自动检查更新` : undefined}
        actions={
          <Button icon={<ArrowSyncRegular />} disabled={!supportedKinds || anyChecking} onClick={checkAll}>
            {anyChecking ? '检查中…' : '全部检查更新'}
          </Button>
        }
      />
      {loadError && <MessageBar intent="error"><MessageBarBody>{loadError}</MessageBarBody></MessageBar>}
      {!clients && !loadError && <Spinner label="正在读取 frpc 依赖" />}
      {clients && (
        <ul className={classes.cards}>
          {clients.map((client) => (
            <ClientCard
              key={client.kind}
              client={client}
              release={releases[client.kind] ?? { checking: false }}
              pending={pending?.kind === client.kind ? pending.action : null}
              locked={pending !== null && pending.kind !== client.kind}
              error={actionErrors[client.kind]}
              onAction={(action) => void run(client, action)}
              onCheck={() => void checkRelease(client.kind)}
            />
          ))}
        </ul>
      )}
    </section>
  )
}
