import { useState, type FormEvent } from 'react'
import {
  Tab, TabList, Avatar, Badge, Button, Checkbox, Dialog, DialogActions, DialogBody, DialogContent,
  DialogSurface, DialogTitle, Field, Input, MessageBar, MessageBarBody, Spinner, Switch,
} from '@fluentui/react-components'
import { AddRegular, EditRegular, DeleteRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type { ConsoleUser } from '../api/types'
import { LoginSecurityPanel } from '../components/LoginSecurityPanel'
import { PageHeader } from '../components/PageHeader'
import { useRemoteData } from '../hooks/useRemoteData'
import type { AppView } from '../navigation'

const scopes: Record<Exclude<AppView, 'users'>, string> = {
  dashboard: '仪表盘', tunnels: '隧道管理', rules: '规则管理', status: '服务状态',
  selections: '优选结果', providers: '服务商账户', frp: 'frpc 依赖下载', domains: '域名管理',
  records: '解析记录', notifications: '推送渠道', logs: '日志', settings: '设置',
}
const options = Object.entries(scopes)

function AccountDialog({ user, self, close }: {
  user?: ConsoleUser
  self: boolean
  close: (saved?: boolean) => void
}) {
  const [username, setUsername] = useState(user?.username ?? '')
  const [password, setPassword] = useState('')
  const [disabled, setDisabled] = useState(user?.disabled ?? false)
  const [admin, setAdmin] = useState(user?.admin ?? false)
  const [selected, setSelected] = useState<string[]>(user?.scopes ?? [])
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (busy) return
    setBusy(true)
    try {
      await api.users.save({ username, password, disabled, admin, scopes: admin ? [] : selected }, user?.id)
      close(true)
      if (self) window.dispatchEvent(new Event('session-expired'))
    } catch (err) { setError(getErrorMessage(err)) }
    finally { setBusy(false) }
  }
  return (
    <Dialog open onOpenChange={(_, data) => { if (!data.open && !busy) close() }}>
      <DialogSurface className="user-surface">
        <form onSubmit={submit}>
          <DialogBody>
            <DialogTitle>{user ? '编辑控制台账户' : '添加控制台账户'}</DialogTitle>
            <DialogContent>
              <div className="user-editor">
                <Field label="用户名" required>
                  <Input autoComplete="off" required maxLength={48} value={username} onChange={(_, v) => setUsername(v.value)} />
                </Field>
                <Field label={user ? '重置密码' : '密码'} required={!user} hint="至少 10 个字符，最多 72 字节。">
                  <Input type="password" autoComplete="new-password" value={password} required={!user}
                    placeholder={user ? '留空则保留原密码' : ''} onChange={(_, v) => setPassword(v.value)} />
                </Field>
                <div className="user-actions">
                  <Switch checked={!disabled} disabled={self} label="启用账户" onChange={(_, v) => setDisabled(!v.checked)} />
                  <Switch checked={admin} disabled={self} label="管理员" onChange={(_, v) => setAdmin(v.checked)} />
                </div>
                {admin ? <MessageBar intent="warning"><MessageBarBody>管理员可以访问所有功能，包括创建账户和分配权限。</MessageBarBody></MessageBar> : (
                  <fieldset className="user-scopes">
                    <legend>作用域 · 已选 {selected.length} 项</legend>
                    <p>勾选后可查看并操作该模块内的全部共享资源。设置包含控制台更新和重启权限。</p>
                    <div>
                      {options.map(([key, label]) => (
                        <Checkbox key={key} label={label} checked={selected.includes(key)}
                          onChange={(_, v) => setSelected(v.checked ? [...selected, key] : selected.filter(k => k !== key))} />
                      ))}
                    </div>
                  </fieldset>
                )}
                {user && <span>{self ? '保存后需要重新登录。' : '保存后，该账户已登录的会话将失效。'}</span>}
                {error && <MessageBar intent="error"><MessageBarBody>{error}</MessageBarBody></MessageBar>}
              </div>
            </DialogContent>
            <DialogActions>
              <Button disabled={busy} onClick={() => close()}>取消</Button>
              <Button appearance="primary" type="submit" disabled={busy || (!admin && !selected.length)}>保存</Button>
            </DialogActions>
          </DialogBody>
        </form>
      </DialogSurface>
    </Dialog>
  )
}

export function UsersPage({ current }: { current: ConsoleUser }) {
  const [security, setSecurity] = useState(false)
  const { data, error, reload } = useRemoteData(api.users.list)
  const [editing, setEditing] = useState<ConsoleUser | 'new'>()
  const [failure, setFailure] = useState('')
  async function remove(user: ConsoleUser) {
    if (!window.confirm(`确定删除控制台账户「${user.username}」？该账户将立即退出，已配置的隧道和服务商账户会保留。`)) return
    try {
      await api.users.remove(user.id)
      setFailure('')
      reload()
    } catch (err) { setFailure(getErrorMessage(err)) }
  }
  return (
    <section className="users-page">
      <PageHeader title="控制台账户" description="管理登录此控制台的人员和作用域。服务商账户、隧道等资源由获授权的人员共享。"
        actions={!security && <Button appearance="primary" icon={<AddRegular />} onClick={() => setEditing('new')}>添加账户</Button>} />
      <TabList selectedValue={security ? 'security' : 'users'} onTabSelect={(_, item) => setSecurity(item.value === 'security')}>
        <Tab value="users">账户与权限</Tab>
        <Tab value="security">登录风控</Tab>
      </TabList>
      {security ? <LoginSecurityPanel /> : <>
      {(error || failure) && <MessageBar intent="error"><MessageBarBody>{error || failure}</MessageBarBody></MessageBar>}
      {!data && !error && <Spinner />}
      {data?.map(user => (
        <article className="user-row" key={user.id}>
          <Avatar name={user.username} color="colorful" size={40} />
          <div className="user-info">
            <div className="user-actions">
              <strong>{user.username}</strong>
              <Badge appearance="tint" color={user.admin ? 'brand' : 'subtle'}>{user.admin ? '管理员' : '普通账户'}</Badge>
              {user.disabled && <Badge color="warning">已禁用</Badge>}
              {current.id === user.id && <Badge appearance="outline">当前账户</Badge>}
            </div>
            <span>{user.admin ? '所有功能及账户管理' : options.filter(([key]) => user.scopes.includes(key)).map(([, label]) => label).join('、')}</span>
          </div>
          <div className="user-actions">
            <Button icon={<EditRegular />} onClick={() => setEditing(user)}>编辑</Button>
            <Button icon={<DeleteRegular />} disabled={current.id === user.id} onClick={() => void remove(user)}>删除</Button>
          </div>
        </article>
      ))}
      </>}
      {editing && <AccountDialog user={editing === 'new' ? undefined : editing}
        self={editing !== 'new' && current.id === editing.id} close={saved => { setEditing(undefined); if (saved) reload() }} />}
    </section>
  )
}
