import { useState } from 'react'

import {
  Badge,
  Button,
  Dialog,
  DialogActions,
  DialogBody,
  DialogContent,
  DialogSurface,
  DialogTitle,
  MessageBar,
  MessageBarBody,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { DeleteRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { FrpcDomain, TunnelOption } from '../../api/types'

const useStyles = makeStyles({
  content: {
    display: 'grid',
    gap: tokens.spacingVerticalM,
    color: tokens.colorNeutralForeground2,
  },
  tunnelList: {
    display: 'flex',
    flexWrap: 'wrap',
    gap: tokens.spacingHorizontalXS,
    margin: 0,
    padding: 0,
    listStyle: 'none',
  },
})

interface DeleteDomainDialogProps {
  domain: FrpcDomain
  /** 仍绑定该域名的本地隧道；存在时不允许删除。 */
  tunnels: TunnelOption[]
  onClose: () => void
  onDeleted: () => void
}

/** 仅删除本地域名配置。 */
export function DeleteDomainDialog({
  domain,
  tunnels,
  onClose,
  onDeleted,
}: DeleteDomainDialogProps) {
  const classes = useStyles()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const blocked = tunnels.length > 0

  const remove = async () => {
    if (busy || blocked) {
      return
    }
    setBusy(true)
    setError(null)
    try {
      await api.domains.remove(domain.id)
      onDeleted()
    } catch (failure) {
      setError(getErrorMessage(failure))
      setBusy(false)
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(_, data) => {
        if (!data.open && !busy) {
          onClose()
        }
      }}
    >
      <DialogSurface>
        <DialogBody>
          <DialogTitle>删除域名「{domain.name}」</DialogTitle>
          <DialogContent className={classes.content}>
            <span>
              删除后，本机会移除域名配置和访问凭据，并停止自动同步。服务商处的 DNS 记录会保留。
            </span>
            {blocked ? (
              <MessageBar intent="warning">
                <MessageBarBody>
                  以下隧道仍在使用该域名，请先在「隧道管理」中修改或删除它们：
                  <ul className={classes.tunnelList}>
                    {tunnels.map((tunnel) => (
                      <li key={tunnel.id}>
                        <Badge appearance="outline" color="informative">{tunnel.name}</Badge>
                      </li>
                    ))}
                  </ul>
                </MessageBarBody>
              </MessageBar>
            ) : null}
            {error && (
              <MessageBar intent="error">
                <MessageBarBody>{error}</MessageBarBody>
              </MessageBar>
            )}
          </DialogContent>
          <DialogActions>
            <Button disabled={busy} onClick={onClose}>
              取消
            </Button>
            <Button
              appearance="primary"
              icon={<DeleteRegular aria-hidden="true" />}
              disabled={busy || blocked}
              onClick={() => void remove()}
            >
              {busy ? '正在删除…' : '确认删除'}
            </Button>
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}
