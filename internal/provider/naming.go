package provider

import "strings"

// IsManagedTunnelName 判断服务商上的隧道名称是否为本软件生成的受管名称。
// 当前随机名称为 frp + 12 位十六进制；旧版本使用 tun- + 12 位十六进制。
func IsManagedTunnelName(name string) bool {
	name = strings.TrimSpace(name)
	switch {
	case len(name) == 15 && strings.HasPrefix(name, "frp"):
		return isLowerHex(name[3:])
	case len(name) == 16 && strings.HasPrefix(name, "tun-"):
		return isLowerHex(name[4:])
	default:
		return false
	}
}

func isLowerHex(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char >= '0' && char <= '9' || char >= 'a' && char <= 'f' {
			continue
		}
		return false
	}
	return true
}
