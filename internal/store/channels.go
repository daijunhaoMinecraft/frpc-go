package store

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"frpc-go/internal/model"
	"frpc-go/internal/notify"
)

const maxChannelNameRunes = 80

var notificationEvents = []string{model.NotifyEventTunnelReady, model.NotifyEventNodeSelected}

// normalizeChannelEvents 规范化渠道订阅的事件，空值表示订阅全部事件。
func normalizeChannelEvents(events []string) ([]string, error) {
	if len(events) == 0 {
		return append([]string{}, notificationEvents...), nil
	}
	result := make([]string, 0, len(events))
	for _, event := range events {
		event = strings.TrimSpace(event)
		if event == "" {
			continue
		}
		if !slices.Contains(notificationEvents, event) {
			return nil, &ValidationError{Message: "不支持的推送事件：" + event}
		}
		if !slices.Contains(result, event) {
			result = append(result, event)
		}
	}
	if len(result) == 0 {
		return append([]string{}, notificationEvents...), nil
	}
	return result, nil
}

// channelResponse 组装对外的渠道结构，密钥只通过 Configured 表示是否已配置。
// 旧记录没有 kind 字段时按 Server 酱处理，兼容升级前的渠道。
func channelResponse(channel model.NotificationChannel, secret string) model.NotificationChannel {
	if strings.TrimSpace(channel.Kind) == "" {
		channel.Kind = model.NotificationKindServerChan
	}
	channel.Configured = secret != ""
	if channel.Kind == model.NotificationKindServerChan && secret != "" && notify.ValidateSendKey(secret) != nil {
		channel.NeedsMigration = true
		channel.Enabled = false
		channel.Configured = false
	}
	channel.Events = append([]string{}, channel.Events...)
	return channel
}

func (s *Store) NotificationChannels() []model.NotificationChannel {
	s.mu.RLock()
	defer s.mu.RUnlock()

	channels := make([]model.NotificationChannel, 0, len(s.channels))
	for _, channel := range s.channels {
		channels = append(channels, channelResponse(channel, s.channelSecrets[channel.ID]))
	}
	return channels
}

func (s *Store) NotificationChannelByID(id string) (model.NotificationChannel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, channel := range s.channels {
		if channel.ID == id {
			return channelResponse(channel, s.channelSecrets[channel.ID]), true
		}
	}
	return model.NotificationChannel{}, false
}

// NotificationChannelSecret 返回渠道的 SendKey，仅用于后端发送推送。
func (s *Store) NotificationChannelSecret(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.channelSecrets[id]
}

func (s *Store) CreateNotificationChannel(req model.CreateNotificationChannelRequest) (model.NotificationChannel, error) {
	return s.createChannel(req, false)
}
func (s *Store) createChannel(req model.CreateNotificationChannelRequest, legacy bool) (model.NotificationChannel, error) {
	kind, err := notify.NormalizeKind(req.Kind)
	if err != nil {
		return model.NotificationChannel{}, &ValidationError{Message: err.Error()}
	}
	secretLabel := notify.SecretLabel(kind)

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return model.NotificationChannel{}, &ValidationError{Message: "推送渠道名称为必填项"}
	}
	if utf8.RuneCountInString(name) > maxChannelNameRunes {
		return model.NotificationChannel{}, &ValidationError{Message: "推送渠道名称不能超过 80 个字符"}
	}

	sendKey := strings.TrimSpace(req.SendKey)
	if sendKey == "" {
		return model.NotificationChannel{}, &ValidationError{Message: secretLabel + " 为必填项"}
	}
	if err := notify.ValidateSecret(kind, sendKey); err != nil && !legacy {
		return model.NotificationChannel{}, &ValidationError{Message: err.Error()}
	}

	events, err := normalizeChannelEvents(req.Events)
	if err != nil {
		return model.NotificationChannel{}, err
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	channel := model.NotificationChannel{
		ID:        newID("ntf"),
		Kind:      kind,
		Name:      name,
		Enabled:   enabled,
		Events:    events,
		CreatedAt: time.Now().UTC(),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.channels {
		if existing.Name == name {
			return model.NotificationChannel{}, &ConflictError{Message: "同名推送渠道已经存在"}
		}
	}
	if err := s.save("channel", channel.ID, channel, []byte(sendKey)); err != nil {
		return model.NotificationChannel{}, err
	}
	s.channelSecrets[channel.ID] = sendKey
	s.channels = append([]model.NotificationChannel{channel}, s.channels...)
	return channelResponse(channel, sendKey), nil
}

func (s *Store) UpdateNotificationChannel(id string, req model.UpdateNotificationChannelRequest) (model.NotificationChannel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := slices.IndexFunc(s.channels, func(channel model.NotificationChannel) bool {
		return channel.ID == id
	})
	if index < 0 {
		return model.NotificationChannel{}, &NotFoundError{Message: "推送渠道不存在"}
	}

	channel := s.channels[index]
	if strings.TrimSpace(channel.Kind) == "" {
		// 兼容没有 kind 字段的旧渠道记录。
		channel.Kind = model.NotificationKindServerChan
	}
	secret := s.channelSecrets[id]
	if channelResponse(channel, secret).NeedsMigration {
		channel.Enabled = false
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return model.NotificationChannel{}, &ValidationError{Message: "推送渠道名称为必填项"}
		}
		if utf8.RuneCountInString(name) > maxChannelNameRunes {
			return model.NotificationChannel{}, &ValidationError{Message: "推送渠道名称不能超过 80 个字符"}
		}
		for _, existing := range s.channels {
			if existing.ID != id && existing.Name == name {
				return model.NotificationChannel{}, &ConflictError{Message: "同名推送渠道已经存在"}
			}
		}
		channel.Name = name
	}
	if req.Enabled != nil {
		channel.Enabled = *req.Enabled
	}
	if req.Events != nil {
		if len(*req.Events) == 0 {
			return model.NotificationChannel{}, &ValidationError{Message: "请至少订阅一个推送事件"}
		}
		events, err := normalizeChannelEvents(*req.Events)
		if err != nil {
			return model.NotificationChannel{}, err
		}
		channel.Events = events
	}

	var storedSecret []byte
	if req.SendKey != nil {
		next := strings.TrimSpace(*req.SendKey)
		if next == "" {
			// 长度为 0 的非 nil 切片会写入空 BLOB，从而清除旧密钥。
			secret = ""
			channel.Configured = false
			channel.Enabled = false
			storedSecret = []byte{}
		} else {
			if err := notify.ValidateSecret(channel.Kind, next); err != nil {
				return model.NotificationChannel{}, &ValidationError{Message: err.Error()}
			}
			secret = next
			storedSecret = []byte(next)
		}
	}

	if channel.Enabled && channelResponse(channel, secret).NeedsMigration {
		return model.NotificationChannel{}, &ValidationError{Message: "请先替换 Server 酱 Max SendKey"}
	}
	if err := s.save("channel", channel.ID, channel, storedSecret); err != nil {
		return model.NotificationChannel{}, err
	}
	if secret == "" {
		delete(s.channelSecrets, id)
	} else {
		s.channelSecrets[id] = secret
	}
	s.channels[index] = channel
	return channelResponse(channel, secret), nil
}

func (s *Store) DeleteNotificationChannel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := slices.IndexFunc(s.channels, func(channel model.NotificationChannel) bool {
		return channel.ID == id
	})
	if index < 0 {
		return &NotFoundError{Message: "推送渠道不存在"}
	}
	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'channel' AND id = ?`, id); err != nil {
			return fmt.Errorf("删除推送渠道失败: %w", err)
		}
	}
	s.channels = slices.Delete(s.channels, index, index+1)
	delete(s.channelSecrets, id)
	return nil
}

// migrateLegacyNotificationChannel 把旧版本设置中的 Server 酱配置迁移为一个推送渠道。
// 迁移成功后清空旧设置密钥，避免用户删除渠道后下次启动又被迁移回来。
func (s *Store) migrateLegacyNotificationChannel() error {
	s.mu.RLock()
	key := s.serverChanKey
	enabled := s.settings.ServerChanEnabled
	hasChannels := len(s.channels) > 0
	s.mu.RUnlock()
	if key == "" || hasChannels {
		return nil
	}

	if _, err := s.createChannel(model.CreateNotificationChannelRequest{
		Kind:    model.NotificationKindServerChan,
		Name:    "Server 酱 Max",
		SendKey: key,
		Enabled: &enabled,
		Events:  []string{model.NotifyEventTunnelReady, model.NotifyEventNodeSelected},
	}, true); err != nil {
		return fmt.Errorf("迁移旧版推送设置失败: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	settings := s.settings
	settings.ServerChanEnabled = false
	return s.saveSettings(settings, "")
}
