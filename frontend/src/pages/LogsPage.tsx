import { useDeferredValue, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import {
  Badge,
  Button,
  Checkbox,
  CounterBadge,
  Input,
  MessageBar,
  MessageBarBody,
  Spinner,
  Text,
} from '@fluentui/react-components'
import { DeleteRegular, SearchRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { ProcessLogEntry, RemoteOption, TunnelOption } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { useRemoteData } from '../hooks/useRemoteData'
import { clearAppLogs, useAppLogs } from '../utils/appLog'
import './logs.css'

const GENERAL_KEY = '__general__'
const APP_KEY = '__app__'

function formatTime(value: string) {
  return new Date(value).toLocaleTimeString('zh-CN', { hour12: false })
}

/** 高亮搜索关键字（不区分大小写）。 */
function highlight(text: string, query: string): ReactNode {
  if (!query) return text
  const lower = text.toLowerCase()
  const parts: ReactNode[] = []
  let index = 0
  let found = lower.indexOf(query, index)
  while (found !== -1) {
    if (found > index) parts.push(text.slice(index, found))
    parts.push(<mark key={found}>{text.slice(found, found + query.length)}</mark>)
    index = found + query.length
    found = lower.indexOf(query, index)
  }
  parts.push(text.slice(index))
  return parts
}

interface TunnelGroup {
  key: string
  kind: 'general' | 'managed' | 'existing'
  title: string
  subtitle?: string
  /** 服务商上的远端隧道名，用于向后端读取该隧道所对应 frpc 进程的完整输出。 */
  tunnelName?: string
}

interface ExistingTunnelMeta {
  providerId: string
  providerName: string
  tunnel: RemoteOption
}

interface LogStream {
  cursor: number
  source?: string
  entries: ProcessLogEntry[]
  loaded: boolean
  error: string | null
}

const EMPTY_STREAM: LogStream = { cursor: 0, entries: [], loaded: false, error: null }

function sameCounts(first: Record<string, number>, second: Record<string, number>) {
  const firstKeys = Object.keys(first)
  if (firstKeys.length !== Object.keys(second).length) return false
  return firstKeys.every((key) => first[key] === second[key])
}

function streamKeyFor(group: TunnelGroup) {
  return group.kind === 'general' ? 'general' : `tunnel:${group.tunnelName ?? ''}`
}

function buildGroups(tunnels: TunnelOption[], existingTunnels: ExistingTunnelMeta[]): TunnelGroup[] {
  const groups: TunnelGroup[] = [{
    key: GENERAL_KEY,
    kind: 'general',
    title: '系统 / 通用',
    subtitle: '进程启停、登录等',
  }]
  for (const tunnel of tunnels) {
    if (!tunnel.remoteName) continue
    groups.push({
      key: tunnel.id,
      kind: 'managed',
      title: tunnel.name,
      subtitle: [tunnel.providerName, tunnel.nodeName].filter(Boolean).join(' · ') || tunnel.remoteName,
      tunnelName: tunnel.remoteName,
    })
  }
  for (const meta of existingTunnels) {
    if (!meta.tunnel.name) continue
    const key = `existing:${meta.providerId}:${meta.tunnel.id}`
    if (groups.some((group) => group.key === key)) continue
    groups.push({
      key,
      kind: 'existing',
      title: meta.tunnel.displayName?.trim() || meta.tunnel.name,
      subtitle: [meta.providerName, meta.tunnel.node].filter(Boolean).join(' · ') || '服务商原有隧道',
      tunnelName: meta.tunnel.name,
    })
  }
  return groups
}

/**
 * 按分类分别读取日志：每个隧道携带隧道名与 after 游标，系统分类只读进程生命周期日志。
 * 各分类保留独立的游标与缓存，切换分类时继续增量读取。
 */
function useProcessLogs(paused: boolean, streamKey: string, tunnelName: string | undefined, general: boolean) {
  const [streams, setStreams] = useState<Record<string, LogStream>>({})
  const [counts, setCounts] = useState<Record<string, number>>({})
  const streamsRef = useRef<Record<string, LogStream>>({})

  useEffect(() => {
    if (paused || !streamKey) return
    let active = true
    let timer: number | undefined
    const options = tunnelName ? { tunnel: tunnelName } : general ? { general: true } : {}
    async function load() {
      const previous = streamsRef.current[streamKey] ?? EMPTY_STREAM
      try {
        let page = await api.process.logs(previous.cursor, options)
        if (!active) return
        const changed = page.source !== previous.source
        if (changed && previous.cursor !== 0) {
          page = await api.process.logs(0, options)
          if (!active) return
        }
        const reset = changed || page.nextCursor < previous.cursor ||
          (page.entries.length > 0 && page.entries[0].seq <= previous.cursor)
        const changedStream = reset || page.entries.length > 0 || !previous.loaded ||
          previous.error !== null || page.nextCursor !== previous.cursor || page.source !== previous.source
        if (changedStream) {
          const next: LogStream = {
            cursor: page.nextCursor,
            source: page.source,
            entries: [...(reset ? [] : previous.entries), ...page.entries].slice(-1000),
            loaded: true,
            error: null,
          }
          streamsRef.current = { ...streamsRef.current, [streamKey]: next }
          setStreams(streamsRef.current)
        }
        if (page.counts) {
          const nextCounts = page.counts
          setCounts((current) => (sameCounts(current, nextCounts) ? current : nextCounts))
        }
      } catch (failure) {
        if (!active) return
        const latest = streamsRef.current[streamKey] ?? previous
        const next: LogStream = { ...latest, loaded: true, error: getErrorMessage(failure) }
        streamsRef.current = { ...streamsRef.current, [streamKey]: next }
        setStreams(streamsRef.current)
      } finally {
        if (active) timer = window.setTimeout(load, 1500)
      }
    }
    void load()
    return () => { active = false; window.clearTimeout(timer) }
  }, [paused, streamKey, tunnelName, general])

  const reset = () => {
    streamsRef.current = {}
    setStreams({})
    setCounts({})
  }
  return { streams, counts, reset }
}

interface NavEntry {
  key: string
  title: string
  subtitle?: string
  count: number
  badge?: string
}

function NavButton({ item, selected, onSelect }: { item: NavEntry; selected: boolean; onSelect: () => void }) {
  return (
    <li>
      <button
        type="button"
        className={selected ? 'logs-nav-item is-active' : 'logs-nav-item'}
        aria-current={selected ? 'true' : undefined}
        onClick={onSelect}
      >
        <span className="logs-nav-text">
          <span className="logs-nav-title-row">
            <span className="logs-nav-title">{item.title}</span>
            {item.badge && (
              <Badge appearance="outline" color="informative" size="small">{item.badge}</Badge>
            )}
          </span>
          {item.subtitle && <span className="logs-nav-sub">{item.subtitle}</span>}
        </span>
        <CounterBadge size="small" appearance={selected ? 'filled' : 'ghost'} count={item.count} showZero overflowCount={999} />
      </button>
    </li>
  )
}

export function LogsPage() {
  const { data: process } = useRemoteData(api.process.get, 2000)
  const { data: tunnels } = useRemoteData(api.options.tunnels, 5000)
  const [existingTunnels, setExistingTunnels] = useState<ExistingTunnelMeta[]>([])
  const [clearing, setClearing] = useState(false)
  const [clearError, setClearError] = useState<string | null>(null)
  const appEntries = useAppLogs()
  const [selected, setSelected] = useState<string>(GENERAL_KEY)
  const [follow, setFollow] = useState(true)
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim().toLowerCase())
  const consoleRef = useRef<HTMLDivElement>(null)

  const providerId = process?.providerId
  const processProviderName = process?.providerName ?? ''
  const processState = process?.state
  const tunnelIdsKey = (process?.tunnelIds ?? []).join(',')
  const attemptedExisting = useRef(new Set<string>())

  // 原有隧道不在本地隧道表中，按当前或最近一次 frpc 使用的隧道 ID 读取服务商信息。
  // 已解析过的元数据会保留，便于停止隧道后继续查看历史输出。
  useEffect(() => {
    if (!providerId || !tunnelIdsKey) return
    const tunnelIds = tunnelIdsKey.split(',').filter(Boolean)
    const managedIds = new Set(
      (tunnels ?? []).map((tunnel) => tunnel.remoteId).filter((id): id is string => Boolean(id)),
    )
    const knownIds = new Set(
      existingTunnels.filter((meta) => meta.providerId === providerId).map((meta) => meta.tunnel.id),
    )
    const attempted = attemptedExisting.current
    const missing = tunnelIds.filter((id) => {
      const marker = `${providerId}|${id}`
      return !managedIds.has(id) && !knownIds.has(id) && !attempted.has(marker)
    })
    if (missing.length === 0) return

    let active = true
    let settled = false
    for (const id of missing) attempted.add(`${providerId}|${id}`)
    void api.options.remote(providerId)
      .then((list) => {
        settled = true
        if (!active) return
        const wanted = new Set(tunnelIds)
        const matched = list.filter((tunnel) => wanted.has(tunnel.id))
        if (matched.length === 0) return
        setExistingTunnels((current) => {
          const keys = new Set(current.map((meta) => `${meta.providerId}|${meta.tunnel.id}`))
          const additions = matched
            .filter((tunnel) => !keys.has(`${providerId}|${tunnel.id}`))
            .map((tunnel) => ({ providerId, providerName: processProviderName, tunnel }))
          return additions.length > 0 ? [...current, ...additions] : current
        })
      })
      .catch(() => {
        settled = true
        if (!active) return
        // 读取失败不阻断日志显示，隧道列表刷新后可以重试。
        for (const id of missing) attempted.delete(`${providerId}|${id}`)
      })
    return () => {
      active = false
      // 请求被取消或结果尚未返回时允许下次重新读取，避免永久跳过该隧道。
      if (!settled) {
        for (const id of missing) attempted.delete(`${providerId}|${id}`)
      }
    }
  }, [providerId, processProviderName, processState, tunnelIdsKey, existingTunnels, tunnels])

  const groups = useMemo(
    () => buildGroups(tunnels ?? [], existingTunnels),
    [tunnels, existingTunnels],
  )
  const filteredApp = useMemo(
    () => (query
      ? appEntries.filter((entry) => `${entry.source} ${entry.text}`.toLowerCase().includes(query))
      : appEntries),
    [appEntries, query],
  )

  // 选中的隧道被删除后回到系统 / 通用。
  const isApp = selected === APP_KEY
  const group = groups.find((item) => item.key === selected) ?? groups[0]
  const activeKey = isApp ? APP_KEY : group.key
  const streamKey = isApp ? '' : streamKeyFor(group)
  const tunnelName = group.kind === 'general' ? undefined : group.tunnelName
  const generalOnly = !isApp && group.kind === 'general'
  const frpc = useProcessLogs(clearing, streamKey, tunnelName, generalOnly)
  const stream = (streamKey ? frpc.streams[streamKey] : undefined) ?? EMPTY_STREAM
  const filteredEntries = useMemo(
    () => (query
      ? stream.entries.filter((entry) => entry.text.toLowerCase().includes(query))
      : stream.entries),
    [stream.entries, query],
  )
  const visible = isApp ? filteredApp.length : filteredEntries.length

  useEffect(() => {
    if (follow && consoleRef.current) consoleRef.current.scrollTop = consoleRef.current.scrollHeight
  }, [follow, activeKey, visible, filteredEntries, filteredApp])

  async function clear() {
    setClearError(null)
    if (isApp) { clearAppLogs(); return }
    setClearing(true)
    try {
      await api.process.clearLogs()
      frpc.reset()
    } catch (failure) {
      setClearError(getErrorMessage(failure))
    } finally {
      setClearing(false)
    }
  }

  const running = process?.running
  const starting = process?.state === 'starting'
  const error = (isApp ? null : stream.error) || clearError || process?.lastError
  const canClear = isApp
    ? appEntries.length > 0
    : !clearing && (stream.entries.length > 0 || Object.values(frpc.counts).some((count) => count > 0))
  const generalGroup = groups[0]
  const tunnelGroups = groups.slice(1)
  const managedGroups = tunnelGroups.filter((item) => item.kind === 'managed')
  const existingGroups = tunnelGroups.filter((item) => item.kind === 'existing')
  const countFor = (item: TunnelGroup) => {
    const key = item.kind === 'general' ? '' : item.tunnelName ?? ''
    if (Object.prototype.hasOwnProperty.call(frpc.counts, key)) {
      return frpc.counts[key]
    }
    return streamKeyFor(item) === streamKey ? stream.entries.length : 0
  }
  const toNav = (item: TunnelGroup): NavEntry => ({
    key: item.key,
    title: item.title,
    subtitle: item.subtitle,
    count: countFor(item),
    badge: item.kind === 'existing' ? '原有' : undefined,
  })
  const title = isApp ? '前端日志' : group.title
  const subtitle = isApp ? '接口请求、操作结果与运行时错误' : group.subtitle

  return (
    <section className="logs-page">
      <PageHeader title="日志" actions={
        <>
          <Input
            className="logs-search"
            contentBefore={<SearchRegular />}
            placeholder="搜索当前分类日志"
            value={search}
            onChange={(_, data) => setSearch(data.value)}
            aria-label="搜索日志"
          />
          <Button icon={<DeleteRegular />} disabled={!canClear} onClick={() => void clear()}>
            {isApp ? '清空前端日志' : '清空 frpc 日志'}
          </Button>
        </>
      } />
      {error && (
        <MessageBar intent={starting && !stream.error && !clearError ? 'warning' : 'error'}>
          <MessageBarBody>{error}</MessageBarBody>
        </MessageBar>
      )}

      <div className="logs-layout">
        <nav className="logs-nav" aria-label="日志分类">
          <div className="logs-nav-heading">
            <span>frpc</span>
            <Badge size="small" appearance="tint" color={starting ? 'warning' : running ? 'success' : 'subtle'}>
              {starting ? '等待成功日志' : running ? '运行中' : '未运行'}
            </Badge>
          </div>
          <ul className="logs-nav-list">
            <NavButton item={toNav(generalGroup)} selected={activeKey === generalGroup.key} onSelect={() => setSelected(generalGroup.key)} />
          </ul>
          <div className="logs-nav-heading"><span>隧道</span></div>
          <ul className="logs-nav-list">
            {managedGroups.length === 0 && <li className="logs-nav-empty">暂无已部署的隧道</li>}
            {managedGroups.map((item) => (
              <NavButton key={item.key} item={toNav(item)} selected={activeKey === item.key} onSelect={() => setSelected(item.key)} />
            ))}
          </ul>
          <div className="logs-nav-heading"><span>原有隧道</span></div>
          <ul className="logs-nav-list">
            {existingGroups.length === 0 && <li className="logs-nav-empty">暂无原有隧道日志</li>}
            {existingGroups.map((item) => (
              <NavButton key={item.key} item={toNav(item)} selected={activeKey === item.key} onSelect={() => setSelected(item.key)} />
            ))}
          </ul>
          <div className="logs-nav-heading"><span>前端</span></div>
          <ul className="logs-nav-list">
            <NavButton
              item={{ key: APP_KEY, title: '前端日志', count: filteredApp.length }}
              selected={isApp}
              onSelect={() => setSelected(APP_KEY)}
            />
          </ul>
        </nav>

        <div className="logs-detail">
          <div className="logs-detail-header">
            <span className="logs-nav-text">
              <span className="logs-nav-title-row">
                <Text weight="semibold" size={400}>{title}</Text>
                {!isApp && group.kind === 'existing' && (
                  <Badge appearance="outline" color="informative" size="small">原有隧道</Badge>
                )}
              </span>
              {subtitle && <Text size={200} className="logs-nav-sub">{subtitle}</Text>}
            </span>
            <div className="logs-detail-tools">
              {query && <Text size={200}>匹配 {visible} 条</Text>}
              {!isApp && process?.providerName && <Text size={200}>{process.providerName}</Text>}
              <Checkbox checked={follow} label="自动滚动" onChange={(_, data) => setFollow(data.checked === true)} />
            </div>
          </div>
          <div className="logs-console" ref={consoleRef} role="log" aria-label={`${title} 日志`}>
            {!isApp && !stream.loaded && !stream.error && <Spinner size="small" label="正在读取日志" />}
            {(isApp || stream.loaded) && visible === 0 && <Text>{query ? '没有匹配的日志' : '暂无日志'}</Text>}
            {isApp
              ? filteredApp.map((entry) => (
                <div className="log-line" key={entry.id} data-stream={entry.level === 'error' ? 'stderr' : entry.level}>
                  <time dateTime={entry.time}>{formatTime(entry.time)}</time>
                  <span>{entry.source}</span>
                  <span>{highlight(entry.text, query)}</span>
                </div>
              ))
              : filteredEntries.map((entry) => (
                <div className="log-line" key={entry.seq} data-stream={entry.stream}>
                  <time dateTime={entry.time}>{formatTime(entry.time)}</time>
                  <span>{entry.stream}</span>
                  <span>{highlight(entry.text, query)}</span>
                </div>
              ))}
          </div>
        </div>
      </div>
    </section>
  )
}
