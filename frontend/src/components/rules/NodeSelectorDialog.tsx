import { useEffect, useMemo, useRef, useState } from 'react'

import {
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogBody,
  DialogContent,
  DialogSurface,
  DialogTitle,
  Dropdown,
  Input,
  MessageBar,
  MessageBarBody,
  Option,
  Spinner,
  Tab,
  TabList,
} from '@fluentui/react-components'
import {
  ArrowClockwiseRegular,
  ChevronDownRegular,
  ChevronUpRegular,
  DismissRegular,
  LocationRegular,
  SearchRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type {
  ProviderNodeWithProvider,
  RuleNode,
  RuleNodeSelector,
} from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'
import { groupRuleNodes } from './ruleMeta'
import '../../styles/node-selector.css'

export interface RuleNodeSelection {
  nodes: RuleNode[]
  selector?: RuleNodeSelector
}

interface NodeSelectorDialogProps {
  open: boolean
  selected: RuleNodeSelection
  onClose: () => void
  onApply: (selection: RuleNodeSelection) => void
}

interface NodePreview {
  /** 触发本次预览的匹配条件签名，用于判断结果是否仍对应当前输入。 */
  signature: string
  candidates: ProviderNodeWithProvider[]
  matchedKeys?: Set<string>
  error?: string
}

function nodeKey(providerId: string, nodeId: string): string {
  return JSON.stringify([providerId, nodeId])
}

function toRuleNode(node: ProviderNodeWithProvider): RuleNode {
  return {
    providerKind: node.providerKind,
    providerId: node.providerId,
    providerName: node.providerName,
    nodeId: node.id,
    nodeName: node.name,
    hostname: node.hostname,
    port: node.port,
  }
}

const providerLabels: Record<string, string> = {
  openfrp: 'OpenFrp',
  sakurafrp: 'SakuraFrp',
  loliafrp: 'LoliaFrp',
}

function accountLabel(kind: string, name: string) {
  return [providerLabels[kind] ?? kind, name].filter(Boolean).join(' · ')
}

interface NodeCardProps {
  nodes: ProviderNodeWithProvider[]
  checked: boolean | 'mixed'
  onChange?: (checked: boolean) => void
  isSelected: (node: ProviderNodeWithProvider) => boolean
  onToggle: (node: ProviderNodeWithProvider, checked: boolean) => void
}

function NodeCard({ nodes, checked, onChange, isSelected, onToggle }: NodeCardProps) {
  const [expanded, setExpanded] = useState(false)
  const node = nodes.find((item) => item.status === 'online' && !item.loaded) ?? nodes[0]
  const account = accountLabel(node.providerKind, nodes.map((item) => item.providerName).join('、'))
  const online = nodes.some((item) => item.status === 'online')
  const label = (
    <span className="node-picker-info">
      <span className="node-picker-name">{node.name}</span>
      <span className="node-picker-status" data-online={online} data-loaded={node.loaded}>
        {online ? '在线' : '离线'}{node.loaded && ' · 满载'}{node.premium && ' · 高级'}
      </span>
      <span className="node-picker-meta">{account}{node.bandwidth && ` · ${node.bandwidth}`}</span>
    </span>
  )

  return (
    <div className="node-picker-card" data-checked={checked !== false}>
      {onChange ? (
        <Checkbox
          aria-label={`选择节点 ${account} ${node.name}`}
          checked={checked}
          label={label}
          onChange={(_, state) => onChange(state.checked === true)}
        />
      ) : label}
      <Button
        appearance="subtle"
        aria-label={`${node.name} 节点详情`}
        aria-expanded={expanded}
        icon={expanded ? <ChevronUpRegular /> : <ChevronDownRegular />}
        onClick={() => setExpanded(!expanded)}
      />
      {expanded && (
        <div className="node-picker-details">
          {onChange && nodes.length > 1 && nodes.map((item) => (
            <Checkbox key={item.providerId} label={item.providerName} checked={isSelected(item)}
              onChange={(_, data) => onToggle(item, data.checked === true)} />
          ))}
          {node.comments && <strong>{node.comments}</strong>}
          {node.description && <span>{node.description}</span>}
          {node.protocols?.length > 0 && <span>{node.protocols.join(' · ').toUpperCase()}</span>}
          <code>{node.hostname || '地址未公开'}{node.hostname && node.port && `:${node.port}`}</code>
        </div>
      )}
    </div>
  )
}

export function NodeSelectorDialog({
  open,
  selected,
  onClose,
  onApply,
}: NodeSelectorDialogProps) {
  const {
    data,
    error: nodesError,
    loading: nodesLoading,
    reload: reloadNodes,
  } = useRemoteData(api.nodes.list)
  const catalog = useRemoteData(api.catalog.list)
  const accounts = useRemoteData(api.options.providers)
  const loading = nodesLoading || catalog.loading
  const error = nodesError || catalog.error
  const reload = () => {
    reloadNodes()
    catalog.reload()
  }
  const optimizableNodes = useMemo(() => {
    if (!data || !catalog.data) return []
    const supported = new Set(
      catalog.data
        .filter((item) => item.capabilities.nodeOptimization !== false)
        .map((item) => item.kind),
    )
    return data.filter((node) => supported.has(node.providerKind))
  }, [data, catalog.data])
  const unsupportedAccounts = (accounts.data ?? []).filter((account) =>
    catalog.data?.find((item) => item.kind === account.kind)?.capabilities.nodeOptimization === false)
  const hasOptimizableAccount = (accounts.data ?? []).some((account) =>
    catalog.data?.find((item) => item.kind === account.kind)?.capabilities.nodeOptimization !== false)
  const content = useRef<HTMLDivElement>(null)
  const [mode, setMode] = useState<'manual' | 'regex'>(selected.selector ? 'regex' : 'manual')
  const [selectedMap, setSelectedMap] = useState<Record<string, RuleNode>>(() =>
    Object.fromEntries(
      selected.nodes.map((node) => [nodeKey(node.providerId, node.nodeId), node]),
    ),
  )
  const [providerFilter, setProviderFilter] = useState<string[]>(() =>
    selected.selector?.providerIds ?? (selected.selector?.providerId ? [selected.selector.providerId] : []))
  const [pattern, setPattern] = useState(selected.selector?.pattern ?? '')
  const [titlePattern, setTitlePattern] = useState(selected.selector?.titlePattern ?? '')
  const [descriptionPattern, setDescriptionPattern] = useState(
    selected.selector?.descriptionPattern ?? '',
  )
  const [onlineOnly, setOnlineOnly] = useState(selected.selector?.onlineOnly ?? false)
  const [regions, setRegions] = useState<string[]>(selected.selector?.regions ?? [])
  const [preview, setPreview] = useState<NodePreview | null>(null)
  const regexMode = mode === 'regex'
  const trimmedPattern = pattern.trim()
  const trimmedTitlePattern = titlePattern.trim()
  const trimmedDescriptionPattern = descriptionPattern.trim()
  const regexSet = Boolean(
    trimmedPattern || trimmedTitlePattern || trimmedDescriptionPattern,
  )
  const previewSignature = JSON.stringify([
    trimmedPattern,
    trimmedTitlePattern,
    trimmedDescriptionPattern,
  ])

  const regionOptions = useMemo(() => {
    const set = new Set<string>()
    for (const node of optimizableNodes) {
      if (node.region) set.add(node.region)
    }
    for (const region of regions) set.add(region)
    return [...set].sort((a, b) => a.localeCompare(b, 'zh-CN'))
  }, [optimizableNodes, regions])

  const providers = new Map(
    (accounts.data ?? [])
      .filter((account) => catalog.data?.find((item) => item.kind === account.kind)?.capabilities.nodeOptimization !== false)
      .map((account) => [account.id, accountLabel(account.kind, account.name)]),
  )
  for (const node of optimizableNodes) {
    providers.set(node.providerId, accountLabel(node.providerKind, node.providerName))
  }
  for (const id of providerFilter) {
    if (!providers.has(id)) providers.set(id, id)
  }

  const candidates = useMemo(
    () =>
      optimizableNodes.filter(
        (node) =>
          (!providerFilter.length || providerFilter.includes(node.providerId)) &&
          (!onlineOnly || node.status === 'online') &&
          (regions.length === 0 || regions.includes(node.region)),
      ),
    [optimizableNodes, providerFilter, onlineOnly, regions],
  )

  // 桌面端的筛选栏固定在滚动区顶部，更改条件时从第一组结果开始浏览。
  useEffect(() => {
    content.current?.scrollTo({ top: 0 })
  }, [candidates, mode, previewSignature])

  useEffect(() => {
    if (!regexMode || !regexSet || loading) {
      return
    }
    let active = true
    const timer = window.setTimeout(async () => {
      try {
        const result = await api.rules.previewNodes({
          pattern: trimmedPattern || undefined,
          titlePattern: trimmedTitlePattern || undefined,
          descriptionPattern: trimmedDescriptionPattern || undefined,
          nodes: candidates.map((node) => ({
            key: nodeKey(node.providerId, node.id),
            name: node.name,
            comments: node.comments,
            description: node.description,
          })),
        })
        if (active) {
          setPreview({
            signature: previewSignature,
            candidates,
            matchedKeys: new Set(result.matched ?? []),
          })
        }
      } catch (previewError) {
        if (active) {
          setPreview({
            signature: previewSignature,
            candidates,
            error: getErrorMessage(previewError),
          })
        }
      }
    }, 250)
    return () => {
      active = false
      window.clearTimeout(timer)
    }
  }, [
    regexMode,
    regexSet,
    previewSignature,
    trimmedPattern,
    trimmedTitlePattern,
    trimmedDescriptionPattern,
    candidates,
    loading,
  ])

  const currentPreview =
    preview?.signature === previewSignature && preview.candidates === candidates
      ? preview
      : null
  const previewPending = regexMode && regexSet && !currentPreview
  const autoReady = regexSet ? Boolean(currentPreview?.matchedKeys) : regions.length > 0 || providerFilter.length > 0

  let matcher: RegExp | null = null
  let regexError: string | null = null
  if (regexMode) {
    regexError = currentPreview?.error ?? null
  } else if (pattern.trim()) {
    try {
      matcher = new RegExp(pattern, 'i')
    } catch {
      regexError = '正则表达式不合法'
    }
  }

  const filtered = candidates.filter((node) =>
    regexMode
      ? regexSet
        ? currentPreview?.matchedKeys?.has(nodeKey(node.providerId, node.id)) === true
        : autoReady
      : !regexError && (!matcher || matcher.test(node.name)),
  )

  const selectedNodes = regexMode ? filtered.map(toRuleNode) : Object.values(selectedMap)
  const isSelected = (node: ProviderNodeWithProvider) =>
    selectedMap[nodeKey(node.providerId, node.id)] !== undefined
  const allFilteredSelected = filtered.length > 0 && filtered.every(isSelected)
  const physical = new Map<string, ProviderNodeWithProvider[]>()
  for (const node of filtered) {
    const key = nodeKey(node.providerKind, node.id)
    const group = physical.get(key)
    if (group) group.push(node)
    else physical.set(key, [node])
  }
  const groups = new Map<string, ProviderNodeWithProvider[][]>()
  for (const batch of physical.values()) {
    const region = batch[0].region || '未知区域'
    const group = groups.get(region)
    if (group) group.push(batch)
    else groups.set(region, [batch])
  }

  // 与完整的账户节点列表比较，避免把筛选隐藏的节点当作缺失节点。
  const knownKeys = new Set(optimizableNodes.map((node) => nodeKey(node.providerId, node.id)))
  const missingNodes = regexMode || loading ? [] : selectedNodes.filter(
    (node) => !knownKeys.has(nodeKey(node.providerId, node.nodeId)),
  )

  const updateSelection = (nodes: RuleNode[], checked: boolean) => {
    setSelectedMap((current) => {
      const next = { ...current }
      for (const node of nodes) {
        const key = nodeKey(node.providerId, node.nodeId)
        if (checked) next[key] = node
        else delete next[key]
      }
      return next
    })
  }

  const applySelection = () => {
    onApply({
      nodes: selectedNodes,
      selector: regexMode
        ? {
            pattern: trimmedPattern,
            ...(trimmedTitlePattern ? { titlePattern: trimmedTitlePattern } : {}),
            ...(trimmedDescriptionPattern
              ? { descriptionPattern: trimmedDescriptionPattern }
              : {}),
            regions: regions.length > 0 ? regions : undefined,
            providerIds: providerFilter.length ? providerFilter : undefined,
            onlineOnly,
          }
        : undefined,
    })
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(_, state) => {
        if (!state.open) onClose()
      }}
    >
      <DialogSurface className="node-picker" data-empty={!loading && optimizableNodes.length === 0}>
        <DialogBody>
          <DialogTitle
            action={
              <Button
                appearance="subtle"
                aria-label="关闭节点选择"
                icon={<DismissRegular />}
                onClick={onClose}
              />
            }
          >
            选择节点
          </DialogTitle>
          <DialogContent ref={content}>
            <div className="node-picker-tools">
              <div className="node-picker-row">
                <TabList
                  aria-label="节点选择方式"
                  selectedValue={mode}
                  onTabSelect={(_, tab) => setMode(tab.value === 'regex' ? 'regex' : 'manual')}
                >
                  <Tab value="manual">手动勾选</Tab>
                  <Tab value="regex">自动匹配</Tab>
                </TabList>
                <Button
                  appearance="subtle"
                  aria-label="重新获取节点"
                  title="重新获取节点"
                  icon={<ArrowClockwiseRegular />}
                  disabled={loading || accounts.loading}
                  onClick={() => {
                    setPreview(null)
                    reload()
                    accounts.reload()
                  }}
                />
              </div>
              <div className="node-picker-filters">
                <Input
                  aria-label="节点名称正则"
                  contentBefore={<SearchRegular />}
                  value={pattern}
                  placeholder={regexMode ? '名称正则，如 香港|HK' : '搜索节点名称，支持正则'}
                  onChange={(_, input) => setPattern(input.value)}
                />
                <Dropdown
                  aria-label="服务商账户"
                  multiselect
                  clearable
                  placeholder="全部账户"
                  selectedOptions={providerFilter}
                  value={providerFilter.length > 1 ? `已选 ${providerFilter.length} 个账户` : providers.get(providerFilter[0]) ?? ''}
                  onOptionSelect={(_, data) => setProviderFilter(data.selectedOptions)}
                >
                  {Array.from(providers, ([id, name]) => (
                    <Option key={id} value={id} text={name}>{name}</Option>
                  ))}
                </Dropdown>
                <Dropdown
                  aria-label="节点地区"
                  multiselect
                  clearable
                  placeholder="全部地区"
                  value={regions.join('、')}
                  selectedOptions={regions}
                  onOptionSelect={(_, options) => setRegions(options.selectedOptions)}
                >
                  {regionOptions.map((region) => (
                    <Option key={region} value={region}>{region}</Option>
                  ))}
                </Dropdown>
                <Checkbox
                  checked={onlineOnly}
                  label="仅在线节点"
                  onChange={(_, option) => setOnlineOnly(option.checked === true)}
                />
                {regexMode && (
                  <>
                    <Input
                      aria-label="节点标题正则"
                      value={titlePattern}
                      placeholder="标题正则，如 专线|IEPL"
                      onChange={(_, input) => setTitlePattern(input.value)}
                    />
                    <Input
                      className="node-picker-description"
                      aria-label="节点简介正则"
                      value={descriptionPattern}
                      placeholder="简介正则，如 流媒体|解锁"
                      onChange={(_, input) => setDescriptionPattern(input.value)}
                    />
                  </>
                )}
              </div>
              <span className="node-picker-note">
                {regexMode ? '选择账户、地区或填写正则，多个条件需同时满足。' : '筛选不会清除已选项。'}
                同一服务商的相同节点合并展示，{regexMode ? '各账户均参与调度。' : '展开可单独勾选账户。'}
              </span>
            </div>

            {regexError && (
              <MessageBar intent="error"><MessageBarBody>{regexError}</MessageBarBody></MessageBar>
            )}
            {(error || accounts.error) && (
              <MessageBar intent="error"><MessageBarBody>{error ?? accounts.error}</MessageBarBody></MessageBar>
            )}
            {missingNodes.length > 0 && (
              <div className="node-picker-missing">
                <span>本次未获取到的已选节点</span>
                {missingNodes.map((node) => (
                  <Button
                    key={nodeKey(node.providerId, node.nodeId)}
                    size="small"
                    icon={<DismissRegular />}
                    iconPosition="after"
                    aria-label={`移除 ${node.providerName} ${node.nodeName}`}
                    onClick={() => updateSelection([node], false)}
                  >
                    {node.providerName} · {node.nodeName}
                  </Button>
                ))}
              </div>
            )}
            {loading || previewPending ? (
              <Spinner className="node-picker-empty" label={loading ? '正在读取服务商节点…' : '正在匹配节点…'} />
            ) : filtered.length === 0 ? (
              !regexError && !error && (
                <div className="node-picker-empty">
                  {accounts.data?.length === 0 && optimizableNodes.length === 0
                    ? '请先在「服务商账户」添加账户。'
                    : unsupportedAccounts.length > 0 && !hasOptimizableAccount
                      ? '该服务商不支持节点优选，请新建隧道时选择「普通创建（选择节点）」'
                    : regexMode && !autoReady
                      ? '设置条件后可在这里预览匹配结果'
                      : '没有匹配的节点'}
                </div>
              )
            ) : (
              <>
                {!regexMode && (
                  <div className="node-picker-row">
                    <span className="node-picker-note">{groups.size} 个地区 · {physical.size} 个节点</span>
                    <Button
                      appearance="transparent"
                      size="small"
                      onClick={() => updateSelection(filtered.map(toRuleNode), !allFilteredSelected)}
                    >
                      {allFilteredSelected ? '取消全选筛选结果' : '全选筛选结果'}
                    </Button>
                  </div>
                )}
                {Array.from(groups, ([region, batches]) => {
                  const nodes = batches.flat()
                  const selectedCount = batches.filter((batch) => batch.some(isSelected)).length
                  const allSelected = nodes.every(isSelected)
                  const regionAction = allSelected ? '取消全选' : '全选'
                  return (
                    <section key={region} className="node-picker-region" aria-label={region}>
                      <div className="node-picker-row">
                        <h3><LocationRegular aria-hidden="true" />{region}</h3>
                        <span className="node-picker-note">
                          {regexMode ? `${batches.length} 个节点` : `${selectedCount} / ${batches.length}`}
                        </span>
                        {!regexMode && (
                          <Button
                            size="small"
                            appearance="subtle"
                            aria-label={`${regionAction}${region}的筛选结果`}
                            onClick={() => updateSelection(nodes.map(toRuleNode), !allSelected)}
                          >
                            {regionAction}
                          </Button>
                        )}
                      </div>
                      <div className="node-picker-grid">
                        {batches.map((batch) => (
                          <NodeCard
                            key={nodeKey(batch[0].providerKind, batch[0].id)}
                            nodes={batch}
                            checked={regexMode ? false : batch.every(isSelected) || (batch.some(isSelected) && 'mixed')}
                            isSelected={isSelected}
                            onToggle={(item, checked) => updateSelection([toRuleNode(item)], checked)}
                            onChange={regexMode ? undefined : (checked) => updateSelection(batch.map(toRuleNode), checked)}
                          />
                        ))}
                      </div>
                    </section>
                  )
                })}
              </>
            )}
          </DialogContent>
          <DialogActions fluid>
            <div className="node-picker-summary">
              <span aria-live="polite">
                {regexMode ? '当前匹配' : '已选择'} <strong>{groupRuleNodes(selectedNodes).length}</strong> 个节点
                {' · '}{new Set(selectedNodes.map((node) => node.providerId)).size} 个账户
              </span>
              {!regexMode && selectedNodes.length > 0 && (
                <Button appearance="subtle" size="small" onClick={() => setSelectedMap({})}>清空已选</Button>
              )}
            </div>
            <Button appearance="secondary" onClick={onClose}>取消</Button>
            <Button
              appearance="primary"
              disabled={regexMode ? !autoReady || loading : selectedNodes.length === 0}
              onClick={applySelection}
            >
              {regexMode ? '应用匹配条件' : '应用选择'}
            </Button>
          </DialogActions>
        </DialogBody>
      </DialogSurface>
    </Dialog>
  )
}
