import {
  Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Link, MessageBar, MessageBarBody, Spinner,
} from '@fluentui/react-components'

import type { AppUpdate } from '../../hooks/useAppUpdate'

export function AppUpdateDialog({ update }: { update: AppUpdate }) {
  const { status, open, busy, installing, error } = update
  if (!open || !status) return null
  return (
    <Dialog open onOpenChange={(_, data) => { if (!data.open && (!busy || installing)) update.close() }}>
      <DialogSurface>
        <DialogBody>
          <DialogTitle>frpc-go v{status.latest} 可用</DialogTitle>
          <DialogContent>
            <div className="app-update-summary">
              <span>
                当前版本 v{status.current} ·{' '}
                <Link href={`https://github.com/daijunhaoMinecraft/frpc-go/releases/tag/v` + encodeURIComponent(status.latest ?? '')} target="_blank" rel="noopener noreferrer">
                  在 GitHub 查看正式版
                </Link>
              </span>
              {status.notes && <div className="app-update-notes" tabIndex={0}>{status.notes}</div>}
              {status.manualReason
                ? <span>{status.manualReason}</span>
                : <span>将使用「设置 → GitHub 下载」中已保存的下载源。校验通过后会更新程序和网页，保留数据并重启控制台。</span>}
              <MessageBar intent="warning" layout="multiline">
                <MessageBarBody>重启会中断运行中的隧道。请先备份数据，未设置自动启动的隧道需要手动恢复。</MessageBarBody>
              </MessageBar>
              {installing && <Spinner size="small" label="正在更新，重启后将自动刷新…" />}
              {error && <MessageBar intent="error" layout="multiline">
                <MessageBarBody>{error}</MessageBarBody>
              </MessageBar>}
            </div>
          </DialogContent>
          <DialogActions>
            <Button disabled={busy && !installing} onClick={update.close}>{installing ? '后台运行' : '稍后再说'}</Button>
            {!status.manualReason && <Button appearance="primary" disabled={busy} onClick={update.install}>更新并重启</Button>}
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}
