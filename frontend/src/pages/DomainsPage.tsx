import { useEffect, useRef, useState } from 'react'
import { Badge, Button, MessageBar, MessageBarBody, Spinner } from '@fluentui/react-components'
import {
  AddRegular, ArrowRoutingRegular, DeleteRegular, EditRegular, ShieldCheckmarkRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { DomainPermissionReport, DomainProvider, FrpcDomain, TunnelOption } from '../api/types'
import { PageHeader } from '../components/PageHeader'
import { AddDomainDialog } from '../components/domains/AddDomainDialog'
import { DeleteDomainDialog } from '../components/domains/DeleteDomainDialog'
import { DNSProviderMark, DNSProviderPicker } from '../components/domains/DNSProviderPicker'
import { dnsProviders } from '../components/domains/dnsProviders'
import { PermissionCheckList } from '../components/domains/PermissionCheckList'
import { summarizePermission } from '../components/domains/permissionMeta'
import { useRemoteData } from '../hooks/useRemoteData'
import { formatDateTime } from '../utils/date'
import '../styles/domains.css'

interface CardProps {
  domain: FrpcDomain
  tunnels: TunnelOption[] | undefined
  onEdit: () => void
  onDelete: () => void
}

function DomainCard({ domain, tunnels, onEdit, onDelete }: CardProps) {
  const [checking, setChecking] = useState(false)
  const [report, setReport] = useState<DomainPermissionReport>()
  const [error, setError] = useState('')
  const provider = dnsProviders[domain.provider]
  const summary = summarizePermission(report)

  async function verify() {
    if (checking) return
    setReport(undefined)
    setError('')
    setChecking(true)
    try {
      setReport(await api.domains.verify({ domainId: domain.id }))
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setChecking(false)
    }
  }

  return (
    <li className="dns-card">
      <header>
        <DNSProviderMark kind={domain.provider} />
        <div className="dns-identity"><h2>{domain.name}</h2><span>{provider.name} · {provider.service}</span></div>
        <Badge appearance="tint" color={domain.autoSwitch ? 'success' : 'subtle'}>
          {domain.autoSwitch ? '自动同步' : '手动管理'}
        </Badge>
      </header>
      <dl>
        <div><dt>解析方式</dt><dd>{domain.autoSwitch && domain.dnsProxied ? provider.proxyLabel : '仅 DNS'}</dd></div>
        {provider.zoneLabel && <div><dt>{provider.zoneLabel}</dt><dd>{domain.zoneId || '按域名查找'}</dd></div>}
        <div><dt>添加时间</dt><dd>{formatDateTime(domain.createdAt)}</dd></div>
        <div>
          <dt>关联隧道</dt>
          <dd>{tunnels ? tunnels.length === 0 ? '暂无' : tunnels.map((tunnel) => (
            <span className="dns-tunnel" key={tunnel.id}><ArrowRoutingRegular />{tunnel.name}</span>
          )) : '待获取'}</dd>
        </div>
      </dl>
      {report && (
        <details className="dns-report" open>
          <summary>
            <Badge appearance="tint" color={summary.color}>{summary.label}</Badge>
            <span className="dns-note">{formatDateTime(report.checkedAt)}</span>
          </summary>
          <PermissionCheckList report={report} />
        </details>
      )}
      {error && <MessageBar intent="error"><MessageBarBody>{error}</MessageBarBody></MessageBar>}
      <footer>
        <Button appearance="subtle" icon={<ShieldCheckmarkRegular />} onClick={verify} disabled={checking}>
          {checking ? '正在检查…' : '检查权限'}
        </Button>
        <Button appearance="subtle" icon={<EditRegular />} aria-label={`编辑 ${domain.name}`}
          disabled={checking} onClick={onEdit}>编辑</Button>
        <Button appearance="subtle" icon={<DeleteRegular />} title="删除域名" aria-label={`删除 ${domain.name}`}
          disabled={checking} onClick={onDelete} />
      </footer>
    </li>
  )
}

type DialogState =
  | { action: 'add'; provider?: DomainProvider }
  | { action: 'edit' | 'delete'; domain: FrpcDomain }

export function DomainsPage({ active }: { active: boolean }) {
  const { data, error, loading, reload, setData } = useRemoteData(api.domains.list)
  const tunnels = useRemoteData(api.options.tunnels)
  const { reload: reloadTunnels } = tunnels
  const wasActive = useRef(active)
  const [dialog, setDialog] = useState<DialogState>()
  const [notice, setNotice] = useState('')
  const [lastEdit, setLastEdit] = useState({ id: '', revision: 0 })
  if (!active && dialog) setDialog(undefined)

  useEffect(() => {
    if (active && !wasActive.current) reloadTunnels()
    wasActive.current = active
  }, [active, reloadTunnels])

  const byDomain = new Map<string, TunnelOption[]>()
  for (const tunnel of tunnels.data ?? []) {
    if (!tunnel.domainId) continue
    const group = byDomain.get(tunnel.domainId) ?? []
    group.push(tunnel)
    byDomain.set(tunnel.domainId, group)
  }

  function saved(domain: FrpcDomain) {
    if (dialog?.action === 'edit') {
      setData((current) => current?.map((item) => item.id === domain.id ? domain : item) ?? null)
      // 即使只轮换密钥，重新挂载该卡片以丢弃旧凭据的权限报告。
      setLastEdit((prev) => ({ id: domain.id, revision: prev.revision + 1 }))
      setNotice(`已更新 ${domain.name}`)
    } else {
      setData((current) => [domain, ...(current ?? [])])
      setNotice(`已添加 ${domain.name}`)
    }
    setDialog(undefined)
  }

  function deleted(domain: FrpcDomain) {
    setDialog(undefined)
    setData((current) => current?.filter((item) => item.id !== domain.id) ?? null)
    setNotice(`已删除 ${domain.name}`)
  }

  return (
    <section className="domains-page">
      <PageHeader title="域名管理" actions={data && data.length > 0 && (
        <Button appearance="primary" icon={<AddRegular />} onClick={() => setDialog({ action: 'add' })}>添加域名</Button>
      )} />
      {notice && <MessageBar intent="success"><MessageBarBody>{notice}</MessageBarBody>
        <Button appearance="transparent" size="small" onClick={() => setNotice('')}>关闭</Button>
      </MessageBar>}
      {(error || tunnels.error) && (
        <MessageBar intent="error">
          <MessageBarBody>{error || tunnels.error}</MessageBarBody>
          <Button size="small" onClick={() => { if (error) reload(); if (tunnels.error) reloadTunnels() }}>重试</Button>
        </MessageBar>
      )}
      {loading && !data && <Spinner label="正在读取域名" />}
      {data && data.length === 0 && (
        <section className="dns-start">
          <h2>选择 DNS 服务商</h2>
          <p>添加托管域名后，可在 HTTP 和 HTTPS 隧道启动或切换节点时自动更新解析。</p>
          <DNSProviderPicker onSelect={(provider) => setDialog({ action: 'add', provider })} />
        </section>
      )}
      {data && data.length > 0 && (
        <ul className="dns-cards">
          {data.map((domain) => (
            <DomainCard key={lastEdit.id === domain.id ? `${domain.id}-${lastEdit.revision}` : domain.id}
              domain={domain} tunnels={tunnels.data ? byDomain.get(domain.id) ?? [] : undefined}
              onEdit={() => setDialog({ action: 'edit', domain })}
              onDelete={() => setDialog({ action: 'delete', domain })} />
          ))}
        </ul>
      )}
      {active && dialog && (dialog.action === 'delete' ? (
        <DeleteDomainDialog domain={dialog.domain} tunnels={byDomain.get(dialog.domain.id) ?? []}
          onClose={() => setDialog(undefined)} onDeleted={() => deleted(dialog.domain)} />
      ) : (
        <AddDomainDialog initialProvider={dialog.action === 'add' ? dialog.provider : undefined}
          domain={dialog.action === 'edit' ? dialog.domain : undefined} onClose={() => setDialog(undefined)} onSaved={saved} />
      ))}
    </section>
  )
}
