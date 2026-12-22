import { useEffect, useState } from 'react'
import {
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogBody,
  DialogContent,
  DialogSurface,
  DialogTitle,
  MessageBar,
  MessageBarBody,
  Spinner,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  ArrowRoutingRegular,
  CheckmarkCircleRegular,
  HeartPulseRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type {
  ServiceMonitorStatus,
  ServiceStatus,
  ServiceTunnelMonitor,
} from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { formatSchedule } from '../components/rules/ruleSchedule'
import { formatDateTime, formatDateTimeSeconds } from '../utils/date'
import '../styles/status.css'

const REFRESH_INTERVAL = 10000
const MAX_HEARTBEATS = 60

const STATUS_META: Record<ServiceMonitorStatus, { label: string; tone: string }> = {
  reachable: { label: '可访问', tone: 'up' },
  unreachable: { label: '不可访问', tone: 'down' },
  pending: { label: '等待测活', tone: 'pending' },
  not_running: { label: '未运行', tone: 'pending' },
  starting: { label: '启动中', tone: 'running' },
  not_deployed: { label: '未部署', tone: 'pending' },
  running: { label: '运行中', tone: 'running' },
  unprobeable: { label: '无法测活', tone: 'pending' },
}

function formatPercent(value: number): string {
  return `${value.toFixed(1)}%`
}

function Heartbeats({ monitor }: { monitor: ServiceTunnelMonitor }) {
  const checks = monitor.checks.slice(-MAX_HEARTBEATS)
  const waitingForFirstProbe = checks.length === 0 && monitor.probingSupported && monitor.status === 'pending'
  const placeholders = waitingForFirstProbe
    ? Array.from({ length: 30 }, (_, index) => index)
    : []
  const label = checks.length === 0
    ? '等待首次 TCPing 测活'
    : `最近 ${checks.length} 次 TCPing，可访问 ${checks.filter((check) => check.up).length} 次`

  if (checks.length === 0 && !waitingForFirstProbe) {
    return (
      <div className="status-heartbeats-wrap">
        <div className="status-heartbeats-empty">
          {monitor.probingSupported
            ? '尚无测活记录'
            : '该隧道不参与 TCPing 测活'}
        </div>
        <div className="status-heartbeats-foot">
          <span>
            测活间隔 · {formatSchedule(monitor.intervalCron)}
            {monitor.livenessTrigger ? ' · 异常自动切换（排除当前节点）' : ''}
          </span>
        </div>
      </div>
    )
  }

  return (
    <div className="status-heartbeats-wrap">
      <div className="status-heartbeats" role="img" aria-label={label}>
        {placeholders.map((index) => (
          <span
            key={`pending-${index}`}
            className="status-bar pending"
            title="等待首次 TCPing 测活"
          />
        ))}
        {checks.map((check, index) => {
          const latency = check.latencyMs === undefined
            ? ''
            : ` · ${check.latencyMs} ms`
          const detail = check.error ? ` · ${check.error}` : ''
          const title = `${formatDateTimeSeconds(check.time)} · ${check.up ? '可访问' : '不可访问'}${latency}${detail}`
          return (
            <span
              key={`${check.time}-${index}`}
              className={`status-bar ${check.up ? 'up' : 'down'}`}
              title={title}
            />
          )
        })}
      </div>
      <div className="status-heartbeats-foot">
        <span>
          {checks.length > 0 ? `最近 ${checks.length} 次 TCPing（最新在右）` : '尚无测活记录'}
          {' · '}测活间隔 {formatSchedule(monitor.intervalCron)}
          {monitor.livenessTrigger ? ' · 异常自动切换（排除当前节点）' : ''}
        </span>
        {checks.length > 0 ? (
          <span className="status-legend">
            <i className="up" />可访问
            <i className="down" />不可访问
          </span>
        ) : null}
      </div>
    </div>
  )
}

function RefreshDialog({ monitor, onClose, onSuccess }: {
  monitor: ServiceTunnelMonitor
  onClose: () => void
  onSuccess: (status: ServiceStatus) => void
}) {
  const running = ['reachable', 'unreachable', 'pending', 'running', 'unprobeable'].includes(monitor.status)
  const canDNS = Boolean(monitor.dnsCheck)
  const canNode = running && monitor.probingSupported
  const [dns, setDNS] = useState(canDNS)
  const [node, setNode] = useState(canNode)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const refreshDNS = canDNS && dns
  const refreshNode = canNode && node

  async function refresh() {
    if (busy || (!refreshDNS && !refreshNode)) return
    setBusy(true)
    setError('')
    try {
      onSuccess(await api.serviceStatus.refresh(monitor.tunnelId, refreshDNS, refreshNode))
    } catch (failure) {
      setError(getErrorMessage(failure))
      setBusy(false)
    }
  }

  return (
    <Dialog open onOpenChange={(_, data) => { if (!data.open && !busy) onClose() }}>
      <DialogSurface className="status-refresh-dialog">
        <DialogBody>
          <DialogTitle>立即刷新状态</DialogTitle>
          <DialogContent>
            <p>选择要为「{monitor.tunnelName}」刷新的项目。</p>
            <ul className="status-refresh-options">
              <li>
                <Checkbox label="刷新 DNS 同步状态" checked={refreshDNS} disabled={busy || !canDNS}
                  onChange={(_, data) => setDNS(data.checked === true)} />
                <span>{canDNS ? `通过 ${monitor.dnsCheck?.server || '系统 DNS'} 核对域名解析。` : '仅适用于运行中且绑定域名的 HTTP/HTTPS 隧道。'}</span>
              </li>
              <li>
                <Checkbox label="刷新节点状态" checked={refreshNode} disabled={busy || !canNode}
                  onChange={(_, data) => setNode(data.checked === true)} />
                <span>{canNode ? '立即执行一次 TCPing 并记录延迟，不触发节点切换。' :
                  !running ? '请先启动隧道。' : monitor.statusMessage || '当前隧道不支持 TCPing。'}</span>
              </li>
            </ul>
            {error && <MessageBar layout="multiline" intent="error"><MessageBarBody>{error}</MessageBarBody></MessageBar>}
          </DialogContent>
          <DialogActions>
            <Button disabled={busy} onClick={onClose}>取消</Button>
            <Button appearance="primary" disabled={busy || (!refreshDNS && !refreshNode)} onClick={() => void refresh()}>
              {busy ? '刷新中…' : '确定'}
            </Button>
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}

function MonitorRow({ monitor, dnsInterval, onRefresh }: {
  monitor: ServiceTunnelMonitor
  dnsInterval: number
  onRefresh: () => void
}) {
  const meta = STATUS_META[monitor.status] ?? STATUS_META.pending
  const hasChecks = monitor.checks.length > 0
  const dns = monitor.dnsCheck
  const address = monitor.remoteAddress || dns?.hostname || monitor.probeAddress
  const metaParts = [
    monitor.providerName,
    monitor.nodeName,
    monitor.ruleName ? `规则：${monitor.ruleName}` : '',
  ].filter(Boolean)

  return (
    <div className="status-monitor">
      <div className="status-monitor-head">
        <span className={`status-dot ${meta.tone}`} aria-hidden="true" />
        <div className="status-monitor-title">
          <div className="status-monitor-name">
            <strong>{monitor.tunnelName}</strong>
            <span className="status-protocol">{monitor.protocol.toUpperCase()}</span>
          </div>
          <span>
            {metaParts.join(' · ') || '未绑定服务商账户'}
            {address ? <> · <code>{address}</code></> : null}
          </span>
        </div>
        <div className="status-badges">
          <span className={`status-pill ${meta.tone}`}>{meta.label}</span>
          {dns && (
            <span role="status" className={`status-pill ${!dns.checkedAt ? 'pending' : dns.synced ? 'up' : 'warning'}`}>
              {!dns.checkedAt ? 'DNS 检查中' : dns.synced
                ? <><CheckmarkCircleRegular aria-hidden="true" />DNS 已同步</>
                : <><span className="status-dns-ring" aria-hidden="true" />DNS 未同步</>}
            </span>
          )}
          <Button size="small" appearance="subtle" icon={<ArrowClockwiseRegular />}
            aria-label={`立即刷新状态 · ${monitor.tunnelName}`} onClick={onRefresh}>立即刷新</Button>
        </div>
      </div>

      {dns && (
        <div className="status-dns">
          {monitor.probeAddress && <span>{dns.target ? '节点测活' : '测活地址'} <code>{monitor.probeAddress}</code></span>}
          <span>DNS 检查 · {dns.server || '系统默认'} · 每 {dnsInterval} 秒</span>
          {dns.checkedAt && <span>上次检查 {formatDateTimeSeconds(dns.checkedAt)}</span>}
          {dns.message && <span>{dns.message}</span>}
        </div>
      )}

      <dl className="status-monitor-metrics">
        <div>
          <dt>当前延迟</dt>
          <dd>{monitor.latencyMs === undefined ? '—' : `${monitor.latencyMs} ms`}</dd>
        </div>
        <div>
          <dt>平均延迟</dt>
          <dd>{monitor.averageLatencyMs === undefined ? '—' : `${monitor.averageLatencyMs} ms`}</dd>
        </div>
        <div>
          <dt>可用率</dt>
          <dd>{hasChecks ? formatPercent(monitor.uptimePercent) : '—'}</dd>
        </div>
        <div>
          <dt>最近测活</dt>
          <dd>{monitor.lastCheckedAt ? formatDateTime(monitor.lastCheckedAt) : '尚未测活'}</dd>
        </div>
      </dl>

      {monitor.status === 'unreachable' && monitor.lastError ? (
        <p className="status-monitor-error" role="status">{monitor.lastError}</p>
      ) : monitor.statusMessage ? (
        <p className="status-monitor-note">{monitor.statusMessage}</p>
      ) : null}

      <Heartbeats monitor={monitor} />
    </div>
  )
}

interface ServiceStatusPageProps {
  active: boolean
  onOpenTunnels?: () => void
}

export function ServiceStatusPage({ active, onOpenTunnels }: ServiceStatusPageProps) {
  const [data, setData] = useState<ServiceStatus | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [revision, setRevision] = useState(0)
  const [refreshId, setRefreshId] = useState<string | null>(null)
  if (!active && refreshId) setRefreshId(null)

  useEffect(() => {
    if (!active) return
    let cancelled = false
    let timer: number | undefined

    async function load() {
      try {
        const nextData = await api.serviceStatus.get()
        if (cancelled) return
        setData((current) => current && Date.parse(current.updatedAt) > Date.parse(nextData.updatedAt) ? current : nextData)
        setError(null)
      } catch (nextError) {
        if (!cancelled) setError(getErrorMessage(nextError))
      } finally {
        if (!cancelled) {
          setLoading(false)
          timer = window.setTimeout(load, REFRESH_INTERVAL)
        }
      }
    }

    void load()
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [active, revision])

  const monitors = data?.monitors ?? []
  const refreshing = monitors.find((item) => item.tunnelId === refreshId)
  const hasChecks = monitors.some((monitor) => monitor.checks.length > 0)

  return (
    <section className="status-page">
      <PageHeader
        title="服务状态"
        description="HTTP/HTTPS 隧道优先通过本地缓存的节点地址测活，域名解析单独检查。TCP 隧道探测公网地址，UDP 隧道仅显示进程状态。"
        actions={
          <div className="status-header-actions">
            {data ? (
              <span>更新于 {formatDateTime(data.updatedAt)}</span>
            ) : null}
            <Button
              appearance="secondary"
              icon={<ArrowClockwiseRegular aria-hidden="true" />}
              onClick={() => setRevision((current) => current + 1)}
            >
              刷新
            </Button>
          </div>
        }
      />

      {error ? (
        <MessageBar intent="error">
          <MessageBarBody>服务状态加载失败：{error}</MessageBarBody>
        </MessageBar>
      ) : null}

      {loading && !data ? (
        <Spinner label="正在读取隧道状态..." />
      ) : !data ? null : monitors.length === 0 ? (
        <EmptyState
          icon={<HeartPulseRegular aria-hidden="true" />}
          title="还没有隧道"
          description="在隧道管理中创建并启动隧道后，服务状态会按测活间隔检查公网地址是否可访问；未运行、未部署和 UDP 隧道也会显示各自的状态。"
          action={
            onOpenTunnels && <Button
              appearance="primary"
              icon={<ArrowRoutingRegular aria-hidden="true" />}
              onClick={onOpenTunnels}
            >
              前往隧道管理
            </Button>
          }
        />
      ) : (
        <>
          <div className="status-summary">
            <div className="status-summary-card">
              <span>监控隧道</span>
              <strong>{data.total}</strong>
              <small>来自本软件创建的隧道</small>
            </div>
            <div className="status-summary-card up">
              <span>可访问</span>
              <strong>{data.reachable}</strong>
              <small>最近一次 TCPing 成功</small>
            </div>
            <div className="status-summary-card down">
              <span>不可访问</span>
              <strong>{data.unreachable}</strong>
              <small>最近一次 TCPing 失败</small>
            </div>
            <div className="status-summary-card">
              <span>整体可用率</span>
              <strong>{hasChecks ? formatPercent(data.uptimePercent) : '—'}</strong>
              <small>{data.pending > 0 ? `${data.pending} 条隧道等待首次测活` : '按已保留测活记录统计'}</small>
            </div>
          </div>

          <div className="status-groups">
            <article className="status-group">
              <header className="status-group-head">
                <div>
                  <h2>隧道状态</h2>
                  <span>{monitors.length} 条隧道 · 运行状态与公网可访问性</span>
                </div>
                <span className="status-interval">TCPing 测活</span>
              </header>
              <div className="status-monitors">
                {monitors.map((monitor) => (
                  <MonitorRow key={monitor.tunnelId} monitor={monitor} dnsInterval={data.dnsCheckIntervalSeconds}
                    onRefresh={() => setRefreshId(monitor.tunnelId)} />
                ))}
              </div>
            </article>
          </div>
        </>
      )}
      {active && refreshing && <RefreshDialog monitor={refreshing}
        onClose={() => setRefreshId(null)}
        onSuccess={(next) => { setData(next); setRefreshId(null); setError(null) }} />}
    </section>
  )
}
