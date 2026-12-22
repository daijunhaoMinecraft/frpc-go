import { useState } from 'react'
import { Badge, Button, MessageBar, MessageBarBody, Spinner } from '@fluentui/react-components'
import { ArrowSyncRegular, ShieldCheckmarkRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import { useRemoteData } from '../hooks/useRemoteData'
import { formatDateTime } from '../utils/date'

export function LoginSecurityPanel() {
  const { data, error, loading, reload } = useRemoteData(api.security.list, 10000)
  const [busy, setBusy] = useState('')
  const [failure, setFailure] = useState('')
  const [blockedOnly, setBlockedOnly] = useState(false)

  async function unban(ip: string) {
    if (!window.confirm(`确定解除 ${ip} 的登录封禁？该地址可以立即重新尝试登录。`)) return
    setBusy(ip)
    setFailure('')
    try { await api.security.unban(ip) }
    catch (err) { setFailure(getErrorMessage(err)) }
    finally { setBusy(''); reload() }
  }

  const now = data ? Date.parse(data.now) : 0
  const records = data?.records ?? []
  const blocked = records.filter(r => Date.parse(r.blockedUntil) > now)
  const visible = blockedOnly ? blocked : records
  return (
    <section className="risk-panel">
      <div className="risk-heading">
        <h2><ShieldCheckmarkRegular />登录风控</h2>
        <Button icon={<ArrowSyncRegular />} disabled={loading} onClick={reload}>刷新</Button>
      </div>
      {data && <p>同一 IP 在 {data.windowMinutes} 分钟内累计失败 {data.limit} 次，暂停登录 {data.blockMinutes} 分钟。
        统计直连地址，最近 7 天内每个地址显示最后一次失败记录。每 10 秒刷新。</p>}
      <div className="user-actions">
        <Button appearance={blockedOnly ? 'subtle' : 'primary'} onClick={() => setBlockedOnly(false)}>全部地址 · {records.length}</Button>
        <Button appearance={blockedOnly ? 'primary' : 'subtle'} onClick={() => setBlockedOnly(true)}>封禁中 · {blocked.length}</Button>
      </div>
      {(error || failure) && <MessageBar intent="error"><MessageBarBody>{error || failure}</MessageBarBody></MessageBar>}
      {!data && loading && <Spinner />}
      {data && !visible.length && <p className="risk-empty">{blockedOnly ? '当前没有被封禁的 IP' : '最近 7 天没有登录失败记录'}</p>}
      {visible.map(r => {
        const active = Date.parse(r.blockedUntil) > now
        const status = active ? '封禁中' : Date.parse(r.releasedAt) > 0 ? '手动解封' :
          Date.parse(r.blockedUntil) > 0 ? '已到期' : '未封禁'
        return (
          <article className="user-row" key={r.ip}>
            <div className="user-info">
              <div className="user-actions">
                <strong>{r.ip}</strong>
                <Badge appearance="tint" color={active ? 'danger' : 'subtle'}>{status}</Badge>
              </div>
              <span>{r.reason} · 当时累计 {r.failures} 次</span>
              <span>最近失败 {formatDateTime(r.lastFailure)}</span>
              {active && <span>自动解封 {formatDateTime(r.blockedUntil)}</span>}
              {Date.parse(r.releasedAt) > 0 && <span>解封时间 {formatDateTime(r.releasedAt)}</span>}
            </div>
            {active && <Button disabled={!!busy} onClick={() => void unban(r.ip)}>立即解封</Button>}
          </article>
        )
      })}
    </section>
  )
}
