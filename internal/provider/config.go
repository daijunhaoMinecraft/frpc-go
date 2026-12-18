package provider

import "strings"

// configSecretKeywords 是需要脱敏的配置键关键字。
// 服务商生成的 frpc 配置里 token、password、user 等字段都是凭据，
// 展示给前端之前必须替换成占位符。
var configSecretKeywords = []string{"token", "password", "passwd", "secret", "user", "key"}

// MaskConfigSecrets 把 frpc 配置中的凭据字段替换为固定占位符，
// 让「隧道详情」可以安全地展示配置文件内容。
func MaskConfigSecrets(config string) string {
	if strings.TrimSpace(config) == "" {
		return config
	}
	lines := strings.Split(strings.ReplaceAll(config, "\r\n", "\n"), "\n")
	for index, line := range lines {
		separator := strings.IndexAny(line, "=:")
		if separator < 0 || !isSecretConfigKey(line[:separator]) {
			continue
		}
		rest := line[separator+1:]
		if strings.TrimSpace(rest) == "" {
			continue
		}
		// 保留原有的缩进与等号后的空格，只替换值本身。
		spacing := rest[:len(rest)-len(strings.TrimLeft(rest, " \t"))]
		if spacing == "" {
			spacing = " "
		}
		masked := "******"
		value := strings.TrimSpace(rest)
		switch {
		case strings.HasPrefix(value, `"`):
			masked = `"******"`
		case strings.HasPrefix(value, "'"):
			masked = "'******'"
		}
		lines[index] = line[:separator+1] + spacing + masked
	}
	return strings.Join(lines, "\n")
}

// isSecretConfigKey 判断配置键是否携带凭据。
func isSecretConfigKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if normalized == "" {
		return false
	}
	for _, keyword := range configSecretKeywords {
		if strings.Contains(normalized, keyword) {
			return true
		}
	}
	return false
}

// AddProxyProtocolV2 给服务商返回的配置文件补充 Proxy Protocol v2。
// 不同服务商的 frpc 版本可能使用 TOML 或兼容旧版的 INI，配置主体仍由适配器生成。
func AddProxyProtocolV2(config, format string) string {
	if strings.TrimSpace(config) == "" {
		return config
	}
	if strings.EqualFold(format, "toml") {
		lines := strings.Split(strings.ReplaceAll(config, "\r\n", "\n"), "\n")
		result := make([]string, 0, len(lines)+1)
		inProxy := false
		hasProxyProtocol := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if trimmed == "[[proxies]]" {
				if inProxy && !hasProxyProtocol {
					result = append(result, "transport.proxyProtocolVersion = \"v2\"")
				}
				inProxy = true
				hasProxyProtocol = false
			} else if inProxy && strings.Contains(strings.ToLower(trimmed), "transport.proxyprotocolversion") {
				hasProxyProtocol = true
			}
			result = append(result, line)
		}
		if inProxy && !hasProxyProtocol {
			result = append(result, "transport.proxyProtocolVersion = \"v2\"")
		}
		return strings.Join(result, "\n")
	}
	if !strings.EqualFold(format, "ini") || strings.Contains(strings.ToLower(config), "proxy_protocol_version") {
		return config
	}
	lines := strings.Split(strings.ReplaceAll(config, "\r\n", "\n"), "\n")
	result := make([]string, 0, len(lines)+1)
	section := ""
	inserted := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			section = strings.Trim(strings.ToLower(trimmed), "[]")
			inserted = false
		}
		result = append(result, line)
		if section != "common" && !inserted && strings.HasPrefix(strings.ToLower(trimmed), "type") {
			result = append(result, "proxy_protocol_version = v2")
			inserted = true
		}
	}
	return strings.Join(result, "\n")
}
