import { useState } from 'react'
import type { FormEvent } from 'react'
import {
  Button, Checkbox, Combobox, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Input, MessageBar, MessageBarBody, Option, Select, Textarea, makeStyles, tokens,
} from '@fluentui/react-components'
import { ArrowShuffleRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { ProviderOption, DomainOption, RuleOption, LocalPort, Tunnel, TunnelNodeMode, TunnelOptions, TunnelProtocol } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'
import { LiveSelection } from '../selections/LiveSelection'
import { sakuraMuxProfileLabel, tunnelOptionBadges } from './tunnelOptions'

const protocols: TunnelProtocol[] = ['tcp', 'udp', 'http', 'https']
const nodeModeLabels: Record<TunnelNodeMode, string> = {
  manual: '普通创建（选择节点）',
  schedule: '走调度（节点优选）',
  match: '指定隧道的节点',
}

const twoColumns = {
  display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: tokens.spacingHorizontalM, minWidth: 0,
  '@media (max-width: 560px)': { gridTemplateColumns: 'minmax(0, 1fr)' },
} as const

const useStyles = makeStyles({
  portSurface: { width: 'min(680px, calc(100vw - 28px))', maxWidth: '680px', maxHeight: 'calc(100dvh - 28px)', minWidth: 0, overflow: 'hidden' },
  form: { display: 'flex', flexDirection: 'column', flex: '1 1 auto', minHeight: 0 },
  body: { display: 'flex', flexDirection: 'column', flex: '1 1 auto', minHeight: 0, overflow: 'hidden' },
  content: {
    display: 'grid', alignContent: 'start', flex: '1 1 auto', gap: tokens.spacingVerticalL,
    minHeight: 0, gridTemplateColumns: 'minmax(0, 1fr)', overflowY: 'auto', overflowX: 'hidden',
  },
  fields: { display: 'grid', gap: tokens.spacingVerticalM },
  portContent: { width: '100%', maxWidth: '100%', minWidth: 0, overflowX: 'hidden' },
  section: { display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: tokens.spacingVerticalM, minWidth: 0 },
  sectionHeader: { display: 'flex', alignItems: 'center', gap: tokens.spacingHorizontalS, minWidth: 0 },
  sectionTitle: {
    flex: '0 0 auto', fontSize: tokens.fontSizeBase200, fontWeight: tokens.fontWeightSemibold,
    color: tokens.colorNeutralForeground3, letterSpacing: '0.03em',
  },
  sectionDivider: { flex: '1 1 auto', height: '1px', backgroundColor: tokens.colorNeutralStroke3 },
  row: twoColumns,
  endpointRow: {
    display: 'grid', gridTemplateColumns: 'minmax(0, 1.25fr) auto minmax(112px, 0.75fr) auto',
    alignItems: 'center', gap: tokens.spacingHorizontalXS, minWidth: 0,
    '@media (max-width: 560px)': { gridTemplateColumns: 'minmax(0, 1fr) auto minmax(86px, 0.55fr)' },
  },
  endpointColon: { color: tokens.colorNeutralForeground3 },
  endpointButton: { whiteSpace: 'nowrap', '@media (max-width: 560px)': { gridColumn: '1 / -1', justifySelf: 'start' } },
  advancedPanel: {
    display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', border: `1px solid ${tokens.colorNeutralStroke2}`, borderRadius: tokens.borderRadiusMedium,
    overflow: 'hidden', backgroundColor: tokens.colorNeutralBackground1, minWidth: 0,
  },
  advancedToggle: {
    display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: tokens.spacingHorizontalM,
    width: '100%', minWidth: 0, padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
    border: 'none', backgroundColor: tokens.colorNeutralBackground2, color: tokens.colorNeutralForeground1,
    fontFamily: 'inherit', fontSize: tokens.fontSizeBase300, fontWeight: tokens.fontWeightSemibold,
    textAlign: 'left', cursor: 'pointer', ':hover': { backgroundColor: tokens.colorNeutralBackground2Hover },
  },
  advancedSummary: {
    minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
    fontSize: tokens.fontSizeBase200, fontWeight: tokens.fontWeightRegular, color: tokens.colorNeutralForeground3,
  },
  advancedBody: {
    display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: tokens.spacingVerticalM, padding: tokens.spacingHorizontalM,
    borderTop: `1px solid ${tokens.colorNeutralStroke2}`, minWidth: 0,
  },
  target: twoColumns,
  webTarget: twoColumns,
  portSearch: { width: '100%' },
  portList: { display: 'flex', flexDirection: 'column', width: '100%', minWidth: 0, maxHeight: 'min(360px, 42vh)', overflowY: 'auto', overflowX: 'hidden', border: `1px solid ${tokens.colorNeutralStroke2}`, borderRadius: tokens.borderRadiusMedium, backgroundColor: tokens.colorNeutralBackground1 },
  portGroup: { display: 'grid', flex: '0 0 auto', gap: tokens.spacingVerticalXS, minWidth: 0, padding: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`, ':not(:last-child)': { borderBottom: `1px solid ${tokens.colorNeutralStroke3}` } },
  portGroupHeader: { display: 'flex', flexWrap: 'wrap', alignItems: 'baseline', gap: '2px 8px', minWidth: 0 },
  portProcess: { minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontWeight: tokens.fontWeightSemibold },
  portPid: { color: tokens.colorNeutralForeground3, fontSize: tokens.fontSizeBase200, whiteSpace: 'nowrap' },
  portCount: { marginInlineStart: 'auto', color: tokens.colorNeutralForeground3, fontSize: tokens.fontSizeBase200, whiteSpace: 'nowrap' },
  portGroupPorts: { display: 'flex', flexWrap: 'wrap', gap: tokens.spacingHorizontalXS, minWidth: 0 },
  portChip: { justifyContent: 'flex-start', gap: tokens.spacingHorizontalXS, minWidth: 0, height: 'auto', minHeight: '30px', padding: '2px 10px', whiteSpace: 'normal' },
  portChipProtocol: { fontSize: tokens.fontSizeBase200 },
  portChipAddress: { fontFamily: 'ui-monospace, Consolas, "Cascadia Mono", monospace', fontSize: tokens.fontSizeBase200, overflowWrap: 'anywhere' },
  portMeta: { minWidth: 0, color: tokens.colorNeutralForeground3, fontSize: tokens.fontSizeBase200, overflowWrap: 'anywhere', whiteSpace: 'normal' },
  field: { minWidth: 0 },
  suffix: { minWidth: 0 },
  portInputRow: { display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: tokens.spacingHorizontalS, minWidth: 0 },
  portInput: { flex: '1 1 auto', minWidth: 0 },
  randomPortButton: { flex: '0 0 auto', whiteSpace: 'nowrap', '@media (max-width: 560px)': { flex: '1 1 100%' } },
  optionGroup: { display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: tokens.spacingVerticalM, minWidth: 0 },
  optionTitle: { fontSize: tokens.fontSizeBase300, fontWeight: tokens.fontWeightSemibold, color: tokens.colorNeutralForeground2 },
  optionChecks: {
    ...twoColumns,
    gap: `${tokens.spacingVerticalS} ${tokens.spacingHorizontalM}`,
  },
})

interface AddTunnelDialogProps {
  providers: ProviderOption[]
  domains: DomainOption[]
  rules: RuleOption[] | null
  tunnel?: Tunnel
  onClose: () => void
  onOpenRules?: () => void
  onSaved: (tunnel: Tunnel) => void
}

export function AddTunnelDialog({ domains, providers, rules, tunnel, onClose, onOpenRules, onSaved }: AddTunnelDialogProps) {
  const classes = useStyles()
  const [protocol, setProtocol] = useState<TunnelProtocol>(tunnel?.protocol ?? 'tcp')
  const [wizardStep, setWizardStep] = useState(0)
  const [ruleId, setRuleId] = useState(tunnel?.ruleId ?? '')
  const [nodeMode, setNodeMode] = useState<TunnelNodeMode>(
    tunnel
      ? tunnel.nodeMode ?? (tunnel.remotePortMode === 'match' ? 'match' : 'schedule')
      : 'manual',
  )
  const [manualProviderId, setManualProviderId] = useState(
    tunnel?.nodeMode === 'manual' ? tunnel.providerId ?? '' : '',
  )
  const [manualNodeId, setManualNodeId] = useState(
    tunnel?.nodeMode === 'manual' ? tunnel.nodeId ?? '' : '',
  )
  const [domainChoice, setDomainChoice] = useState(tunnel?.domainId ?? domains[0]?.id ?? '')
  const [customMode, setCustomMode] = useState(false)
  const [baseDomainId, setBaseDomainId] = useState(tunnel?.domainId ?? domains[0]?.id ?? '')
  const [customHostname, setCustomHostname] = useState(tunnel?.hostname ?? '')
  const [localPort, setLocalPort] = useState(tunnel ? String(tunnel.localPort) : '')
  const [autoStart, setAutoStart] = useState(tunnel?.autoStart ?? false)
  const [remotePortMode, setRemotePortMode] = useState<'auto' | 'fixed' | 'match'>(
    tunnel?.remotePortMode ?? (tunnel ? 'auto' : 'fixed'),
  )
  const [fixedRemotePort, setFixedRemotePort] = useState(tunnel?.fixedRemotePort ? String(tunnel.fixedRemotePort) : '')
  const [matchTunnelId, setMatchTunnelId] = useState(tunnel?.matchTunnelId ?? '')
  const [portPickerOpen, setPortPickerOpen] = useState(false)
  const [proxyProtocol, setProxyProtocol] = useState(tunnel?.proxyProtocol ?? false)
  const [advancedOpen, setAdvancedOpen] = useState(() => {
    const initial = tunnel?.options
    if (!initial) return false
    return Boolean(
      initial.autoTls || initial.custom?.trim() || initial.dataEncrypt || initial.dataGzip || initial.forceHttps ||
      initial.autoHttps || initial.autoHttpsMode || initial.autoHttpsPolicy || initial.accessPassword ||
      initial.sakuraForceHttps || initial.sakuraMuxProfile || initial.sakuraMuxKey || initial.extra?.trim(),
    )
  })
  const [options, setOptions] = useState<TunnelOptions>(() => ({ ...(tunnel?.options ?? {}) }))
  const [autoTlsCustom, setAutoTlsCustom] = useState(() => {
    const value = tunnel?.options?.autoTls ?? ''
    return value !== '' && value !== 'true' && value !== 'false'
  })
  const [autoHttpsCustom, setAutoHttpsCustom] = useState(() => {
    const value = tunnel?.options?.autoHttps ?? ''
    return value !== '' && value !== 'auto'
  })
  const tunnelData = useRemoteData(api.tunnels.list)
  const allNodesData = useRemoteData(api.nodes.list)
  const providerCatalog = useRemoteData(api.catalog.list)
  const [submitting, setSubmitting] = useState(false)
  const [requestError, setRequestError] = useState<string | null>(null)
  const [randomPortLoading, setRandomPortLoading] = useState(false)
  const [randomPortError, setRandomPortError] = useState<string | null>(null)
  const web = protocol === 'http' || protocol === 'https'
  const localPorts = useRemoteData(api.localPorts.list)
  const listenerProtocol = protocol === 'udp' ? 'udp' : 'tcp'
  const matchingPorts = (localPorts.data ?? []).filter((item) => item.protocol === listenerProtocol)
  const [portSearch, setPortSearch] = useState('')
  const normalizedPortSearch = portSearch.trim().toLocaleLowerCase()
  const filteredPorts = matchingPorts.filter((item) => {
    if (!normalizedPortSearch) return true
    return [item.process ?? '', item.pid ? String(item.pid) : '', item.protocol, item.address, String(item.port)]
      .some((value) => value.toLocaleLowerCase().includes(normalizedPortSearch))
  })
  const portGroups = groupLocalPorts(filteredPorts)
  const portFollows = (protocol === 'tcp' || protocol === 'udp') && remotePortMode === 'match'
  const effectiveNodeMode: TunnelNodeMode = portFollows ? 'match' : nodeMode
  const followsTunnel = effectiveNodeMode === 'match'
  const deploying = submitting && Boolean(tunnel) && (web || Boolean(tunnel?.recovering)) && effectiveNodeMode === 'schedule'
  const allTunnels = tunnelData.data ?? []
  const allNodes = allNodesData.data ?? []
  const manualProviders = Array.from(
    new Map(
      allNodes.map((node) => [
        node.providerId,
        { id: node.providerId, name: node.providerName, kind: node.providerKind },
      ]),
    ).values(),
  )
  const manualNodes = allNodes.filter((node) => node.providerId === manualProviderId)
  const selectedManualNode = manualNodes.find((node) => node.id === manualNodeId)
  const manualNodeUsable = (node: (typeof manualNodes)[number]) => {
    const keepsLoadedBinding = tunnel?.providerId === node.providerId && tunnel?.nodeId === node.id
    return node.status === 'online' &&
      node.protocols.includes(protocol) &&
      (!node.loaded || keepsLoadedBinding)
  }
  const manualReady = Boolean(selectedManualNode && manualNodeUsable(selectedManualNode))
  const providerKindName = (kind: string) =>
    providerCatalog.data?.find((item) => item.kind === kind)?.name ?? kind
  const followTargets = allTunnels.filter((item) =>
    isFollowTargetEligible(item, tunnel, protocol, portFollows, remotePortMode, fixedRemotePort),
  )
  const selectedTarget = allTunnels.find((item) => item.id === matchTunnelId)
  const selectedTargetEligible = followTargets.some((item) => item.id === matchTunnelId)
  const optionSummary = [
    proxyProtocol ? 'Proxy Protocol v2' : '',
    ...tunnelOptionBadges(options),
  ].filter(Boolean).join(' · ')
  const setOption = (patch: Partial<TunnelOptions>) => setOptions((current) => ({ ...current, ...patch }))
  const kindsByAccount = new Map(providers.map((item) => [item.id, item.kind]))
  for (const item of manualProviders) kindsByAccount.set(item.id, item.kind)
  const effectiveRuleId = followsTunnel ? selectedTarget?.ruleId : ruleId
  const rule = rules?.find((item) => item.id === effectiveRuleId)
  const fixedAccount = effectiveNodeMode === 'manual' ? manualProviderId : followsTunnel ? selectedTarget?.providerId : ''
  const selector = rule?.nodeSelector
  const scopedIds = selector?.providerIds ?? (selector?.providerId ? [selector.providerId] : [])
  const candidateKinds = fixedAccount
    ? [kindsByAccount.get(fixedAccount)]
    : rule?.nodes.length
      ? rule.nodes.map((node) => node.providerKind || kindsByAccount.get(node.providerId))
      : (scopedIds.length ? scopedIds.map((id) => kindsByAccount.get(id)) : [...kindsByAccount.values()])
  const kinds = new Set(candidateKinds.filter((kind): kind is string => Boolean(kind) &&
    (Boolean(fixedAccount) || providerCatalog.data?.find((item) => item.kind === kind)?.capabilities.nodeOptimization !== false)))
  const isLoliaProvider = kinds.size === 1 && kinds.has('loliafrp')
  const showProviderOptions = !(effectiveNodeMode === 'manual' && !manualProviderId)
  const showOpenFrpOptions = showProviderOptions && kinds.has('openfrp')
  const showSakuraOptions = showProviderOptions && kinds.has('sakurafrp')
  const showOptionScopeHint = showProviderOptions && kinds.size > 1
  const targetOptionsLoaded = tunnelData.data !== null
  const submitBlocked = submitting ||
    (followsTunnel && (!targetOptionsLoaded || !selectedTargetEligible)) ||
    (effectiveNodeMode === 'manual' && !manualReady)

  async function fillRandomPort() {
    if (randomPortLoading || isLoliaProvider) return
    setRandomPortLoading(true)
    setRandomPortError(null)
    try {
      const result = await api.tunnels.randomPort({
        protocol: protocol === 'udp' ? 'udp' : 'tcp',
        ...(tunnel?.id ? { tunnelId: tunnel.id } : {}),
        ...(ruleId && effectiveNodeMode === 'schedule' ? { ruleId } : {}),
        nodeMode: effectiveNodeMode,
        ...(effectiveNodeMode === 'manual' ? {
          providerId: manualProviderId,
          nodeId: manualNodeId,
        } : {}),
        ...(followsTunnel && matchTunnelId ? { matchTunnelId } : {}),
      })
      setFixedRemotePort(String(result.port))
    } catch (error) {
      setRandomPortError(getErrorMessage(error))
    } finally {
      setRandomPortLoading(false)
    }
  }

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (submitting) return
    const form = new FormData(event.currentTarget)
    const field = (name: string) => String(form.get(name) ?? '').trim()
    if (followsTunnel && (!targetOptionsLoaded || !selectedTargetEligible)) {
      setRequestError(!targetOptionsLoaded
        ? '正在读取可跟随的隧道列表，请稍后重试'
        : followTargets.length === 0 ? '没有可用的指定隧道，无法保存或启动隧道' : '请选择可用的指定隧道')
      return
    }
    if (effectiveNodeMode === 'manual' && !manualReady) {
      setRequestError('请选择当前协议可用的服务商账户和节点')
      return
    }
    setSubmitting(true)
    setRequestError(null)
    try {
      const needsFollowTarget = followsTunnel || portFollows
      const optionPayload: TunnelOptions = {
        autoTls: (options.autoTls ?? '').trim(),
        custom: (options.custom ?? '').trim(),
        dataEncrypt: Boolean(options.dataEncrypt),
        dataGzip: Boolean(options.dataGzip),
        forceHttps: web && Boolean(options.forceHttps),
        autoHttps: (options.autoHttps ?? '').trim(),
        autoHttpsMode: options.autoHttpsMode ?? '',
        autoHttpsPolicy: options.autoHttpsPolicy ?? '',
        accessPassword: (options.accessPassword ?? '').trim(),
        sakuraForceHttps: Number(options.sakuraForceHttps) || 0,
        sakuraMuxProfile: protocol === 'tcp' ? (options.sakuraMuxProfile ?? '').trim() : '',
        sakuraMuxKey: protocol === 'tcp' ? (options.sakuraMuxKey ?? '').trim() : '',
        extra: (options.extra ?? '').trim(),
      }
      if (!optionPayload.sakuraMuxProfile) optionPayload.sakuraMuxKey = ''
      const loliaBlankRandomPort = isLoliaProvider &&
        (protocol === 'tcp' || protocol === 'udp') &&
        remotePortMode === 'fixed' &&
        fixedRemotePort.trim() === ''
      const submittedRemotePortMode = loliaBlankRandomPort ? 'auto' : remotePortMode
      const input = {
        name: field('name'), description: field('description'), protocol,
        ...(effectiveNodeMode === 'schedule' ? { ruleId } : {}),
        localIp: field('localIp'), localPort: Number(localPort),
        nodeMode: effectiveNodeMode,
        ...(effectiveNodeMode === 'manual' && selectedManualNode ? {
          providerId: selectedManualNode.providerId,
          providerName: selectedManualNode.providerName,
          nodeId: selectedManualNode.id,
          nodeName: selectedManualNode.name,
        } : {}),
        matchTunnelId: needsFollowTarget ? matchTunnelId : '',
        ...(protocol === 'tcp' || protocol === 'udp' ? {
          remotePortMode: submittedRemotePortMode,
          fixedRemotePort: submittedRemotePortMode === 'fixed' ? Number(fixedRemotePort) : 0,
        } : {}),
        proxyProtocol,
        options: optionPayload,
        autoStart,
        ...(web ? customMode
          ? { domainId: baseDomainId, hostname: customHostname.trim() }
          : { domainId: domainChoice, subdomain: field('subdomain') } : {}),
      }
      onSaved(tunnel
        ? await api.tunnels.update(tunnel.id, input)
        : await api.tunnels.create(input))
    } catch (error) {
      setRequestError(getErrorMessage(error))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <>
    <Dialog open={!portPickerOpen} onOpenChange={(_, data) => { if (!data.open && !submitting && !portPickerOpen) onClose() }}>
      <DialogSurface className="tunnel-editor" data-deploying={deploying}>
        <form onSubmit={create} className={classes.form}>
          <DialogBody className={classes.body}>
            <DialogTitle>{tunnel ? '编辑隧道' : '新建隧道'}</DialogTitle>
            <DialogContent className={classes.content}>
              <nav className="tunnel-wizard" aria-label="隧道设置步骤">
                <div className={wizardStep === 0 ? 'tunnel-wizard-step is-current' : 'tunnel-wizard-step is-complete'}>
                  <span className="tunnel-wizard-number">{wizardStep === 0 ? '1' : '✓'}</span>
                  <span><strong>选择节点</strong><small>选择服务商账户或调度规则</small></span>
                </div>
                <span className="tunnel-wizard-connector" aria-hidden="true" />
                <div className={wizardStep === 1 ? 'tunnel-wizard-step is-current' : 'tunnel-wizard-step'}>
                  <span className="tunnel-wizard-number">2</span>
                  <span><strong>配置目标与端口</strong><small>设置本机地址和公网访问</small></span>
                </div>
              </nav>
              {deploying && (
                <div className="tunnel-editor-progress">
                  <LiveSelection deploying />
                </div>
              )}
              <section className={classes.section} hidden={wizardStep === 0}>
                <div className={classes.sectionHeader}>
                  <span className={classes.sectionTitle}>基础信息</span>
                  <span className={classes.sectionDivider} />
                </div>
                <div className={classes.row}>
                  <Field className={classes.field} label="名称" required>
                    <Input name="name" defaultValue={tunnel?.name} placeholder="例如 家中 NAS" maxLength={80} required />
                  </Field>
                </div>
                <Field className={classes.field} label="内网目标" required>
                  <div className={classes.endpointRow}>
                    <Input aria-label="内网 IP" name="localIp" defaultValue={tunnel?.localIp ?? '127.0.0.1'} required />
                    <span className={classes.endpointColon}>:</span>
                    <Input
                      aria-label="内网端口"
                      name="localPort"
                      type="number"
                      min={1}
                      max={65535}
                      value={localPort}
                      onChange={(_, data) => setLocalPort(data.value)}
                      required
                    />
                    <Button
                      type="button"
                      className={classes.endpointButton}
                      appearance="secondary"
                      onClick={() => setPortPickerOpen(true)}
                    >
                      选择端口
                    </Button>
                  </div>
                </Field>
                <span className={classes.portMeta}>
                  {localPort ? `当前内网端口 ${localPort}。` : ''}点击「选择端口」可按程序选择本机 {listenerProtocol.toUpperCase()} 监听端口。
                </span>
                <Checkbox
                  checked={autoStart}
                  disabled={submitting}
                  label="程序启动时自动启动"
                  onChange={(_, data) => setAutoStart(data.checked === true)}
                />
              </section>

              <section className={classes.section} hidden={wizardStep === 0}>
                <div className={classes.sectionHeader}>
                  <span className={classes.sectionTitle}>公网访问</span>
                  <span className={classes.sectionDivider} />
                </div>
              {(protocol === 'tcp' || protocol === 'udp') && (
                <div className={classes.row}>
                  <Field
                    className={classes.field}
                    label="外网端口"
                    hint={remotePortMode === 'auto'
                      ? effectiveNodeMode === 'manual'
                        ? (isLoliaProvider
                          ? '每次启动会由服务端重新随机分配端口'
                          : '每次启动会在普通创建所选节点上重新随机分配端口')
                        : '每次启动会先优选节点，再随机分配符合节点条件的端口'
                      : isLoliaProvider
                        ? '留空表示由服务端随机分配端口'
                        : undefined}
                  >
                    <Select value={remotePortMode} onChange={(_, data) => {
                      const nextMode = data.value as 'auto' | 'fixed' | 'match'
                      setRemotePortMode(nextMode)
                      if (nextMode === 'match') setNodeMode('match')
                      setRandomPortError(null)
                    }}>
                      <option value="fixed">手动指定</option>
                      <option value="auto">随机分配</option>
                      <option value="match">跟随指定隧道</option>
                    </Select>
                  </Field>
                  {remotePortMode === 'fixed' ? (
                    <Field
                      className={classes.field}
                      label="端口"
                      required={!isLoliaProvider}
                      validationMessage={isLoliaProvider ? undefined : randomPortError ?? undefined}
                      validationState={!isLoliaProvider && randomPortError ? 'error' : undefined}
                    >
                      <div className={classes.portInputRow}>
                        <Input
                          className={classes.portInput}
                          type="number"
                          min={1}
                          max={65535}
                          value={fixedRemotePort}
                          onChange={(_, data) => { setFixedRemotePort(data.value); setRandomPortError(null) }}
                          placeholder={isLoliaProvider ? '留空随机分配' : '1-65535'}
                          required={!isLoliaProvider}
                        />
                        {!isLoliaProvider ? (
                          <Button
                            type="button"
                            className={classes.randomPortButton}
                            appearance="secondary"
                            icon={<ArrowShuffleRegular aria-hidden="true" />}
                            disabled={submitting || randomPortLoading || (effectiveNodeMode === 'manual' && !manualReady)}
                            onClick={() => void fillRandomPort()}
                          >
                            {randomPortLoading ? '获取中…' : '随机端口'}
                          </Button>
                        ) : null}
                      </div>
                    </Field>
                  ) : <div />}
                </div>
              )}
              {web && (
                <div className={classes.webTarget}>
                  {customMode
                    ? <Field className={classes.field} label="自定义绑定域名" required><Input value={customHostname} onChange={(_, data) => setCustomHostname(data.value)} placeholder="app.example.com" required /></Field>
                    : <Field className={classes.field} label="子域名"><Input name="subdomain" defaultValue={subdomainForTunnel(tunnel, domains)} placeholder="可留空，@ 表示根域名" /></Field>}
                  <Field className={classes.suffix} label="绑定域名" required>
                    <Combobox aria-label="选择绑定域名" value={customMode ? '自定义绑定域名' : domains.find((domain) => domain.id === domainChoice)?.name ?? ''} selectedOptions={[customMode ? '__custom__' : domainChoice]} onOptionSelect={(_, data) => {
                      if (data.optionValue === '__custom__') {
                        setCustomMode(true)
                      } else {
                        setCustomMode(false)
                        setBaseDomainId(data.optionValue ?? '')
                        setDomainChoice(data.optionValue ?? '')
                      }
                    }}>
                      {domains.map((domain) => <Option key={domain.id} value={domain.id} text={`.${domain.name}`}>.{domain.name}</Option>)}
                      <Option value="__custom__" text="自定义绑定域名">自定义绑定域名</Option>
                    </Combobox>
                  </Field>
                  {customMode && domains.length > 1 && (
                    <Field className={classes.field} label="所属托管域名" required>
                      <Select aria-label="选择自定义域名所属区域" value={baseDomainId} onChange={(_, data) => setBaseDomainId(data.value)} required>
                        {domains.map((domain) => <option key={domain.id} value={domain.id}>{domain.name}</option>)}
                      </Select>
                    </Field>
                  )}
                </div>
              )}
              {protocol === 'tcp' || protocol === 'http' || protocol === 'https' ? (
                <label className="tunnel-option">
                  <input type="checkbox" checked={proxyProtocol} onChange={(event) => setProxyProtocol(event.target.checked)} />
                  使用 Proxy Protocol v2
                </label>
              ) : null}
              </section>

              <section className={classes.section} hidden={wizardStep !== 0}>
                <div className={classes.sectionHeader}>
                  <span className={classes.sectionTitle}>连接方式</span>
                  <span className={classes.sectionDivider} />
                </div>
                <Field label="隧道协议" required>
                  <Select value={protocol} onChange={(_, data) => {
                    const nextProtocol = data.value as TunnelProtocol
                    setProtocol(nextProtocol)
                    if (nextProtocol !== 'tcp' && options.sakuraMuxProfile) {
                      setOption({ sakuraMuxProfile: '', sakuraMuxKey: '' })
                    }
                    if (nextProtocol !== 'http' && nextProtocol !== 'https' && options.forceHttps) {
                      setOption({ forceHttps: false })
                    }
                  }}>
                    {protocols.map((option) => (
                      <option key={option} value={option} disabled={option.startsWith('http') && domains.length === 0}>
                        {option.toUpperCase()}{option.startsWith('http') && domains.length === 0 ? '（需添加域名）' : ''}
                      </option>
                    ))}
                  </Select>
                </Field>
              <Field
                label="节点来源"
                hint={portFollows
                  ? '外网端口跟随指定隧道时，节点也会复用该隧道当前绑定的节点。'
                  : effectiveNodeMode === 'manual'
                    ? '普通创建直接使用所选节点，不探测延迟，也不会自动切换节点。'
                    : '走调度时按调度规则优选节点；指定隧道时只使用该隧道当前绑定的节点，不可用时不会启动。'}
              >
                <Combobox
                  aria-label="节点来源"
                  freeform={false}
                  value={nodeModeLabels[effectiveNodeMode]}
                  selectedOptions={[effectiveNodeMode]}
                  disabled={submitting || portFollows}
                  onOptionSelect={(_, data) => {
                    if (data.optionValue === 'manual' || data.optionValue === 'schedule' || data.optionValue === 'match') {
                      setNodeMode(data.optionValue as TunnelNodeMode)
                      setRandomPortError(null)
                    }
                  }}
                >
                  <Option value="manual" text="普通创建（选择节点）">普通创建（选择节点）</Option>
                  <Option value="schedule" text="走调度">走调度</Option>
                  <Option value="match" text="指定隧道的节点">指定隧道的节点</Option>
                </Combobox>
              </Field>
              {effectiveNodeMode === 'manual' ? (
                <>
                  <Field
                    label="服务商账户"
                    required
                    hint={allNodesData.loading && !allNodesData.data ? '正在读取服务商节点…' : undefined}
                  >
                    <Select
                      aria-label="选择普通创建的服务商账户"
                      value={manualProviderId}
                      disabled={submitting || !allNodesData.data}
                      required
                      onChange={(_, data) => {
                        setManualProviderId(data.value)
                        setManualNodeId('')
                        setRequestError(null)
                      }}
                    >
                      <option value="">选择服务商账户</option>
                      {manualProviders.map((item) => (
                        <option key={item.id} value={item.id}>
                          {providerKindName(item.kind)} · {item.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  {manualProviderId ? (
                    <Field
                      label="节点"
                      required
                      hint="直接使用该节点创建隧道；服务商隐藏节点地址时，公网地址会在创建成功后显示。"
                    >
                      <Select
                        aria-label="选择普通创建的节点"
                        value={manualNodeId}
                        disabled={submitting || !allNodesData.data}
                        required
                        onChange={(_, data) => {
                          setManualNodeId(data.value)
                          setRequestError(null)
                        }}
                      >
                        <option value="">选择节点</option>
                        {manualNodes.map((node) => {
                          const unsupported = !node.protocols.includes(protocol)
                          const unavailable = node.status !== 'online' || unsupported ||
                            node.loaded && !(tunnel?.providerId === node.providerId && tunnel?.nodeId === node.id)
                          const detail = [
                            node.status !== 'online' ? '离线' : '',
                            node.loaded ? '满载' : '',
                            unsupported ? `不支持 ${protocol.toUpperCase()}` : '',
                          ].filter(Boolean).join(' · ')
                          return (
                            <option key={node.id} value={node.id} disabled={unavailable}>
                              {node.name}{detail ? `（${detail}）` : ''}
                            </option>
                          )
                        })}
                      </Select>
                    </Field>
                  ) : null}
                  {selectedManualNode && !manualReady ? (
                    <MessageBar intent="warning">
                      <MessageBarBody>所选节点当前不可用、已满载或不支持 {protocol.toUpperCase()} 协议，请重新选择节点。</MessageBarBody>
                    </MessageBar>
                  ) : null}
                  {allNodesData.error ? (
                    <MessageBar intent="warning">
                      <MessageBarBody>读取节点失败：{allNodesData.error}</MessageBarBody>
                      <Button type="button" size="small" onClick={allNodesData.reload}>重试</Button>
                    </MessageBar>
                  ) : allNodesData.data && manualProviders.length === 0 ? (
                    <MessageBar intent="warning">
                      <MessageBarBody>没有可用于普通创建的在线节点，请先检查服务商账户和实名状态。</MessageBarBody>
                    </MessageBar>
                  ) : null}
                </>
              ) : followsTunnel ? (
                <>
                  <Field
                    label="指定隧道"
                    required
                    hint={portFollows
                      ? '外网端口和节点都会复用该隧道，请选择协议不同的隧道。'
                      : '目标隧道需先启动一次以绑定节点；启动当前隧道时不会回退到调度节点。'}
                  >
                    <Select
                      aria-label="选择要跟随节点的指定隧道"
                      value={matchTunnelId}
                      disabled={submitting || !targetOptionsLoaded}
                      required
                      onChange={(_, data) => {
                        setMatchTunnelId(data.value)
                        setRequestError(null)
                      }}
                    >
                      <option value="">选择指定隧道</option>
                      {selectedTarget && !selectedTargetEligible ? (
                        <option value={selectedTarget.id}>{selectedTarget.name}（不可用）</option>
                      ) : null}
                      {followTargets.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.name} · {item.protocol.toUpperCase()}{item.nodeName ? ` · ${item.nodeName}` : ' · 尚未绑定节点'}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  {targetOptionsLoaded && followTargets.length === 0 ? (
                    <MessageBar intent="warning">
                      <MessageBarBody>没有可用的指定隧道，无法保存并启动隧道。请先创建一条使用调度规则的隧道。</MessageBarBody>
                    </MessageBar>
                  ) : null}
                  {targetOptionsLoaded && matchTunnelId && !selectedTargetEligible ? (
                    <MessageBar intent="warning">
                      <MessageBarBody>所选隧道已跟随其他隧道，或与当前隧道的协议、外网端口和节点相同，请重新选择。</MessageBarBody>
                    </MessageBar>
                  ) : null}
                  {!targetOptionsLoaded && !tunnelData.error ? (
                    <MessageBar><MessageBarBody>正在读取可跟随的隧道列表…</MessageBarBody></MessageBar>
                  ) : null}
                  {tunnelData.error ? (
                    <MessageBar intent="warning"><MessageBarBody>读取隧道列表失败：{tunnelData.error}</MessageBarBody></MessageBar>
                  ) : null}
                </>
              ) : rules ? (
                rules.length > 0 ? (
                  <Field label="调度规则" hint={kinds.size > 0
                    ? `候选服务商 · ${Array.from(kinds, providerKindName).join('、')}`
                    : '不指定时使用全部支持优选的账户。'}>
                    <Select
                      name="ruleId"
                      value={ruleId}
                      disabled={submitting}
                      onChange={(_, data) => {
                        setRuleId(data.value)
                        setRandomPortError(null)
                      }}
                    >
                      <option value="">自动选择</option>
                      {rules.map((rule) => <option key={rule.id} value={rule.id}>{rule.name}</option>)}
                    </Select>
                  </Field>
                ) : (
                  <MessageBar intent="warning">
                    <MessageBarBody>还没有调度规则。先设置调度规则，新建隧道时即可指定候选节点和检测时间。</MessageBarBody>
                    {onOpenRules && <Button
                      type="button"
                      size="small"
                      appearance="transparent"
                      disabled={submitting}
                      onClick={onOpenRules}
                    >
                      去设置调度规则
                    </Button>}
                  </MessageBar>
                )
              ) : null}
              </section>

              <section className={classes.section} hidden={wizardStep === 0}>
                <div className={classes.sectionHeader}>
                  <span className={classes.sectionTitle}>高级选项</span>
                  <span className={classes.sectionDivider} />
                </div>
                <div className={classes.advancedPanel}>
                  <button
                    type="button"
                    className={classes.advancedToggle}
                    aria-expanded={advancedOpen}
                    onClick={() => setAdvancedOpen((open) => !open)}
                  >
                    <span>服务商选项</span>
                    <span className={classes.advancedSummary}>
                      {advancedOpen ? '收起' : optionSummary || Array.from(kinds, providerKindName).join('、') || '展开配置'}
                    </span>
                  </button>
                  {advancedOpen && (
                    <div className={classes.advancedBody}>
                      {showOptionScopeHint && (
                        <MessageBar>
                          <MessageBarBody>当前隧道由调度或指定节点决定服务商，以下选项会按实际部署节点所属服务商生效。</MessageBarBody>
                        </MessageBar>
                      )}
                      {!showProviderOptions ? (
                        <span className={classes.portMeta}>选择服务商账户后即可配置该服务商的扩展选项。</span>
                      ) : null}
                      {showProviderOptions && !showOpenFrpOptions && !showSakuraOptions ? (
                        <span className={classes.portMeta}>当前选择的服务商没有可配置的扩展选项。</span>
                      ) : null}
                      {showOpenFrpOptions && (
                    <div className={classes.optionGroup}>
                      <div className={classes.optionTitle}>OpenFrp</div>
                      <div className={classes.optionChecks}>
                        <label className="tunnel-option">
                          <input type="checkbox" checked={Boolean(options.dataEncrypt)} onChange={(event) => setOption({ dataEncrypt: event.target.checked })} />
                          数据加密
                        </label>
                        <label className="tunnel-option">
                          <input type="checkbox" checked={Boolean(options.dataGzip)} onChange={(event) => setOption({ dataGzip: event.target.checked })} />
                          数据压缩
                        </label>
                        {web && (
                          <label className="tunnel-option">
                            <input type="checkbox" checked={Boolean(options.forceHttps)} onChange={(event) => setOption({ forceHttps: event.target.checked })} />
                            HTTP 强制跳转 HTTPS
                          </label>
                        )}
                      </div>
                      <Field label="自动 TLS" hint="选择自定义证书时填写 OpenFrp 节点工作目录中的证书文件名。">
                        <Select
                          aria-label="OpenFrp 自动 TLS"
                          value={autoTlsCustom ? '__custom__' : options.autoTls === 'true' ? 'true' : 'false'}
                          onChange={(_, data) => {
                            const value = data.value
                            if (value === '__custom__') {
                              setAutoTlsCustom(true)
                              if (options.autoTls === 'true' || options.autoTls === 'false') setOption({ autoTls: '' })
                            } else {
                              setAutoTlsCustom(false)
                              setOption({ autoTls: value })
                            }
                          }}
                        >
                          <option value="false">关闭</option>
                          <option value="true">开启</option>
                          <option value="__custom__">自定义证书</option>
                        </Select>
                      </Field>
                      {autoTlsCustom && (
                        <Field label="TLS 证书文件名">
                          <Input
                            value={options.autoTls ?? ''}
                            onChange={(_, data) => setOption({ autoTls: data.value })}
                            placeholder="例如 fullchain.pem"
                          />
                        </Field>
                      )}
                      <Field label="自定义配置" hint="写入隧道代理配置的额外 TOML 字段；留空表示不追加。">
                        <Textarea
                          value={options.custom ?? ''}
                          onChange={(_, data) => setOption({ custom: data.value })}
                          placeholder="例如 transport.heartbeatInterval = 30"
                          resize="vertical"
                          rows={3}
                        />
                      </Field>
                    </div>
                      )}
                      {showSakuraOptions && (
                        <div className={classes.optionGroup}>
                          <div className={classes.optionTitle}>SakuraFrp</div>
                      <Field label="自动 HTTPS" hint="自动使用节点域名证书；选择自定义时填写逗号分隔的域名，frpc 会加载工作目录下的 <域名>.crt 与 .key。">
                        <Select
                          aria-label="SakuraFrp 自动 HTTPS"
                          value={autoHttpsCustom ? '__custom__' : options.autoHttps === 'auto' ? 'auto' : ''}
                          onChange={(_, data) => {
                            const value = data.value
                            if (value === '__custom__') {
                              setAutoHttpsCustom(true)
                              if (options.autoHttps === 'auto') setOption({ autoHttps: '' })
                            } else {
                              setAutoHttpsCustom(false)
                              setOption({ autoHttps: value })
                            }
                          }}
                        >
                          <option value="">关闭</option>
                          <option value="auto">自动</option>
                          <option value="__custom__">自定义域名证书</option>
                        </Select>
                      </Field>
                      {autoHttpsCustom && (
                        <Field label="HTTPS 域名列表">
                          <Input
                            value={options.autoHttps ?? ''}
                            onChange={(_, data) => setOption({ autoHttps: data.value })}
                            placeholder="例如 example.com,*.example.com"
                          />
                        </Field>
                      )}
                      <div className={classes.target}>
                        <Field label="自动 HTTPS 模式">
                          <Select
                            aria-label="SakuraFrp 自动 HTTPS 模式"
                            value={options.autoHttpsMode ?? ''}
                            onChange={(_, data) => setOption({ autoHttpsMode: data.value as TunnelOptions['autoHttpsMode'] })}
                          >
                            <option value="">自动探测</option>
                            <option value="http">HTTP 反代</option>
                            <option value="passthrough">TLS 直通</option>
                            <option value="https">HTTPS 反代</option>
                          </Select>
                        </Field>
                        <Field label="自动 HTTPS 证书策略">
                          <Select
                            aria-label="SakuraFrp 自动 HTTPS 证书策略"
                            value={options.autoHttpsPolicy ?? ''}
                            onChange={(_, data) => setOption({ autoHttpsPolicy: data.value as TunnelOptions['autoHttpsPolicy'] })}
                          >
                            <option value="">默认（loose）</option>
                            <option value="loose">loose（自动加载证书）</option>
                            <option value="exist">exist（加载失败则拒绝）</option>
                            <option value="strict">strict（禁止自动加载）</option>
                          </Select>
                        </Field>
                      </div>
                      <div className={classes.target}>
                        <Field label="访问认证密码" hint="填写后连接时需要通过 SakuraFrp 访问认证。">
                          <Input
                            type="password"
                            autoComplete="new-password"
                            value={options.accessPassword ?? ''}
                            onChange={(_, data) => setOption({ accessPassword: data.value })}
                            placeholder="留空表示禁用"
                          />
                        </Field>
                        {protocol === 'https' && (
                          <Field label="强制 HTTPS" hint="将 HTTP 请求重定向到 HTTPS。">
                            <Select
                              aria-label="SakuraFrp 强制 HTTPS 状态码"
                              value={String(options.sakuraForceHttps ?? 0)}
                              onChange={(_, data) => setOption({ sakuraForceHttps: Number(data.value) || 0 })}
                            >
                              <option value="0">关闭</option>
                              <option value="301">301 永久重定向</option>
                              <option value="302">302 临时重定向</option>
                              {options.sakuraForceHttps && ![0, 301, 302].includes(options.sakuraForceHttps) && (
                                <option value={String(options.sakuraForceHttps)}>{options.sakuraForceHttps}</option>
                              )}
                            </Select>
                          </Field>
                        )}
                      </div>
                      {protocol === 'tcp' && (
                        <>
                          <Field label="多端口穿透模式" hint="Sakura Mux 仅支持 TCP 隧道，需 frpc 0.51.0-sakura-15 及以上版本。">
                            <Select
                              aria-label="SakuraFrp 多端口穿透模式"
                              value={options.sakuraMuxProfile ?? ''}
                              onChange={(_, data) => setOption({
                                sakuraMuxProfile: data.value,
                                ...(data.value ? {} : { sakuraMuxKey: '' }),
                              })}
                            >
                              <option value="">关闭</option>
                              <option value="moonlight">Moonlight 串流</option>
                              {options.sakuraMuxProfile && options.sakuraMuxProfile !== 'moonlight' && (
                                <option value={options.sakuraMuxProfile}>{sakuraMuxProfileLabel(options.sakuraMuxProfile)}</option>
                              )}
                            </Select>
                          </Field>
                          {options.sakuraMuxProfile && (
                            <Field label="多端口穿透密码" hint="Sakura Mux 客户端连接时使用，不是上面的访问认证密码。">
                              <Input
                                type="password"
                                autoComplete="new-password"
                                value={options.sakuraMuxKey ?? ''}
                                onChange={(_, data) => setOption({ sakuraMuxKey: data.value })}
                                placeholder="可留空，但建议设置密码"
                              />
                            </Field>
                          )}
                        </>
                      )}
                      <Field label="额外配置（extra）" hint="每行一个 key = value；与上方选项冲突时以上方选项为准。">
                        <Textarea
                          value={options.extra ?? ''}
                          onChange={(_, data) => setOption({ extra: data.value })}
                          placeholder="例如 bandwidth_limit = 10"
                          resize="vertical"
                          rows={3}
                        />
                      </Field>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </section>
              <Field label="备注" className={wizardStep === 0 ? "tunnel-wizard-hidden" : undefined}><Input name="description" defaultValue={tunnel?.description} maxLength={500} /></Field>
              {tunnel && web && wizardStep === 1 && (
                <MessageBar intent="info" layout="multiline">
                  <MessageBarBody>
                    保存后将重建并启动远端隧道。更换域名时仅清理不再共用的旧自动解析记录。
                  </MessageBarBody>
                </MessageBar>
              )}
              {requestError && <MessageBar intent="error"><MessageBarBody>{requestError}</MessageBarBody></MessageBar>}
            </DialogContent>
            <DialogActions>
              <Button type="button" disabled={submitting} onClick={wizardStep === 1 ? () => { setWizardStep(0); setRequestError(null) } : onClose}>
                {wizardStep === 1 ? '返回选节点' : '取消'}
              </Button>
              {wizardStep === 0 ? (
                <Button type="button" appearance="primary" disabled={submitBlocked} onClick={() => { setWizardStep(1); setRequestError(null) }}>
                  下一步：配置目标
                </Button>
              ) : (
                <Button type="submit" appearance="primary" disabled={submitBlocked}>
                  {submitting ? '正在保存…' : tunnel && web ? '保存并启动' : tunnel ? '保存修改' : '创建隧道'}
                </Button>
              )}
            </DialogActions>
          </DialogBody>
        </form>
      </DialogSurface>
    </Dialog>
    <Dialog open={portPickerOpen} onOpenChange={(_, data) => { if (!data.open) setPortPickerOpen(false) }}>
      <DialogSurface className={classes.portSurface}>
        <DialogBody>
          <DialogTitle>选择本机 {listenerProtocol.toUpperCase()} 监听端口</DialogTitle>
          <DialogContent className={`${classes.fields} ${classes.portContent}`}>
            <MessageBar>
              <MessageBarBody>点击端口即可填入内网端口。列表包含 127.0.0.1 等本机监听地址。</MessageBarBody>
            </MessageBar>
            <Field label="搜索端口" className={classes.portSearch}>
              <Input value={portSearch} onChange={(_, data) => setPortSearch(data.value)} placeholder="程序名、PID、地址或端口" />
            </Field>
            {localPorts.loading && !localPorts.data ? <MessageBar><MessageBarBody>正在读取本机监听端口…</MessageBarBody></MessageBar> : null}
            {localPorts.error ? <MessageBar intent="warning"><MessageBarBody>{localPorts.error}</MessageBarBody></MessageBar> : null}
            {!localPorts.loading && !localPorts.error && matchingPorts.length === 0 ? <MessageBar><MessageBarBody>当前没有发现 {listenerProtocol.toUpperCase()} 监听端口。</MessageBarBody></MessageBar> : null}
            {!localPorts.loading && !localPorts.error && matchingPorts.length > 0 && filteredPorts.length === 0 ? <MessageBar><MessageBarBody>没有匹配的监听端口。</MessageBarBody></MessageBar> : null}
            {portGroups.length > 0 ? (
              <div className={classes.portList}>
                {portGroups.map((group) => (
                  <div className={classes.portGroup} key={group.key}>
                    <div className={classes.portGroupHeader}>
                      <strong className={classes.portProcess} title={group.name}>{group.name}</strong>
                      {group.pids.length > 0 ? <span className={classes.portPid}>PID {group.pids.join(', ')}</span> : null}
                      <span className={classes.portCount}>{group.items.length} 个端口</span>
                    </div>
                    <div className={classes.portGroupPorts}>
                      {group.items.map((item) => (
                        <Button
                          type="button"
                          key={`${item.protocol}:${item.address}:${item.port}:${item.pid ?? 0}`}
                          className={classes.portChip}
                          appearance={localPort === String(item.port) ? 'primary' : 'outline'}
                          aria-label={`选择 ${item.protocol.toUpperCase()} ${item.address}:${item.port}`}
                          onClick={() => { setLocalPort(String(item.port)); setPortPickerOpen(false) }}
                        >
                          <strong className={classes.portChipProtocol}>{item.protocol.toUpperCase()}</strong>
                          <span className={classes.portChipAddress}>{item.address}:{item.port}</span>
                        </Button>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            ) : null}
          </DialogContent>
          <DialogActions>
            <Button type="button" appearance="secondary" onClick={() => localPorts.reload()}>重新读取</Button>
            <Button type="button" onClick={() => setPortPickerOpen(false)}>返回隧道设置</Button>
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
    </>
  )
}

function subdomainForTunnel(tunnel: Tunnel | undefined, domains: DomainOption[]): string {
  if (!tunnel?.hostname || !tunnel.domainId) return ''
  const domain = domains.find((item) => item.id === tunnel.domainId)
  if (!domain || tunnel.hostname === domain.name) return ''
  const suffix = `.${domain.name}`
  return tunnel.hostname.endsWith(suffix) ? tunnel.hostname.slice(0, -suffix.length) : ''
}

interface LocalPortGroup {
  key: string
  name: string
  pids: number[]
  items: LocalPort[]
}

function groupLocalPorts(ports: LocalPort[]): LocalPortGroup[] {
  const groups = new Map<string, LocalPortGroup>()
  for (const item of ports) {
    const name = item.process?.trim() || '未知程序'
    const key = name.toLocaleLowerCase()
    let group = groups.get(key)
    if (!group) {
      group = { key, name, pids: [], items: [] }
      groups.set(key, group)
    }
    if (item.pid && !group.pids.includes(item.pid)) group.pids.push(item.pid)
    group.items.push(item)
  }
  return Array.from(groups.values())
}

/**
 * 判断隧道能否作为当前表单的跟随目标：
 * 自身、已跟随其他隧道节点/端口的隧道，以及会与当前配置形成相同
 *「协议 + 外网端口 + 节点」的隧道都不可选，避免循环依赖和重复端点。
 */
function isFollowTargetEligible(
  item: Tunnel,
  current: Tunnel | undefined,
  protocol: TunnelProtocol,
  portFollows: boolean,
  remotePortMode: 'auto' | 'fixed' | 'match',
  fixedRemotePort: string,
): boolean {
  if (item.id === current?.id) return false
  if (item.nodeMode === 'match' || item.remotePortMode === 'match') return false
  if (portFollows && item.protocol !== 'tcp' && item.protocol !== 'udp') return false
  if (item.protocol !== protocol) return true
  if (portFollows) return false
  if (protocol !== 'tcp' && protocol !== 'udp') return true
  if (remotePortMode !== 'fixed') return true
  const port = Number(fixedRemotePort)
  if (!Number.isFinite(port) || port <= 0) return true
  const targetPort = item.remotePort && item.remotePort > 0
    ? item.remotePort
    : item.remotePortMode === 'fixed' ? item.fixedRemotePort ?? 0 : 0
  return !(targetPort > 0 && targetPort === port)
}
