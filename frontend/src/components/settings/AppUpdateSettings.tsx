import { Button, Field, MessageBar, MessageBarBody, Spinner, Switch } from '@fluentui/react-components'
import { ArrowSyncRegular } from '@fluentui/react-icons'

import type { AppUpdate } from '../../hooks/useAppUpdate'

export function AppUpdateSettings({ update }: { update: AppUpdate }) {
  const { status, busy, error, installing } = update
  return (
    <section className="settings-panel">
      <h2><ArrowSyncRegular />控制台更新</h2>
      {status && (
        <>
          <div className="app-update-summary" aria-live="polite">
            <strong>当前版本 v{status.current}</strong>
            {installing ? <Spinner size="tiny" label="正在更新，完成后将自动重启…" />
              : status.phase === 'checking' ? <Spinner size="tiny" label="正在检查 GitHub…" />
              : status.available ? <span>发现新版本 v{status.latest}</span>
              : status.latest && <span>已是最新版本</span>}
            {status.checkedAt && <small>上次检查于 {new Date(status.checkedAt).toLocaleString()}</small>}
          </div>
          <Field hint="启动后及每 6 小时检查一次正式版。关闭时弹窗提醒，开启后将在定期检查时自动安装并重启，运行中的隧道会中断。">
            <Switch label="自动更新" checked={status.autoUpdate} disabled={busy || (!!status.manualReason && !status.autoUpdate)}
              onChange={(_, data) => update.toggle(data.checked)} />
          </Field>
          {status.manualReason && <MessageBar layout="multiline">
            <MessageBarBody>{status.manualReason}</MessageBarBody>
          </MessageBar>}
        </>
      )}
      {error && <MessageBar intent="error" layout="multiline"><MessageBarBody>{error}</MessageBarBody></MessageBar>}
      <div className="settings-form-actions">
        <Button disabled={busy} onClick={update.check}>检查更新</Button>
        {status?.available && (
          <Button appearance="primary" disabled={busy} onClick={update.show}>查看更新</Button>
        )}
      </div>
    </section>
  )
}
