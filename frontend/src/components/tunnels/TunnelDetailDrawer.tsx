import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'

import {
  Badge,
  Button,
  DrawerBody,
  DrawerFooter,
  DrawerHeader,
  DrawerHeaderTitle,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  OverlayDrawer,
  Spinner,
  Text,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  ArrowDownloadRegular,
  CopyRegular,
  DeleteRegular,
  DismissRegular,
  EditRegular,
  PlayRegular,
  StopRegular,
} from '@fluentui/react-icons'

import { api } from '../../api/client'
import type { ProcessState, SelectionSummary, Tunnel, TunnelDetail } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'
import { formatDateTimeSeconds } from '../../utils/date'
import { getSelectionSpeedProbeLabel, getSelectionStrategyLabel } from '../selections/selectionMeta'
import { tunnelOptionFacts } from './tunnelOptions'

type PendingAction = 'start' | 'restart' | 'stop' | 'rule' | 'autoStart' | 'delete'

interface TunnelStatus {
  label: string
  color: 'success' | 'warning' | 'subtle'
  enabled: boolean
}

/** 状态文案必须与「隧道管理」列表卡片保持一致：先看进行中的操作，再看进程回报的状态。 */
function tunnelStatus(tunnel: Tunnel, pending?: PendingAction): TunnelStatus {
  const running = tunnel.status === 'running'
  const starting = tunnel.status === 'starting'
  const enabled = Boolean(tunnel.recovering) || running || starting
  let label = '已停止'
  if (pending === 'restart') {
    label = '重启中'
  } else if (pending === 'stop') {
    label = '停止中'
  } else if (running) {
    label = '运行中'
  } else if (starting) {
    label = '等待成功日志'
  } else if (pending === 'start') {
    label = '启动中'
  } else if (enabled) {
    label = '等待恢复'
  }
  return {
    label,
    color: running ? 'success' : enabled ? 'warning' : 'subtle',
    enabled,
  }
}

const PROCESS_STATE_LABELS: Record<ProcessState, string> = {
  stopped: '已停止',
  starting: '启动中',
  running: '运行中',
  exited: '已退出',
}

/** 内网目标与公网地址的展示，IPv6 地址用方括号包裹端口。 */
function hostPort(ip: string, port: number): string {
  return `${ip.includes(':') ? `[${ip}]` : ip}:${port}`
}

/** 把服务商返回的 MiB 流量转换为更易读的 MiB / GiB。 */
function formatMiB(value?: number): string {
  if (value === undefined || !Number.isFinite(value) || value < 0) {
    return '—'
  }
  return value < 1024 ? `${Math.round(value)} MiB` : `${(value / 1024).toFixed(1)} GiB`
}

/** 远端隧道名称与 ID，未部署到服务商时给出说明。 */
function remoteTunnelText(tunnel: Tunnel): string {
  if (!tunnel.remoteName && !tunnel.remoteId) {
    return '尚未部署到服务商'
  }
  const name = tunnel.remoteName || '—'
  return tunnel.remoteId ? `${name}（${tunnel.remoteId}）` : name
}

/** 把隧道名转换为安全的文件名片段。 */
function sanitizeFilePart(value: string): string {
  return (
    value
      .replace(/[\\/:*?"<>|\s]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 60) || 'tunnel'
  )
}

/** 用 Blob + a[download] 保存配置文件，避免额外的后端接口。 */
function downloadTextFile(fileName: string, content: string) {
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = fileName
  document.body.append(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

function selectionOutcome(selection: SelectionSummary): string {
  if (selection.chosenName) {
    return `最终：${selection.chosenName}`
  }
  return selection.error ? '失败' : '未选出节点'
}

interface Fact {
  label: string
  value: ReactNode
  /** 独占整行的长文本字段。 */
  wide?: boolean
}

function FactList({ facts }: { facts: Fact[] }) {
  return (
    <dl className="tunnel-facts">
      {facts.map((fact) => (
        <div
          key={fact.label}
          className={fact.wide ? 'tunnel-fact tunnel-fact-wide' : 'tunnel-fact'}
        >
          <dt className="tunnel-fact-label">{fact.label}</dt>
          <dd className="tunnel-fact-value">{fact.value}</dd>
        </div>
      ))}
    </dl>
  )
}

/** 详情抽屉的宽度：宽屏固定 640px，窄屏占满窗口。 */
const drawerStyle = {
  '--fui-Drawer--size': 'min(640px, 100vw)',
  width: 'min(640px, 100vw)',
} as CSSProperties

interface TunnelDetailSectionsProps {
  detail: TunnelDetail
  pending?: PendingAction
}

/** 抽屉正文：概要、调度与运行、连接与流量、配置文件、最近优选。 */
function TunnelDetailSections({ detail }: TunnelDetailSectionsProps) {
  const tunnel = detail.tunnel
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const copyTimer = useRef<number | undefined>(undefined)

  useEffect(() => () => window.clearTimeout(copyTimer.current), [])

  const configContent = detail.config.content ?? ''
  const configFormat = detail.config.format || 'toml'
  const trafficMeta = [detail.traffic.providerName, detail.traffic.group]
    .filter(Boolean)
    .join(' · ')
  const connectionNote = detail.connections.supported
    ? `统计到内网端口 ${hostPort(tunnel.localIp, detail.connections.port)} 的已建立 TCP 连接。`
    : detail.connections.error ||
      (detail.connections.protocol.toLowerCase() === 'udp'
        ? 'UDP 隧道是无连接的，无法统计当前连接数。'
        : '当前环境无法统计这个端口的连接数。')

  const copyConfig = async () => {
    if (!configContent) {
      return
    }
    try {
      await navigator.clipboard.writeText(configContent)
      setCopyState('copied')
    } catch {
      setCopyState('failed')
    }
    window.clearTimeout(copyTimer.current)
    copyTimer.current = window.setTimeout(() => setCopyState('idle'), 2200)
  }

  const downloadConfig = () => {
    if (!configContent) {
      return
    }
    downloadTextFile(`${sanitizeFilePart(tunnel.name)}.${configFormat}`, configContent)
  }

  const summaryFacts: Fact[] = [
    { label: '协议', value: tunnel.protocol.toUpperCase() },
    { label: '创建时间', value: formatDateTimeSeconds(tunnel.createdAt) },
    { label: '访问域名', value: tunnel.hostname || '—' },
    { label: 'Proxy Protocol', value: tunnel.proxyProtocol ? 'Proxy Protocol v2' : '未启用' },
    ...tunnelOptionFacts(tunnel.options),
    { label: '远端隧道', value: remoteTunnelText(tunnel) },
    { label: '描述', value: tunnel.description || '—', wide: true },
  ]

  const nodeMode = tunnel.nodeMode ?? (tunnel.remotePortMode === 'match' ? 'match' : 'schedule')
  const nodeSourceFact: Fact = nodeMode === 'manual'
    ? { label: '节点来源', value: '普通创建（选择节点）' }
    : nodeMode === 'match'
      ? { label: '节点来源', value: '跟随指定隧道' }
      : { label: '调度规则', value: tunnel.ruleName || '自动选择' }
  const runtimeFacts: Fact[] = [
    nodeSourceFact,
    { label: '当前节点', value: tunnel.nodeName || '—' },
    {
      label: '服务商账户',
      value: detail.traffic.providerName || tunnel.providerName || '—',
    },
    {
      label: 'frpc 承载',
      value: detail.managed
        ? '正由当前 frpc 承载'
        : detail.process.running
          ? '当前 frpc 未承载'
          : 'frpc 未运行',
    },
    { label: '进程状态', value: PROCESS_STATE_LABELS[detail.process.state] },
    { label: 'PID', value: detail.process.pid ?? '—' },
    {
      label: '启动时间',
      value: detail.process.startedAt
        ? formatDateTimeSeconds(detail.process.startedAt)
        : '—',
    },
    { label: '退出码', value: detail.process.exitCode ?? '—' },
    { label: '程序启动时自启动', value: tunnel.autoStart ? '已启用' : '未启用' },
  ]

  return (
    <>
      <section className="tunnel-hero" aria-label="链路与实时指标">
        <div className="tunnel-hero-chain">
          <div className="tunnel-hero-endpoint">
            <span className="tunnel-hero-label">内网目标</span>
            <code>{hostPort(tunnel.localIp, tunnel.localPort)}</code>
          </div>
          <span className="tunnel-hero-arrow" aria-hidden="true">→</span>
          <div className="tunnel-hero-endpoint">
            <span className="tunnel-hero-label">公网地址</span>
            {tunnel.remoteAddress ? (
              <code>{tunnel.remoteAddress}</code>
            ) : (
              <span className="tunnel-chain-empty">尚未分配公网地址</span>
            )}
          </div>
        </div>

        <dl className="tunnel-stats">
          <div className="tunnel-stat">
            <dt>当前连接</dt>
            <dd>{detail.connections.supported ? detail.connections.count : '—'}</dd>
          </div>
          <div className="tunnel-stat">
            <dt>今日已用</dt>
            <dd>{detail.traffic.error ? '—' : formatMiB(detail.traffic.todayMiB)}</dd>
          </div>
          <div className="tunnel-stat">
            <dt>剩余流量</dt>
            <dd>{detail.traffic.error ? '—' : formatMiB(detail.traffic.leftMiB)}</dd>
          </div>
          <div className="tunnel-stat">
            <dt>流量上限</dt>
            <dd>{detail.traffic.error ? '—' : formatMiB(detail.traffic.limitMiB)}</dd>
          </div>
        </dl>

        {detail.traffic.error ? (
          <MessageBar intent="warning">
            <MessageBarBody>{detail.traffic.error}</MessageBarBody>
          </MessageBar>
        ) : null}

        <Text size={100} className="tunnel-detail-note">
          {connectionNote}
          {' '}流量为账户级统计{trafficMeta ? `（${trafficMeta}）` : ''}，服务商不提供按隧道拆分。
        </Text>
      </section>

      <section className="tunnel-section">
        <Text as="h3" size={400} weight="semibold" className="tunnel-section-title">
          概要
        </Text>
        <FactList facts={summaryFacts} />
      </section>

      <section className="tunnel-section">
        <Text as="h3" size={400} weight="semibold" className="tunnel-section-title">
          调度与运行
        </Text>
        <FactList facts={runtimeFacts} />
        {detail.process.lastError ? (
          <MessageBar intent="error">
            <MessageBarBody>
              <MessageBarTitle>frpc 运行错误</MessageBarTitle>
              {detail.process.lastError}
            </MessageBarBody>
          </MessageBar>
        ) : null}
        {detail.process.running && !detail.managed ? (
          <MessageBar intent="warning">
            <MessageBarBody>
              当前 frpc 正在承载其他隧道，这条隧道没有随当前进程运行。
            </MessageBarBody>
          </MessageBar>
        ) : null}
      </section>

      <section className="tunnel-section">
        <div className="tunnel-section-head">
          <Text as="h3" size={400} weight="semibold" className="tunnel-section-title">
            配置文件
          </Text>
          <div className="tunnel-section-actions">
            {detail.config.format ? (
              <Badge appearance="outline" color="informative">
                {detail.config.format.toUpperCase()}
              </Badge>
            ) : null}
            <Button
              size="small"
              appearance="secondary"
              icon={<CopyRegular aria-hidden="true" />}
              disabled={!configContent}
              onClick={() => void copyConfig()}
            >
              {copyState === 'copied'
                ? '已复制'
                : copyState === 'failed'
                  ? '复制失败'
                  : '复制'}
            </Button>
            <Button
              size="small"
              appearance="secondary"
              icon={<ArrowDownloadRegular aria-hidden="true" />}
              disabled={!configContent}
              onClick={downloadConfig}
            >
              下载
            </Button>
          </div>
        </div>
        {detail.config.error ? (
          <MessageBar intent="warning">
            <MessageBarBody>{detail.config.error}</MessageBarBody>
          </MessageBar>
        ) : configContent ? (
          <pre
            className="tunnel-config"
            tabIndex={0}
            aria-label={`${tunnel.name} 的 frpc 配置文件`}
          >
            <code>{configContent}</code>
          </pre>
        ) : (
          <Text size={200} className="tunnel-detail-note">暂无配置文件。</Text>
        )}
      </section>

      {nodeMode !== 'manual' && <section className="tunnel-section">
        <div className="tunnel-section-head">
          <Text as="h3" size={400} weight="semibold" className="tunnel-section-title">
            最近优选
          </Text>
          <Text size={100} className="tunnel-detail-note">最多显示 5 条</Text>
        </div>
        {detail.selections.length === 0 ? (
          <Text size={200} className="tunnel-detail-note">
            这条隧道还没有优选记录。
          </Text>
        ) : (
          <ul className="tunnel-selections">
            {detail.selections.map((selection) => (
              <li key={selection.id} className="tunnel-selection">
                <span className="tunnel-selection-time">
                  {formatDateTimeSeconds(selection.createdAt)}
                </span>
                <Badge
                  appearance="outline"
                  color={selection.strategy === 'speed' ? 'success' : 'informative'}
                >
                  {getSelectionStrategyLabel(selection.strategy)}
                  {selection.strategy === 'speed'
                    ? ` · ${getSelectionSpeedProbeLabel(selection.speedProbe)}`
                    : ''}
                </Badge>
                <span
                  className="tunnel-selection-outcome"
                  title={selection.error ?? undefined}
                >
                  {selectionOutcome(selection)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>}
    </>
  )
}

interface TunnelDetailDrawerProps {
  tunnel: Tunnel
  /** 列表页正在执行的操作类型，用于把启动/停止按钮显示为进行中。 */
  pending?: PendingAction
  /** 是否有操作正在进行，期间禁用抽屉里的按钮。 */
  busy: boolean
  onClose: () => void
  onEdit: () => void
  onStart: () => void
  onStop: () => void
  onDelete: () => void
}

/**
 * 隧道详情抽屉：读取 /api/tunnels/:id/detail，展示运行状态、连接数、账户流量、
 * 配置文件与最近优选，并在底部提供编辑、启动/停止、删除操作。
 * 由父组件在关闭时卸载，因此每次打开都会重新拉取数据。
 */
export function TunnelDetailDrawer({
  tunnel,
  pending,
  busy,
  onClose,
  onEdit,
  onStart,
  onStop,
  onDelete,
}: TunnelDetailDrawerProps) {
  const load = useCallback(() => api.tunnels.detail(tunnel.id), [tunnel.id])
  const { data, error, loading, reload } = useRemoteData(load)
  const wasBusy = useRef(busy)
  const detailTunnel = data?.tunnel ?? tunnel
  const status = tunnelStatus(detailTunnel, pending)

  // 启动/停止结束后重新读取一次详情，让承载状态、配置文件与连接数跟上最新进程。
  useEffect(() => {
    if (wasBusy.current && !busy) {
      reload()
    }
    wasBusy.current = busy
  }, [busy, reload])

  return (
    <OverlayDrawer
      open
      position="end"
      size="medium"
      style={drawerStyle}
      onOpenChange={(_, change) => {
        if (!change.open) {
          onClose()
        }
      }}
    >
      <DrawerHeader>
        <DrawerHeaderTitle
          action={
            <Button
              appearance="subtle"
              icon={<DismissRegular aria-hidden="true" />}
              aria-label="关闭隧道详情"
              onClick={onClose}
            />
          }
        >
          <span className="tunnel-drawer-title">
            <span className="tunnel-drawer-name">{detailTunnel.name}</span>
            <Badge appearance="tint" color={status.color}>{status.label}</Badge>
          </span>
        </DrawerHeaderTitle>
      </DrawerHeader>

      <DrawerBody>
        <div className="tunnel-drawer-content">
          {loading && data ? <Spinner size="tiny" label="正在刷新隧道详情…" /> : null}
          {error ? (
            <div className="tunnel-drawer-error">
              <MessageBar intent="error">
                <MessageBarBody>
                  <MessageBarTitle>{data ? '隧道详情刷新失败' : '隧道详情读取失败'}</MessageBarTitle>
                  {error}
                </MessageBarBody>
              </MessageBar>
              <Button
                appearance="secondary"
                icon={<ArrowClockwiseRegular aria-hidden="true" />}
                onClick={reload}
              >
                重试
              </Button>
            </div>
          ) : null}
          {!data && loading ? (
            <div className="tunnel-drawer-loading">
              <Spinner label="正在读取隧道详情…" />
            </div>
          ) : null}
          {data ? <TunnelDetailSections detail={data} pending={pending} /> : null}
        </div>
      </DrawerBody>

      <DrawerFooter>
        <div className="tunnel-drawer-footer">
          <Button
            appearance="secondary"
            icon={<EditRegular aria-hidden="true" />}
            disabled={busy}
            onClick={onEdit}
          >
            编辑
          </Button>
          {status.enabled ? (
            <Button
              appearance="secondary"
              icon={<StopRegular aria-hidden="true" />}
              disabled={busy}
              onClick={onStop}
            >
              {pending === 'stop' ? '正在停止…' : '停止'}
            </Button>
          ) : (
            <Button
              appearance="primary"
              icon={<PlayRegular aria-hidden="true" />}
              disabled={busy}
              onClick={onStart}
            >
              {pending === 'start' ? '正在启动…' : '启动'}
            </Button>
          )}
          <Button
            className="tunnel-drawer-delete"
            appearance="subtle"
            icon={<DeleteRegular aria-hidden="true" />}
            disabled={busy}
            onClick={onDelete}
          >
            删除
          </Button>
        </div>
      </DrawerFooter>
    </OverlayDrawer>
  )
}
