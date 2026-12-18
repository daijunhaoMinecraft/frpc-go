package sakurafrp

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"frpc-go/internal/model"
)

const sakuraMuxExtraKey = "__natfrp__mux"

type sakuraMuxConfig struct {
	Profile string `json:"profile"`
	Key     string `json:"key,omitempty"`
}

// buildSakuraExtra 将结构化的 SakuraFrp 选项与原始额外配置合并为 API extra 字段。
// extra 使用换行分隔的 "key = value" 格式；多端口模式以 __natfrp__mux JSON 行传递。
func buildSakuraExtra(options model.TunnelOptions) string {
	ordered := make([]string, 0, 8)
	values := make(map[string]string, 8)
	set := func(key, value string) {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			return
		}
		if _, exists := values[key]; !exists {
			ordered = append(ordered, key)
		}
		values[key] = value
	}

	for _, line := range strings.Split(strings.ReplaceAll(options.Extra, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		separator := strings.Index(line, "=")
		if separator <= 0 {
			continue
		}
		set(line[:separator], line[separator+1:])
	}

	set("auto_https", options.AutoHTTPS)
	set("auto_https_mode", options.AutoHTTPSMode)
	set("auto_https_policy", options.AutoHTTPSPolicy)
	set("auth_pass", options.AccessPassword)
	if options.SakuraForceHTTPS > 0 {
		set("force_https", strconv.Itoa(options.SakuraForceHTTPS))
	}
	if profile := strings.TrimSpace(options.SakuraMuxProfile); profile != "" {
		encoded, err := json.Marshal(sakuraMuxConfig{
			Profile: profile,
			Key:     strings.TrimSpace(options.SakuraMuxKey),
		})
		if err == nil {
			set(sakuraMuxExtraKey, string(encoded))
		}
	}

	lines := make([]string, 0, len(ordered))
	for _, key := range ordered {
		lines = append(lines, key+" = "+values[key])
	}
	return strings.Join(lines, "\n")
}

// equalSakuraExtra 按配置项比较 extra，忽略行顺序、首尾空白和等号两侧空格。
func equalSakuraExtra(left, right string) bool {
	leftMap := parseSakuraExtra(left)
	rightMap := parseSakuraExtra(right)
	if len(leftMap) != len(rightMap) {
		return false
	}
	for key, leftValue := range leftMap {
		rightValue, exists := rightMap[key]
		if !exists {
			return false
		}
		if leftValue == rightValue {
			continue
		}
		if key == sakuraMuxExtraKey {
			var leftJSON, rightJSON any
			if json.Unmarshal([]byte(leftValue), &leftJSON) == nil &&
				json.Unmarshal([]byte(rightValue), &rightJSON) == nil &&
				reflect.DeepEqual(leftJSON, rightJSON) {
				continue
			}
		}
		return false
	}
	return true
}

func parseSakuraExtra(raw string) map[string]string {
	result := make(map[string]string)
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		separator := strings.Index(line, "=")
		if separator <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:separator])
		value := strings.TrimSpace(line[separator+1:])
		if key != "" {
			result[key] = value
		}
	}
	return result
}
