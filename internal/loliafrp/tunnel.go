package loliafrp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/provider"
)

func parseTunnelIDs(values []string) ([]int64, error) {
	if len(values) == 0 {
		return nil, &ValidationError{Message: "请至少选择一条 LoliaFrp 隧道"}
	}
	seen := make(map[int64]struct{}, len(values))
	result := make([]int64, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			return nil, &ValidationError{Message: "LoliaFrp 隧道 ID 不合法"}
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	if len(result) == 0 {
		return nil, &ValidationError{Message: "请至少选择一条 LoliaFrp 隧道"}
	}
	return result, nil
}

func (s *Service) listTunnels(ctx context.Context, providerID string) ([]Tunnel, error) {
	const pageLimit = 100
	all := make([]Tunnel, 0)
	for page := 1; page <= 50; page++ {
		query := url.Values{
			"page":  {strconv.Itoa(page)},
			"limit": {strconv.Itoa(pageLimit)},
		}
		var data struct {
			List      []Tunnel `json:"list"`
			Total     flexInt  `json:"total"`
			TotalPage flexInt  `json:"total_page"`
			Page      flexInt  `json:"page"`
			Limit     flexInt  `json:"limit"`
		}
		if err := s.authorizedJSON(ctx, providerID, http.MethodGet, "/user/tunnel", query, nil, &data); err != nil {
			return nil, err
		}
		if len(data.List) == 0 {
			break
		}
		all = append(all, data.List...)
		totalPage := int(data.TotalPage)
		total := int(data.Total)
		switch {
		case totalPage > 0:
			if page >= totalPage {
				return all, nil
			}
		case total > 0:
			limit := int(data.Limit)
			if limit <= 0 {
				limit = pageLimit
			}
			if len(all) >= total || page >= (total+limit-1)/limit {
				return all, nil
			}
		case len(data.List) < pageLimit:
			return all, nil
		}
	}
	return all, nil
}

func findManagedTunnel(tunnels []Tunnel, names ...string) (Tunnel, bool) {
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		for _, tunnel := range tunnels {
			if int64(tunnel.ID) > 0 && (strings.TrimSpace(tunnel.Name) == name || strings.TrimSpace(tunnel.Remark) == name) {
				return tunnel, true
			}
		}
	}
	return Tunnel{}, false
}

func tunnelMatches(existing Tunnel, spec provider.TunnelSpec, nodeID int, protocol string) bool {
	if int(existing.NodeID) != nodeID || strings.ToLower(strings.TrimSpace(existing.Type)) != protocol {
		return false
	}
	existingIP := net.ParseIP(strings.TrimSpace(existing.LocalIP))
	specIP := net.ParseIP(strings.TrimSpace(spec.LocalIP))
	if existingIP == nil || specIP == nil || !existingIP.Equal(specIP) || int(existing.LocalPort) != spec.LocalPort {
		return false
	}
	if protocol == "http" || protocol == "https" {
		if !strings.EqualFold(strings.TrimSpace(existing.CustomDomain), strings.TrimSpace(spec.Hostname)) {
			return false
		}
	}
	existingProxy := strings.EqualFold(strings.TrimSpace(string(existing.Config.ProxyProtocolVersion)), "v2")
	if existingProxy != spec.ProxyProtocol {
		return false
	}
	if (protocol == "tcp" || protocol == "udp") && spec.RemotePort > 0 && int(existing.RemotePort) != spec.RemotePort {
		return false
	}
	return true
}

func managedTunnel(existing Tunnel, spec provider.TunnelSpec) provider.Tunnel {
	result := toProviderTunnel(existing)
	host := strings.TrimSpace(existing.NodeAddress)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if validNodeHost(host) {
		result.NodeHostname = host
	}
	protocol := strings.ToLower(strings.TrimSpace(spec.Protocol))
	domain := strings.TrimSpace(spec.Hostname)
	if result.RemoteAddress == "" {
		if (protocol == "http" || protocol == "https") && domain != "" {
			result.RemoteAddress = protocol + "://" + domain
		} else if (protocol == "tcp" || protocol == "udp") && int(existing.RemotePort) > 0 && validNodeHost(spec.Node.Hostname) {
			result.RemoteAddress = net.JoinHostPort(strings.TrimSpace(spec.Node.Hostname), strconv.Itoa(int(existing.RemotePort)))
		}
	}
	if result.RemotePort == 0 && (protocol == "tcp" || protocol == "udp") && int(existing.RemotePort) > 0 {
		result.RemotePort = int(existing.RemotePort)
	}
	if strings.TrimSpace(result.Node) == "" {
		result.Node = firstNonEmpty(spec.Node.Name, spec.Node.ID)
	}
	return result
}

type createTunnelPayload struct {
	NodeID       int                  `json:"node_id"`
	Type         string               `json:"type"`
	LocalIP      string               `json:"local_ip"`
	LocalPort    int                  `json:"local_port"`
	RemotePort   int                  `json:"remote_port,omitempty"`
	CustomDomain string               `json:"custom_domain,omitempty"`
	Remark       string               `json:"remark"`
	Config       *tunnelConfigPayload `json:"config,omitempty"`
}

type tunnelConfigPayload struct {
	ProxyProtocolVersion string `json:"proxy_protocol_version,omitempty"`
}

func protocolSupported(protocols []string, protocol string) bool {
	for _, item := range protocols {
		if strings.EqualFold(strings.TrimSpace(item), protocol) {
			return true
		}
	}
	return false
}

func (s *Service) EnsureTunnel(ctx context.Context, accountID string, spec provider.TunnelSpec) (provider.Tunnel, error) {
	nodeID64, err := strconv.ParseInt(strings.TrimSpace(spec.Node.ID), 10, 64)
	if err != nil || nodeID64 <= 0 {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 节点 ID 不合法"}
	}
	nodeID := int(nodeID64)
	spec.LocalIP = strings.TrimSpace(spec.LocalIP)
	if net.ParseIP(spec.LocalIP) == nil || spec.LocalPort < 1 || spec.LocalPort > 65535 {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 本地地址或端口不合法"}
	}
	protocol := strings.ToLower(strings.TrimSpace(spec.Protocol))
	if protocol != "tcp" && protocol != "udp" && protocol != "http" && protocol != "https" {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 不支持所选协议"}
	}
	if !protocolSupported(spec.Node.Protocols, protocol) {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 当前节点不支持所选协议"}
	}
	domain := strings.TrimSpace(spec.Hostname)
	if (protocol == "http" || protocol == "https") && domain == "" {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 的 HTTP/HTTPS 隧道必须选择已绑定域名"}
	}
	if len(domain) > 256 {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 自定义域名长度不能超过 256 个字符"}
	}
	remark := strings.TrimSpace(spec.Name)
	if remark == "" {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 受管隧道名称不能为空"}
	}
	if len(remark) > 500 {
		return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 受管隧道名称过长"}
	}

	tunnels, err := s.listTunnels(ctx, accountID)
	if err != nil {
		return provider.Tunnel{}, err
	}
	if existing, ok := findManagedTunnel(tunnels, spec.Name, spec.LegacyName); ok {
		if !tunnelMatches(existing, spec, nodeID, protocol) {
			return provider.Tunnel{}, &ConflictError{Message: "LoliaFrp 上同名隧道的配置与本地记录不一致"}
		}
		return managedTunnel(existing, spec), nil
	}
	// 先读取账户隧道上限并与当前隧道数比较，达到上限时不再发起创建请求。
	// 预检失败时中止创建，避免在无法确认额度时误发创建请求。
	user, err := s.getUserInfo(ctx, accountID)
	if err != nil {
		return provider.Tunnel{}, err
	}
	if err := provider.CheckTunnelLimit(len(tunnels), int(user.MaxTunnelCount)); err != nil {
		return provider.Tunnel{}, err
	}

	payload := createTunnelPayload{
		NodeID:       nodeID,
		Type:         protocol,
		LocalIP:      spec.LocalIP,
		LocalPort:    spec.LocalPort,
		CustomDomain: domain,
		Remark:       remark,
	}
	if protocol == "tcp" || protocol == "udp" {
		if spec.RemotePort > 0 {
			if spec.RemotePort > 65535 {
				return provider.Tunnel{}, &ValidationError{Message: "LoliaFrp 固定公网端口不合法"}
			}
			payload.RemotePort = spec.RemotePort
		}
	} else {
		payload.CustomDomain = domain
	}
	if spec.ProxyProtocol {
		payload.Config = &tunnelConfigPayload{ProxyProtocolVersion: "v2"}
	}

	var created createdTunnel
	if err := s.authorizedJSON(ctx, accountID, http.MethodPost, "/user/tunnel", nil, payload, &created); err != nil {
		return provider.Tunnel{}, provider.ClassifyTunnelLimitError(err)
	}
	if int64(created.ID) <= 0 || strings.TrimSpace(created.Name) == "" {
		tunnels, listErr := s.listTunnels(ctx, accountID)
		if listErr != nil {
			return provider.Tunnel{}, listErr
		}
		if found, ok := findManagedTunnel(tunnels, spec.Name, spec.LegacyName); ok {
			return managedTunnel(found, spec), nil
		}
		return provider.Tunnel{}, &UpstreamError{Message: "LoliaFrp 未返回新建隧道信息，请重试启动"}
	}
	resolved := created.Tunnel
	// 创建响应不包含节点名称与连接地址，重新读取列表以补齐页面展示所需的远端地址。
	if strings.TrimSpace(resolved.NodeName) == "" || strings.TrimSpace(resolved.NodeAddress) == "" {
		if tunnels, listErr := s.listTunnels(ctx, accountID); listErr == nil {
			for _, tunnel := range tunnels {
				if int64(tunnel.ID) == int64(created.ID) {
					resolved = tunnel
					break
				}
			}
		}
	}
	if strings.TrimSpace(resolved.Name) == "" {
		resolved.Name = strings.TrimSpace(created.Name)
	}
	if int64(resolved.ID) == 0 {
		resolved.ID = created.ID
	}
	if strings.TrimSpace(resolved.Remark) == "" {
		resolved.Remark = remark
	}
	if int(resolved.NodeID) == 0 {
		resolved.NodeID = flexInt(nodeID)
	}
	if strings.TrimSpace(resolved.Type) == "" {
		resolved.Type = protocol
	}
	if strings.TrimSpace(resolved.LocalIP) == "" {
		resolved.LocalIP = spec.LocalIP
	}
	if int(resolved.LocalPort) == 0 {
		resolved.LocalPort = flexInt(spec.LocalPort)
	}
	if strings.TrimSpace(resolved.CustomDomain) == "" && (protocol == "http" || protocol == "https") {
		resolved.CustomDomain = domain
	}
	if strings.TrimSpace(resolved.NodeName) == "" {
		resolved.NodeName = spec.Node.Name
	}
	if strings.TrimSpace(resolved.NodeAddress) == "" {
		resolved.NodeAddress = spec.Node.Hostname
	}
	return managedTunnel(resolved, spec), nil
}

func (s *Service) RemoveTunnel(ctx context.Context, accountID string, spec provider.TunnelSpec, remoteID string) error {
	tunnels, err := s.listTunnels(ctx, accountID)
	if err != nil {
		return err
	}
	remoteID = strings.TrimSpace(remoteID)
	if remoteID != "" {
		for _, tunnel := range tunnels {
			if strconv.FormatInt(int64(tunnel.ID), 10) != remoteID {
				continue
			}
			return s.deleteTunnelByName(ctx, accountID, tunnel.Name)
		}
		if _, ok := findManagedTunnel(tunnels, spec.Name, spec.LegacyName); ok {
			return &ConflictError{Message: "LoliaFrp 隧道 ID 已变更，请先在服务商面板确认"}
		}
		return nil
	}
	if tunnel, ok := findManagedTunnel(tunnels, spec.Name, spec.LegacyName); ok {
		return s.deleteTunnelByName(ctx, accountID, tunnel.Name)
	}
	return nil
}

func (s *Service) deleteTunnelByName(ctx context.Context, providerID, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return &ValidationError{Message: "LoliaFrp 隧道名称不能为空"}
	}
	var reply struct {
		Message string `json:"message"`
	}
	err := s.authorizedJSON(ctx, providerID, http.MethodDelete, "/user/tunnel/"+url.PathEscape(name), nil, nil, &reply)
	if err != nil {
		var notFound *NotFoundError
		if errors.As(err, &notFound) {
			return nil
		}
		return err
	}
	return nil
}

func (s *Service) DeleteTunnel(ctx context.Context, accountID, remoteID string) error {
	id, err := strconv.ParseInt(strings.TrimSpace(remoteID), 10, 64)
	if err != nil || id <= 0 {
		return &provider.ValidationError{Message: "LoliaFrp 隧道 ID 不合法"}
	}
	tunnels, err := s.listTunnels(ctx, accountID)
	if err != nil {
		return err
	}
	for _, tunnel := range tunnels {
		if int64(tunnel.ID) == id {
			return s.deleteTunnelByName(ctx, accountID, tunnel.Name)
		}
	}
	return nil
}

func (s *Service) tunnelDetailByName(ctx context.Context, providerID, name string) (tunnelDetail, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return tunnelDetail{}, &ValidationError{Message: "LoliaFrp 隧道名称不能为空"}
	}
	var detail tunnelDetail
	if err := s.authorizedJSON(ctx, providerID, http.MethodGet, "/user/tunnel/"+url.PathEscape(name), nil, nil, &detail); err != nil {
		return tunnelDetail{}, err
	}
	return detail, nil
}

func (s *Service) BuildConfig(ctx context.Context, providerID string, tunnelIDs []string) (string, string, error) {
	ids, err := parseTunnelIDs(tunnelIDs)
	if err != nil {
		return "", "", err
	}
	tunnels, err := s.listTunnels(ctx, providerID)
	if err != nil {
		return "", "", err
	}
	byID := make(map[int64]Tunnel, len(tunnels))
	for _, tunnel := range tunnels {
		byID[int64(tunnel.ID)] = tunnel
	}
	selected := make([]Tunnel, 0, len(ids))
	for _, id := range ids {
		tunnel, ok := byID[id]
		if !ok {
			return "", "", &ValidationError{Message: "LoliaFrp 隧道不存在或不属于当前账户"}
		}
		selected = append(selected, tunnel)
	}

	if len(selected) == 1 {
		name := strings.TrimSpace(selected[0].Name)
		if name == "" {
			return "", "", &UpstreamError{Message: "LoliaFrp 隧道缺少名称"}
		}
		var data struct {
			Config      string `json:"config"`
			LoliaConfig string `json:"lolia_config"`
		}
		query := url.Values{"tunnel": {name}}
		if err := s.authorizedJSON(ctx, providerID, http.MethodGet, "/user/frpc/config", query, nil, &data); err != nil {
			return "", "", err
		}
		raw := strings.TrimSpace(data.LoliaConfig)
		if raw == "" {
			raw = strings.TrimSpace(data.Config)
		}
		text, err := decodeBase64Config(raw)
		if err != nil {
			return "", "", err
		}
		return text, "toml", nil
	}

	nodeID := int(selected[0].NodeID)
	if nodeID <= 0 {
		return "", "", &ValidationError{Message: "LoliaFrp 隧道缺少节点信息"}
	}
	for _, tunnel := range selected[1:] {
		if int(tunnel.NodeID) != nodeID {
			return "", "", &ValidationError{Message: "同一 frpc 进程中的 LoliaFrp 隧道必须使用同一节点"}
		}
	}
	detail, err := s.tunnelDetailByName(ctx, providerID, selected[0].Name)
	if err != nil {
		return "", "", err
	}
	token := strings.TrimSpace(string(detail.TunnelToken))
	if token == "" {
		return "", "", &UpstreamError{Message: "LoliaFrp 隧道尚未生成节点 Token，请稍后重试"}
	}
	idStrings := make([]string, 0, len(selected))
	for _, tunnel := range selected {
		idStrings = append(idStrings, strconv.FormatInt(int64(tunnel.ID), 10))
	}
	envelope, err := s.client.getTunnelConfigByToken(ctx, token, idStrings, s.cliUserAgent())
	if err != nil {
		return "", "", err
	}
	var data struct {
		Config string `json:"config"`
	}
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		return "", "", &UpstreamError{Message: "LoliaFrp frpc 配置响应格式无法解析"}
	}
	text, err := decodeBase64Config(data.Config)
	if err != nil {
		return "", "", err
	}
	return text, "toml", nil
}

func (s *Service) tunnelSecret(ctx context.Context, providerID string, tunnelID int64) string {
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tunnels, err := s.listTunnels(requestCtx, providerID)
	if err != nil {
		return ""
	}
	for _, tunnel := range tunnels {
		if int64(tunnel.ID) != tunnelID {
			continue
		}
		detail, err := s.tunnelDetailByName(requestCtx, providerID, tunnel.Name)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(detail.TunnelToken))
	}
	return ""
}
