import { useState } from 'react'
import type { FormEvent } from 'react'

import {
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogBody,
  DialogContent,
  DialogSurface,
  DialogTitle,
  Field,
  Input,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Radio,
  RadioGroup,
  Switch,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'

import { api, getErrorMessage } from '../../api/client'
import type {
  CreateNotificationChannelInput,
  NotificationChannel,
  NotificationEvent,
  NotificationKind,
  NotificationKindInfo,
} from '../../api/types'
import {
  ALL_NOTIFICATION_EVENTS,
  NOTIFICATION_EVENT_OPTIONS,
  getNotificationKindInfo,
  sortNotificationEvents,
} from './notificationMeta'

const useStyles = makeStyles({
  surface: {
    width: 'min(520px, calc(100vw - 32px))',
  },
  content: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalL,
  },
  note: {
    color: tokens.colorNeutralForeground2,
  },
  kindGroup: {
    flexWrap: 'wrap',
    gap: tokens.spacingHorizontalM,
  },
  section: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalS,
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
  enableRow: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalXS,
  },
  hint: {
    color: tokens.colorNeutralForeground3,
  },
  errorText: {
    color: tokens.colorPaletteRedForeground1,
  },
})

interface FormErrors {
  name?: string
  sendKey?: string
  events?: string
}

interface AddChannelDialogProps {
  /** 渠道类型目录，来自 GET /api/notification-kinds。 */
  kinds: NotificationKindInfo[]
  onClose: () => void
  onSaved: (channel: NotificationChannel) => void
}

/** 新增推送渠道弹窗：渠道类型、名称、密钥、订阅事件与默认启用状态。 */
export function AddChannelDialog({ kinds, onClose, onSaved }: AddChannelDialogProps) {
  const classes = useStyles()
  const [kind, setKind] = useState<NotificationKind>(
    () => kinds[0]?.kind ?? 'serverchan',
  )
  const [name, setName] = useState('')
  const [sendKey, setSendKey] = useState('')
  const [events, setEvents] = useState<NotificationEvent[]>(() => [
    ...ALL_NOTIFICATION_EVENTS,
  ])
  const [enabled, setEnabled] = useState(true)
  const [errors, setErrors] = useState<FormErrors>({})
  const [requestError, setRequestError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)
  const kindInfo = getNotificationKindInfo(kinds, kind)

  const selectKind = (nextKind: NotificationKind) => {
    if (nextKind === kind) {
      return
    }
    setKind(nextKind)
    // 不同渠道的密钥格式不同，切换类型后清空已输入的密钥。
    setSendKey('')
    setErrors((current) => ({ ...current, sendKey: undefined }))
  }

  const toggleEvent = (event: NotificationEvent, subscribed: boolean) => {
    setEvents((current) =>
      subscribed
        ? [...current, event]
        : current.filter((item) => item !== event),
    )
    if (errors.events) {
      setErrors((current) => ({ ...current, events: undefined }))
    }
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) {
      return
    }

    const trimmedName = name.trim()
    const trimmedKey = sendKey.trim()
    const nextErrors: FormErrors = {}
    if (!trimmedName) {
      nextErrors.name = '请输入渠道名称'
    }
    if (!trimmedKey) {
      nextErrors.sendKey = `请输入 ${kindInfo.secretLabel}`
    }
    if (events.length === 0) {
      nextErrors.events = '请至少订阅一个推送事件'
    }
    setErrors(nextErrors)
    if (Object.keys(nextErrors).length > 0) {
      return
    }

    const payload: CreateNotificationChannelInput = {
      kind,
      name: trimmedName,
      sendKey: trimmedKey,
      enabled,
      events: sortNotificationEvents(events),
    }

    setSubmitting(true)
    setRequestError(null)
    try {
      const saved = await api.notifications.create(payload)
      onSaved(saved)
    } catch (failure) {
      setRequestError(getErrorMessage(failure))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog
      open
      onOpenChange={(_event, data) => {
        if (!data.open && !submitting) {
          onClose()
        }
      }}
    >
      <DialogSurface className={classes.surface}>
        <form onSubmit={handleSubmit} noValidate>
          <DialogBody>
            <DialogTitle>新增推送渠道</DialogTitle>

            <DialogContent className={classes.content}>
              <Field label="渠道类型" required>
                <RadioGroup
                  aria-label="推送渠道类型"
                  layout="horizontal"
                  className={classes.kindGroup}
                  value={kind}
                  disabled={submitting}
                  onChange={(_event, data) =>
                    selectKind(data.value as NotificationKind)
                  }
                >
                  {kinds.map((item) => (
                    <Radio key={item.kind} value={item.kind} label={item.name} />
                  ))}
                </RadioGroup>
              </Field>
              <Text size={200} className={classes.note}>
                {kindInfo.description}
              </Text>

              <Field label="渠道名称" required validationMessage={errors.name}>
                <Input
                  value={name}
                  placeholder="例如 微信通知"
                  autoComplete="off"
                  autoFocus
                  disabled={submitting}
                  onChange={(_event, data) => {
                    setName(data.value)
                    if (errors.name) {
                      setErrors((current) => ({ ...current, name: undefined }))
                    }
                  }}
                />
              </Field>

              <Field
                label={kindInfo.secretLabel}
                required
                validationMessage={errors.sendKey}
                hint={kind === 'serverchan'
                  ? <a href="https://max.ft07.com/" target="_blank" rel="noreferrer">前往 Server 酱 Max 获取 SendKey</a>
                  : '在推送服务控制台获取，保存后不会回显。'}
              >
                <Input
                  type="password"
                  autoComplete="new-password"
                  value={sendKey}
                  placeholder={
                    kind === 'serverchan' ? 'scx-数字UID-24位字母或数字' : 'PushPlus Token'
                  }
                  disabled={submitting}
                  onChange={(_event, data) => {
                    setSendKey(data.value)
                    if (errors.sendKey) {
                      setErrors((current) => ({ ...current, sendKey: undefined }))
                    }
                  }}
                />
              </Field>

              <div className={classes.section}>
                <Text size={200} weight="semibold">
                  订阅事件
                </Text>
                <div className={classes.events} role="group" aria-label="订阅事件">
                  {NOTIFICATION_EVENT_OPTIONS.map((option) => (
                    <Checkbox
                      key={option.value}
                      checked={events.includes(option.value)}
                      disabled={submitting}
                      label={
                        <span className={classes.eventLabel}>
                          <Text size={300}>{option.label}</Text>
                          <Text size={100} className={classes.eventHint}>
                            {option.description}
                          </Text>
                        </span>
                      }
                      onChange={(_event, data) =>
                        toggleEvent(option.value, data.checked === true)
                      }
                    />
                  ))}
                </div>
                <Text size={100} className={classes.hint}>
                  勾选的事件发生时，通过这个渠道推送。
                </Text>
                {errors.events ? (
                  <Text size={100} className={classes.errorText}>
                    {errors.events}
                  </Text>
                ) : null}
              </div>

              <div className={classes.enableRow}>
                <Switch
                  checked={enabled}
                  disabled={submitting}
                  label="创建后立即启用"
                  onChange={(_event, data) => setEnabled(data.checked)}
                />
                <Text size={100} className={classes.hint}>
                  启用后会按订阅事件推送，也可以稍后在列表中开启。
                </Text>
              </div>

              {requestError ? (
                <MessageBar intent="error">
                  <MessageBarBody>
                    <MessageBarTitle>创建失败</MessageBarTitle>
                    {requestError}
                  </MessageBarBody>
                </MessageBar>
              ) : null}
            </DialogContent>

            <DialogActions>
              <Button
                type="button"
                appearance="secondary"
                disabled={submitting}
                onClick={onClose}
              >
                取消
              </Button>
              <Button type="submit" appearance="primary" disabled={submitting}>
                {submitting ? '正在创建…' : '创建渠道'}
              </Button>
            </DialogActions>
          </DialogBody>
        </form>
      </DialogSurface>
    </Dialog>
  )
}
