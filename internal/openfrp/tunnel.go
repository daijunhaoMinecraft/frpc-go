package openfrp

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"strings"

	"frpc-go/internal/provider"
)

func (s *Service) EnsureTunnel(ctx context.Context, accountID string, spec provider.TunnelSpec) (provider.Tunnel, error) {
	nodeID, err := strconv.Atoi(spec.Node.ID)
	if err != nil || nodeID <= 0 {
		return provider.Tunnel{}, &ValidationError{Message: "OpenFrp 节点 ID 不合法"}
	}
	if net.ParseIP(spec.LocalIP) == nil || spec.LocalPort < 1 || spec.LocalPort > 65535 {
		return provider.Tunnel{}, &ValidationError{Message: "OpenFrp 本地地址或端口不合法"}
	}
	protocol := strings.ToLower(strings.TrimSpace(spec.Protocol))
	if !slices.Contains(spec.Node.Protocols, protocol) {
		return provider.Tunnel{}, &ValidationError{Message: "OpenFrp 当前节点不支持所选协议"}
	}
	if protocol != "tcp" && protocol != "udp" && protocol != "http" && protocol != "https" {
		return provider.Tunnel{}, &ValidationError{Message: "OpenFrp 不支持所选协议"}
	}
	tunnels, err := s.accountTunnels(ctx, accountID)
	if err != nil {
		return provider.Tunnel{}, err
	}
	options := spec.Options
	autoTLS := normalizeAutoTLS(options.AutoTLS)
	custom := strings.TrimSpace(options.Custom)
	if protocol != "http" && protocol != "https" {
		options.ForceHTTPS = false
	}
	if existing, ok := findManagedTunnel(tunnels, spec.Name, spec.LegacyName); ok {
		if existing.NodeID != nodeID || existing.Type != spec.Protocol ||
			!net.ParseIP(existing.LocalIP).Equal(net.ParseIP(spec.LocalIP)) || existing.LocalPort != spec.LocalPort ||
			existing.ProxyProtocol != spec.ProxyProtocol || spec.Hostname != "" && existing.Domain != spec.Hostname ||
			normalizeAutoTLS(existing.AutoTLS) != autoTLS || strings.TrimSpace(existing.Custom) != custom ||
			existing.DataEncrypt != options.DataEncrypt || existing.DataGzip != options.DataGzip ||
			existing.ForceHTTPS != options.ForceHTTPS ||
			spec.RemotePort > 0 && existing.RemotePort != spec.RemotePort {
			return provider.Tunnel{}, &ConflictError{Message: "OpenFrp 上同名隧道的配置与本地记录不一致"}
		}
		return managedTunnel(existing, spec), nil
	}
	// 先读取账户隧道上限并与当前隧道数比较，达到上限时不再发起创建请求。
	// 预检失败时中止创建，避免在无法确认额度时误发创建请求。
	session, ok := s.accountByProviderID(accountID)
	if !ok {
		return provider.Tunnel{}, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	account, token, updatedAuthorization, err := s.client.getUserInfo(ctx, session.Authorization)
	if err != nil {
		return provider.Tunnel{}, err
	}
	s.updateSession(accountID, session, updatedAuthorization, token, &account)
	if err := provider.CheckTunnelLimit(len(tunnels), account.Proxies); err != nil {
		return provider.Tunnel{}, err
	}

	payload := struct {
		AutoTLS       string   `json:"autoTls"`
		Custom        string   `json:"custom"`
		DataEncrypt   bool     `json:"dataEncrypt"`
		DataGzip      bool     `json:"dataGzip"`
		DomainBind    []string `json:"domain_bind"`
		ForceHTTPS    bool     `json:"forceHttps"`
		LocalAddr     string   `json:"local_addr"`
		LocalPort     int      `json:"local_port"`
		Name          string   `json:"name"`
		NodeID        int      `json:"node_id"`
		ProxyProtocol bool     `json:"proxyProtocolVersion"`
		RemotePort    int      `json:"remote_port,omitempty"`
		Type          string   `json:"type"`
	}{
		AutoTLS: autoTLS, Custom: custom, DataEncrypt: options.DataEncrypt, DataGzip: options.DataGzip,
		ForceHTTPS: options.ForceHTTPS, LocalAddr: spec.LocalIP, ProxyProtocol: spec.ProxyProtocol,
		LocalPort: spec.LocalPort, Name: spec.Name, NodeID: nodeID, Type: protocol,
	}
	if spec.Hostname != "" {
		payload.DomainBind = []string{spec.Hostname}
	} else {
		payload.DomainBind = []string{}
	}
	attempts := 1
	var firstPort, lastPort int
	if spec.Protocol == "tcp" || spec.Protocol == "udp" {
		firstPort, lastPort, err = allowedPorts(spec.Node.PortRange)
		if err != nil {
			return provider.Tunnel{}, err
		}
		if spec.RemotePort > 0 {
			if spec.RemotePort < firstPort || spec.RemotePort > lastPort {
				return provider.Tunnel{}, &ValidationError{Message: fmt.Sprintf("固定公网端口 %d 不在节点允许范围 %d-%d 内", spec.RemotePort, firstPort, lastPort)}
			}
			payload.RemotePort = spec.RemotePort
		}
	}
	used := make(map[int]bool)
	for _, existing := range tunnels {
		if existing.NodeID == nodeID && existing.RemotePort > 0 && strings.EqualFold(strings.TrimSpace(existing.Type), protocol) {
			used[existing.RemotePort] = true
		}
	}
	tried := make(map[int]bool, 5)
	if firstPort > 0 && spec.RemotePort == 0 {
		available := countUnusedPorts(firstPort, lastPort, used)
		if available == 0 {
			return provider.Tunnel{}, &ValidationError{Message: fmt.Sprintf("OpenFrp 节点允许的端口范围 %d-%d 已无可用端口", firstPort, lastPort)}
		}
		attempts = min(5, available)
	}
	for i := 0; i < attempts; i++ {
		if firstPort > 0 && spec.RemotePort == 0 {
			port, ok := pickRandomPort(firstPort, lastPort, used, tried)
			if !ok {
				return provider.Tunnel{}, &ValidationError{Message: fmt.Sprintf("OpenFrp 节点允许的端口范围 %d-%d 已无可用端口", firstPort, lastPort)}
			}
			payload.RemotePort = port
			tried[port] = true
		}
		err = provider.ClassifyTunnelLimitError(s.changeProxy(ctx, accountID, "/frp/api/newProxy", payload, "OpenFrp 创建隧道失败"))
		if err == nil {
			break
		}
		if !isPortConflict(err) {
			return provider.Tunnel{}, err
		}
	}
	if err != nil {
		return provider.Tunnel{}, err
	}

	tunnels, err = s.accountTunnels(ctx, accountID)
	if err != nil {
		return provider.Tunnel{}, err
	}
	if created, ok := findManagedTunnel(tunnels, spec.Name, spec.LegacyName); ok {
		return managedTunnel(created, spec), nil
	}
	return provider.Tunnel{}, &UpstreamError{Message: "OpenFrp 已接受创建请求，隧道尚未出现在列表，请重试启动"}
}

func normalizeAutoTLS(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "false") {
		return "false"
	}
	if strings.EqualFold(value, "true") {
		return "true"
	}
	return value
}

func (s *Service) RemoveTunnel(ctx context.Context, accountID string, spec provider.TunnelSpec, remoteID string) error {
	tunnels, err := s.accountTunnels(ctx, accountID)
	if err != nil {
		return err
	}
	tunnel, exists := findManagedTunnel(tunnels, spec.Name, spec.LegacyName)
	if !exists {
		for _, item := range tunnels {
			if remoteID == strconv.FormatInt(item.ID, 10) {
				return &ConflictError{Message: "OpenFrp 远端隧道名称已变更，请先在服务商面板确认"}
			}
		}
		return nil
	}
	if remoteID != "" && remoteID != strconv.FormatInt(tunnel.ID, 10) {
		return &ConflictError{Message: "OpenFrp 隧道 ID 已变更，请在服务商管理中确认同名隧道"}
	}
	payload := struct {
		ID int64 `json:"proxy_id"`
	}{ID: tunnel.ID}
	return s.changeProxy(ctx, accountID, "/frp/api/removeProxy", payload, "OpenFrp 删除隧道失败")
}

func (s *Service) DeleteTunnel(ctx context.Context, accountID, remoteID string) error {
	id, err := strconv.ParseInt(strings.TrimSpace(remoteID), 10, 64)
	if err != nil || id <= 0 {
		return &provider.ValidationError{Message: "OpenFrp 隧道 ID 不合法"}
	}
	tunnels, err := s.accountTunnels(ctx, accountID)
	if err != nil {
		return err
	}
	exists := false
	for _, tunnel := range tunnels {
		if tunnel.ID == id {
			exists = true
			break
		}
	}
	if !exists {
		return nil
	}
	payload := struct {
		ID int64 `json:"proxy_id"`
	}{ID: id}
	return s.changeProxy(ctx, accountID, "/frp/api/removeProxy", payload, "OpenFrp 删除隧道失败")
}

func (s *Service) changeProxy(ctx context.Context, accountID, route string, payload any, fallback string) error {
	account, ok := s.accountByProviderID(accountID)
	if !ok {
		return &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	reply, authorization, err := s.client.postAuthorizedJSON(ctx, route, account.Authorization, body)
	if err != nil {
		return err
	}
	s.updateAuthorization(accountID, account, authorization)
	if !reply.Flag {
		message := apiMessage(reply, fallback)
		if route == "/frp/api/newProxy" && provider.IsTunnelLimitMessage(message) {
			return &provider.TunnelLimitError{Message: message}
		}
		if reply.Code == 401 || reply.Code == 403 {
			return &UnauthorizedError{Message: "OpenFrp 登录凭据无效或已过期"}
		}
		return &UpstreamError{Message: message}
	}
	return nil
}

func findManagedTunnel(tunnels []Tunnel, names ...string) (Tunnel, bool) {
	for _, name := range names {
		if name == "" {
			continue
		}
		for _, tunnel := range tunnels {
			if tunnel.Name == name && tunnel.ID > 0 {
				return tunnel, true
			}
		}
	}
	return Tunnel{}, false
}

func managedTunnel(tunnel Tunnel, spec provider.TunnelSpec) provider.Tunnel {
	result := toProviderTunnel(tunnel)
	if strings.HasPrefix(result.RemoteAddress, ":") && validNodeHost(spec.Node.Hostname) {
		result.RemoteAddress = net.JoinHostPort(spec.Node.Hostname, strings.TrimPrefix(result.RemoteAddress, ":"))
	}
	if spec.Hostname != "" {
		result.RemoteAddress = spec.Protocol + "://" + spec.Hostname
	}
	return result
}

func validNodeHost(host string) bool {
	return net.ParseIP(host) != nil || (host != "" && strings.IndexFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.')
	}) < 0)
}

func allowedPorts(raw string) (int, int, error) {
	if strings.TrimSpace(raw) == "" {
		return 1024, 65535, nil
	}
	first, last, ok := provider.ParsePortRange(raw)
	if !ok {
		return 0, 0, &ValidationError{Message: "OpenFrp 节点返回了无法识别的端口范围"}
	}
	return first, last, nil
}

func countUnusedPorts(first, last int, used map[int]bool) int {
	count := 0
	for port := first; port <= last; port++ {
		if !used[port] {
			count++
		}
	}
	return count
}

func pickRandomPort(first, last int, used, tried map[int]bool) (int, bool) {
	width := last - first + 1
	if width <= 0 {
		return 0, false
	}
	start := rand.IntN(width)
	for offset := 0; offset < width; offset++ {
		port := first + (start+offset)%width
		if !used[port] && !tried[port] {
			return port, true
		}
	}
	return 0, false
}

func isPortConflict(err error) bool {
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "端口") && (strings.Contains(message, "占用") || strings.Contains(message, "冲突") ||
		strings.Contains(message, "已被") || strings.Contains(message, "已使用")) ||
		strings.Contains(message, "port") && (strings.Contains(message, "already") || strings.Contains(message, "in use"))
}
