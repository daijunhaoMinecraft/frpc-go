import { useState } from 'react'
import {
  Button, Field, Input, MessageBar, MessageBarBody, Radio, RadioGroup, Select, Spinner,
} from '@fluentui/react-components'
import { SaveRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { Settings } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'

const sources = ['https://gh-proxy.com/', 'https://github.akams.cn/']
const example = 'https://github.com/Lolia-FRP/lolia-frp/releases/download/v0.71.4/LoliaFrp_windows_amd64.zip'

function sourceOption(source: string) {
  return sources.includes(source) ? source : 'custom'
}

export function GitHubDownloadSettings() {
  const { data, error, reload } = useRemoteData(api.settings.get)
  if (error) return (
    <MessageBar intent="error">
      <MessageBarBody>{error}</MessageBarBody>
      <Button size="small" onClick={reload}>重试</Button>
    </MessageBar>
  )
  return data ? <DownloadForm initial={data} /> : <Spinner label="正在读取下载设置" />
}

function DownloadForm({ initial }: { initial: Settings }) {
  const [saved, setSaved] = useState(initial)
  const [mode, setMode] = useState(initial.githubDownloadMode)
  const [option, setOption] = useState(sourceOption(initial.githubDownloadSource))
  const [custom, setCustom] = useState(option === 'custom' ? initial.githubDownloadSource : '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState(false)
  const mirror = mode === 'mirror'
  const prefix = (option === 'custom' ? custom.trim() : option).replace(/\/+$/, '') + '/'
  const source = mirror ? prefix : saved.githubDownloadSource
  const invalid = mirror && (!/^https:\/\/[^/?#\s]+/i.test(prefix) || /[?#\s\\]/.test(prefix))
  const changed = mode !== saved.githubDownloadMode || source !== saved.githubDownloadSource

  async function save() {
    if (busy || invalid || !changed) return
    setBusy(true)
    try {
      const next = await api.settings.setGitHubDownload(mode, source)
      setSaved(next)
      setOption(sourceOption(next.githubDownloadSource))
      if (!sources.includes(next.githubDownloadSource)) setCustom(next.githubDownloadSource)
      setSuccess(true)
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="settings-form" onChange={() => { setSuccess(false); setError('') }}
      onSubmit={(event) => { event.preventDefault(); void save() }}>
      <Field label="GitHub 下载方式" hint="用于 frpc-go 更新包和服务商的 GitHub 客户端下载。版本信息和校验值始终从官方来源获取。">
        <RadioGroup layout="horizontal" value={mode} disabled={busy}
          onChange={(_, data) => setMode(data.value === 'mirror' ? 'mirror' : 'direct')}>
          <Radio value="direct" label="直接下载" />
          <Radio value="mirror" label="通过下载源下载" />
        </RadioGroup>
      </Field>
      {mirror && <>
        <Field label="下载源" hint="下载源会收到完整的 GitHub 下载地址，请选择信任的服务。">
          <Select value={option} disabled={busy} onChange={(_, data) => setOption(data.value)}>
            {sources.map((item) => <option key={item} value={item}>{item}</option>)}
            <option value="custom">自定义下载源</option>
          </Select>
        </Field>
        {option === 'custom' && (
          <Field label="自定义下载源前缀" required validationMessage={invalid ? '请输入有效的 HTTPS 前缀' : undefined}>
            <Input type="url" placeholder="https://mirror.example.com/" required disabled={busy} value={custom}
              onChange={(_, data) => setCustom(data.value)} />
          </Field>
        )}
        {!invalid && <div className="github-download-example">
          <span>下载地址示例</span>
          <code><strong>{prefix}</strong>{example}</code>
        </div>}
      </>}
      <div className="settings-form-actions">
        <Button type="submit" appearance="primary" icon={<SaveRegular />} disabled={busy || invalid || !changed}>
          {busy ? '保存中…' : '保存修改'}
        </Button>
      </div>
      {(error || success) && <MessageBar intent={error ? 'error' : 'success'} layout="multiline">
        <MessageBarBody>{error || '已保存，将在下次下载时生效。'}</MessageBarBody>
      </MessageBar>}
    </form>
  )
}
