import type {
  NotificationEvent,
  NotificationKind,
  NotificationKindInfo,
} from '../../api/types'

export interface NotificationEventOption {
  value: NotificationEvent
  label: string
  description: string
}

/** 推送渠道可订阅的事件；顺序同时用于展示和事件数组归一化。 */
export const NOTIFICATION_EVENT_OPTIONS: NotificationEventOption[] = [
  {
    value: 'tunnel_ready',
    label: '启动成功',
    description: 'frpc 启动并成功运行后推送。',
  },
  {
    value: 'node_selected',
    label: '节点优选结果',
    description: '推送节点优选结果及流量触发的切换或停止通知。',
  },
]

export const ALL_NOTIFICATION_EVENTS: NotificationEvent[] = NOTIFICATION_EVENT_OPTIONS.map(
  (option) => option.value,
)

/** 按界面顺序归一化事件数组，避免 PATCH 后的顺序随勾选顺序变化。 */
export function sortNotificationEvents(
  events: readonly NotificationEvent[],
): NotificationEvent[] {
  return NOTIFICATION_EVENT_OPTIONS.filter((option) =>
    events.includes(option.value),
  ).map((option) => option.value)
}

/** 渠道卡片上的操作反馈。 */
export interface ChannelNotice {
  intent: 'success' | 'error'
  text: string
}

/**
 * 渠道类型目录读取失败时的兜底，保证页面仍可新增和编辑渠道。
 * 正常情况下类型、名称与密钥标签以 GET /api/notification-kinds 为准。
 */
export const FALLBACK_NOTIFICATION_KINDS: NotificationKindInfo[] = [
  {
    kind: 'serverchan',
    name: 'Server 酱 Max',
    secretLabel: 'SendKey',
    description: '使用 Server 酱 Max 控制台的 scx- 开头的 SendKey，将消息推送到手机 App。',
  },
  {
    kind: 'pushplus',
    name: 'PushPlus 推送加',
    secretLabel: 'Token',
    description: '使用 PushPlus 控制台生成的 Token，把消息推送到微信。',
  },
]

/** 按类型标识查找渠道描述，未知类型退化为通用文案。 */
export function getNotificationKindInfo(
  kinds: readonly NotificationKindInfo[],
  kind: NotificationKind,
): NotificationKindInfo {
  return (
    kinds.find((item) => item.kind === kind) ??
    FALLBACK_NOTIFICATION_KINDS.find((item) => item.kind === kind) ?? {
      kind,
      name: kind,
      secretLabel: '密钥',
      description: '',
    }
  )
}
