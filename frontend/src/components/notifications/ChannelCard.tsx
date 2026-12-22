import { useState } from 'react'
import type { FormEvent } from 'react'

import {
  Badge,
  Button,
  Card,
  CardHeader,
  Checkbox,
  Field,
  Input,
  MessageBar,
  MessageBarBody,
  Switch,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { DeleteRegular, KeyRegular, SendRegular } from '@fluentui/react-icons'

import type {
  NotificationChannel,
  NotificationEvent,
  NotificationKindInfo,
} from '../../api/types'
import { formatDateTime } from '../../utils/date'
import { NOTIFICATION_EVENT_OPTIONS } from './notificationMeta'
import type { ChannelNotice } from './notificationMeta'

const useStyles = makeStyles({
  card: {
    minWidth: 0,
  },
  titleGroup: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalXS,
  },
  enableRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
  },
  section: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
  },
  events: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
  },
  eventLabel: {
    display: 'flex',
    flexDirection: 'column',
    gap: '1px',
  },
  eventHint: {
    color: tokens.colorNeutralForeground3,
  },
  hint: {
    color: tokens.colorNeutralForeground3,
  },
  warning: {
    color: tokens.colorStatusWarningForeground1,
  },
  actions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  keyForm: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
    padding: tokens.spacingVerticalM,
    border: `1px solid ${tokens.colorNeutralStroke2}`,
    borderRadius: tokens.borderRadiusMedium,
    backgroundColor: tokens.colorNeutralBackground2,
  },
  keyActions: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  footnote: {
    paddingTop: tokens.spacingVerticalS,
    color: tokens.colorNeutralForeground3,
    borderTop: `1px solid ${tokens.colorNeutralStroke2}`,
  },
})

interface ChannelCardProps {
  channel: NotificationChannel
  /** 渠道类型描述，用于展示类型名称与密钥标签。 */
  kindInfo: NotificationKindInfo
  /** 该渠道有 PATCH/测试/删除请求进行中时禁用所有操作。 */
  busy: boolean
  notice?: ChannelNotice
  onToggleEnabled: (enabled: boolean) => void
  onToggleEvent: (event: NotificationEvent, subscribed: boolean) => void
  onTestPush: () => Promise<void>
  /** 返回是否保存成功，成功后才收起行内输入框。 */
  onReplaceSendKey: (sendKey: string) => Promise<boolean>
  onDelete: () => void
}

/** 单个推送渠道卡片：启用开关、订阅事件、替换密钥、测试推送与删除。 */
export function ChannelCard({
  channel,
  kindInfo,
  busy,
  notice,
  onToggleEnabled,
  onToggleEvent,
  onTestPush,
  onReplaceSendKey,
  onDelete,
}: ChannelCardProps) {
  const classes = useStyles()
  const [editingKey, setEditingKey] = useState(false)
  const [keyValue, setKeyValue] = useState('')
  const [keyError, setKeyError] = useState<string | undefined>(undefined)
  const [savingKey, setSavingKey] = useState(false)
  const [testing, setTesting] = useState(false)

  const openKeyEditor = () => {
    setKeyValue('')
    setKeyError(undefined)
    setEditingKey(true)
  }

  const closeKeyEditor = () => {
    if (busy || savingKey) {
      return
    }
    setEditingKey(false)
    setKeyValue('')
    setKeyError(undefined)
  }

  const handleKeySubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (busy || savingKey) {
      return
    }
    const nextKey = keyValue.trim()
    if (!nextKey && !channel.configured) {
      setKeyError(`请输入 ${kindInfo.secretLabel}`)
      return
    }
    if (
      !nextKey &&
      channel.configured &&
      !window.confirm(
        `确定移除推送渠道「${channel.name}」已保存的 ${kindInfo.secretLabel}？移除后该渠道无法发送推送。`,
      )
    ) {
      return
    }
    setKeyError(undefined)
    setSavingKey(true)
    try {
      const saved = await onReplaceSendKey(nextKey)
      if (saved) {
        setEditingKey(false)
        setKeyValue('')
      }
    } finally {
      setSavingKey(false)
    }
  }

  const handleTest = async () => {
    if (testing || busy) {
      return
    }
    setTesting(true)
    try {
      await onTestPush()
    } finally {
      setTesting(false)
    }
  }

  return (
    <Card className={classes.card}>
      <CardHeader
        header={
          <div className={classes.titleGroup}>
            <Text size={400} weight="semibold">
              {channel.name}
            </Text>
            <Badge appearance="outline" color="brand">
              {kindInfo.name}
            </Badge>
          </div>
        }
        action={
          <Badge
            appearance="tint"
            color={channel.configured ? 'success' : 'warning'}
          >
            {channel.configured
              ? `已配置 ${kindInfo.secretLabel}`
              : `未配置 ${kindInfo.secretLabel}`}
          </Badge>
        }
      />

      {channel.needsMigration && (
        <MessageBar intent="warning">
          <MessageBarBody>旧版 SendKey 已停用。请替换为 Server 酱 Max 的 scx- 密钥，再启用此渠道。</MessageBarBody>
        </MessageBar>
      )}
      <div className={classes.enableRow}>
        <Switch
          checked={channel.enabled}
          disabled={busy || !channel.configured}
          label="启用此渠道"
          onChange={(_event, data) => onToggleEnabled(data.checked)}
        />
        <Text size={100} className={classes.hint}>
          {channel.enabled ? '正在接收所选事件的推送。' : '已停用，不会发送任何推送。'}
        </Text>
      </div>

      <div className={classes.section}>
        <Text size={200} weight="semibold">
          订阅事件
        </Text>
        <div className={classes.events}>
          {NOTIFICATION_EVENT_OPTIONS.map((option) => (
            <Checkbox
              key={option.value}
              checked={channel.events.includes(option.value)}
              disabled={
                busy ||
                (channel.events.length === 1 && channel.events.includes(option.value))
              }
              label={
                <span className={classes.eventLabel}>
                  <Text size={300}>{option.label}</Text>
                  <Text size={100} className={classes.eventHint}>
                    {option.description}
                  </Text>
                </span>
              }
              onChange={(_event, data) =>
                onToggleEvent(option.value, data.checked === true)
              }
            />
          ))}
        </div>
        {channel.events.length === 0 ? (
          <Text size={100} className={classes.warning}>
            未订阅任何事件，这个渠道不会收到推送。
          </Text>
        ) : null}
      </div>

      {notice ? (
        <MessageBar intent={notice.intent}>
          <MessageBarBody>{notice.text}</MessageBarBody>
        </MessageBar>
      ) : null}

      <div className={classes.actions}>
        <Button
          size="small"
          appearance="secondary"
          icon={<KeyRegular aria-hidden="true" />}
          disabled={busy || editingKey}
          onClick={openKeyEditor}
        >
          替换 {kindInfo.secretLabel}
        </Button>
        <Button
          size="small"
          appearance="secondary"
          icon={<SendRegular aria-hidden="true" />}
          disabled={busy || testing || !channel.configured}
          onClick={() => void handleTest()}
        >
          {testing ? '正在发送…' : '测试推送'}
        </Button>
        <Button
          size="small"
          appearance="subtle"
          icon={<DeleteRegular aria-hidden="true" />}
          disabled={busy}
          onClick={onDelete}
        >
          删除
        </Button>
      </div>

      {editingKey ? (
        <form className={classes.keyForm} onSubmit={handleKeySubmit}>
          <Field
            label={`新的 ${kindInfo.secretLabel}`}
            validationMessage={keyError}
            hint="保存后立即替换当前密钥；留空保存会移除已保存的密钥。"
          >
            <Input
              type="password"
              autoComplete="new-password"
              value={keyValue}
              disabled={busy || savingKey}
              placeholder={
                channel.configured
                  ? '已配置，输入新密钥可替换'
                  : `请输入 ${kindInfo.secretLabel}`
              }
              onChange={(_event, data) => {
                setKeyValue(data.value)
                if (keyError) {
                  setKeyError(undefined)
                }
              }}
            />
          </Field>
          <div className={classes.keyActions}>
            <Button
              type="submit"
              size="small"
              appearance="primary"
              disabled={busy || savingKey}
            >
              {savingKey ? '正在保存…' : '保存密钥'}
            </Button>
            <Button
              type="button"
              size="small"
              appearance="secondary"
              disabled={busy || savingKey}
              onClick={closeKeyEditor}
            >
              取消
            </Button>
          </div>
        </form>
      ) : null}

      <Text size={100} className={classes.footnote}>
        创建于 {formatDateTime(channel.createdAt)}
      </Text>
    </Card>
  )
}
