import { useEffect, useRef, useState } from 'react'
import type { MouseEvent } from 'react'
import {
  Badge, Button, Checkbox, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Menu, MenuItem, MenuList, MenuPopover, MenuTrigger, MessageBar, MessageBarBody, Select, Spinner, SplitButton, Text, Tooltip,
} from '@fluentui/react-components'
import {
  AddRegular, ArrowRoutingRegular, CheckmarkRegular, CopyRegular, DeleteRegular, DocumentRegular, EditRegular,
  ArrowClockwiseRegular, PlayRegular, StopRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { Tunnel } from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { LiveSelection } from '../components/selections/LiveSelection'
import { AddTunnelDialog } from '../components/tunnels/AddTunnelDialog'
import { ExistingRemoteTunnels } from '../components/tunnels/ExistingRemoteTunnels'
import { TunnelDetailDrawer } from '../components/tunnels/TunnelDetailDrawer'
import { tunnelOptionBadges } from '../components/tunnels/tunnelOptions'
import { useAppNotify } from '../components/notifications/appNotification'
import { useRemoteData } from '../hooks/useRemoteData'
import '../styles/tunnels.css'

type Action = 'start' | 'restart' | 'stop' | 'rule' | 'autoStart' | 'delete'

/**
 * 卡片状态文案：先看进行中的操作，再看进程回报的状态。
 * 详情抽屉使用同样的顺序，两处文案需要保持一致。
 */
function tunnelStatus(tunnel: Tunnel, pending?: Action) {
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
  } as const
}

/** 卡片里的可复制文本：文字可以选中，旁边的小按钮一键复制。 */
function CopyValue({ value, label }: { value: string; label: string }) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => () => window.clearTimeout(timer.current), [])

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setState('copied')
    } catch {
      setState('failed')
    }
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setState('idle'), 1800)
  }

  const tip = state === 'copied' ? '已复制' : state === 'failed' ? '复制失败' : `复制${label}`
  return (
    <span className="tunnel-copy">
      <code>{value}</code>
      <Tooltip content={tip} relationship="label">
        <Button
          size="small"
          appearance="transparent"
          className="tunnel-copy-button"
          icon={state === 'copied' ? <CheckmarkRegular /> : <CopyRegular />}
          onClick={() => void copy()}
        />
      </Tooltip>
    </span>
  )
}

export function TunnelPage({ active, onOpenLogs, onOpenProviders, onOpenRules }: {
  active: boolean
  onOpenLogs?: () => void
  onOpenProviders?: () => void
  onOpenRules?: () => void
}) {
  const tunnels = useRemoteData(api.tunnels.list, 3000)
  const rules = useRemoteData(api.options.rules)
  const domains = useRemoteData(api.options.domains)
  const providers = useRemoteData(api.options.providers)
  const process = useRemoteData(api.process.get, active ? 2000 : undefined)
  const notify = useAppNotify()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<Tunnel | undefined>()
  const [action, setAction] = useState<{ id: string; type: Action } | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [bulkAction, setBulkAction] = useState<'start' | 'stop' | null>(null)
  const [bulkError, setBulkError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<{ id: string; message: string } | null>(null)
  const [deleting, setDeleting] = useState<Tunnel | null>(null)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const [detail, setDetail] = useState<Tunnel | null>(null)

  // 离开页面时收起本页打开的弹窗与抽屉，隐藏中的缓存页不保留模态层。
  if (!active && (dialogOpen || editing || deleting || deleteError || detail)) {
    setDialogOpen(false)
    setEditing(undefined)
    setDeleting(null)
    setDeleteError(null)
    setDetail(null)
  }

  // 在缓存页重新显示时同步其他页面已修改的下拉选项和账户状态。
  const wasActive = useRef(active)
  const { reload: reloadRules } = rules
  const { reload: reloadDomains } = domains
  const { reload: reloadProviders } = providers
  useEffect(() => {
    if (active && !wasActive.current) {
      reloadRules()
      reloadDomains()
      reloadProviders()
    }
    wasActive.current = active
  }, [active, reloadRules, reloadDomains, reloadProviders])

  const list = tunnels.data ?? []
  const busy = Boolean(action) || Boolean(bulkAction)
  const selectedList = list.filter((tunnel) => selected.has(tunnel.id))
  const stoppedSelected = selectedList.filter((tunnel) => !tunnelStatus(tunnel).enabled)
  const enabledSelected = selectedList.filter((tunnel) => tunnelStatus(tunnel).enabled)
  const allSelected = list.length > 0 && selectedList.length === list.length
  const someSelected = selectedList.length > 0 && !allSelected

  function toggleTunnelSelection(id: string, checked: boolean) {
    setBulkError(null)
    setSelected((current) => {
      const next = new Set(current)
      if (checked) {
        next.add(id)
      } else {
        next.delete(id)
      }
      return next
    })
  }

  function toggleAll(checked: boolean) {
    setBulkError(null)
    setSelected(checked ? new Set(list.map((tunnel) => tunnel.id)) : new Set())
  }

  async function runBulk(type: 'start' | 'stop') {
    if (busy) return
    const ids = type === 'start' ? stoppedSelected.map((tunnel) => tunnel.id) : enabledSelected.map((tunnel) => tunnel.id)
    if (ids.length === 0) return
    setBulkError(null)
    setActionError(null)
    if (type === 'start') {
      const leaders = new Set(
        list
          .filter((tunnel) => ids.includes(tunnel.id))
          .map((tunnel) => (tunnel.nodeMode === 'match' || tunnel.remotePortMode === 'match') && tunnel.matchTunnelId ? tunnel.matchTunnelId : tunnel.id),
      )
      if (leaders.size > 1) {
        setBulkError('一次只能启动同一节点跟随组内的隧道，请只选择同一组内的隧道')
        return
      }
    }
    setBulkAction(type)
    try {
      const updated = type === 'start'
        ? await api.tunnels.batchStart(ids)
        : await api.tunnels.batchStop(ids)
      tunnels.setData((current) => current?.map((item) => updated.find((candidate) => candidate.id === item.id) ?? item) ?? null)
    } catch (error) {
      const message = getErrorMessage(error)
      setBulkError(message)
      if (type === 'start') {
        notify({
          intent: 'error',
          title: '受管隧道批量启动失败',
          message,
          dedupeKey: `managed-batch-failed:${message}`,
          timeout: 12000,
        })
      }
    } finally {
      tunnels.reload()
      process.reload()
      setBulkAction(null)
    }
  }

  async function apply(tunnel: Tunnel, type: Action, run: () => Promise<Tunnel>) {
    if (busy) return
    setAction({ id: tunnel.id, type })
    setActionError(null)
    try {
      const updated = await run()
      tunnels.setData((current) => current?.map((item) => item.id === updated.id ? updated : item) ?? null)
    } catch (error) {
      const message = getErrorMessage(error)
      setActionError({ id: tunnel.id, message })
      if (type === 'start' || type === 'restart') {
        notify({
          intent: 'error',
          title: `受管隧道「${tunnel.name}」${type === 'restart' ? '重启' : '启动'}失败`,
          message,
          dedupeKey: `managed-failed:${tunnel.id}:${message}`,
          timeout: 12000,
        })
      }
    } finally {
      tunnels.reload()
      setAction(null)
    }
  }

  async function remove(tunnel: Tunnel) {
    if (busy) return
    setDeleteError(null)
    setAction({ id: tunnel.id, type: 'delete' })
    try {
      await api.tunnels.remove(tunnel.id)
      tunnels.setData((current) => current?.filter((item) => item.id !== tunnel.id) ?? null)
      setDeleting(null)
    } catch (error) {
      setDeleteError(getErrorMessage(error))
    } finally {
      tunnels.reload()
      setAction(null)
    }
  }

  const openDetail = (tunnel: Tunnel) => {
    setDetail(tunnel)
  }

  // 点击卡片空白处打开详情；点到按钮/下拉框，或刚选中了文字时不打开，方便复制。
  const handleCardClick = (event: MouseEvent<HTMLDivElement>, tunnel: Tunnel) => {
    if ((event.target as HTMLElement).closest('button, a, input, select, textarea, label')) return
    if (window.getSelection()?.toString()) return
    openDetail(tunnel)
  }

  const editTunnel = (tunnel: Tunnel) => {
    setDetail(null)
    setEditing(tunnel)
    setDialogOpen(true)
  }

  const requestDelete = (tunnel: Tunnel) => {
    setDetail(null)
    setDeleteError(null)
    setDeleting(tunnel)
  }

  return (
    <section className="tunnel-page">
      <PageHeader
        title="隧道管理"
        actions={
          <>
            {onOpenLogs && <Button appearance="subtle" icon={<DocumentRegular />} onClick={onOpenLogs}>日志</Button>}
            <Button appearance="primary" icon={<AddRegular />} onClick={() => { setEditing(undefined); setDialogOpen(true) }} disabled={!domains.data}>
              新建隧道
            </Button>
          </>
        }
      />

      {active && !dialogOpen && <LiveSelection />}
      {(tunnels.error || rules.error || domains.error) && (
        <MessageBar intent="error">
          <MessageBarBody>{tunnels.error || rules.error || domains.error}</MessageBarBody>
          <Button size="small" onClick={() => { tunnels.reload(); rules.reload(); domains.reload() }}>重试</Button>
        </MessageBar>
      )}
      {providers.data?.length === 0 && list.length > 0 && (
        <MessageBar intent="info">
          <MessageBarBody>启动隧道需要服务商账户。</MessageBarBody>
          {onOpenProviders && <Button size="small" appearance="transparent" onClick={onOpenProviders}>添加账户</Button>}
        </MessageBar>
      )}
      {tunnels.data && (
        <div className="tunnel-section-heading">
          <div className="tunnel-section-title">
            <Text as="span" size={400} weight="semibold">本软件创建的隧道</Text>
            <Badge appearance="outline" color="brand" size="small">本软件创建</Badge>
            <Text size={200} className="tunnel-section-hint">
              {list.length} 条 · 由本软件创建并管理，可编辑配置
            </Text>
          </div>
          {list.length > 0 && (
            <div className="tunnel-bulk-actions">
              <Checkbox
                checked={someSelected ? 'mixed' : allSelected}
                disabled={busy}
                label="全选"
                aria-label="全选本软件创建的隧道"
                onChange={(_, data) => toggleAll(data.checked === true)}
              />
              <Button
                appearance="secondary"
                size="small"
                icon={<PlayRegular />}
                disabled={busy || stoppedSelected.length === 0}
                onClick={() => void runBulk('start')}
              >
                {bulkAction === 'start' ? '启动中…' : '启动所选'}
              </Button>
              <Button
                appearance="secondary"
                size="small"
                icon={<StopRegular />}
                disabled={busy || enabledSelected.length === 0}
                onClick={() => void runBulk('stop')}
              >
                {bulkAction === 'stop' ? '停止中…' : '停止所选'}
              </Button>
              {selectedList.length > 0 && (
                <Text size={200} className="tunnel-section-hint">已选 {selectedList.length} 条</Text>
              )}
            </div>
          )}
        </div>
      )}
      {bulkError && (
        <MessageBar intent="error">
          <MessageBarBody>{bulkError}</MessageBarBody>
          <Button size="small" onClick={() => setBulkError(null)}>关闭</Button>
        </MessageBar>
      )}
      {!tunnels.data && tunnels.loading && <Spinner label="正在读取隧道" />}
      {tunnels.data && list.length === 0 && (
        <EmptyState
          icon={<ArrowRoutingRegular />}
          title="还没有通过本软件创建的隧道"
          description={providers.data?.length === 0 ? '添加服务商账户后，即可通过本软件创建并启动隧道。' : '点击右上角「新建隧道」创建，节点和公网端口由本软件管理。'}
          action={providers.data?.length === 0 && onOpenProviders && <Button icon={<AddRegular />} onClick={onOpenProviders}>添加账户</Button>}
        />
      )}

      {list.length > 0 && (
        <ul className="tunnel-list">
          {list.map((tunnel) => {
            const pending = action?.id === tunnel.id ? action.type : undefined
            const status = tunnelStatus(tunnel, pending)
            const enabled = status.enabled
            const leader = tunnel.nodeMode === 'match' || tunnel.remotePortMode === 'match'
              ? list.find((other) => other.id === tunnel.matchTunnelId) : tunnel
            const restart = (mode: 'current' | 'reselect') =>
              void apply(tunnel, 'restart', () => api.tunnels.restart(tunnel.id, mode))
            const error = (actionError?.id === tunnel.id ? actionError.message : null) || tunnel.lastError
            const localIP = tunnel.localIp.includes(':') ? `[${tunnel.localIp}]` : tunnel.localIp
            const localAddress = `${localIP}:${tunnel.localPort}`
            const protocol = tunnel.protocol.toUpperCase()
            // 公网地址已经包含域名时不再重复展示，避免次级信息重复。
            const showDomain = Boolean(tunnel.hostname) && !tunnel.remoteAddress?.includes(tunnel.hostname ?? '')
            const optionBadges = tunnelOptionBadges(tunnel.options)
            const showMeta = showDomain || Boolean(tunnel.nodeName) || tunnel.proxyProtocol || optionBadges.length > 0
            return (
              <li key={tunnel.id} className="tunnel-card">
                <div className="tunnel-card-main" onClick={(event) => handleCardClick(event, tunnel)}>
                  <span className="tunnel-card-heading">
                    <span className="tunnel-card-select" onClick={(event) => event.stopPropagation()}>
                      <Checkbox
                        checked={selected.has(tunnel.id)}
                        disabled={busy}
                        aria-label={`选择隧道 ${tunnel.name}`}
                        onChange={(_, data) => toggleTunnelSelection(tunnel.id, data.checked === true)}
                      />
                    </span>
                    {/* 标题按钮负责键盘打开详情；卡片其余文字可以自由选中复制 */}
                    <button
                      type="button"
                      className="tunnel-card-title"
                      aria-label={`查看 ${tunnel.name} 详情`}
                      onClick={() => openDetail(tunnel)}
                    >
                      <Text as="span" size={400} weight="semibold" className="tunnel-card-name">{tunnel.name}</Text>
                    </button>
                    <Badge appearance="outline" color="brand" size="small">本软件创建</Badge>
                    <Badge appearance="tint" color={status.color}>{status.label}</Badge>
                  </span>
                  <span className="tunnel-card-chain">
                    <span className="tunnel-card-protocol">{protocol}</span>
                    <CopyValue value={localAddress} label="内网地址" />
                    {tunnel.remoteAddress && (
                      <>
                        <span className="tunnel-card-arrow" aria-hidden="true">→</span>
                        <CopyValue value={tunnel.remoteAddress} label="公网地址" />
                      </>
                    )}
                  </span>
                  {showMeta && (
                    <span className="tunnel-card-meta">
                      {showDomain && tunnel.hostname && (
                        <span>域名 <CopyValue value={tunnel.hostname} label="域名" /></span>
                      )}
                      {tunnel.nodeName && (
                        <span>{[tunnel.providerName, tunnel.nodeName].filter(Boolean).join(' · ')}</span>
                      )}
                      {tunnel.proxyProtocol && <span>Proxy Protocol v2</span>}
                      {optionBadges.map((badge, index) => <span key={`${badge}-${index}`}>{badge}</span>)}
                    </span>
                  )}
                  {tunnel.description && (
                    <Text size={200} className="tunnel-card-desc">{tunnel.description}</Text>
                  )}
                </div>

                {error && <Text size={200} className="tunnel-error tunnel-card-error" role="status">{error}</Text>}

                <div className="tunnel-card-footer">
                  <div className="tunnel-card-rule">
                    {tunnel.nodeMode === 'manual' ? (
                      <Field label="普通创建" orientation="horizontal" size="small" className="tunnel-rule">
                        <Text size={200}>
                          {[tunnel.providerName, tunnel.nodeName || tunnel.nodeId].filter(Boolean).join(' · ') || '已选择节点'}
                        </Text>
                      </Field>
                    ) : tunnel.nodeMode === 'match' || tunnel.remotePortMode === 'match' ? (
                      <Field label="节点来源" orientation="horizontal" size="small" className="tunnel-rule">
                        <Text size={200}>跟随指定隧道</Text>
                      </Field>
                    ) : (
                      <Field label="调度规则" orientation="horizontal" size="small" className="tunnel-rule">
                        <Select
                          size="small"
                          aria-label={`${tunnel.name} 的调度规则`}
                          value={tunnel.ruleId ?? ''}
                          disabled={busy || !rules.data}
                          onChange={(_, data) => void apply(tunnel, 'rule', () => api.tunnels.updateRule(tunnel.id, data.value))}
                        >
                          <option value="">自动选择</option>
                          {tunnel.ruleId && !rules.data?.some((rule) => rule.id === tunnel.ruleId) && (
                            <option value={tunnel.ruleId}>{tunnel.ruleName}</option>
                          )}
                          {rules.data?.map((rule) => <option key={rule.id} value={rule.id}>{rule.name}</option>)}
                        </Select>
                      </Field>
                    )}
                    <Tooltip content="程序启动时自动启动此隧道（同一时间只启动一个受管隧道组）" relationship="description">
                      <Checkbox
                        checked={tunnel.autoStart}
                        disabled={busy}
                        label="自启动"
                        aria-label={`设置 ${tunnel.name} 自启动`}
                        onChange={(_, data) => void apply(
                          tunnel,
                          'autoStart',
                          () => api.tunnels.setAutoStart(tunnel.id, data.checked === true),
                        )}
                      />
                    </Tooltip>
                  </div>

                  <div className="tunnel-card-actions">
                    <Tooltip content="编辑隧道" relationship="description">
                      <Button appearance="subtle" icon={<EditRegular />} aria-label={`编辑 ${tunnel.name}`} disabled={busy}
                        onClick={() => editTunnel(tunnel)} />
                    </Tooltip>
                    {(tunnel.status === 'running' || tunnel.status === 'starting' || pending === 'restart') && (
                      leader && leader.nodeMode !== 'manual' ? (
                        <Menu>
                          <MenuTrigger disableButtonEnhancement>
                            {(props) => (
                              <SplitButton
                                disabled={busy}
                                primaryActionButton={{ onClick: () => restart('current'), 'aria-label': `重启 ${tunnel.name}` }}
                                menuButton={{ ...props, 'aria-label': `${tunnel.name} 的重启方式` }}
                              >重启</SplitButton>
                            )}
                          </MenuTrigger>
                          <MenuPopover>
                            <MenuList>
                              <MenuItem icon={<ArrowClockwiseRegular />} onClick={() => restart('current')}>原地重启</MenuItem>
                              <MenuItem icon={<ArrowRoutingRegular />} onClick={() => restart('reselect')}>重新优选并重启</MenuItem>
                            </MenuList>
                          </MenuPopover>
                        </Menu>
                      ) : (
                        <Button disabled={busy} aria-label={`重启 ${tunnel.name}`} onClick={() => restart('current')}>重启</Button>
                      )
                    )}
                    <Button
                      appearance={enabled ? 'secondary' : 'primary'}
                      icon={enabled ? <StopRegular /> : <PlayRegular />}
                      disabled={busy}
                      aria-label={`${enabled ? '停止' : '启动'} ${tunnel.name}`}
                      onClick={() => void (enabled
                        ? apply(tunnel, 'stop', () => api.tunnels.stop(tunnel.id))
                        : apply(tunnel, 'start', () => api.tunnels.start(tunnel.id)))}
                    >
                      {enabled ? '停止' : '启动'}
                    </Button>
                    <Tooltip content="删除隧道" relationship="description">
                      <Button appearance="subtle" icon={<DeleteRegular />} aria-label={`删除 ${tunnel.name}`}
                        disabled={busy} onClick={() => requestDelete(tunnel)} />
                    </Tooltip>
                  </div>
                </div>
              </li>
            )
          })}
        </ul>
      )}

      {providers.data && providers.data.length > 0 && (
        <ExistingRemoteTunnels
          providers={providers.data}
          process={process.data}
          active={active}
          onProcessReload={process.reload}
          onProcessUpdate={(status) => process.setData(status)}
        />
      )}

      {active && detail && (
        <TunnelDetailDrawer
          key={detail.id}
          tunnel={detail}
          pending={action?.id === detail.id ? action.type : undefined}
          busy={busy}
          onClose={() => setDetail(null)}
          onEdit={() => editTunnel(detail)}
          onStart={() => { void apply(detail, 'start', () => api.tunnels.start(detail.id)) }}
          onStop={() => { void apply(detail, 'stop', () => api.tunnels.stop(detail.id)) }}
          onDelete={() => requestDelete(detail)}
        />
      )}

      {active && dialogOpen && domains.data && (
        <AddTunnelDialog domains={domains.data} providers={providers.data ?? []} rules={rules.data} tunnel={editing} onClose={() => { setDialogOpen(false); setEditing(undefined) }} onOpenRules={onOpenRules && (() => {
          setDialogOpen(false)
          setEditing(undefined)
          onOpenRules()
        })} onSaved={(saved) => {
          tunnels.setData((current) => current?.some((item) => item.id === saved.id)
            ? current.map((item) => item.id === saved.id ? saved : item)
            : [saved, ...(current ?? [])])
          tunnels.reload()
          setDialogOpen(false)
          setEditing(undefined)
        }} />
      )}
      {active && deleting && (
        <Dialog open onOpenChange={(_, data) => {
          if (!data.open && action?.type !== 'delete') setDeleting(null)
        }}>
          <DialogSurface>
            <DialogBody>
              <DialogTitle>删除隧道「{deleting.name}」</DialogTitle>
              <DialogContent>
                删除会停止隧道、取消自动恢复，并清除服务商上的对应隧道。
                {deleteError && <MessageBar intent="error"><MessageBarBody>{deleteError}</MessageBarBody></MessageBar>}
              </DialogContent>
              <DialogActions>
                <Button disabled={action?.type === 'delete'} onClick={() => setDeleting(null)}>取消</Button>
                <Button appearance="primary" icon={<DeleteRegular />} disabled={Boolean(action)}
                  onClick={() => void remove(deleting)}>{action?.type === 'delete' ? '正在删除…' : '确认删除'}</Button>
              </DialogActions>
            </DialogBody>
          </DialogSurface>
        </Dialog>
      )}
    </section>
  )
}
