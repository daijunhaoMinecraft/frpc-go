import { useEffect, useState } from 'react'

import {
  Button,
  MessageBar,
  MessageBarBody,
  Spinner,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  ArrowRoutingRegular,
  PulseRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type {
  DashboardAccount,
  DashboardLive,
  DashboardTunnel,
} from '../../api/types'
import { formatDateTimeSeconds } from '../../utils/date'
import { formatRate } from '../../utils/format'
import '../../styles/dashboard.css'

const REFRESH_INTERVAL = 1000

interface DashboardLivePanelProps {
  active: boolean
  refreshKey: number
  onOpenTunnels?: () => void
}

function tunnelStatusLabel(tunnel: DashboardTunnel): string {
  if (tunnel.running) {
    return tunnel.status === 'starting' ? '启动中' : '运行中'
  }
  return '未运行'
}

function accountLabel(account: DashboardAccount): string {
  const kind = account.kindName?.trim() || account.kind
  return `${kind} · ${account.providerName}`
}

/**
 * 仪表盘实时面板：展示每条隧道的当前连接数与每个服务商账户的 frpc 进程实时速率。
 * 仅在仪表盘激活时每秒读取一次 /api/dashboard/live。
 */
export function DashboardLivePanel({
  active,
  refreshKey,
  onOpenTunnels,
}: DashboardLivePanelProps) {
  const [data, setData] = useState<DashboardLive | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [retry, setRetry] = useState(0)

  useEffect(() => {
    if (!active) return
    let cancelled = false
    let timer: number | undefined

    async function load() {
      try {
        const nextData = await api.dashboard.live()
        if (cancelled) return
        setData(nextData)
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
  }, [active, refreshKey, retry])

  return (
    <section className="dashboard-live" aria-label="实时状态">
      <header className="dashboard-live-head">
        <div>
          <h2><PulseRegular aria-hidden="true" />实时状态</h2>
          <p>
            连接数来自本机 TCP 连接统计；用户速率由运行中的 frpc 进程 I/O 每秒采样，折算为双向总速率。
          </p>
        </div>
        <div className="dashboard-live-updated">
          <span className="dashboard-live-dot" aria-hidden="true" />
          {data ? `更新于 ${formatDateTimeSeconds(data.updatedAt)}` : '正在读取实时状态'}
        </div>
      </header>

      {error ? (
        <MessageBar intent="error">
          <MessageBarBody>实时状态读取失败：{error}</MessageBarBody>
          <Button
            size="small"
            appearance="transparent"
            icon={<ArrowClockwiseRegular aria-hidden="true" />}
            onClick={() => setRetry((current) => current + 1)}
          >
            重试
          </Button>
        </MessageBar>
      ) : null}

      {loading && !data ? (
        <Spinner label="正在读取隧道连接与 frpc 速率..." />
      ) : data ? (
        <>
          <div className="dashboard-live-stats">
            <div className="dashboard-live-stat">
              <span>运行中隧道</span>
              <strong>{data.runningTunnels} / {data.tunnels.length}</strong>
            </div>
            <div className="dashboard-live-stat">
              <span>当前连接数</span>
              <strong>{data.totalConnections}</strong>
            </div>
            <div className="dashboard-live-stat">
              <span>frpc 总速率</span>
              <strong>
                {data.totalRateBytesPerSec === undefined
                  ? '—'
                  : formatRate(data.totalRateBytesPerSec)}
              </strong>
            </div>
          </div>

          <div className="dashboard-live-columns">
            <section className="dashboard-live-section" aria-label="隧道当前连接数">
              <div className="dashboard-live-section-head">
                <h3>隧道连接数</h3>
                {onOpenTunnels && <Button
                  size="small"
                  appearance="subtle"
                  icon={<ArrowRoutingRegular aria-hidden="true" />}
                  onClick={onOpenTunnels}
                >
                  隧道管理
                </Button>}
              </div>
              {data.tunnels.length === 0 ? (
                <p className="dashboard-live-empty">还没有本软件创建的隧道。</p>
              ) : (
                <ul className="dashboard-live-list">
                  {data.tunnels.map((tunnel) => (
                    <li key={tunnel.id} className="dashboard-live-row">
                      <div className="dashboard-live-main">
                        <div className="dashboard-live-name">
                          <strong title={tunnel.name}>{tunnel.name}</strong>
                          <span className="dashboard-live-protocol">
                            {tunnel.protocol.toUpperCase()}
                          </span>
                          <span className={`dashboard-live-state ${tunnel.running ? 'running' : 'stopped'}`}>
                            {tunnelStatusLabel(tunnel)}
                          </span>
                        </div>
                        <span className="dashboard-live-sub">
                          {tunnel.providerName || '未绑定账户'}
                          {tunnel.nodeName ? ` · ${tunnel.nodeName}` : ''}
                        </span>
                      </div>
                      <div className="dashboard-live-value">
                        {!tunnel.connectionsSupported ? (
                          <span
                            className="dashboard-live-muted"
                            title={tunnel.connectionsError || '该协议无法统计连接数'}
                          >
                            不支持
                          </span>
                        ) : !tunnel.running ? (
                          <span className="dashboard-live-muted">未运行</span>
                        ) : tunnel.connectionsError ? (
                          <span
                            className="dashboard-live-muted"
                            title={tunnel.connectionsError}
                          >
                            —
                          </span>
                        ) : (
                          <>
                            <strong>{tunnel.connections}</strong>
                            <span>连接</span>
                          </>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <section className="dashboard-live-section" aria-label="用户实时速率">
              <div className="dashboard-live-section-head">
                <h3>用户实时速率</h3>
              </div>
              {data.accounts.length === 0 ? (
                <p className="dashboard-live-empty">还没有服务商账户。</p>
              ) : (
                <ul className="dashboard-live-list">
                  {data.accounts.map((account) => (
                    <li key={account.providerId} className="dashboard-live-row">
                      <div className="dashboard-live-main">
                        <div className="dashboard-live-name">
                          <strong title={accountLabel(account)}>{accountLabel(account)}</strong>
                          <span className={`dashboard-live-state ${account.running ? 'running' : 'stopped'}`}>
                            {account.running ? `${account.processCount} 个 frpc` : '未运行'}
                          </span>
                        </div>
                        <span className="dashboard-live-sub">
                          {account.running ? '通过 frpc 进程读取实时速率' : '没有运行中的 frpc 进程'}
                        </span>
                      </div>
                      <div className="dashboard-live-value dashboard-live-rate">
                        <strong>
                          {!account.running
                            ? '—'
                            : account.rateBytesPerSec === undefined
                              ? '采样中…'
                              : formatRate(account.rateBytesPerSec)}
                        </strong>
                        <span>实时速率</span>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </div>
        </>
      ) : null}
    </section>
  )
}
