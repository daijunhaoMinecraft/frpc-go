import { useState } from 'react'
import {
  Button,
  Field,
  Input,
  MessageBar,
  MessageBarBody,
  Select,
  Spinner,
} from '@fluentui/react-components'
import { SaveRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { Settings } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'

const servers = [
  { value: '', label: '系统默认' },
  { value: '223.5.5.5', label: '阿里 DNS · 223.5.5.5' },
  { value: '119.29.29.29', label: '腾讯 DNSPod · 119.29.29.29' },
  { value: '1.1.1.1', label: 'Cloudflare · 1.1.1.1' },
  { value: '8.8.8.8', label: 'Google · 8.8.8.8' },
]

function serverOption(server: string) {
  return servers.some(({ value }) => value === server) ? server : 'custom'
}

export function DNSCheckSettings() {
  const { data, error, reload } = useRemoteData(api.settings.get)
  if (error) {
    return (
      <MessageBar intent="error">
        <MessageBarBody>{error}</MessageBarBody>
        <Button size="small" onClick={reload}>重试</Button>
      </MessageBar>
    )
  }
  return data ? <DNSCheckForm initial={data} /> : <Spinner label="正在读取设置" />
}

function DNSCheckForm({ initial }: { initial: Settings }) {
  const [saved, setSaved] = useState(initial)
  const [option, setOption] = useState(serverOption(initial.dnsCheckServer))
  const [custom, setCustom] = useState(option === 'custom' ? initial.dnsCheckServer : '')
  const [seconds, setSeconds] = useState(String(initial.dnsCheckIntervalSeconds))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState(false)
  const server = option === 'custom' ? custom.trim() : option
  const interval = Number(seconds)
  const valid = Number.isInteger(interval) && interval >= 1 && interval <= 86400
  const changed = server !== saved.dnsCheckServer || interval !== saved.dnsCheckIntervalSeconds
  const disabled = busy || !changed || !valid || (option === 'custom' && !server)

  async function save() {
    if (disabled) return
    setBusy(true)
    try {
      const next = await api.settings.setDNSCheck(server, interval)
      setSaved(next)
      setOption(serverOption(next.dnsCheckServer))
      setSeconds(String(next.dnsCheckIntervalSeconds))
      setCustom(next.dnsCheckServer)
      setSuccess(true)
      setError('')
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="settings-form"
      onChange={() => { setError(''); setSuccess(false) }}
      onSubmit={(event) => { event.preventDefault(); void save() }}
    >
      <div className="dns-check-fields">
        <Field label="DNS 检查服务器" hint="用于核对 HTTP/HTTPS 域名解析，不会更改系统 DNS。">
          <Select value={option} disabled={busy} onChange={(_, data) => setOption(data.value)}>
            {servers.map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
            <option value="custom">自定义服务器</option>
          </Select>
        </Field>
        <Field label="检查间隔" hint="默认每 60 秒检查一次。" validationMessage={valid ? undefined : '请输入 1–86400 之间的整数'}>
          <Input type="number" contentAfter="秒" min={1} max={86400} step={1} required
            disabled={busy} value={seconds} onChange={(_, data) => setSeconds(data.value)} />
        </Field>
      </div>
      {option === 'custom' && (
        <Field label="自定义服务器地址" required hint="支持 IPv4 或 IPv6，默认端口为 53。指定端口时可填写 192.0.2.1:5353 或 [2001:db8::1]:5353。">
          <Input required value={custom} disabled={busy} placeholder="输入 DNS 服务器 IP 地址"
            onChange={(_, data) => setCustom(data.value)} />
        </Field>
      )}
      <div className="settings-form-actions">
        <Button type="submit" appearance="primary" icon={<SaveRegular />} disabled={disabled}>
          {busy ? '保存中…' : '保存修改'}
        </Button>
      </div>
      {(error || success) && (
        <MessageBar intent={error ? 'error' : 'success'}>
          <MessageBarBody>{error || 'DNS 检查设置已保存。'}</MessageBarBody>
        </MessageBar>
      )}
    </form>
  )
}
