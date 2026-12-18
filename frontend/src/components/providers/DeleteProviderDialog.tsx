import { useState } from 'react'

import {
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
import type { FrpProvider } from '../../api/types'

const useStyles = makeStyles({
  content: {
    display: 'grid',
    gap: tokens.spacingVerticalM,
    color: tokens.colorNeutralForeground2,
  },
})

interface DeleteProviderDialogProps {
  provider: FrpProvider
  onClose: () => void
  onDeleted: () => void
}

/** 删除本地服务商账户。远端隧道和共用的 frpc 核心不随账户删除。 */
export function DeleteProviderDialog({
  provider,
  onClose,
  onDeleted,
}: DeleteProviderDialogProps) {
  const classes = useStyles()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const name = provider.accountName || provider.name

  const remove = async () => {
    if (busy) {
      return
    }
    setBusy(true)
    setError(null)
    try {
      await api.providers.remove(provider.id)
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
          <DialogTitle>删除服务商账户「{name}」</DialogTitle>
          <DialogContent className={classes.content}>
            <span>
              删除会从本地数据库移除该账户和凭据，并清理规则中属于该账户的节点、
              解除本地隧道与该账户的远程绑定。服务商上的远程隧道和已下载的 frpc
              核心不会被删除。
            </span>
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
              disabled={busy}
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
