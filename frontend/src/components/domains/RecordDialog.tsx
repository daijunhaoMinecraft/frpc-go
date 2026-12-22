import { useState } from 'react'
import type { FormEvent } from 'react'
import {
  Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Input, MessageBar, MessageBarBody, Select, Switch,
} from '@fluentui/react-components'
import { DismissRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { DnsRecord, DomainOption } from '../../api/types'
import { DNSProviderMark } from './DNSProviderPicker'
import { dnsProviders } from './dnsProviders'

function relativeRecordName(recordName: string, domainName: string): string {
  const name = recordName.toLowerCase().replace(/\.$/, '')
  const domain = domainName.toLowerCase().replace(/\.$/, '')
  if (name === domain) {
    return '@'
  }
  const suffix = `.${domain}`
  return name.endsWith(suffix) ? name.slice(0, -suffix.length) : name
}

interface RecordDialogProps {
  domain: DomainOption
  record?: DnsRecord
  onClose: () => void
  onSaved: (record: DnsRecord) => void
}

/** 新增或编辑手动解析记录；仅支持单值的 A、AAAA、CNAME。 */
export function RecordDialog({ domain, record, onClose, onSaved }: RecordDialogProps) {
  const provider = dnsProviders[domain.provider]
  const types = domain.provider === 'esa' ? ['A', 'CNAME'] : ['A', 'AAAA', 'CNAME']
  const [name, setName] = useState(record ? relativeRecordName(record.name, domain.name) : '')
  const [type, setType] = useState(record?.editable ? record.type : 'A')
  const [content, setContent] = useState(record?.content ?? '')
  const [proxied, setProxied] = useState(record?.proxied ?? false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [submitted, setSubmitted] = useState(false)

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setSubmitted(true)
    if (busy || !content.trim()) {
      return
    }
    setBusy(true)
    setError('')
    try {
      const input = {
        name: name.trim(),
        type,
        content: content.trim(),
        proxied: provider.proxyLabel ? proxied : false,
      }
      const saved = record
        ? await api.domains.updateRecord(domain.id, record.id, input)
        : await api.domains.createRecord(domain.id, input)
      onSaved(saved)
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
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
      <DialogSurface className="dns-dialog">
        <DialogBody>
          <DialogTitle action={
            <Button
              type="button"
              appearance="subtle"
              icon={<DismissRegular />}
              aria-label="关闭"
              disabled={busy}
              onClick={onClose}
            />
          }>
            {record ? '编辑解析记录' : '添加解析记录'}
          </DialogTitle>
          <DialogContent>
            <form id="dns-record-form" className="dns-form record-form" onSubmit={save} noValidate>
              <div className="dns-provider-heading">
                <DNSProviderMark kind={domain.provider} />
                <span className="dns-identity">
                  <strong>{domain.name}</strong>
                  <span>{provider.name} · {provider.service}</span>
                </span>
              </div>
              {record?.managed ? (
                <MessageBar intent="info">
                  <MessageBarBody>
                    该记录由隧道自动同步维护；修改后，隧道下次启动或切换节点时可能重新同步。
                  </MessageBarBody>
                </MessageBar>
              ) : null}
              <div className="dns-fields">
                <Field label="主机记录">
                  <Input
                    value={name}
                    placeholder="@ 或 app"
                    autoComplete="off"
                    spellCheck={false}
                    disabled={busy}
                    onChange={(_, data) => setName(data.value)}
                  />
                </Field>
                <Field label="记录类型">
                  <Select
                    value={type}
                    disabled={busy}
                    onChange={(_, data) => setType(data.value)}
                  >
                    {types.map((item) => <option key={item} value={item}>{item}</option>)}
                  </Select>
                </Field>
                <Field
                  label="记录值"
                  required
                  className="record-value-field"
                  validationMessage={submitted && !content.trim() ? '请填写记录值' : undefined}
                >
                  <Input
                    value={content}
                    placeholder={type === 'A' ? '192.0.2.1' : type === 'AAAA' ? '2001:db8::1' : 'target.example.com'}
                    autoComplete="off"
                    spellCheck={false}
                    disabled={busy}
                    onChange={(_, data) => setContent(data.value)}
                  />
                </Field>
              </div>
              <span className="dns-note">
                主机记录留空或填写 @ 表示根域名；也可以填写相对名称或完整域名。
              </span>
              {provider.proxyLabel && (
                <div className="dns-switches">
                  <Switch
                    label={provider.proxyLabel}
                    checked={proxied}
                    disabled={busy}
                    onChange={(_, data) => setProxied(data.checked)}
                  />
                </div>
              )}
              {error && <MessageBar intent="error"><MessageBarBody>{error}</MessageBarBody></MessageBar>}
            </form>
          </DialogContent>
          <DialogActions fluid>
            <Button type="button" onClick={onClose} disabled={busy}>取消</Button>
            <Button appearance="primary" type="submit" form="dns-record-form" disabled={busy}>
              {busy ? '保存中…' : '保存'}
            </Button>
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}
