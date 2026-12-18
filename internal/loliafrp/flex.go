package loliafrp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// flexString 接受字符串、数字、布尔值或 null，兼容服务商返回类型不稳定的字段。
type flexString string

func (value *flexString) UnmarshalJSON(data []byte) error {
	raw := bytes.TrimSpace(data)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		*value = ""
		return nil
	}
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return err
		}
		*value = flexString(text)
		return nil
	}
	if bytes.Equal(raw, []byte("true")) || bytes.Equal(raw, []byte("false")) {
		*value = flexString(string(raw))
		return nil
	}
	if _, err := strconv.ParseFloat(string(raw), 64); err == nil {
		*value = flexString(string(raw))
		return nil
	}
	return fmt.Errorf("无法把 %s 解析为字符串", string(raw))
}

// flexInt 接受整数、带引号的整数、浮点数或 null。
type flexInt int

func (value *flexInt) UnmarshalJSON(data []byte) error {
	parsed, err := parseFlexInt64(data)
	if err != nil {
		return err
	}
	*value = flexInt(parsed)
	return nil
}

// flexInt64 接受整数、带引号的整数、浮点数或 null。
type flexInt64 int64

func (value *flexInt64) UnmarshalJSON(data []byte) error {
	parsed, err := parseFlexInt64(data)
	if err != nil {
		return err
	}
	*value = flexInt64(parsed)
	return nil
}

func parseFlexInt64(data []byte) (int64, error) {
	raw := strings.TrimSpace(string(data))
	raw = strings.Trim(raw, `"`)
	if raw == "" || raw == "null" {
		return 0, nil
	}
	if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return parsed, nil
	}
	if parsed, err := strconv.ParseFloat(raw, 64); err == nil {
		return int64(parsed), nil
	}
	return 0, fmt.Errorf("无法把 %s 解析为整数", raw)
}

// flexBool 接受布尔值、字符串 "true"/"false" 和 0/1。
type flexBool bool

func (value *flexBool) UnmarshalJSON(data []byte) error {
	raw := strings.ToLower(strings.Trim(strings.TrimSpace(string(data)), `"`))
	switch raw {
	case "", "null", "false", "0", "no", "off":
		*value = false
		return nil
	case "true", "1", "yes", "on":
		*value = true
		return nil
	default:
		return fmt.Errorf("无法把 %s 解析为布尔值", raw)
	}
}

var canonicalProtocolOrder = []string{"tcp", "udp", "http", "https", "stcp", "xtcp"}

func parseProtocols(raw json.RawMessage) []string {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return []string{}
	}
	result := make([]string, 0, 4)
	seen := make(map[string]struct{})

	var values map[string]flexBool
	if err := json.Unmarshal(raw, &values); err == nil {
		for _, protocol := range canonicalProtocolOrder {
			if value, ok := values[protocol]; ok && bool(value) {
				result = append(result, protocol)
				seen[protocol] = struct{}{}
			}
		}
		for protocol, enabled := range values {
			protocol = strings.ToLower(strings.TrimSpace(protocol))
			if !bool(enabled) || protocol == "" {
				continue
			}
			if _, exists := seen[protocol]; exists {
				continue
			}
			seen[protocol] = struct{}{}
			result = append(result, protocol)
		}
		return normalizeNodeProtocols(result)
	}

	var list []flexString
	if err := json.Unmarshal(raw, &list); err == nil {
		for _, item := range list {
			protocol := strings.ToLower(strings.TrimSpace(string(item)))
			if protocol == "" {
				continue
			}
			if _, exists := seen[protocol]; exists {
				continue
			}
			seen[protocol] = struct{}{}
			result = append(result, protocol)
		}
		return normalizeNodeProtocols(result)
	}

	var joined string
	if err := json.Unmarshal(raw, &joined); err == nil {
		for _, item := range strings.FieldsFunc(joined, func(r rune) bool {
			return r == ',' || r == ' ' || r == ';' || r == '|'
		}) {
			protocol := strings.ToLower(strings.TrimSpace(item))
			if protocol != "" {
				result = append(result, protocol)
			}
		}
		return normalizeNodeProtocols(result)
	}
	return []string{}
}

// normalizeNodeProtocols 统一协议名，并补齐 HTTP/HTTPS 的等价支持：
// LoliaFrp 的 HTTPS 隧道复用节点的 HTTP 能力标识。
func normalizeNodeProtocols(values []string) []string {
	seen := make(map[string]struct{}, len(values)+2)
	for _, value := range values {
		protocol := strings.ToLower(strings.TrimSpace(value))
		if protocol != "" {
			seen[protocol] = struct{}{}
		}
	}
	if _, ok := seen["http"]; ok {
		seen["https"] = struct{}{}
	}
	if _, ok := seen["https"]; ok {
		seen["http"] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for _, protocol := range canonicalProtocolOrder {
		if _, ok := seen[protocol]; ok {
			result = append(result, protocol)
			delete(seen, protocol)
		}
	}
	rest := make([]string, 0, len(seen))
	for protocol := range seen {
		rest = append(rest, protocol)
	}
	slices.Sort(rest)
	return append(result, rest...)
}
