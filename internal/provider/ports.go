package provider

import (
	"strconv"
	"strings"
)

// ParsePortRange 解析节点允许的公网端口范围。
// 支持 "50000-60000"、"50000,60000"、"(50000,60000)" 和单个端口。
// 空值或格式无法识别时返回 ok=false。
func ParsePortRange(raw string) (first, last int, ok bool) {
	raw = strings.Trim(strings.TrimSpace(raw), "()[]（）")
	if raw == "" {
		return 0, 0, false
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case '-', '~', '—', '–', ',', '，', '、', ' ', '\t':
			return true
		}
		return false
	})
	if len(fields) == 1 {
		port, err := strconv.Atoi(fields[0])
		if err != nil || port < 1 || port > 65535 {
			return 0, 0, false
		}
		return port, port, true
	}
	if len(fields) != 2 {
		return 0, 0, false
	}
	first, firstErr := strconv.Atoi(fields[0])
	last, lastErr := strconv.Atoi(fields[1])
	if firstErr != nil || lastErr != nil || first < 1 || last > 65535 || first > last {
		return 0, 0, false
	}
	return first, last, true
}
