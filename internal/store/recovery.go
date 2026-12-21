package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// sanitizeStoredText 清理终端 ANSI 序列和控制字符，避免从日志复制的字符串进入配置或 JSON。
func sanitizeStoredText(value string) string {
	if value == "" {
		return ""
	}
	var builder strings.Builder
	builder.Grow(len(value))
	for index := 0; index < len(value); index++ {
		b := value[index]
		if b == 0x1b {
			if index+1 < len(value) && value[index+1] == '[' {
				index += 2
				for index < len(value) && !(value[index] >= 0x40 && value[index] <= 0x7e) {
					index++
				}
				continue
			}
			if index+1 < len(value) && value[index+1] == ']' {
				index += 2
				for index < len(value) {
					if value[index] == 0x07 {
						break
					}
					if value[index] == 0x1b && index+1 < len(value) && value[index+1] == '\\' {
						index++
						break
					}
					index++
				}
				continue
			}
			continue
		}
		if b == 0x7f || (b < 0x20 && b != '\t' && b != '\n' && b != '\r') {
			continue
		}
		builder.WriteByte(b)
	}
	return builder.String()
}

// recoverSavedSettings 从损坏的 settings/app JSON 中尽量恢复已知字段。
// 损坏字段的键名无法恢复时使用零值，其他完整字段仍保留。
func recoverSavedSettings(payload []byte) savedSettings {
	var settings savedSettings
	if value, ok := extractJSONStringField(payload, "githubDownloadSource"); ok {
		settings.GitHubDownloadSource, _ = normalizeGitHubSource(value)
	}
	if value, ok := extractJSONStringField(payload, "githubDownloadMode"); ok && value == "mirror" && settings.GitHubDownloadSource != "" {
		settings.GitHubDownloadMode = value
	}
	settings.PreferPremiumNodes = true
	if value, ok := extractJSONBoolField(payload, "preferPremiumNodes"); ok {
		settings.PreferPremiumNodes = value
	}
	if value, ok := extractJSONStringField(payload, "theme"); ok {
		switch value {
		case "system", "light", "dark":
			settings.Theme = value
		}
	}
	if value, ok := extractJSONStringField(payload, "startupPattern"); ok {
		settings.StartupPattern = sanitizeStoredText(value)
	}
	if value, ok := extractJSONIntField(payload, "trafficThresholdMiB"); ok && value >= 0 {
		settings.TrafficThresholdMiB = value
	}
	if value, ok := extractJSONStringField(payload, "dnsCheckServer"); ok {
		settings.DNSCheckServer, _ = normalizeDNSCheckServer(value)
	}
	if value, ok := extractJSONIntField(payload, "dnsCheckIntervalSeconds"); ok && value > 0 && value <= maxDNSCheckIntervalSeconds {
		settings.DNSCheckIntervalSeconds = int(value)
	}
	if value, ok := extractJSONBoolField(payload, "serverChanEnabled"); ok {
		settings.ServerChanEnabled = value
	}
	if value, ok := extractJSONStringField(payload, "activeTunnelId"); ok {
		settings.ActiveTunnelID = sanitizeStoredText(value)
	}
	if value, ok := extractJSONBoolField(payload, "autoStartMigrated"); ok {
		settings.AutoStartMigrated = value
	}
	if value, ok := extractJSONIntField(payload, "rulesVersion"); ok && value >= 0 {
		settings.RulesVersion = int(value)
	}
	if value, ok := extractJSONIntField(payload, "dataVersion"); ok && value >= 0 {
		settings.DataVersion = int(value)
	}
	return settings
}

func extractJSONStringField(payload []byte, key string) (string, bool) {
	raw, ok := findJSONFieldValue(payload, key)
	if !ok {
		return "", false
	}
	return decodeRecoveredJSONString(raw), true
}

func extractJSONIntField(payload []byte, key string) (int64, bool) {
	raw, ok := findJSONFieldValue(payload, key)
	if !ok {
		return 0, false
	}
	value, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	return value, err == nil
}

func extractJSONBoolField(payload []byte, key string) (bool, bool) {
	raw, ok := findJSONFieldValue(payload, key)
	if !ok {
		return false, false
	}
	switch strings.TrimSpace(string(raw)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func findJSONFieldValue(payload []byte, key string) ([]byte, bool) {
	marker := []byte(`"` + key + `"`)
	index := bytes.Index(payload, marker)
	if index < 0 {
		return nil, false
	}
	cursor := skipJSONSpace(payload, index+len(marker))
	if cursor >= len(payload) || payload[cursor] != ':' {
		return nil, false
	}
	cursor = skipJSONSpace(payload, cursor+1)
	if cursor >= len(payload) {
		return nil, false
	}

	start := cursor
	if payload[cursor] == '"' {
		cursor++
		escaped := false
		for cursor < len(payload) {
			if escaped {
				escaped = false
				cursor++
				continue
			}
			switch payload[cursor] {
			case '\\':
				escaped = true
			case '"':
				return payload[start : cursor+1], true
			}
			cursor++
		}
		return nil, false
	}
	for cursor < len(payload) {
		switch payload[cursor] {
		case ' ', '\t', '\r', '\n', ',', '}':
			if cursor > start {
				return payload[start:cursor], true
			}
			return nil, false
		}
		cursor++
	}
	return payload[start:cursor], cursor > start
}

func skipJSONSpace(payload []byte, cursor int) int {
	for cursor < len(payload) {
		switch payload[cursor] {
		case ' ', '\t', '\r', '\n':
			cursor++
		default:
			return cursor
		}
	}
	return cursor
}

func decodeRecoveredJSONString(raw []byte) string {
	var value string
	if err := json.Unmarshal(raw, &value); err == nil {
		return sanitizeStoredText(value)
	}
	var builder strings.Builder
	for _, b := range raw {
		if b < 0x20 {
			fmt.Fprintf(&builder, `\u%04x`, b)
		} else {
			builder.WriteByte(b)
		}
	}
	if err := json.Unmarshal([]byte(builder.String()), &value); err == nil {
		return sanitizeStoredText(value)
	}
	text := strings.Trim(string(raw), `"`)
	return sanitizeStoredText(text)
}
