import { useState } from 'react'

import {
  Button,
  Field,
  Input,
  MessageBar,
  MessageBarBody,
  Spinner,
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
  const [saved, setSaved] = useState(initialValue)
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
      const settings = await api.settings.setTrafficThreshold(parsed)
      const next = settings.trafficThresholdMiB ?? 0
      setSaved(next)
      setValue(String(next))
      setNotice(
        next === 0
          ? '已关闭剩余流量阈值保护。'
          : `已保存，剩余流量低于 ${formatTrafficMiB(next)} 时将自动停用并重新优选。`,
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
      <Field
        label="剩余流量阈值"
        className="traffic-threshold-field"
        hint={`账户剩余流量低于该值时，将停止使用该账户并重新优选隧道；设为 0 表示关闭。（当前：${saved === 0 ? '关闭' : formatTrafficMiB(saved)}）`}
        validationMessage={invalid ?? undefined}
      >
        <Input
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
          disabled={busy || Boolean(invalid) || parsed === saved}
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
