import type { TunnelOptions } from '../../api/types'

export function sakuraMuxProfileLabel(profile?: string): string {
  if (!profile) return ''
  if (profile === 'moonlight') return 'Moonlight 串流'
  return profile
}

export function tunnelOptionBadges(options?: TunnelOptions): string[] {
  if (!options) return []
  const badges: string[] = []
  if (options.dataEncrypt) badges.push('数据加密')
  if (options.dataGzip) badges.push('数据压缩')
  if (options.autoTls === 'true') badges.push('自动 TLS')
  else if (options.autoTls) badges.push('TLS 证书')
  if (options.forceHttps) badges.push('强制 HTTPS')
  if (options.autoHttps === 'auto') badges.push('自动 HTTPS')
  else if (options.autoHttps) badges.push('HTTPS 域名证书')
  if (options.accessPassword) badges.push('访问认证')
  if (options.sakuraMuxProfile) badges.push(`Sakura Mux · ${sakuraMuxProfileLabel(options.sakuraMuxProfile)}`)
  return badges
}

export interface TunnelOptionFact {
  label: string
  value: string
}

export function tunnelOptionFacts(options?: TunnelOptions): TunnelOptionFact[] {
  if (!options) return []
  const facts: TunnelOptionFact[] = []
  if (options.dataEncrypt) facts.push({ label: '数据加密', value: '已启用' })
  if (options.dataGzip) facts.push({ label: '数据压缩', value: '已启用' })
  if (options.autoTls) {
    facts.push({ label: '自动 TLS', value: options.autoTls === 'true' ? '开启' : `自定义证书（${options.autoTls}）` })
  }
  if (options.forceHttps) facts.push({ label: '强制 HTTPS', value: '已启用' })
  if (options.custom?.trim()) facts.push({ label: '自定义配置', value: '已配置' })
  if (options.autoHttps) {
    facts.push({ label: '自动 HTTPS', value: options.autoHttps === 'auto' ? '自动' : `域名证书（${options.autoHttps}）` })
  }
  if (options.autoHttpsMode) {
    const labels: Record<string, string> = { http: 'HTTP 反代', passthrough: 'TLS 直通', https: 'HTTPS 反代' }
    facts.push({ label: '自动 HTTPS 模式', value: labels[options.autoHttpsMode] ?? options.autoHttpsMode })
  }
  if (options.autoHttpsPolicy) facts.push({ label: '自动 HTTPS 策略', value: options.autoHttpsPolicy })
  if (options.accessPassword) facts.push({ label: '访问认证', value: '已设置密码' })
  if (options.sakuraForceHttps) facts.push({ label: '强制 HTTPS', value: String(options.sakuraForceHttps) })
  if (options.sakuraMuxProfile) {
    facts.push({ label: '多端口穿透模式', value: sakuraMuxProfileLabel(options.sakuraMuxProfile) })
    if (options.sakuraMuxKey) facts.push({ label: 'Sakura Mux 密码', value: '已设置' })
  }
  if (options.extra?.trim()) facts.push({ label: '额外配置', value: '已配置' })
  return facts
}
