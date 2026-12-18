package tunnels

import (
	"context"
	"strings"
	"time"

	"frpc-go/internal/localports"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

const (
	// tunnelDetailConfigTimeout 是生成 frpc 配置文件的时间上限，需要访问服务商接口。
	tunnelDetailConfigTimeout = 25 * time.Second
	// tunnelDetailAccountTimeout 是读取账户流量资料的时间上限。
	tunnelDetailAccountTimeout = 20 * time.Second
	// tunnelDetailProbeTimeout 是统计本地连接数的时间上限。
	tunnelDetailProbeTimeout = 6 * time.Second
	// tunnelDetailSelectionLimit 是详情中展示的最近优选条数。
	tunnelDetailSelectionLimit = 5
)

// TunnelConnections 是隧道内网端口的实时连接统计。
type TunnelConnections struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	// Count 是当前连接到内网端口的已建立 TCP 连接数。
	Count int `json:"count"`
	// Supported 为 false 时表示该协议没有连接级计数（例如 UDP）。
	Supported bool      `json:"supported"`
	Error     string    `json:"error,omitempty"`
	FetchedAt time.Time `json:"fetchedAt"`
}

// TunnelConfig 是按隧道当前绑定生成的 frpc 配置文件，密钥已脱敏。
type TunnelConfig struct {
	Format  string `json:"format,omitempty"`
	Content string `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
	// FetchedAt 是本次生成的时间。
	FetchedAt time.Time `json:"fetchedAt"`
}

// TunnelTraffic 是隧道所属服务商账户的流量。
// 服务商只提供账户级流量，不提供按隧道拆分的数据。
type TunnelTraffic struct {
	ProviderID   string    `json:"providerId,omitempty"`
	ProviderName string    `json:"providerName,omitempty"`
	Kind         string    `json:"kind,omitempty"`
	Group        string    `json:"group,omitempty"`
	TodayMiB     *int64    `json:"todayMiB,omitempty"`
	LeftMiB      *int64    `json:"leftMiB,omitempty"`
	LimitMiB     *int64    `json:"limitMiB,omitempty"`
	Error        string    `json:"error,omitempty"`
	FetchedAt    time.Time `json:"fetchedAt"`
}

// TunnelDetail 是「隧道管理」详情抽屉的完整数据。
type TunnelDetail struct {
	Tunnel      model.Tunnel             `json:"tunnel"`
	Process     provider.ProcessStatus   `json:"process"`
	Managed     bool                     `json:"managed"`
	Connections TunnelConnections        `json:"connections"`
	Config      TunnelConfig             `json:"config"`
	Traffic     TunnelTraffic            `json:"traffic"`
	Selections  []model.SelectionSummary `json:"selections"`
}

// Detail 汇总一条隧道的详情。连接数、配置文件和账户流量都是附加信息，
// 单项失败只写入各自的 error 字段，不影响其余数据返回。
func (s *Service) Detail(ctx context.Context, id string) (TunnelDetail, error) {
	tunnel, exists := s.store.TunnelByID(id)
	if !exists {
		return TunnelDetail{}, &store.NotFoundError{Message: "隧道不存在"}
	}
	status := s.providers.ProcessStatus()
	tunnel = withProcessStatus(tunnel, status, s.store.ActiveTunnelID())
	selections := s.store.SelectionSummariesForTunnel(tunnel.ID, tunnelDetailSelectionLimit)
	if selections == nil {
		selections = []model.SelectionSummary{}
	}
	detail := TunnelDetail{
		Tunnel:     tunnel,
		Process:    status,
		Managed:    processCarriesTunnel(status, tunnel),
		Selections: selections,
	}
	detail.Connections = s.connections(ctx, tunnel)
	detail.Config = s.tunnelConfig(ctx, tunnel)
	detail.Traffic = s.accountTraffic(ctx, tunnel)
	return detail, nil
}

// connections 统计内网端口上已建立的连接数。UDP 是无连接的，无法按会话计数。
func (s *Service) connections(ctx context.Context, tunnel model.Tunnel) TunnelConnections {
	connections := TunnelConnections{
		Port:      tunnel.LocalPort,
		Protocol:  tunnel.Protocol,
		FetchedAt: time.Now().UTC(),
	}
	if strings.EqualFold(tunnel.Protocol, "udp") {
		connections.Error = "UDP 隧道是无连接的，无法统计当前连接数"
		return connections
	}
	probeCtx, cancel := context.WithTimeout(ctx, tunnelDetailProbeTimeout)
	defer cancel()
	count, err := localports.CountInboundConnections(probeCtx, tunnel.LocalPort)
	if err != nil {
		connections.Error = err.Error()
		return connections
	}
	connections.Count = count
	connections.Supported = true
	return connections
}

// tunnelConfig 生成隧道当前绑定的 frpc 配置文件。尚未部署到服务商的隧道没有远程隧道 ID，
// 服务商无法生成配置，此时给出可读的提示而不是报错。
func (s *Service) tunnelConfig(ctx context.Context, tunnel model.Tunnel) TunnelConfig {
	config := TunnelConfig{FetchedAt: time.Now().UTC()}
	if tunnel.ProviderID == "" || tunnel.RemoteID == "" {
		config.Error = "隧道还没有部署到服务商，暂无配置文件；启动隧道后再查看。"
		return config
	}
	configCtx, cancel := context.WithTimeout(ctx, tunnelDetailConfigTimeout)
	defer cancel()
	text, format, err := s.providers.BuildTunnelConfig(configCtx, tunnel.ProviderID, []string{tunnel.RemoteID})
	if err != nil {
		config.Error = err.Error()
		return config
	}
	config.Content, config.Format = text, format
	return config
}

// accountTraffic 读取隧道所属服务商账户的流量资料。
func (s *Service) accountTraffic(ctx context.Context, tunnel model.Tunnel) TunnelTraffic {
	traffic := TunnelTraffic{
		ProviderID:   tunnel.ProviderID,
		ProviderName: tunnel.ProviderName,
		FetchedAt:    time.Now().UTC(),
	}
	if tunnel.ProviderID == "" {
		traffic.Error = "隧道还没有绑定服务商账户"
		return traffic
	}
	accountCtx, cancel := context.WithTimeout(ctx, tunnelDetailAccountTimeout)
	defer cancel()
	detail, err := s.providers.AccountDetail(accountCtx, tunnel.ProviderID)
	if err != nil {
		traffic.Error = err.Error()
		return traffic
	}
	traffic.Kind, traffic.Group = detail.Kind, detail.Group
	traffic.TodayMiB = detail.Traffic.TodayMiB
	traffic.LeftMiB = detail.Traffic.LeftMiB
	traffic.LimitMiB = detail.Traffic.LimitMiB
	return traffic
}
