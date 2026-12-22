import { useCallback, useEffect, useRef, useState } from 'react'

import {
  Badge, Button, MessageBar, MessageBarBody, Spinner, Text, Tooltip,
} from '@fluentui/react-components'
import {
  AddRegular, ArrowClockwiseRegular, DeleteRegular, EditRegular, GlobeRegular, GlobeSearchRegular,
} from '@fluentui/react-icons'

import { api } from '../api/client'
import type { DnsRecord, DomainOption } from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { DeleteRecordDialog } from '../components/domains/DeleteRecordDialog'
import { DNSProviderMark } from '../components/domains/DNSProviderPicker'
import { dnsProviders } from '../components/domains/dnsProviders'
import { RecordDialog } from '../components/domains/RecordDialog'
import { useRemoteData } from '../hooks/useRemoteData'
import '../styles/domains.css'
import '../styles/records.css'

type DialogState =
  | { kind: 'add'; domain: DomainOption }
  | { kind: 'edit'; domain: DomainOption; record: DnsRecord }
  | { kind: 'delete'; domain: DomainOption; record: DnsRecord }

function DomainRecordsSection({
  domain,
  active,
  refreshKey,
  onAdd,
  onEdit,
  onDelete,
}: {
  domain: DomainOption
  active: boolean
  refreshKey: number
  onAdd: (domain: DomainOption) => void
  onEdit: (domain: DomainOption, record: DnsRecord) => void
  onDelete: (domain: DomainOption, record: DnsRecord) => void
}) {
  const loadRecords = useCallback(() => api.domains.records(domain.id), [domain.id])
  const { data, error, loading, reload } = useRemoteData(loadRecords)
  const lastRefreshKey = useRef(refreshKey)
  const wasActive = useRef(active)
  const provider = dnsProviders[domain.provider]

  useEffect(() => {
    if (lastRefreshKey.current === refreshKey) {
      return
    }
    lastRefreshKey.current = refreshKey
    reload()
  }, [refreshKey, reload])

  useEffect(() => {
    if (active && !wasActive.current) {
      reload()
    }
    wasActive.current = active
  }, [active, reload])

  const records = [...(data ?? [])].sort((first, second) =>
    Number(second.managed) - Number(first.managed))
  const synced = records.filter((record) => record.managed).length

  return (
    <section className="record-group" aria-label={`${domain.name} 解析记录`}>
      <header className="record-group-header">
        <div className="record-domain">
          <DNSProviderMark kind={domain.provider} />
          <div className="dns-identity">
            <h2>{domain.name}</h2>
            <span>{provider.name} · {provider.service}</span>
          </div>
        </div>
        <div className="record-domain-tools">
          {data && (
            <Text size={200} className="dns-note">
              共 {records.length} 条{synced > 0 ? ` · 自动同步 ${synced}` : ''}
            </Text>
          )}
          <Badge appearance="tint" color={domain.autoSwitch ? 'success' : 'subtle'}>
            {domain.autoSwitch ? '自动同步开启' : '自动同步关闭'}
          </Badge>
          <Button
            size="small"
            appearance="primary"
            icon={<AddRegular />}
            onClick={() => onAdd(domain)}
          >
            添加记录
          </Button>
        </div>
      </header>

      {error ? (
        <MessageBar intent="error">
          <MessageBarBody>{error}</MessageBarBody>
          <Button size="small" onClick={reload}>重试</Button>
        </MessageBar>
      ) : null}

      {loading && !data ? (
        <div className="record-center">
          <Spinner size="small" label="正在读取解析记录" />
        </div>
      ) : records.length === 0 && !error ? (
        <div className="record-empty">该域名暂无解析记录。</div>
      ) : records.length > 0 ? (
        <ul className="record-list">
          {records.map((record) => (
            <li key={record.id} className="record-row">
              <div className="record-main">
                <div className="record-heading">
                  <Badge appearance="outline" color="informative">{record.type}</Badge>
                  <code className="record-name">{record.name}</code>
                  <Badge appearance="tint" color={record.managed ? 'brand' : 'subtle'}>
                    {record.managed ? '自动同步' : '手动'}
                  </Badge>
                  {record.proxied && (
                    <Badge appearance="tint" color="warning">已代理</Badge>
                  )}
                </div>
                <code className="record-content">{record.content}</code>
              </div>
              <div className="record-actions">
                <Tooltip
                  content={record.editable
                    ? '编辑解析记录'
                    : '仅支持编辑单值的 A/AAAA/CNAME 记录'}
                  relationship="description"
                >
                  <Button
                    size="small"
                    appearance="subtle"
                    icon={<EditRegular />}
                    disabled={!record.editable}
                    aria-label={`编辑解析记录 ${record.name}`}
                    onClick={() => onEdit(domain, record)}
                  />
                </Tooltip>
                <Tooltip
                  content={record.managed
                    ? '该解析由本软件创建，请前往隧道管理删除或停止对应隧道'
                    : '删除解析记录'}
                  relationship="description"
                >
                  <span
                    className="record-action-wrap"
                    title={record.managed
                      ? '该解析由本软件创建，请前往隧道管理删除或停止对应隧道'
                      : undefined}
                  >
                    <Button
                      size="small"
                      appearance="subtle"
                      icon={<DeleteRegular />}
                      disabled={record.managed}
                      aria-label={`删除解析记录 ${record.name}`}
                      onClick={() => onDelete(domain, record)}
                    />
                  </span>
                </Tooltip>
              </div>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

export function DnsRecordsPage({
  active,
  onOpenDomains,
}: {
  active: boolean
  onOpenDomains?: () => void
}) {
  const domains = useRemoteData(api.options.domains)
  const [dialog, setDialog] = useState<DialogState>()
  const [refreshKey, setRefreshKey] = useState(0)
  const [notice, setNotice] = useState('')
  const wasActive = useRef(active)
  const { reload: reloadDomains } = domains

  if (!active && dialog) {
    setDialog(undefined)
  }

  useEffect(() => {
    if (active && !wasActive.current) {
      reloadDomains()
      setRefreshKey((current) => current + 1)
    }
    wasActive.current = active
  }, [active, reloadDomains])

  const refresh = () => {
    reloadDomains()
    setRefreshKey((current) => current + 1)
  }

  const saved = (record: DnsRecord) => {
    setDialog(undefined)
    setNotice(`已保存解析记录 ${record.name}`)
    setRefreshKey((current) => current + 1)
  }

  const deleted = (record: DnsRecord) => {
    setDialog(undefined)
    setNotice(`已删除解析记录 ${record.name}`)
    setRefreshKey((current) => current + 1)
  }

  const list = domains.data ?? []

  return (
    <section className="records-page">
      <PageHeader
        title="解析记录"
        description="自动同步解析由本软件隧道维护并置顶，不能在此删除；请在隧道管理中停止或删除对应隧道。"
        actions={
          <>
            {onOpenDomains && <Button appearance="subtle" icon={<GlobeRegular />} onClick={onOpenDomains}>
              域名管理
            </Button>}
            {list.length > 0 && (
              <Button
                appearance="secondary"
                icon={<ArrowClockwiseRegular />}
                onClick={refresh}
              >
                刷新
              </Button>
            )}
          </>
        }
      />

      {notice && (
        <MessageBar intent="success">
          <MessageBarBody>{notice}</MessageBarBody>
          <Button appearance="transparent" size="small" onClick={() => setNotice('')}>关闭</Button>
        </MessageBar>
      )}

      {domains.error && (
        <MessageBar intent="error">
          <MessageBarBody>{domains.error}</MessageBarBody>
          <Button size="small" onClick={reloadDomains}>重试</Button>
        </MessageBar>
      )}

      {domains.loading && !domains.data && <Spinner label="正在读取域名" />}

      {domains.data && list.length === 0 && (
        <EmptyState
          icon={<GlobeSearchRegular />}
          title="还没有托管域名"
          description="先在域名管理中添加 DNS 服务商和域名，即可查看和管理解析记录。"
          action={
            onOpenDomains && <Button icon={<GlobeRegular />} onClick={onOpenDomains}>
              前往域名管理
            </Button>
          }
        />
      )}

      {list.length > 0 && (
        <div className="record-groups">
          {list.map((domain) => (
            <DomainRecordsSection
              key={domain.id}
              domain={domain}
              active={active}
              refreshKey={refreshKey}
              onAdd={(target) => setDialog({ kind: 'add', domain: target })}
              onEdit={(target, record) => setDialog({ kind: 'edit', domain: target, record })}
              onDelete={(target, record) => setDialog({ kind: 'delete', domain: target, record })}
            />
          ))}
        </div>
      )}

      {active && dialog && (dialog.kind === 'delete' ? (
        <DeleteRecordDialog
          domain={dialog.domain}
          record={dialog.record}
          onClose={() => setDialog(undefined)}
          onDeleted={deleted}
        />
      ) : (
        <RecordDialog
          domain={dialog.domain}
          record={dialog.kind === 'edit' ? dialog.record : undefined}
          onClose={() => setDialog(undefined)}
          onSaved={saved}
        />
      ))}
    </section>
  )
}
