import { useCallback, useEffect, useRef, useState } from 'react'

import {
  Badge,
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
  Text,
  Tooltip,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  DeleteRegular,
  PlayRegular,
  StopRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type {
  FrpProvider,
  ProcessStatus,
  RemoteTunnel,
} from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'
import { publishProcessStatus } from '../../utils/processStatusEvents'
import { useAppNotify } from '../notifications/appNotification'

const useStyles = makeStyles({
  section: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
  },
  heading: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
  },
  headingTitle: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
    minWidth: 0,
  },
  hint: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  groups: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
  },
  group: {
    display: 'flex',
    flexDirection: 'column',
    overflow: 'hidden',
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusLarge,
    backgroundColor: tokens.colorNeutralBackground1,
  },
  groupHeader: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: tokens.spacingHorizontalS,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    backgroundColor: tokens.colorNeutralBackground2,
    borderBottom: `1px solid ${tokens.colorNeutralStroke3}`,
  },
  account: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
    minWidth: 0,
  },
  accountName: {
    fontWeight: tokens.fontWeightSemibold,
    overflowWrap: 'anywhere',
  },
  headerActions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  row: {
    display: 'grid',
    gridTemplateColumns: 'auto minmax(0, 1fr) auto',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    ':not(:last-child)': {
      borderBottom: `1px solid ${tokens.colorNeutralStroke3}`,
    },
    ':hover': {
      backgroundColor: tokens.colorNeutralBackground2,
    },
  },
  selectedRow: {
    backgroundColor: tokens.colorNeutralBackground2,
  },
  info: {
    display: 'flex',
    flexDirection: 'column',
    gap: '3px',
    minWidth: 0,
  },
  titleRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  name: {
    fontWeight: tokens.fontWeightSemibold,
    overflowWrap: 'anywhere',
  },
  protocol: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase100,
    fontWeight: tokens.fontWeightSemibold,
    letterSpacing: '0.04em',
  },
  chain: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'baseline',
    gap: '2px 6px',
    color: tokens.colorNeutralForeground2,
    fontSize: tokens.fontSizeBase200,
    overflowWrap: 'anywhere',
  },
  chainCode: {
    fontFamily: 'ui-monospace, Consolas, "Cascadia Mono", monospace',
    color: tokens.colorNeutralForeground1,
  },
  meta: {
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  actions: {
    display: 'flex',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  empty: {
    padding: `${tokens.spacingVerticalM} ${tokens.spacingHorizontalM}`,
    color: tokens.colorNeutralForeground3,
    fontSize: tokens.fontSizeBase200,
  },
  center: {
    display: 'flex',
    justifyContent: 'center',
    padding: tokens.spacingVerticalL,
  },
  error: {
    color: tokens.colorPaletteRedForeground1,
    overflowWrap: 'anywhere',
  },
  batchError: {
    padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    borderBottom: `1px solid ${tokens.colorNeutralStroke3}`,
  },
})

function remoteTunnelLabel(tunnel: RemoteTunnel) {
  return tunnel.displayName?.trim() || tunnel.name
}

interface ExistingRemoteTunnelsProps {
  providers: FrpProvider[]
  process: ProcessStatus | null
  active: boolean
  onProcessReload: () => void
  onProcessUpdate: (status: ProcessStatus) => void
}

/**
 * 服务商原有隧道：按账号分组展示，排除本软件创建的受管隧道。
 * 与上方本软件创建的隧道分开展示，只支持启动、停止和删除。
 */
export function ExistingRemoteTunnels({
  providers,
  process,
  active,
  onProcessReload,
  onProcessUpdate,
}: ExistingRemoteTunnelsProps) {
  const classes = useStyles()
  const catalog = useRemoteData(api.catalog.list)
  const [refreshKey, setRefreshKey] = useState(0)
  const refresh = () => {
    setRefreshKey((current) => current + 1)
    onProcessReload()
  }

  return (
    <section className={classes.section} aria-label="服务商原有隧道">
      <div className={classes.heading}>
        <div className={classes.headingTitle}>
          <Text as="span" size={400} weight="semibold">服务商原有隧道</Text>
          <Badge appearance="outline" color="informative" size="small">原有隧道</Badge>
          <Text size={200} className={classes.hint}>
            已排除本软件创建的隧道，仅支持启动、停止和删除
          </Text>
        </div>
        <Button
          appearance="subtle"
          size="small"
          icon={<ArrowClockwiseRegular aria-hidden="true" />}
          onClick={refresh}
        >
          刷新
        </Button>
      </div>

      <div className={classes.groups}>
        {providers.map((provider) => (
          <RemoteTunnelAccount
            key={provider.id}
            provider={provider}
            kindName={catalog.data?.find((item) => item.kind === provider.kind)?.name ?? provider.kind}
            process={process}
            active={active}
            refreshKey={refreshKey}
            onProcessReload={onProcessReload}
            onProcessUpdate={onProcessUpdate}
          />
        ))}
      </div>
    </section>
  )
}

function RemoteTunnelAccount({
  provider,
  kindName,
  process,
  active,
  refreshKey,
  onProcessReload,
  onProcessUpdate,
}: {
  provider: FrpProvider
  kindName: string
  process: ProcessStatus | null
  active: boolean
  refreshKey: number
  onProcessReload: () => void
  onProcessUpdate: (status: ProcessStatus) => void
}) {
  const classes = useStyles()
  const notify = useAppNotify()
  const loadTunnels = useCallback(
    () => api.providers.tunnels(provider.id),
    [provider.id],
  )
  const tunnels = useRemoteData(loadTunnels)
  const [action, setAction] = useState<{
    id: string
    type: 'start' | 'stop' | 'delete'
  } | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [batchAction, setBatchAction] = useState<'start' | 'stop' | null>(null)
  const [batchError, setBatchError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<{
    id: string
    message: string
  } | null>(null)
  const [deleting, setDeleting] = useState<RemoteTunnel | null>(null)
  const [deleteError, setDeleteError] = useState<string | null>(null)

  const lastRefreshKey = useRef(refreshKey)
  const wasActive = useRef(active)
  const { reload: reloadTunnels } = tunnels

  useEffect(() => {
    if (lastRefreshKey.current === refreshKey) {
      return
    }
    lastRefreshKey.current = refreshKey
    reloadTunnels()
  }, [refreshKey, reloadTunnels])

  useEffect(() => {
    if (active && !wasActive.current) {
      reloadTunnels()
    }
    wasActive.current = active
  }, [active, reloadTunnels])

  useEffect(() => {
    if (!tunnels.data) {
      return
    }
    const valid = new Set(tunnels.data.map((item) => item.id))
    setSelected((current) => {
      const next = new Set([...current].filter((id) => valid.has(id)))
      return next.size === current.size ? current : next
    })
  }, [tunnels.data])

  if (!active && deleting) {
    setDeleting(null)
    setDeleteError(null)
  }

  const list = tunnels.data ?? []
  const processRunning = process?.running === true
  const busy = Boolean(action) || Boolean(batchAction)
  const isRunning = (tunnel: RemoteTunnel) =>
    processRunning &&
    (process?.runs?.length
      ? process.runs.some(
          (run) =>
            run.providerId === provider.id && run.tunnelIds.includes(tunnel.id),
        )
      : process?.providerId === provider.id &&
        process.tunnelIds.includes(tunnel.id))
  const selectedIds = list.filter((tunnel) => selected.has(tunnel.id)).map((tunnel) => tunnel.id)
  const runningSelected = list
    .filter((tunnel) => selected.has(tunnel.id) && isRunning(tunnel))
    .map((tunnel) => tunnel.id)
  const stoppedSelected = list
    .filter((tunnel) => selected.has(tunnel.id) && !isRunning(tunnel))
    .map((tunnel) => tunnel.id)
  const allSelected = list.length > 0 && selectedIds.length === list.length
  const someSelected = selectedIds.length > 0 && !allSelected

  function toggleSelection(id: string, checked: boolean) {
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
    setSelected(checked ? new Set(list.map((tunnel) => tunnel.id)) : new Set())
  }

  async function runBatch(type: 'start' | 'stop') {
    if (busy) {
      return
    }
    const ids = type === 'start' ? stoppedSelected : runningSelected
    if (ids.length === 0) {
      return
    }
    setBatchAction(type)
    setBatchError(null)
    setActionError(null)
    try {
      const next = type === 'start'
        ? await api.providers.batchStartTunnels(provider.id, ids)
        : await api.providers.batchStopTunnels(provider.id, ids)
      onProcessUpdate(next)
      publishProcessStatus(next)
    } catch (error) {
      const message = getErrorMessage(error)
      setBatchError(message)
      if (type === 'start') {
        notify({
          intent: 'error',
          title: '原有隧道批量启动失败',
          message,
          dedupeKey: `existing-batch-failed:${provider.id}:${message}`,
          timeout: 12000,
        })
      }
    } finally {
      reloadTunnels()
      onProcessReload()
      setBatchAction(null)
    }
  }

  async function toggle(tunnel: RemoteTunnel) {
    if (busy) {
      return
    }
    const type = isRunning(tunnel) ? 'stop' : 'start'
    setAction({ id: tunnel.id, type })
    setActionError(null)
    try {
      const next = type === 'start'
        ? await api.providers.startTunnel(provider.id, tunnel.id)
        : await api.providers.stopTunnel(provider.id, tunnel.id)
      onProcessUpdate(next)
      publishProcessStatus(next)
    } catch (error) {
      const message = getErrorMessage(error)
      setActionError({ id: tunnel.id, message })
      if (type === 'start') {
        notify({
          intent: 'error',
          title: `原有隧道「${remoteTunnelLabel(tunnel)}」启动失败`,
          message,
          dedupeKey: `existing-failed:${provider.id}:${tunnel.id}:${message}`,
          timeout: 12000,
        })
      }
    } finally {
      reloadTunnels()
      onProcessReload()
      setAction(null)
    }
  }

  async function remove(tunnel: RemoteTunnel) {
    if (busy) {
      return
    }
    setAction({ id: tunnel.id, type: 'delete' })
    setDeleteError(null)
    try {
      await api.providers.deleteTunnel(provider.id, tunnel.id)
      setDeleting(null)
    } catch (error) {
      setDeleteError(getErrorMessage(error))
    } finally {
      reloadTunnels()
      onProcessReload()
      setAction(null)
    }
  }

  return (
    <>
      <section className={classes.group} aria-label={`${kindName} ${provider.accountName || provider.name} 原有隧道`}>
        <div className={classes.groupHeader}>
          <div className={classes.account}>
            {list.length > 0 ? (
              <Checkbox
                checked={someSelected ? 'mixed' : allSelected}
                disabled={busy}
                label="全选"
                aria-label={`全选 ${provider.accountName || provider.name} 的原有隧道`}
                onChange={(_, data) => toggleAll(data.checked === true)}
              />
            ) : null}
            <Text className={classes.accountName}>{provider.accountName || provider.name}</Text>
            <Badge appearance="tint" color="informative" size="small">{kindName}</Badge>
          </div>
          <div className={classes.headerActions}>
            <Text size={200} className={classes.hint}>
              {tunnels.loading ? '正在读取…' : `共 ${list.length} 条原有隧道`}
            </Text>
            {list.length > 0 ? (
              <>
                {selectedIds.length > 0 ? (
                  <Text size={200} className={classes.hint}>已选 {selectedIds.length} 条</Text>
                ) : null}
                <Button
                  appearance="secondary"
                  size="small"
                  icon={<PlayRegular />}
                  disabled={busy || stoppedSelected.length === 0}
                  onClick={() => void runBatch('start')}
                >
                  {batchAction === 'start' ? '启动中…' : '启动所选'}
                </Button>
                <Button
                  appearance="secondary"
                  size="small"
                  icon={<StopRegular />}
                  disabled={busy || runningSelected.length === 0}
                  onClick={() => void runBatch('stop')}
                >
                  {batchAction === 'stop' ? '停止中…' : '停止所选'}
                </Button>
              </>
            ) : null}
          </div>
        </div>

        {batchError ? (
          <div className={classes.batchError}>
            <Text size={200} className={classes.error} role="status">{batchError}</Text>
          </div>
        ) : null}

        {tunnels.error ? (
          <MessageBar intent="error">
            <MessageBarBody>{tunnels.error}</MessageBarBody>
            <Button size="small" onClick={reloadTunnels}>重试</Button>
          </MessageBar>
        ) : null}

        {tunnels.loading && !tunnels.data ? (
          <div className={classes.center}>
            <Spinner label="正在读取原有隧道" />
          </div>
        ) : list.length === 0 && !tunnels.error ? (
          <Text className={classes.empty}>此账号没有原有隧道。</Text>
        ) : list.length > 0 ? (
          list.map((tunnel) => {
            const running = isRunning(tunnel)
            const pending = action?.id === tunnel.id ? action.type : undefined
            const error = actionError?.id === tunnel.id ? actionError.message : null
            return (
              <div
                key={tunnel.id}
                className={`${classes.row} ${selected.has(tunnel.id) ? classes.selectedRow : ''}`}
              >
                <Checkbox
                  checked={selected.has(tunnel.id)}
                  disabled={busy}
                  aria-label={`选择原有隧道 ${remoteTunnelLabel(tunnel)}`}
                  onChange={(_, data) => toggleSelection(tunnel.id, data.checked === true)}
                />
                <div className={classes.info}>
                  <div className={classes.titleRow}>
                    <Badge appearance="outline" color="informative" size="small">原有</Badge>
                    <Text className={classes.name}>{remoteTunnelLabel(tunnel)}</Text>
                    <span className={classes.protocol}>{tunnel.type.toUpperCase()}</span>
                    {running ? (
                      <Badge appearance="tint" color="success">
                        {process?.state === 'starting' ? '启动中' : '运行中'}
                      </Badge>
                    ) : !tunnel.enabled ? (
                      <Badge appearance="tint" color="warning">已停用</Badge>
                    ) : (
                      <Badge appearance="tint" color={tunnel.online ? 'success' : 'subtle'}>
                        {tunnel.online ? '在线' : '离线'}
                      </Badge>
                    )}
                  </div>
                  <div className={classes.chain}>
                    <code className={classes.chainCode}>{tunnel.localAddress || '—'}</code>
                    {tunnel.remoteAddress ? (
                      <>
                        <span aria-hidden="true">→</span>
                        <code className={classes.chainCode}>{tunnel.remoteAddress}</code>
                      </>
                    ) : null}
                  </div>
                  {tunnel.node ? (
                    <Text className={classes.meta}>节点 {tunnel.node}</Text>
                  ) : null}
                  {error ? (
                    <Text size={200} className={classes.error} role="status">{error}</Text>
                  ) : null}
                </div>

                <div className={classes.actions}>
                  <Button
                    appearance={running ? 'secondary' : 'primary'}
                    size="small"
                    icon={running ? <StopRegular /> : <PlayRegular />}
                    disabled={busy}
                    aria-label={`${running ? '停止' : '启动'}原有隧道 ${remoteTunnelLabel(tunnel)}`}
                    onClick={() => void toggle(tunnel)}
                  >
                    {pending === 'start'
                      ? '启动中…'
                      : pending === 'stop'
                        ? '停止中…'
                        : running ? '停止' : '启动'}
                  </Button>
                  <Tooltip content="删除原有隧道" relationship="description">
                    <Button
                      appearance="subtle"
                      size="small"
                      icon={<DeleteRegular />}
                      disabled={busy}
                      aria-label={`删除原有隧道 ${remoteTunnelLabel(tunnel)}`}
                      onClick={() => {
                        setDeleteError(null)
                        setDeleting(tunnel)
                      }}
                    />
                  </Tooltip>
                </div>
              </div>
            )
          })
        ) : null}
      </section>

      {active && deleting ? (
        <Dialog
          open
          onOpenChange={(_, data) => {
            if (!data.open && action?.type !== 'delete') {
              setDeleting(null)
              setDeleteError(null)
            }
          }}
        >
          <DialogSurface>
            <DialogBody>
              <DialogTitle>删除原有隧道「{remoteTunnelLabel(deleting)}」</DialogTitle>
              <DialogContent>
                删除会停止并永久移除服务商上的该隧道，无法恢复。
                {deleteError ? (
                  <MessageBar intent="error">
                    <MessageBarBody>{deleteError}</MessageBarBody>
                  </MessageBar>
                ) : null}
              </DialogContent>
              <DialogActions>
                <Button
                  disabled={busy}
                  onClick={() => {
                    setDeleting(null)
                    setDeleteError(null)
                  }}
                >
                  取消
                </Button>
                <Button
                  appearance="primary"
                  icon={<DeleteRegular />}
                  disabled={busy}
                  onClick={() => void remove(deleting)}
                >
                  {action?.type === 'delete' ? '正在删除…' : '确认删除'}
                </Button>
              </DialogActions>
            </DialogBody>
          </DialogSurface>
        </Dialog>
      ) : null}
    </>
  )
}
