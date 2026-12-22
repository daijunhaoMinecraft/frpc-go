import { useEffect, useState } from 'react'

import {
  Badge,
  Button,
  MessageBar,
  MessageBarBody,
  MessageBarTitle,
  Spinner,
  Text,
  makeStyles,
  tokens,
} from '@fluentui/react-components'
import { AddRegular, AlertRegular, ArrowClockwiseRegular } from '@fluentui/react-icons'

import { api, getErrorMessage } from '../api/client'
import type {
  NotificationChannel,
  NotificationEvent,
  UpdateNotificationChannelInput,
} from '../api/types'
import { EmptyState } from '../components/EmptyState'
import { PageHeader } from '../components/PageHeader'
import { AddChannelDialog } from '../components/notifications/AddChannelDialog'
import { ChannelCard } from '../components/notifications/ChannelCard'
import type { ChannelNotice } from '../components/notifications/notificationMeta'
import {
  FALLBACK_NOTIFICATION_KINDS,
  NOTIFICATION_EVENT_OPTIONS,
  getNotificationKindInfo,
} from '../components/notifications/notificationMeta'
import { useRemoteData } from '../hooks/useRemoteData'

const useStyles = makeStyles({
  page: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalL,
  },
  group: {
    display: 'flex',
    flexDirection: 'column',
    gap: tokens.spacingVerticalM,
  },
  groupHeader: {
    display: 'flex',
    alignItems: 'center',
    gap: tokens.spacingHorizontalS,
  },
  cards: {
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(340px, 1fr))',
    gap: tokens.spacingHorizontalL,
    alignItems: 'start',
  },
  center: {
    display: 'flex',
    justifyContent: 'center',
    padding: `${tokens.spacingVerticalXXL} 0`,
  },
  errorRow: {
    display: 'flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: tokens.spacingHorizontalM,
  },
  errorBar: {
    flex: '1 1 320px',
  },
})

interface NotificationsPageProps {
  active: boolean
}

export function NotificationsPage({ active }: NotificationsPageProps) {
  const classes = useStyles()
  const { data, error, loading, reload, setData } = useRemoteData(
    api.notifications.list,
  )
  const kinds = useRemoteData(api.notifications.kinds)
  const kindOptions = kinds.data ?? FALLBACK_NOTIFICATION_KINDS
  const [dialogOpen, setDialogOpen] = useState(false)
  const [busyIds, setBusyIds] = useState<Record<string, boolean>>({})
  const [notices, setNotices] = useState<
    Record<string, ChannelNotice | undefined>
  >({})

  // 离开页面时收起弹窗，隐藏中的缓存页不保留模态层。
  // Fluent Dialog 通过 Portal 渲染到 body，祖先的 hidden 无法隐藏它，必须显式关闭。
  useEffect(() => {
    if (active) return
    // eslint-disable-next-line react-hooks/set-state-in-effect -- 导航切换需要同步关闭已打开的弹窗
    setDialogOpen(false)
  }, [active])

  const channels = data ?? []
  const canCreate = Boolean(data)

  const setBusy = (id: string, busy: boolean) => {
    setBusyIds((current) => ({ ...current, [id]: busy }))
  }

  const setNotice = (id: string, notice: ChannelNotice | undefined) => {
    setNotices((current) => ({ ...current, [id]: notice }))
  }

  const replaceChannel = (updated: NotificationChannel) => {
    setData(
      (current) =>
        current?.map((item) => (item.id === updated.id ? updated : item)) ??
        null,
    )
  }

  /** 立即 PATCH 渠道并按响应更新列表；失败时把错误显示在对应卡片上。 */
  const patchChannel = async (
    channel: NotificationChannel,
    input: UpdateNotificationChannelInput,
    successText?: string,
  ): Promise<boolean> => {
    setBusy(channel.id, true)
    setNotice(channel.id, undefined)
    try {
      const updated = await api.notifications.update(channel.id, input)
      replaceChannel(updated)
      if (successText) {
        setNotice(channel.id, { intent: 'success', text: successText })
      }
      return true
    } catch (failure) {
      setNotice(channel.id, {
        intent: 'error',
        text: getErrorMessage(failure),
      })
      return false
    } finally {
      setBusy(channel.id, false)
    }
  }

  const toggleEnabled = (channel: NotificationChannel, enabled: boolean) => {
    void patchChannel(channel, { enabled })
  }

  const toggleEvent = (
    channel: NotificationChannel,
    event: NotificationEvent,
    subscribed: boolean,
  ) => {
    const nextEvents = subscribed
      ? [...channel.events, event]
      : channel.events.filter((item) => item !== event)
    // 按界面顺序提交，避免事件的存储顺序随勾选顺序变化。
    const orderedEvents = NOTIFICATION_EVENT_OPTIONS.filter((option) =>
      nextEvents.includes(option.value),
    ).map((option) => option.value)
    void patchChannel(channel, { events: orderedEvents })
  }

  const testPush = async (channel: NotificationChannel) => {
    setBusy(channel.id, true)
    setNotice(channel.id, undefined)
    try {
      await api.notifications.test(channel.id)
      setNotice(channel.id, {
        intent: 'success',
        text: '测试推送已提交，请在对应渠道查看。',
      })
    } catch (failure) {
      setNotice(channel.id, {
        intent: 'error',
        text: `测试推送失败：${getErrorMessage(failure)}`,
      })
    } finally {
      setBusy(channel.id, false)
    }
  }

  const deleteChannel = async (channel: NotificationChannel) => {
    if (
      !window.confirm(
        `确定删除推送渠道「${channel.name}」？删除后不再接收该渠道的推送。`,
      )
    ) {
      return
    }
    setBusy(channel.id, true)
    setNotice(channel.id, undefined)
    try {
      await api.notifications.remove(channel.id)
      setData(
        (current) =>
          current?.filter((item) => item.id !== channel.id) ?? null,
      )
    } catch (failure) {
      setNotice(channel.id, {
        intent: 'error',
        text: getErrorMessage(failure),
      })
      setBusy(channel.id, false)
    }
  }

  const handleCreated = (channel: NotificationChannel) => {
    setData((current) => (current ? [...current, channel] : [channel]))
    setDialogOpen(false)
  }

  return (
    <section className={classes.page}>
      <PageHeader
        title="推送渠道"
        description="管理 Server 酱 Max、PushPlus 等推送渠道，订阅隧道启动成功与节点优选结果的通知。"
        actions={
          <Button
            appearance="primary"
            icon={<AddRegular aria-hidden="true" />}
            disabled={!canCreate}
            onClick={() => setDialogOpen(true)}
          >
            新增渠道
          </Button>
        }
      />

      {error ? (
        <div className={classes.errorRow}>
          <MessageBar intent="error" className={classes.errorBar}>
            <MessageBarBody>
              <MessageBarTitle>推送渠道加载失败</MessageBarTitle>
              {error}
            </MessageBarBody>
          </MessageBar>
          <Button
            appearance="secondary"
            icon={<ArrowClockwiseRegular aria-hidden="true" />}
            onClick={reload}
          >
            重试
          </Button>
        </div>
      ) : null}

      {loading && !data ? (
        <div className={classes.center}>
          <Spinner label="正在读取推送渠道..." />
        </div>
      ) : channels.length === 0 ? (
        <EmptyState
          icon={<AlertRegular aria-hidden="true" />}
          title="还没有推送渠道"
          description="添加 Server 酱 Max或 PushPlus 渠道后，隧道启动成功和节点优选结果会推送到手机，方便及时确认节点切换情况。"
          action={
            <Button
              appearance="primary"
              icon={<AddRegular aria-hidden="true" />}
              disabled={!canCreate}
              onClick={() => setDialogOpen(true)}
            >
              添加第一个渠道
            </Button>
          }
        />
      ) : (
        <div className={classes.group}>
          <div className={classes.groupHeader}>
            <Text as="h2" size={400} weight="semibold">
              渠道列表
            </Text>
            <Badge appearance="tint" color="brand">
              {channels.length} 个
            </Badge>
          </div>

          <div className={classes.cards}>
            {channels.map((channel) => {
              const kindInfo = getNotificationKindInfo(kindOptions, channel.kind)
              return (
                <ChannelCard
                  key={channel.id}
                  channel={channel}
                  kindInfo={kindInfo}
                  busy={Boolean(busyIds[channel.id])}
                  notice={notices[channel.id]}
                  onToggleEnabled={(enabled) => toggleEnabled(channel, enabled)}
                  onToggleEvent={(event, subscribed) =>
                    toggleEvent(channel, event, subscribed)
                  }
                  onTestPush={() => testPush(channel)}
                  onReplaceSendKey={(sendKey) =>
                    patchChannel(
                      channel,
                      { sendKey },
                      sendKey
                        ? `${kindInfo.secretLabel} 已更新。`
                        : `已移除 ${kindInfo.secretLabel}。`,
                    )
                  }
                  onDelete={() => void deleteChannel(channel)}
                />
              )
            })}
          </div>
        </div>
      )}

      {active && dialogOpen && data ? (
        <AddChannelDialog
          kinds={kindOptions}
          onClose={() => setDialogOpen(false)}
          onSaved={handleCreated}
        />
      ) : null}
    </section>
  )
}
