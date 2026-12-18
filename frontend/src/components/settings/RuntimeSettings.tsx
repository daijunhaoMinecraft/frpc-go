import { useState } from 'react'

import {
  Button,
  Field,
  MessageBar,
  MessageBarBody,
  Spinner,
  Textarea,
} from '@fluentui/react-components'
import { SaveRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { Settings } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'

export function RuntimeSettings() {
  const { data, error, reload } = useRemoteData(api.settings.get)

  if (error) {
    return (
      <MessageBar intent="error">
        <MessageBarBody>{error}</MessageBarBody>
        <Button size="small" onClick={reload}>
          重试
        </Button>
      </MessageBar>
    )
  }
  if (!data) {
    return <Spinner label="正在读取设置" />
  }

  return <StartupForm initial={data} />
}

function StartupForm({ initial }: { initial: Settings }) {
  const [saved, setSaved] = useState(initial.startupPattern)
  const [pattern, setPattern] = useState(initial.startupPattern)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  async function save(value: string) {
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const settings = await api.settings.setStartupPattern(value)
      setSaved(settings.startupPattern)
      setPattern(settings.startupPattern)
      setNotice('已保存，下次启动 frpc 时生效。')
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="settings-form"
      onSubmit={(event) => {
        event.preventDefault()
        void save(pattern)
      }}
    >
      <Field label="启动成功日志正则" hint="用 Go 正则逐行匹配 frpc 输出，匹配成功后将隧道标记为运行中。">
        <Textarea
          rows={3}
          spellCheck={false}
          className="startup-pattern"
          value={pattern}
          disabled={busy}
          onChange={(_event, data) => {
            setError('')
            setNotice('')
            setPattern(data.value)
          }}
        />
      </Field>
      <div className="settings-form-actions">
        <Button type="button" disabled={busy} onClick={() => void save('')}>
          恢复默认
        </Button>
        <Button type="submit" appearance="primary" icon={<SaveRegular />} disabled={busy || pattern === saved}>
          {busy ? '保存中…' : '保存修改'}
        </Button>
      </div>
      {(error || notice) && (
        <MessageBar intent={error ? 'error' : 'success'}>
          <MessageBarBody>{error || notice}</MessageBarBody>
        </MessageBar>
      )}
    </form>
  )
}
