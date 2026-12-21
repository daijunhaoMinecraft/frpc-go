import { useState } from 'react'

import {
  Button,
  Field,
  Input,
  MessageBar,
  MessageBarBody,
  Spinner,
  Switch,
} from '@fluentui/react-components'
import { SaveRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../../api/client'
import type { Settings } from '../../api/types'
import { useRemoteData } from '../../hooks/useRemoteData'
import { formatTrafficMiB } from '../../utils/format'

function thresholdError(value: string): string | undefined {
  const trimmed = value.trim()
  if (!/^\d+$/.test(trimmed)) {
    return '请输入不小于 0 的整数'
  }
  const threshold = Number(trimmed)
  if (!Number.isSafeInteger(threshold) || threshold < 0) {
    return '剩余流量阈值无效'
  }
  return undefined
}

export function TrafficThresholdSettings() {
  const { data, error, reload } = useRemoteData(api.settings.get)

  if (error) {
    return (
      <MessageBar intent="error">
        <MessageBarBody>{error}</MessageBarBody>
        <Button size="small" onClick={reload}>
          重试
        </Button>
      </MessageBar>
    )
  }
  if (!data) {
    return <Spinner label="正在读取设置" />
  }

  return <TrafficThresholdForm initial={data} />
}

function TrafficThresholdForm({ initial }: { initial: Settings }) {
  const initialValue = initial.trafficThresholdMiB ?? 0
  const [saved, setSaved] = useState(initial)
  const [premium, setPremium] = useState(initial.preferPremiumNodes)
  const [value, setValue] = useState(String(initialValue))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const invalid = thresholdError(value)
  const parsed = invalid ? 0 : Number(value.trim())

  async function save() {
    if (invalid) {
      setError(invalid)
      return
    }
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const settings = await api.settings.setScheduling(parsed, premium)
      const next = settings.trafficThresholdMiB ?? 0
      setSaved(settings)
      setValue(String(next))
      setNotice(
        next === 0
          ? '已保存调度偏好，流量保护已关闭。'
          : `已保存，剩余流量不超过 ${formatTrafficMiB(next)} 时将停止使用该账户。`,
      )
    } catch (failure) {
      setError(getErrorMessage(failure))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form
      className="settings-form"
      onSubmit={(event) => {
        event.preventDefault()
        void save()
      }}
    >
      <Field hint="优先选择服务商标记为 VIP 或限定高级用户组的可用节点。同档节点仍按规则测速或随机排序。">
        <Switch label="高级节点优先" checked={premium} disabled={busy}
          onChange={(_, data) => { setPremium(data.checked); setNotice(''); setError('') }} />
      </Field>
      <Field
        label="剩余流量阈值"
        hint="每分钟检查一次。剩余流量达到或低于阈值时，调度隧道切换账户，固定节点隧道停止。订阅「节点优选结果」可接收推送。填 0 关闭。"
        validationMessage={invalid ?? undefined}
      >
        <Input
          className="traffic-threshold-field"
          type="number"
          min={0}
          step={1}
          contentAfter="MiB"
          value={value}
          disabled={busy}
          onChange={(_, data) => {
            setError('')
            setNotice('')
            setValue(data.value)
          }}
        />
      </Field>
      <div className="settings-form-actions">
        <Button
          type="submit"
          appearance="primary"
          icon={<SaveRegular />}
          disabled={busy || Boolean(invalid) || (parsed === saved.trafficThresholdMiB && premium === saved.preferPremiumNodes)}
        >
          {busy ? '保存中…' : '保存修改'}
        </Button>
      </div>
      {(error || notice) && (
        <MessageBar intent={error ? 'error' : 'success'}>
          <MessageBarBody>{error || notice}</MessageBarBody>
        </MessageBar>
      )}
    </form>
  )
}
