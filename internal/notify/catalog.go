package notify

import (
	"context"
	"fmt"
	"strings"

	"frpc-go/internal/model"
)

// notificationKinds 是当前支持的推送渠道类型。新增服务商时在这里登记，
// 前端通过 GET /api/notification-kinds 读取类型名称、密钥标签与说明。
var notificationKinds = []model.NotificationKindInfo{
	{
		Kind:        model.NotificationKindServerChan,
		Name:        "Server 酱 Max",
		SecretLabel: "SendKey",
		Description: "使用 Server 酱 Max 控制台的 scx- 开头的 SendKey，将消息推送到手机 App。",
	},
	{
		Kind:        model.NotificationKindPushPlus,
		Name:        "PushPlus 推送加",
		SecretLabel: "Token",
		Description: "使用 PushPlus 控制台生成的 Token，把消息推送到微信。",
	},
}

// Catalog 返回全部推送渠道类型，供前端渲染类型选择。
func Catalog() []model.NotificationKindInfo {
	kinds := make([]model.NotificationKindInfo, len(notificationKinds))
	copy(kinds, notificationKinds)
	return kinds
}

// KindInfo 按类型标识查找渠道描述。
func KindInfo(kind string) (model.NotificationKindInfo, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	for _, item := range notificationKinds {
		if item.Kind == kind {
			return item, true
		}
	}
	return model.NotificationKindInfo{}, false
}

// NormalizeKind 规范化渠道类型。空值按 Server 酱 Max处理，兼容旧版请求。
func NormalizeKind(kind string) (string, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return model.NotificationKindServerChan, nil
	}
	if _, ok := KindInfo(kind); !ok {
		return "", fmt.Errorf("不支持的推送渠道类型：%s", kind)
	}
	return kind, nil
}

// ValidateSecret 按渠道类型校验密钥格式。
func ValidateSecret(kind, secret string) error {
	switch kind {
	case model.NotificationKindServerChan:
		return ValidateSendKey(secret)
	case model.NotificationKindPushPlus:
		return validatePushPlusToken(secret)
	default:
		return fmt.Errorf("不支持的推送渠道类型：%s", kind)
	}
}

// SecretLabel 返回渠道密钥的展示名称，例如 SendKey 或 Token。
func SecretLabel(kind string) string {
	if info, ok := KindInfo(kind); ok {
		return info.SecretLabel
	}
	return "密钥"
}

// Send 按渠道类型发送通知。
func Send(ctx context.Context, kind, secret, title, description string) error {
	switch kind {
	case model.NotificationKindServerChan:
		return SendServerChan(ctx, secret, title, description)
	case model.NotificationKindPushPlus:
		return SendPushPlus(ctx, secret, title, description)
	default:
		return fmt.Errorf("不支持的推送渠道类型：%s", kind)
	}
}
