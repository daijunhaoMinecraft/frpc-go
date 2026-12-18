import { useState } from 'react'
import type { FormEvent } from 'react'
import {
  Button, Dialog, DialogActions, DialogBody, DialogContent, DialogSurface, DialogTitle,
  Field, Input, MessageBar, MessageBarBody,
} from '@fluentui/react-components'
import {
  ChevronRightRegular, DismissRegular, GlobeLocationRegular, ShieldCheckmarkRegular, TopSpeedRegular,
} from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { CreateRuleInput, FrpcRule, RuleStrategy } from '../../api/types'
import { NodeSelectorDialog } from './NodeSelectorDialog'
import type { RuleNodeSelection } from './NodeSelectorDialog'
import {
  DEFAULT_RULE_PING_COUNT,
  MAX_RULE_PING_COUNT,
  MIN_RULE_PING_COUNT,
  RULE_STRATEGY_OPTIONS,
  validateRulePingCount,
} from './ruleMeta'
import { parseSchedule, scheduleCron, scheduleError } from './ruleSchedule'
import { RuleScheduleField } from './RuleScheduleField'
import '../../styles/rules.css'

interface AddRuleDialogProps {
  rule?: FrpcRule
  onClose: () => void
  onSaved: (rule: FrpcRule) => void
}

function SelectionSummary({ nodes, selector }: RuleNodeSelection) {
  if (!selector && !nodes.length) return <span>选择节点</span>

  const preview = selector
    ? [selector.regions?.join('、'), selector.pattern, selector.titlePattern, selector.descriptionPattern]
        .filter(Boolean).join(' · ')
    : nodes.slice(0, 3).map((node) => node.nodeName).join('、') + (nodes.length > 3 ? '…' : '')
  return (
    <span className="rule-selection-summary">
      <strong>{selector ? '自动匹配' : '已选择'} {nodes.length} 个节点</strong>
      <span title={preview}>{preview}</span>
    </span>
  )
}

export function AddRuleDialog({ rule, onClose, onSaved }: AddRuleDialogProps) {
  const [name, setName] = useState(rule?.name ?? '')
  const [schedule, setSchedule] = useState(() => parseSchedule(rule?.cron))
  const [strategy, setStrategy] = useState<RuleStrategy>(rule?.strategy ?? 'speed')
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
  const planError = scheduleError(schedule)
  const pingCountError = validateRulePingCount(pingCount)

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setSubmitted(true)
    if (submitting || !name.trim() || planError || pingCountError || !hasSelection) return

    const payload: CreateRuleInput = {
      name: name.trim(),
      cron: scheduleCron(schedule),
      strategy,
      pingCount: Number(pingCount),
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
                <legend>检测方式</legend>
                <div className="rule-strategies">
                  {RULE_STRATEGY_OPTIONS.map(({ value, label, description }) => (
                    <label key={value}>
                      {value === 'speed' ? <TopSpeedRegular /> : <ShieldCheckmarkRegular />}
                      <strong>{label}</strong>
                      <input type="radio" name="strategy" checked={strategy === value} value={value}
                        disabled={submitting} onChange={() => setStrategy(value)} />
                      <span>{description}</span>
                    </label>
                  ))}
                </div>
              </fieldset>

              <Field
                label="Ping 次数"
                required
                className="rule-ping-field"
                hint={`每次优选对每个候选节点执行的 TCP 探测次数（${MIN_RULE_PING_COUNT}-${MAX_RULE_PING_COUNT}，默认 ${DEFAULT_RULE_PING_COUNT}）`}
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

              <fieldset>
                <legend>节点池更新与检测</legend>
                <RuleScheduleField value={schedule} disabled={submitting} error={submitted ? planError : undefined}
                  onChange={(value) => {
                    setSchedule(value)
                    setRequestError('')
                  }} />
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
