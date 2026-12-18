import type { DomainProvider } from '../../api/types'

interface ProviderInfo {
  name: string
  service: string
  idLabel?: string
  secretLabel: string
  zoneLabel?: string
  proxyLabel?: string
  hint: string
}

export const dnsProviders: Record<DomainProvider, ProviderInfo> = {
  cloudflare: {
    name: 'Cloudflare', service: 'DNS 与 CDN',
    secretLabel: 'API Token', zoneLabel: 'Zone ID', proxyLabel: 'Cloudflare 代理',
    hint: '需要 DNS Edit 权限。留空 Zone ID 时还需 Zone Read 权限。',
  },
  aliyun: {
    name: '阿里云', service: '云解析 DNS',
    idLabel: 'AccessKey ID', secretLabel: 'AccessKey Secret',
    hint: '需要查询、新增、修改解析记录和设置记录备注的权限。',
  },
  tencent: {
    name: '腾讯云', service: 'DNSPod API 3.0',
    idLabel: 'SecretId', secretLabel: 'SecretKey',
    hint: '使用腾讯云 API 密钥，需要 DNSPod 查询、新增和修改记录权限。',
  },
  huawei: {
    name: '华为云', service: '公网 DNS',
    idLabel: 'Access Key ID (AK)', secretLabel: 'Secret Access Key (SK)', zoneLabel: 'Zone ID',
    hint: '使用公网 DNS 的 AK 和 SK，需要读取和修改记录集的权限。',
  },
  dnspod: {
    name: 'DNSPod', service: '传统 Token API',
    idLabel: 'Token ID', secretLabel: 'Token',
    hint: '传统 API 仅支持主账号。使用 DNSPod 生成的数字 ID 和 Token。',
  },
  esa: {
    name: '阿里云 ESA', service: '边缘安全加速',
    idLabel: 'AccessKey ID', secretLabel: 'AccessKey Secret', zoneLabel: '站点 ID', proxyLabel: 'ESA 代理',
    hint: '需要站点查询和记录读写权限。节点需提供 IPv4 或域名。CNAME 接入还需在原 DNS 配置外部解析。',
  },
}

export const dnsKinds = Object.keys(dnsProviders) as DomainProvider[]
