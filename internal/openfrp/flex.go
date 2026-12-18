package openfrp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// flexString 接受字符串、数字、布尔值或 null，兼容 OpenFrp 返回类型不稳定的字段。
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
	raw := strings.TrimSpace(string(data))
	raw = strings.Trim(raw, `"`)
	if raw == "" || raw == "null" {
		*value = 0
		return nil
	}
	if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
		*value = flexInt(parsed)
		return nil
	}
	if parsed, err := strconv.ParseFloat(raw, 64); err == nil {
		*value = flexInt(parsed)
		return nil
	}
	return fmt.Errorf("无法把 %s 解析为整数", raw)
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

func parseProtocols(raw json.RawMessage) []string {
	ordered := []string{"tcp", "udp", "http", "https", "stcp", "xtcp"}
	result := make([]string, 0, len(ordered))

	var values map[string]flexBool
	if err := json.Unmarshal(raw, &values); err == nil {
		for _, protocol := range ordered {
			if bool(values[protocol]) {
				result = append(result, protocol)
			}
		}
		return result
	}

	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		seen := make(map[string]struct{}, len(list))
		for _, protocol := range list {
			protocol = strings.ToLower(strings.TrimSpace(protocol))
			if protocol == "" {
				continue
			}
			if _, exists := seen[protocol]; exists {
				continue
			}
			seen[protocol] = struct{}{}
			result = append(result, protocol)
		}
	}
	return result
}
