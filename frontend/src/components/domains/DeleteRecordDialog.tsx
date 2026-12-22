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
import type { DnsRecord, DomainOption } from '../../api/types'

const useStyles = makeStyles({
  content: {
    display: 'grid',
    gap: tokens.spacingVerticalM,
    color: tokens.colorNeutralForeground2,
  },
  record: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
    padding: tokens.spacingVerticalS,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  name: {
    fontFamily: 'ui-monospace, Consolas, "Cascadia Mono", monospace',
    fontWeight: tokens.fontWeightSemibold,
    overflowWrap: 'anywhere',
  },
})

interface DeleteRecordDialogProps {
  domain: DomainOption
  record: DnsRecord
  onClose: () => void
  onDeleted: (record: DnsRecord) => void
}

export function DeleteRecordDialog({
  domain,
  record,
  onClose,
  onDeleted,
}: DeleteRecordDialogProps) {
  const classes = useStyles()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function remove() {
    if (busy) {
      return
    }
    setBusy(true)
    setError('')
    try {
      await api.domains.removeRecord(domain.id, record.id)
      onDeleted(record)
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
          <DialogTitle>删除解析记录「{record.name}」</DialogTitle>
          <DialogContent className={classes.content}>
            <div className={classes.record}>
              <Badge appearance="outline" color="informative">{record.type}</Badge>
              <span className={classes.name}>{record.name}</span>
              <span>→</span>
              <span className={classes.name}>{record.content}</span>
            </div>
            <span>
              {record.managed
                ? '该记录由本软件创建，不能在此删除；请前往隧道管理停止或删除对应隧道。'
                : '删除后将从 DNS 服务商永久移除，无法恢复。'}
            </span>
            {error && (
              <MessageBar intent="error">
                <MessageBarBody>{error}</MessageBarBody>
              </MessageBar>
            )}
          </DialogContent>
          <DialogActions>
            <Button disabled={busy} onClick={onClose}>取消</Button>
            <Button
              appearance="primary"
              icon={<DeleteRegular />}
              disabled={busy || record.managed}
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
