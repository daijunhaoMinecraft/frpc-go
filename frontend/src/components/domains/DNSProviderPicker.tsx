import {
  ChevronRightRegular, CloudFilled, CloudLinkRegular, CloudSyncRegular, DatabaseRegular,
  GlobeRegular, ShieldGlobeRegular,
} from '@fluentui/react-icons'
import type { DomainProvider } from '../../api/types'
import { dnsKinds, dnsProviders } from './dnsProviders'

const icons = {
  cloudflare: CloudFilled, aliyun: CloudLinkRegular, tencent: CloudSyncRegular,
  huawei: DatabaseRegular, dnspod: GlobeRegular, esa: ShieldGlobeRegular,
}

export function DNSProviderMark({ kind }: { kind: DomainProvider }) {
  const Icon = icons[kind]
  return <span className="dns-mark" data-kind={kind} aria-hidden="true"><Icon /></span>
}

export function DNSProviderPicker({ onSelect }: { onSelect: (kind: DomainProvider) => void }) {
  return (
    <div className="dns-picker" role="group" aria-label="选择 DNS 服务商">
      {dnsKinds.map((kind) => (
        <button type="button" key={kind} onClick={() => onSelect(kind)}>
          <DNSProviderMark kind={kind} />
          <span className="dns-identity">
            <strong>{dnsProviders[kind].name}</strong>
            <span>{dnsProviders[kind].service}</span>
          </span>
          <ChevronRightRegular aria-hidden="true" />
        </button>
      ))}
    </div>
  )
}
