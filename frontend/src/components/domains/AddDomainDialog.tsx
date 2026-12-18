import { useState } from 'react'
import type { FormEvent } from 'react'
import {
  Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Input, MessageBar, MessageBarBody, Select, Switch,
} from '@fluentui/react-components'
import { DismissRegular, ShieldCheckmarkRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type {
  DomainCredentials, DomainPermissionReport, DomainProvider, DomainZone, FrpcDomain,
} from '../../api/types'
import { isValidDomain, normalizeDomain } from '../../utils/domain'
import { DNSProviderMark, DNSProviderPicker } from './DNSProviderPicker'
import { dnsProviders } from './dnsProviders'
import { PermissionCheckList } from './PermissionCheckList'

interface AddDomainDialogProps {
  domain?: FrpcDomain
  initialProvider?: DomainProvider
  onClose: () => void
  onSaved: (domain: FrpcDomain) => void
}

export function AddDomainDialog(props: AddDomainDialogProps) {
  const [selected, setSelected] = useState(props.domain?.provider ?? props.initialProvider)
  const [saving, setSaving] = useState(false)
  const title = props.domain ? '编辑域名' : selected ? '添加域名' : '选择 DNS 服务商'
  return (
    <Dialog open onOpenChange={(_, data) => {
      if (!data.open && !saving) props.onClose()
    }}>
      <DialogSurface className="dns-dialog">
        <DialogBody>
          <DialogTitle action={
            <Button type="button" appearance="subtle" icon={<DismissRegular />} aria-label="关闭"
              disabled={saving} onClick={props.onClose} />
          }>{title}</DialogTitle>
          {selected ? (
            <DomainForm {...props} kind={selected} saving={saving} setSaving={setSaving}
              onChoose={() => setSelected(undefined)} />
          ) : (
            <DialogContent><DNSProviderPicker onSelect={setSelected} /></DialogContent>
          )}
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}

type FormProps = AddDomainDialogProps & {
  kind: DomainProvider
  saving: boolean
  setSaving: (value: boolean) => void
  onChoose: () => void
}

function DomainForm({ kind, domain, onClose, onChoose, onSaved, saving, setSaving }: FormProps) {
  const provider = dnsProviders[kind]
  const [name, setName] = useState(domain?.name ?? '')
  const [zoneId, setZoneId] = useState(domain?.zoneId ?? '')
  const [credentialId, setId] = useState('')
  const [secret, setSecret] = useState('')
  const [replace, setReplace] = useState(!domain)
  const [autoSwitch, setAutoSwitch] = useState(domain?.autoSwitch ?? true)
  const [dnsProxied, setProxied] = useState(domain?.dnsProxied ?? false)
  const [zones, setZones] = useState<DomainZone[]>()
  const [report, setReport] = useState<DomainPermissionReport>()
  const [pending, setPending] = useState<'read' | 'verify'>()
  const [error, setError] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const busy = saving || Boolean(pending)
  const zoneLabel = provider.zoneLabel
  const normalized = normalizeDomain(name)
  const validName = isValidDomain(normalized)
  const validId = !provider.idLabel || (kind === 'dnspod' ? /^[1-9]\d*$/.test(credentialId.trim()) : !!credentialId.trim())
  const hasCredentials = !replace || (validId && !!secret.trim())
  const credentials: DomainCredentials = {}
  if (replace) {
    if (kind === 'cloudflare') credentials.apiToken = secret.trim()
    else {
      credentials.credentialId = credentialId.trim()
      credentials.credentialSecret = secret.trim()
    }
  }

  function invalidate(clearList = false) {
    setReport(undefined)
    setError('')
    if (clearList) setZones(undefined)
  }

  function chooseZone(zone: DomainZone) {
    setName(zone.name)
    setZoneId(zoneLabel ? zone.id : '')
    invalidate()
  }

  async function check(action: 'read' | 'verify') {
    if (busy || !hasCredentials) return
    invalidate(action === 'read')
    setPending(action)
    const access = { provider: kind, domainId: domain?.id, ...credentials }
    try {
      if (action === 'read') {
        const list = await api.domains.zones(access)
        const available = domain ? list.filter((zone) => zone.name === domain.name) : list
        setZones(available)
        if (available.length === 1 && (!normalized || normalized === available[0].name)) chooseZone(available[0])
      } else {
        setReport(await api.domains.verify({ ...access, name: normalized, zoneId: zoneId.trim() }))
      }
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setPending(undefined)
    }
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setSubmitted(true)
    if (busy || !validName || !hasCredentials) return
    setSaving(true)
    setError('')
    try {
      const settings = { ...credentials, zoneId: zoneId.trim(), autoSwitch, dnsProxied }
      const saved = domain
        ? await api.domains.update(domain.id, settings)
        : await api.domains.create({ ...settings, name: normalized, provider: kind })
      onSaved(saved)
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <DialogContent>
        <form id="dns-form" className="dns-form" onSubmit={save} noValidate>
          <div className="dns-provider-heading">
            <DNSProviderMark kind={kind} />
            <span className="dns-identity"><strong>{provider.name}</strong><span>{provider.service}</span></span>
            {!domain && <Button type="button" appearance="transparent" disabled={busy} onClick={onChoose}>切换服务商</Button>}
          </div>
          <section>
            <div className="dns-credential-actions">
              <h3>{domain && !replace ? '已保存访问凭据' : '访问凭据'}</h3>
              {domain && (
                <Button type="button" appearance="transparent" size="small" disabled={busy} onClick={() => {
                  setReplace(!replace)
                  setId('')
                  setSecret('')
                  invalidate(true)
                }}>{replace ? '使用原凭据' : '更换凭据'}</Button>
              )}
            </div>
            {replace && (
              <>
                <div className="dns-fields">
                  {provider.idLabel && (
                    <Field label={provider.idLabel} required validationMessage={submitted && !validId
                      ? kind === 'dnspod' ? '请填写数字 ID' : `请填写 ${provider.idLabel}` : undefined}>
                      <Input value={credentialId} autoComplete="off" spellCheck={false} disabled={busy}
                        onChange={(_, data) => { setId(data.value); invalidate(true) }} />
                    </Field>
                  )}
                  <Field label={provider.secretLabel} required
                    validationMessage={submitted && !secret.trim() ? `请填写 ${provider.secretLabel}` : undefined}>
                    <Input type="password" autoComplete="new-password" value={secret} disabled={busy}
                      onChange={(_, data) => { setSecret(data.value); invalidate(true) }} />
                  </Field>
                </div>
                <span className="dns-note">{provider.hint}</span>
              </>
            )}
          </section>
          <section>
            <div className="dns-credential-actions">
              <h3>托管区域</h3>
              <Button type="button" appearance="transparent" size="small" disabled={busy || !hasCredentials}
                onClick={() => void check('read')}>
                {pending === 'read' ? '正在读取…' : kind === 'esa' ? '读取站点' : '读取域名'}
              </Button>
            </div>
            {zones && (zones.length ? (
              <Select aria-label="选择托管区域" disabled={busy}
                value={zones.find((z) => z.name === normalized && (!zoneLabel || z.id === zoneId))?.id ?? ''}
                onChange={(_, data) => {
                  const zone = zones.find((z) => z.id === data.value)
                  if (zone) chooseZone(zone)
                }}>
                <option value="" disabled>选择域名（共 {zones.length} 个）</option>
                {zones.map((z) => <option key={z.id} value={z.id}>{z.name}{zoneLabel && ` · ${z.id}`}</option>)}
              </Select>
            ) : <span className="dns-note" role="status">当前账号下没有可用的匹配区域。</span>)}
            <div className="dns-fields">
              <Field label="域名" required validationMessage={submitted && !validName ? '请输入有效域名，例如 example.com' : undefined}>
                <Input value={name} placeholder="example.com" readOnly={Boolean(domain)} autoComplete="off"
                  disabled={busy} spellCheck={false} onChange={(_, data) => {
                    setName(data.value)
                    if (zones?.some((z) => z.id === zoneId)) setZoneId('')
                    invalidate()
                  }} />
              </Field>
              {zoneLabel && (
                <Field label={`${zoneLabel}（可选）`}>
                  <Input value={zoneId} placeholder="留空按域名查找" autoComplete="off" spellCheck={false}
                    disabled={busy} onChange={(_, data) => { setZoneId(data.value); invalidate() }} />
                </Field>
              )}
            </div>
          </section>
          <div className="dns-switches">
            <Switch label="自动同步 DNS" checked={autoSwitch} disabled={busy} onChange={(_, data) => setAutoSwitch(data.checked)} />
            {provider.proxyLabel && autoSwitch && (
              <Switch label={provider.proxyLabel} checked={dnsProxied} disabled={busy} onChange={(_, data) => setProxied(data.checked)} />
            )}
          </div>
          {report && <div className="dns-report"><PermissionCheckList report={report} /></div>}
          {error && <MessageBar intent="error"><MessageBarBody>{error}</MessageBarBody></MessageBar>}
        </form>
      </DialogContent>
      <DialogActions fluid>
        <Button type="button" appearance="subtle" disabled={busy || !hasCredentials || !(validName || (kind === 'cloudflare' && zoneId.trim()))}
          icon={<ShieldCheckmarkRegular />} onClick={() => void check('verify')}>
          {pending === 'verify' ? '检查中…' : '检查权限'}
        </Button>
        <Button type="button" onClick={onClose} disabled={saving}>取消</Button>
        <Button appearance="primary" type="submit" form="dns-form" disabled={busy}>{saving ? '保存中…' : '保存'}</Button>
      </DialogActions>
    </>
  )
}
