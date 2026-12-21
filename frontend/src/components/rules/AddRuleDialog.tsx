import { useState } from 'react'
import type { FormEvent } from 'react'
import {
  Button, Checkbox, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Input, MessageBar, MessageBarBody, Select, Text,
} from '@fluentui/react-components'
import {
  ArrowShuffleRegular, ChevronRightRegular, DismissRegular, GlobeLocationRegular, TopSpeedRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { CreateRuleInput, FrpcRule, RuleSpeedProbe, RuleStrategy } from '../../api/types'
import { NodeSelectorDialog } from './NodeSelectorDialog'
import type { RuleNodeSelection } from './NodeSelectorDialog'
import {
  DEFAULT_RULE_PING_COUNT,
  groupRuleNodes,
  MAX_RULE_PING_COUNT,
  MIN_RULE_PING_COUNT,
  RULE_SPEED_PROBE_OPTIONS,
  RULE_STRATEGY_OPTIONS,
  validateRulePingCount,
} from './ruleMeta'
import {
  DEFAULT_LIVENESS_CRON,
  DEFAULT_RULE_CRON,
  intervalUnits,
  livenessIntervalCron,
  livenessIntervalError,
  parseLivenessInterval,
  parseSchedule,
  scheduleCron,
  scheduleError,
} from './ruleSchedule'
import type { LivenessInterval } from './ruleSchedule'
import { RuleScheduleField } from './RuleScheduleField'
import '../../styles/rules.css'

interface AddRuleDialogProps {
  rule?: FrpcRule
  onClose: () => void
  onSaved: (rule: FrpcRule) => void
}

function SelectionSummary({ nodes, selector }: RuleNodeSelection) {
  if (!selector && !nodes.length) return <span>选择节点</span>

  const groups = groupRuleNodes(nodes)
  const preview = selector
    ? [selector.providerIds?.length ? `${selector.providerIds.length} 个账户` : '', selector.regions?.join('、'), selector.pattern, selector.titlePattern, selector.descriptionPattern]
        .filter(Boolean).join(' · ')
    : groups.slice(0, 3).map(([node]) => node.nodeName).join('、') + (groups.length > 3 ? '…' : '')
  return (
    <span className="rule-selection-summary">
      <strong>{selector ? '自动匹配' : '已选择'} {groups.length} 个节点</strong>
      <span title={preview}>{preview}</span>
    </span>
  )
}

export function AddRuleDialog({ rule, onClose, onSaved }: AddRuleDialogProps) {
  const [name, setName] = useState(rule?.name ?? '')
  const [scheduleEnabled, setScheduleEnabled] = useState(() => rule ? rule.scheduleEnabled : true)
  const [schedule, setSchedule] = useState(() => parseSchedule(rule?.cron || DEFAULT_RULE_CRON))
  const [livenessEnabled, setLivenessEnabled] = useState(() => rule ? rule.livenessEnabled : false)
  const [livenessInterval, setLivenessInterval] = useState<LivenessInterval>(() =>
    parseLivenessInterval(rule?.livenessCron || DEFAULT_LIVENESS_CRON),
  )
  const [strategy, setStrategy] = useState<RuleStrategy>(rule?.strategy ?? 'speed')
  const [speedProbe, setSpeedProbe] = useState<RuleSpeedProbe>(rule?.speedProbe || 'tcping')
  const [pingCount, setPingCount] = useState(() =>
    String(rule?.pingCount || DEFAULT_RULE_PING_COUNT),
  )
  const [selection, setSelection] = useState<RuleNodeSelection>(() =>
    rule ? { nodes: rule.nodes, selector: rule.nodeSelector } : { nodes: [] },
  )
  const [selectorOpen, setSelectorOpen] = useState(false)
  const [submitted, setSubmitted] = useState(false)
  const [requestError, setRequestError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const { nodes, selector } = selection
  const hasSelection = Boolean(selector || nodes.length)
  const planError = scheduleEnabled ? scheduleError(schedule) : undefined
  const livenessError = livenessEnabled ? livenessIntervalError(livenessInterval) : undefined
  const pingCountError = validateRulePingCount(pingCount)

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setSubmitted(true)
    if (
      submitting ||
      !name.trim() ||
      planError ||
      livenessError ||
      (strategy === 'speed' && pingCountError) ||
      !hasSelection
    ) return

    const payload: CreateRuleInput = {
      name: name.trim(),
      scheduleEnabled,
      cron: scheduleEnabled ? scheduleCron(schedule) : (scheduleError(schedule) ? '' : scheduleCron(schedule)),
      livenessEnabled,
      ...(livenessEnabled ? { livenessCron: livenessIntervalCron(livenessInterval) } : {}),
      strategy,
      speedProbe: strategy === 'speed' ? speedProbe : 'tcping',
      pingCount: strategy === 'speed' ? Number(pingCount) : DEFAULT_RULE_PING_COUNT,
      ...(selector ? { nodeSelector: selector } : { nodes }),
    }
    setSubmitting(true)
    setRequestError('')
    try {
      const saved = rule
        ? await api.rules.update(rule.id, payload)
        : await api.rules.create(payload)
      onSaved(saved)
    } catch (error) {
      setRequestError(getErrorMessage(error))
    } finally {
      setSubmitting(false)
    }
  }

  if (selectorOpen) {
    return (
      <NodeSelectorDialog
        open
        selected={selection}
        onClose={() => setSelectorOpen(false)}
        onApply={(nextSelection) => {
          setSelection(nextSelection)
          setSelectorOpen(false)
          setRequestError('')
        }}
      />
    )
  }

  return (
    <Dialog open onOpenChange={(_, data) => {
      if (!data.open && !submitting) onClose()
    }}>
      <DialogSurface className="rule-dialog">
        <form onSubmit={handleSubmit} noValidate>
          <DialogBody>
            <DialogTitle action={
              <Button type="button" aria-label="关闭" appearance="subtle" icon={<DismissRegular />}
                disabled={submitting} onClick={onClose} />
            }>
              {rule ? '编辑' : '新建'}节点调度规则
            </DialogTitle>
            <DialogContent>
              <Field label="规则名称" required validationMessage={submitted && !name.trim() ? '请输入规则名称' : undefined}>
                <Input value={name} placeholder="例如，华东低延迟节点" autoComplete="off"
                  disabled={submitting} onChange={(_, data) => setName(data.value)} />
              </Field>

              <Field label="候选节点" required validationMessage={submitted && !hasSelection ? '请选择节点或设置自动匹配条件' : undefined}>
                <button type="button" className="rule-selection" disabled={submitting}
                  onClick={() => setSelectorOpen(true)}>
                  <GlobeLocationRegular />
                  <SelectionSummary {...selection} />
                  <ChevronRightRegular />
                </button>
              </Field>

              <fieldset>
                <legend>节点选择方式</legend>
                <div className="rule-strategies">
                  {RULE_STRATEGY_OPTIONS.map(({ value, label, description }) => (
                    <label key={value}>
                      {value === 'speed' ? <TopSpeedRegular /> : <ArrowShuffleRegular />}
                      <strong>{label}</strong>
                      <input type="radio" name="strategy" checked={strategy === value} value={value}
                        disabled={submitting} onChange={() => setStrategy(value)} />
                      <span>{description}</span>
                    </label>
                  ))}
                </div>
              </fieldset>

              {strategy === 'speed' ? (
                <div className="rule-speed-options">
                  <Field
                    label="速度检测方式"
                    hint={
                      RULE_SPEED_PROBE_OPTIONS.find((option) => option.value === speedProbe)
                        ?.description
                    }
                  >
                    <Select
                      value={speedProbe}
                      disabled={submitting}
                      onChange={(_, data) => {
                        setSpeedProbe(data.value as RuleSpeedProbe)
                        setRequestError('')
                      }}
                    >
                      {RULE_SPEED_PROBE_OPTIONS.map((option) => (
                        <option key={option.value} value={option.value}>
                          {option.label}
                          {option.value === 'tcping' ? '（默认）' : ''}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field
                    label="探测次数"
                    required
                    hint={`每个候选节点连续探测 ${MIN_RULE_PING_COUNT}-${MAX_RULE_PING_COUNT} 次，默认 ${DEFAULT_RULE_PING_COUNT} 次`}
                    validationMessage={submitted ? pingCountError : undefined}
                  >
                    <Input
                      type="number"
                      min={MIN_RULE_PING_COUNT}
                      max={MAX_RULE_PING_COUNT}
                      step={1}
                      contentAfter="次"
                      value={pingCount}
                      disabled={submitting}
                      onChange={(_, data) => {
                        setPingCount(data.value)
                        setRequestError('')
                      }}
                    />
                  </Field>
                </div>
              ) : (
                <p className="rule-schedule-note rule-random-note">
                  随机选择不会测试节点延迟；创建失败时仍会按物理节点切换账户，再尝试下一个节点。
                </p>
              )}

              <fieldset>
                <legend>触发选项</legend>
                <div className="rule-trigger-box">
                  <div className="rule-trigger-item">
                    <Checkbox
                      label="定时触发"
                      checked={scheduleEnabled}
                      disabled={submitting}
                      onChange={(_, data) => {
                        setScheduleEnabled(Boolean(data.checked))
                        setRequestError('')
                      }}
                    />
                    <Text size={200} className="rule-trigger-desc">
                      按固定间隔（如每隔几小时）或 Cron 计划定时触发重新优选，默认每天凌晨 5 点。
                    </Text>
                    {scheduleEnabled ? (
                      <div className="rule-trigger-body">
                        <RuleScheduleField
                          value={schedule}
                          disabled={submitting}
                          error={submitted ? planError : undefined}
                          onChange={(value) => {
                            setSchedule(value)
                            setRequestError('')
                          }}
                        />
                      </div>
                    ) : null}
                  </div>

                  <div className="rule-trigger-divider" />

                  <div className="rule-trigger-item">
                    <Checkbox
                      label="存活检测"
                      checked={livenessEnabled}
                      disabled={submitting}
                      onChange={(_, data) => {
                        setLivenessEnabled(Boolean(data.checked))
                        setRequestError('')
                      }}
                    />
                    <Text size={200} className="rule-trigger-desc">
                      每隔指定时间检测一次服务存活性并将结果展示在「服务状态」中；若超时或无法连接，则自动触发重新优选并排除当前节点。
                    </Text>
                    {livenessEnabled ? (
                      <div className="rule-trigger-body">
                        <div className="rule-liveness-row">
                          <Input
                            aria-label="存活检测间隔"
                            aria-invalid={Boolean(submitted && livenessError)}
                            type="number"
                            min={livenessInterval.unit === 's' ? 30 : 1}
                            contentBefore="每"
                            value={livenessInterval.amount}
                            disabled={submitting}
                            onChange={(_, data) => {
                              setLivenessInterval((current) => ({ ...current, amount: data.value }))
                              setRequestError('')
                            }}
                          />
                          <Select
                            aria-label="存活检测间隔单位"
                            value={livenessInterval.unit}
                            disabled={submitting}
                            onChange={(_, data) => {
                              const unit = data.value as LivenessInterval['unit']
                              setLivenessInterval((current) => ({
                                unit,
                                amount: unit === 's' && Number(current.amount) < 30 ? '30' : current.amount,
                              }))
                              setRequestError('')
                            }}
                          >
                            {Object.entries(intervalUnits).map(([unit, label]) => (
                              <option key={unit} value={unit}>{label}</option>
                            ))}
                          </Select>
                        </div>
                        {submitted && livenessError ? (
                          <Text role="alert" size={200} className="rule-trigger-error">{livenessError}</Text>
                        ) : (
                          <Text size={200} className="rule-trigger-hint">
                            最短检测间隔 30 秒，仅对运行中的 TCP / HTTP / HTTPS 隧道执行 TCPing。
                          </Text>
                        )}
                      </div>
                    ) : null}
                  </div>
                </div>
              </fieldset>
              {requestError && (
                <MessageBar intent="error"><MessageBarBody>{requestError}</MessageBarBody></MessageBar>
              )}
            </DialogContent>
            <DialogActions fluid>
              <Button type="button" disabled={submitting} onClick={onClose}>取消</Button>
              <Button appearance="primary" type="submit" disabled={submitting}>
                {submitting ? '保存中…' : rule ? '保存修改' : '创建规则'}
              </Button>
            </DialogActions>
          </DialogBody>
        </form>
      </DialogSurface>
    </Dialog>
  )
}
