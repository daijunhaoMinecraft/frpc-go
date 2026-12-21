package loliafrp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"frpc-go/internal/frpc"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

func (*Service) Kind() string { return providerKind }

func (*Service) Name() string { return "LoliaFrp" }

// UseConfigFile 让 LoliaFrp 使用临时 TOML 配置文件（-c）启动，
// 配置内容由服务商 OAuth2 或节点 Token 接口生成。
func (*Service) UseConfigFile() bool { return true }

func (*Service) UseProcessPerTunnel() bool { return true }

func (s *Service) Nodes(ctx context.Context, providerID string) ([]provider.Node, error) {
	providerAccount, ok := s.providerByID(providerID)
	if !ok {
		return nil, &NotFoundError{Message: "LoliaFrp 提供商账户不存在，请先重新添加"}
	}
	if _, ok := s.accountByProviderID(providerID); !ok {
		return nil, &NotFoundError{Message: "LoliaFrp 提供商账户不存在，请先重新添加"}
	}

	const pageLimit = 1000
	all := make([]Node, 0)
	for page := 1; page <= 50; page++ {
		var data struct {
			Nodes []json.RawMessage `json:"nodes"`
			Total flexInt           `json:"total"`
		}
		payload := map[string]int{"page": page, "limit": pageLimit}
		if err := s.authorizedJSON(ctx, providerID, http.MethodPost, "/user/nodes", nil, payload, &data); err != nil {
			return nil, err
		}
		if len(data.Nodes) == 0 {
			break
		}
		for _, raw := range data.Nodes {
			var item Node
			if err := json.Unmarshal(raw, &item); err != nil {
				s.logger.Printf("跳过无法解析的 LoliaFrp 节点: %v", err)
				continue
			}
			all = append(all, item)
		}
		total := int(data.Total)
		if total > 0 {
			if len(all) >= total || page >= (total+pageLimit-1)/pageLimit {
				break
			}
			continue
		}
		if len(data.Nodes) < pageLimit {
			break
		}
	}

	result := make([]provider.Node, 0, len(all))
	for _, item := range all {
		if int(item.ID) <= 0 {
			continue
		}
		result = append(result, toProviderNode(item, providerAccount))
	}
	return result, nil
}

func toProviderNode(item Node, account model.Provider) provider.Node {
	hostname := firstNonEmpty(
		string(item.IPAddress),
		string(item.NodeAddress),
		string(item.Host),
		string(item.Address),
	)
	if !validNodeHost(hostname) {
		hostname = ""
	}
	port := ""
	if hostname != "" {
		port = validPort(firstNonEmpty(string(item.FrpsPort), string(item.Port)))
	}
	status := "offline"
	if strings.EqualFold(strings.TrimSpace(item.Status), "online") {
		status = "online"
	}
	loaded := false
	if rawLoad := strings.TrimSpace(string(item.Load)); rawLoad != "" {
		if load, err := strconv.ParseFloat(rawLoad, 64); err == nil {
			loaded = load >= 100
		}
	}
	bandwidth := ""
	if value := int64(item.Bandwidth); value > 0 {
		bandwidth = fmt.Sprintf("%d Mbps", value)
	}
	region := strings.TrimSpace(item.RegionCode)
	if region == "" {
		region = "未知区域"
	}
	remark := strings.TrimSpace(item.Remark)
	needKYC := bool(item.NeedKYC)
	return provider.Node{
		ID:           strconv.Itoa(int(item.ID)),
		Name:         strings.TrimSpace(item.Name),
		Hostname:     hostname,
		Port:         port,
		Region:       region,
		Status:       status,
		Bandwidth:    bandwidth,
		Loaded:       loaded,
		NeedRealName: needKYC,
		Unavailable:  needKYC && !account.RealName,
		Protocols:    normalizeNodeProtocols(parseProtocols(item.SupportedProtocols)),
		Comments:     remark,
		Description:  remark,
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (s *Service) Tunnels(ctx context.Context, providerID string) ([]provider.Tunnel, error) {
	tunnels, err := s.listTunnels(ctx, providerID)
	if err != nil {
		return nil, err
	}
	result := make([]provider.Tunnel, 0, len(tunnels))
	for _, tunnel := range tunnels {
		result = append(result, toProviderTunnel(tunnel))
	}
	return result, nil
}

func toProviderTunnel(tunnel Tunnel) provider.Tunnel {
	protocol := strings.ToLower(strings.TrimSpace(tunnel.Type))
	remoteAddress := ""
	remotePort := 0
	domain := strings.TrimSpace(tunnel.CustomDomain)
	switch protocol {
	case "http", "https":
		if domain != "" {
			remoteAddress = protocol + "://" + domain
		}
	case "tcp", "udp":
		port := int(tunnel.RemotePort)
		if port >= 1 && port <= 65535 {
			remotePort = port
			host := strings.TrimSpace(tunnel.NodeAddress)
			if host != "" {
				if _, _, err := net.SplitHostPort(host); err == nil {
					remoteAddress = host
				} else {
					remoteAddress = net.JoinHostPort(host, strconv.Itoa(port))
				}
			}
		}
	}
	nodeName := strings.TrimSpace(tunnel.NodeName)
	if nodeName == "" {
		nodeName = strconv.Itoa(int(tunnel.NodeID))
	}
	name := strings.TrimSpace(tunnel.Name)
	remark := strings.TrimSpace(tunnel.Remark)
	displayName := remark
	if displayName == "" {
		displayName = name
	}
	return provider.Tunnel{
		ID:            strconv.FormatInt(int64(tunnel.ID), 10),
		Name:          name,
		DisplayName:   displayName,
		Type:          protocol,
		LocalAddress:  net.JoinHostPort(strings.TrimSpace(tunnel.LocalIP), strconv.Itoa(int(tunnel.LocalPort))),
		RemoteAddress: remoteAddress,
		RemotePort:    remotePort,
		Node:          nodeName,
		Online:        strings.EqualFold(strings.TrimSpace(tunnel.Status), "active"),
		Enabled:       true,
		// LoliaFrp 的服务端隧道名本身也是随机生成，不能据此判断来源；
		// 本软件创建隧道时会把受管名称写入 remark。
		Managed: provider.IsManagedTunnelName(remark),
	}
}

func (s *Service) StartProcess(ctx context.Context, providerID string, tunnelIDs []string, options provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	ids, err := parseTunnelIDs(tunnelIDs)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	canonicalIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		canonicalIDs = append(canonicalIDs, strconv.FormatInt(id, 10))
	}
	if _, err := s.InstallClient(ctx); err != nil {
		return provider.ProcessStatus{}, err
	}
	tunnels, err := s.listTunnels(ctx, providerID)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	byID := make(map[int64]Tunnel, len(tunnels))
	for _, tunnel := range tunnels {
		byID[int64(tunnel.ID)] = tunnel
	}

	baseOptions := options
	baseOptions.ConfigText = ""
	baseOptions.ConfigFormat = ""
	baseOptions.ConfigFlag = ""
	specs := make([]frpc.ProcessSpec, 0, len(ids))
	for index, id := range ids {
		idString := canonicalIDs[index]
		tunnel, ok := byID[id]
		if !ok {
			return provider.ProcessStatus{}, &ValidationError{Message: "LoliaFrp 隧道不存在或不属于当前账户"}
		}
		name := strings.TrimSpace(tunnel.Name)
		if name == "" {
			return provider.ProcessStatus{}, &UpstreamError{Message: "LoliaFrp 隧道缺少名称"}
		}
		configText, format := "", ""
		if len(ids) == 1 && strings.TrimSpace(options.ConfigText) != "" {
			configText, format = options.ConfigText, options.ConfigFormat
		} else {
			configText, format, err = s.BuildConfig(ctx, providerID, []string{idString})
			if err != nil {
				return provider.ProcessStatus{}, err
			}
		}
		if options.ProxyProtocolV2 {
			configText = provider.AddProxyProtocolV2(configText, format)
		}
		secret := s.tunnelSecret(ctx, providerID, id)
		childOptions := baseOptions
		childOptions.ConfigText = configText
		childOptions.ConfigFormat = format
		childOptions.LogTunnels = []provider.LogTunnel{{ID: idString, Name: name}}
		childOptions.OnOutput = func(line string) {
			s.updateRuntimeAddress(providerID, idString, line)
		}
		specs = append(specs, frpc.ProcessSpec{
			TunnelIDs: []string{idString},
			Secret:    secret,
			Options:   childOptions,
		})
	}
	if err := ctx.Err(); err != nil {
		return provider.ProcessStatus{}, err
	}
	return s.runner.Start(s.runtime.BinaryPath(), providerID, specs)
}
