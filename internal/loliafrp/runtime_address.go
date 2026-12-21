package loliafrp

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

var runtimeAccessPattern = regexp.MustCompile(`您可通过\s+(\S+)\s+访问您的服务`)

// parseRuntimeAddress 从 LoliaFRP-CLI 输出中提取运行期公网访问地址。
func parseRuntimeAddress(line string) string {
	match := runtimeAccessPattern.FindStringSubmatch(line)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(match[1]), ".,;，。；")
}

// updateRuntimeAddress 把进程输出中报告的访问地址回写到本地受管隧道，
// 供隧道列表、仪表盘和服务状态使用。
func (s *Service) updateRuntimeAddress(providerID, remoteID, line string) {
	address := parseRuntimeAddress(line)
	if address == "" {
		return
	}
	for _, tunnel := range s.accounts.Tunnels() {
		if tunnel.ProviderID != providerID || tunnel.RemoteID != remoteID {
			continue
		}
		remotePort := tunnel.RemotePort
		if _, portText, err := net.SplitHostPort(address); err == nil {
			if port, portErr := strconv.Atoi(portText); portErr == nil && port > 0 && port <= 65535 {
				remotePort = port
			}
		}
		if tunnel.RemoteAddress == address && tunnel.RemotePort == remotePort {
			return
		}
		tunnel.RemoteAddress = address
		tunnel.RemotePort = remotePort
		if err := s.accounts.SaveTunnelRuntime(tunnel); err != nil {
			s.logger.Printf("保存 LoliaFrp 运行地址失败: %v", err)
		}
		return
	}
}
