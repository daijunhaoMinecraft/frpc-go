import { useEffect, useState, type FormEvent } from 'react'
import { Button, Field, Input, MessageBar, MessageBarBody, Spinner } from '@fluentui/react-components'

import App from './App'
import AppRoot from './AppRoot'
import type { LoginCaptcha } from './api/types'
import { api, ApiRequestError, getErrorMessage } from './api/client'
import { AppNotificationProvider } from './components/notifications/AppNotificationProvider'
import { TunnelStatusNotifier } from './components/notifications/TunnelStatusNotifier'
import { useRemoteData } from './hooks/useRemoteData'
import { ThemeProvider } from './theme/ThemeProvider'
import { clearAppLogs } from './utils/appLog'
import './styles/accounts.css'

function SignIn({ setup, refresh }: { setup: boolean; refresh: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [captcha, setCaptcha] = useState<LoginCaptcha>()
  const [captchaError, setCaptchaError] = useState('')
  const [revision, setRevision] = useState(0)
  function reloadCaptcha() {
    setCaptcha(undefined)
    setCaptchaError('')
    setRevision(n => n + 1)
  }
  useEffect(() => {
    if (setup) return
    let active = true
    let timer: number | undefined
    void api.session.captcha().then(challenge => {
      if (!active) return
      setCaptcha(challenge)
      timer = window.setTimeout(reloadCaptcha, challenge.expiresIn * 1000)
    }).catch(err => {
      if (!active) return
      if (err instanceof ApiRequestError && err.code === 'ip_blocked' && err.retryAfter > 0) {
        const until = Date.now() + err.retryAfter * 1000
        const tick = () => {
          const seconds = Math.ceil((until - Date.now()) / 1000)
          if (seconds <= 0) {
            reloadCaptcha()
            return
          }
          setCaptchaError(`该 IP 已被临时封禁，剩余 ${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒。已解封可点击重新获取。`)
          timer = window.setTimeout(tick, 1000)
        }
        setError('')
        tick()
      } else setCaptchaError(getErrorMessage(err))
    })
    return () => { active = false; window.clearTimeout(timer) }
  }, [setup, revision])
  useEffect(() => { document.title = setup ? '创建管理员 · frpc-go' : '登录 · frpc-go' }, [setup])
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || (!setup && !captcha)) return
    const form = new FormData(event.currentTarget)
    const value = (key: string) => String(form.get(key) ?? '')
    if (setup && value('confirm') !== value('password')) {
      setError('两次输入的密码不一致')
      return
    }
    setBusy(true)
    setError('')
    try {
      if (setup) await api.session.setup(value('username'), value('password'), value('code'))
      else if (captcha) await api.session.login(value('username'), value('password'), captcha.id, value('captcha'))
      refresh()
    } catch (err) {
      setError(getErrorMessage(err))
      if (setup) refresh()
      else reloadCaptcha()
    } finally { setBusy(false) }
  }
  return (
    <form className="sign-in" onSubmit={submit}>
      <div className="account-brand"><img src="/favicon.svg" width="42" height="42" alt="" />frpc-go</div>
      <h1>{setup ? '创建首个管理员' : '登录控制台'}</h1>
      {setup && <Field label="初始化码" required hint="请从运行 frpc-go 的终端复制本次启动的初始化码。">
        <Input name="code" autoFocus autoComplete="off" required />
      </Field>}
      <Field label="用户名" required>
        <Input autoFocus={!setup} name="username" autoComplete="username" maxLength={48} required />
      </Field>
      <Field label="密码" required hint={setup ? '至少 10 个字符，最多 72 字节。' : undefined}>
        <Input type="password" name="password" autoComplete={setup ? 'new-password' : 'current-password'} required />
      </Field>
      {setup && <Field label="确认密码" required>
        <Input type="password" name="confirm" autoComplete="new-password" required />
      </Field>}
      {!setup && (
        <div className="login-challenge">
          <Field label="图形验证码" required>
            <Input key={captcha?.id ?? 'pending'} name="captcha" autoComplete="off" inputMode="numeric"
              placeholder="5 位数字" maxLength={5} disabled={!captcha || busy} required />
          </Field>
          <button type="button" className="captcha-image" disabled={busy} onClick={reloadCaptcha}
            aria-label="刷新图形验证码" title="点击换一张">
            {captcha ? <img src={captcha.image} alt="五位数字验证码" /> : captchaError ? '重新获取' : '加载中…'}
          </button>
          <small>点击图片换一张，验证码 2 分钟内有效。</small>
        </div>
      )}
      {(captchaError || error) && <MessageBar intent="error"><MessageBarBody>{captchaError || error}</MessageBarBody></MessageBar>}
      <Button type="submit" size="large" appearance="primary" disabled={busy || (!setup && !captcha)}>
        {busy ? '正在验证…' : setup ? '创建并登录' : '登录'}
      </Button>
    </form>
  )
}

export function SessionRoot() {
  const { data, error, reload, setData } = useRemoteData(api.session.get, 15000)
  const user = data?.user
  useEffect(() => {
    const clear = () => { setData({}); clearAppLogs(); reload() }
    window.addEventListener('session-expired', clear)
    window.addEventListener('focus', reload)
    return () => {
      window.removeEventListener('session-expired', clear)
      window.removeEventListener('focus', reload)
    }
  }, [reload, setData])
  useEffect(() => clearAppLogs(), [user?.id])
  async function logout() {
    try {
      await api.session.logout()
      setData({})
      history.replaceState(null, '', '/')
      reload()
    } catch (err) { window.alert(getErrorMessage(err)) }
  }
  return (
    <ThemeProvider sync={!!user && (user.admin || user.scopes.includes('settings'))}>
      <AppRoot>
        {user ? (
          <AppNotificationProvider key={user.id}>
            {(user.admin || user.scopes.includes('tunnels')) && <TunnelStatusNotifier />}
            <App user={user} onLogout={logout} />
          </AppNotificationProvider>
        ) : (
          <main className="session-screen">
            {data ? <SignIn key={data.setup ? 'setup' : 'login'} setup={!!data.setup} refresh={reload} /> : error
              ? <div role="alert">{error} <Button onClick={reload}>重试</Button></div>
              : <Spinner label="正在连接控制台" />}
          </main>
        )}
      </AppRoot>
    </ThemeProvider>
  )
}
