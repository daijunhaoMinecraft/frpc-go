package openfrp

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const providerKind = "openfrp"

func (s *Service) Kind() string { return providerKind }

func (s *Service) Name() string { return "OpenFrp" }

// UseConfigFile 让 OpenFrp 使用官方推荐的 -u/-p 参数启动。
// BuildConfig 仍保留给需要配置文件启动的通用服务商接口和兼容调用。
func (*Service) UseConfigFile() bool { return false }

func (*Service) UseProcessPerTunnel() bool { return true }

// ConfigFlag 返回 OpenFrp 定制 frpc 要求的配置文件参数。
func (*Service) ConfigFlag() string { return "--config" }

func (s *Service) AuthMethods() []provider.AuthMethod {
	return []provider.AuthMethod{
		{
			ID:          "remote",
			Label:       "浏览器授权（推荐，使用 OpenFrp 远程安全登录）",
			Type:        "remote",
			Description: "拉起 OpenFrp 授权页面，后端轮询并解密授权结果。",
		},
		{
			ID:          "authorization",
			Label:       "粘贴 Authorization（第三方客户端安全登录）",
			Type:        "credentials",
			Description: "在 OpenFrp 个人中心复制第三方客户端 Authorization。",
			Fields: []provider.AuthField{
				{
					Name:        "authorization",
					Label:       "OpenFrp Authorization",
					Placeholder: "OPENFRPeyJ0eXAiOiJKV1Qi...",
					Secret:      true,
					Required:    true,
				},
			},
		},
	}
}

func (s *Service) Capabilities() provider.Capabilities {
	return provider.Capabilities{Nodes: true, NodeOptimization: true, Tunnels: true, Process: true}
}

func (s *Service) Login(ctx context.Context, authType string, credentials map[string]string) (model.Provider, error) {
	if authType != "authorization" {
		return model.Provider{}, &ValidationError{Message: "OpenFrp 当前只支持 Authorization 登录"}
	}
	return s.LoginWithAuthorization(ctx, credentials["authorization"])
}

func (s *Service) BeginAuth(ctx context.Context, method string, _ map[string]string) (provider.AuthChallenge, error) {
	if method != "remote" {
		return provider.AuthChallenge{}, &ValidationError{Message: "OpenFrp 当前只支持浏览器授权"}
	}
	request, err := s.CreateLoginRequest(ctx)
	if err != nil {
		return provider.AuthChallenge{}, err
	}
	return provider.AuthChallenge{
		RequestID: request.RequestID,
		ExpiresAt: request.ExpiresAt,
		Action: provider.AuthAction{
			Type:    "openUrl",
			URL:     request.AuthorizationURL,
			Message: "请在浏览器中完成 OpenFrp 授权。",
		},
	}, nil
}

func (s *Service) PollAuth(ctx context.Context, requestID string) (provider.AuthResult, error) {
	status, err := s.PollLoginRequest(ctx, requestID)
	if err != nil {
		return provider.AuthResult{}, err
	}
	return provider.AuthResult{
		Status:    status.Status,
		RequestID: status.RequestID,
		ExpiresAt: status.ExpiresAt,
		Provider:  status.Provider,
	}, nil
}

func (s *Service) CancelAuth(requestID string) {
	s.CancelLoginRequest(requestID)
}

func (s *Service) Tunnels(ctx context.Context, providerID string) ([]provider.Tunnel, error) {
	tunnels, err := s.accountTunnels(ctx, providerID)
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
	return provider.Tunnel{
		ID: strconv.FormatInt(tunnel.ID, 10), Name: tunnel.Name, Type: tunnel.Type,
		LocalAddress:  net.JoinHostPort(tunnel.LocalIP, strconv.Itoa(tunnel.LocalPort)),
		RemoteAddress: tunnel.RemoteAddress, RemotePort: tunnel.RemotePort, Node: tunnel.Node, Online: tunnel.Online, Enabled: tunnel.Enabled,
		Managed: provider.IsManagedTunnelName(tunnel.Name),
	}
}

func (s *Service) Nodes(ctx context.Context, providerID string) ([]provider.Node, error) {
	nodes, err := s.accountNodes(ctx, providerID)
	if err != nil {
		return nil, err
	}
	result := make([]provider.Node, 0, len(nodes))
	account, ok := s.accountByProviderID(providerID)
	if !ok {
		return nil, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	for _, node := range nodes {
		status := "offline"
		if node.Status == 200 {
			status = "online"
		}
		bandwidth := strings.TrimSpace(node.Bandwidth)
		if bandwidth != "" && !strings.Contains(strings.ToLower(bandwidth), "mbps") {
			bandwidth += " Mbps"
		}
		groups := strings.FieldsFunc(node.Group, func(r rune) bool { return r == ';' || r == ',' || r == ' ' })
		unavailable := node.NeedRealName && !account.Account.RealName ||
			len(groups) > 0 && !slices.Contains(groups, account.Account.Group)
		if !validNodeHost(node.Hostname) {
			node.Hostname, node.Port = "", ""
		}
		if port, err := strconv.Atoi(node.Port); err != nil || port < 1 || port > 65535 {
			node.Port = ""
		}
		portRange := strings.TrimSpace(node.AllowPort)
		if portRange == "" {
			portRange = "1024-65535"
		}
		result = append(result, provider.Node{
			ID:        strconv.Itoa(node.ID),
			Name:      node.Name,
			Hostname:  node.Hostname,
			Port:      node.Port,
			Region:    regionLabel(node.Region),
			Status:    status,
			Bandwidth: bandwidth,
			Premium: len(groups) > 0 && !slices.ContainsFunc(groups, func(group string) bool {
				switch strings.ToLower(group) {
				case "normal", "default", "free", "user", "basic", "0", "普通用户":
					return true
				}
				return false
			}),
			Loaded:       node.FullyLoaded,
			NeedRealName: node.NeedRealName,
			Unavailable:  unavailable,
			PortRange:    portRange,
			Protocols:    node.Protocols,
			Comments:     node.Comments,
			Description:  node.Description,
		})
	}
	return result, nil
}

func (s *Service) StartProcess(ctx context.Context, providerID string, tunnelIDs []string, options provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	ids := make([]int64, 0, len(tunnelIDs))
	for _, raw := range tunnelIDs {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 {
			return provider.ProcessStatus{}, &ValidationError{Message: fmt.Sprintf("隧道 ID「%s」不合法", raw)}
		}
		ids = append(ids, id)
	}
	return s.StartFrpc(ctx, providerID, ids, options)
}

func (s *Service) StopProcess(providerID string) error {
	return s.runner.StopProvider(providerID)
}

func (s *Service) StopTunnels(providerID string, tunnelIDs []string) error {
	return s.runner.StopAccountTunnels(providerID, tunnelIDs)
}

func (s *Service) ProcessStatus() provider.ProcessStatus {
	status := s.runner.Status()
	info := s.runtime.Status()
	status.ClientReady, status.ClientVersion = info.Installed, info.Version
	status.Platform = provider.CurrentSystem().Platform
	return status
}

func (s *Service) Processes() []provider.ProcessStatus {
	return s.runner.Processes()
}

func (s *Service) Logs(query provider.LogQuery) provider.LogPage {
	return s.runner.Logs(query)
}

func (s *Service) ClearLogs() {
	s.runner.ClearLogs()
}

func (s *Service) ClientStatus() provider.ClientRuntime {
	info := s.runtime.Status()
	info.Running = s.runner.Running()
	return info
}

func (s *Service) InstallClient(ctx context.Context) (provider.ClientRuntime, error) {
	return s.runtime.Install(ctx)
}

func (s *Service) RemoveClient() error {
	if s.runner.Running() {
		return &ConflictError{Message: "请先停止正在运行的 frpc"}
	}
	return s.runtime.Remove()
}

func regionLabel(region int) string {
	switch region {
	case 1:
		return "中国大陆"
	case 2:
		return "港澳台"
	case 3:
		return "海外"
	default:
		return "未知区域"
	}
}
