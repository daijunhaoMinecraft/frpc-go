package sakurafrp

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"frpc-go/internal/provider"
)

const (
	nodeHTTP     = 0b11
	nodeCreate   = 1 << 2
	nodeMainland = 1 << 3
	nodeUDP      = 1 << 5
	nodePrivate  = 1 << 6
	nodeOffline  = 1 << 9
)

type node struct {
	Name        string `json:"name"`
	Host        string `json:"host"`
	Description string `json:"description"`
	VIP         int    `json:"vip"`
	Flag        int    `json:"flag"`
}

type remoteTunnel struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Node      int    `json:"node"`
	LocalIP   string `json:"local_ip"`
	LocalPort int    `json:"local_port"`
	Remote    string `json:"remote"`
	Extra     string `json:"extra"`
	Status    int    `json:"status"`
	Online    bool   `json:"online"`
}

func (s *Service) listNodes(ctx context.Context, token string) (map[string]node, error) {
	var nodes map[string]node
	err := s.request(ctx, http.MethodGet, "/nodes", token, nil, &nodes)
	return nodes, err
}

func (s *Service) Nodes(ctx context.Context, accountID string) ([]provider.Node, error) {
	token, err := s.token(accountID)
	if err != nil {
		return nil, err
	}
	info, err := s.getAccount(ctx, token)
	if err != nil {
		return nil, err
	}
	nodes, err := s.listNodes(ctx, token)
	if err != nil {
		return nil, err
	}
	result := make([]provider.Node, 0, len(nodes))
	for id, item := range nodes {
		if number, err := strconv.Atoi(id); err != nil || number <= 0 || item.Name == "" {
			continue
		}
		status := "online"
		if item.Flag&nodeOffline != 0 {
			status = "offline"
		}
		region := "境外"
		if item.Flag&nodeMainland != 0 {
			region = "中国大陆"
		}
		protocols := []string{"tcp"}
		if item.Flag&nodeUDP != 0 {
			protocols = append(protocols, "udp")
		}
		if item.Flag&nodeHTTP != 0 {
			protocols = append(protocols, "http", "https")
		}
		entry := provider.Node{
			ID: id, Name: item.Name, Hostname: item.Host, Region: region, Status: status,
			Premium: item.VIP > 0,
			Loaded:  item.Flag&nodeCreate == 0, Unavailable: item.VIP > info.Group.Level || item.Flag&nodePrivate != 0,
			Description: item.Description, Protocols: protocols, PortRange: "10240-65535",
		}
		if entry.Hostname != "" {
			entry.Port = "7000"
		}
		result = append(result, entry)
	}
	return result, nil
}

func (s *Service) Tunnels(ctx context.Context, accountID string) ([]provider.Tunnel, error) {
	token, err := s.token(accountID)
	if err != nil {
		return nil, err
	}
	tunnels, err := s.listTunnels(ctx, token)
	if err != nil {
		return nil, err
	}
	nodes, _ := s.listNodes(ctx, token)
	result := make([]provider.Tunnel, 0, len(tunnels))
	for _, tunnel := range tunnels {
		item := nodes[strconv.Itoa(tunnel.Node)]
		result = append(result, tunnel.toProvider(item.Name, item.Host))
	}
	return result, nil
}

func (t remoteTunnel) toProvider(nodeName, host string) provider.Tunnel {
	return provider.Tunnel{
		ID: strconv.FormatInt(t.ID, 10), Name: t.Name, Type: t.Type,
		LocalAddress:  net.JoinHostPort(t.LocalIP, strconv.Itoa(t.LocalPort)),
		RemoteAddress: remoteAddress(t.Type, t.Remote, host), RemotePort: remotePort(t.Type, t.Remote), Node: nodeName, Online: t.Online, Enabled: t.Status == 0,
		Managed: provider.IsManagedTunnelName(t.Name),
	}
}

func remotePort(protocol, remote string) int {
	if protocol == "http" || protocol == "https" {
		return 0
	}
	port, err := strconv.Atoi(remote)
	if err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}

func remoteAddress(protocol, remote, host string) string {
	if remote == "" {
		return ""
	}
	if protocol == "http" || protocol == "https" {
		if strings.Contains(remote, "://") {
			return remote
		}
		return protocol + "://" + remote
	}
	if port, err := strconv.Atoi(remote); err == nil && port > 0 && port <= 65535 {
		return net.JoinHostPort(host, remote)
	}
	return remote
}

func (s *Service) EnsureTunnel(ctx context.Context, accountID string, spec provider.TunnelSpec) (provider.Tunnel, error) {
	token, err := s.token(accountID)
	if err != nil {
		return provider.Tunnel{}, err
	}
	nodeID, err := strconv.Atoi(spec.Node.ID)
	if err != nil || nodeID <= 0 {
		return provider.Tunnel{}, &provider.ValidationError{Message: "SakuraFrp 节点 ID 不合法"}
	}
	tunnels, err := s.listTunnels(ctx, token)
	if err != nil {
		return provider.Tunnel{}, err
	}
	for _, tunnel := range tunnels {
		if tunnel.Name != spec.Name || tunnel.ID <= 0 {
			continue
		}
		extra := buildSakuraExtra(spec.Options)
		if tunnel.Type != spec.Protocol || tunnel.Node != nodeID || tunnel.LocalPort != spec.LocalPort ||
			!net.ParseIP(tunnel.LocalIP).Equal(net.ParseIP(spec.LocalIP)) ||
			!equalSakuraExtra(tunnel.Extra, extra) ||
			spec.Hostname != "" && remoteAddress(spec.Protocol, tunnel.Remote, "") != spec.Protocol+"://"+spec.Hostname {
			return provider.Tunnel{}, &provider.ConflictError{Message: "SakuraFrp 同名隧道的配置与本地记录不一致"}
		}
		return tunnel.toProvider(spec.Node.Name, spec.Node.Hostname), nil
	}
	// 先读取账户隧道上限并与当前隧道数比较，达到上限时不再发起创建请求。
	// 预检失败时中止创建，避免在无法确认额度时误发创建请求。
	info, err := s.getAccount(ctx, token)
	if err != nil {
		return provider.Tunnel{}, err
	}
	if err := provider.CheckTunnelLimit(len(tunnels), info.Tunnels); err != nil {
		return provider.Tunnel{}, err
	}
	request := struct {
		Name      string `json:"name"`
		Type      string `json:"type"`
		Node      int    `json:"node"`
		LocalIP   string `json:"local_ip"`
		LocalPort int    `json:"local_port"`
		Remote    string `json:"remote,omitempty"`
		Extra     string `json:"extra,omitempty"`
	}{spec.Name, spec.Protocol, nodeID, spec.LocalIP, spec.LocalPort, spec.Hostname, buildSakuraExtra(spec.Options)}
	if spec.RemotePort > 0 && (spec.Protocol == "tcp" || spec.Protocol == "udp") {
		request.Remote = strconv.Itoa(spec.RemotePort)
	}
	// TCP/UDP 省略 remote，由 SakuraFrp 在节点上分配到可用端口。
	var created remoteTunnel
	if err := s.request(ctx, http.MethodPost, "/tunnels", token, request, &created); err != nil {
		return provider.Tunnel{}, provider.ClassifyTunnelLimitError(err)
	}
	if created.ID <= 0 || created.Name != spec.Name {
		return provider.Tunnel{}, &provider.UpstreamError{Message: "SakuraFrp 未返回新建隧道信息，请重试"}
	}
	created.Type, created.LocalIP, created.LocalPort = spec.Protocol, spec.LocalIP, spec.LocalPort
	if created.Remote == "" {
		created.Remote = spec.Hostname
	}
	if created.Remote == "" {
		tunnels, err := s.listTunnels(ctx, token)
		if err != nil {
			return provider.Tunnel{}, err
		}
		for _, tunnel := range tunnels {
			if tunnel.ID == created.ID {
				return tunnel.toProvider(spec.Node.Name, spec.Node.Hostname), nil
			}
		}
		return provider.Tunnel{}, &provider.UpstreamError{Message: "SakuraFrp 隧道尚未出现在列表，请重试"}
	}
	return created.toProvider(spec.Node.Name, spec.Node.Hostname), nil
}

func (s *Service) RemoveTunnel(ctx context.Context, accountID string, spec provider.TunnelSpec, remoteID string) error {
	token, err := s.token(accountID)
	if err != nil {
		return err
	}
	tunnels, err := s.listTunnels(ctx, token)
	if err != nil {
		return err
	}
	for _, tunnel := range tunnels {
		if tunnel.Name != spec.Name || tunnel.ID <= 0 {
			if tunnel.ID > 0 && remoteID == strconv.FormatInt(tunnel.ID, 10) {
				return &provider.ConflictError{Message: "SakuraFrp 远端隧道名称已变更，请先在服务商面板确认"}
			}
			continue
		}
		id := strconv.FormatInt(tunnel.ID, 10)
		if remoteID != "" && remoteID != id {
			return &provider.ConflictError{Message: "SakuraFrp 隧道 ID 已变更，请先确认同名隧道"}
		}
		var reply struct {
			Deleted []int64 `json:"deleted"`
			Failed  []int64 `json:"failed"`
		}
		if err := s.request(ctx, http.MethodPost, "/tunnel/delete", token, map[string]string{"ids": id}, &reply); err != nil {
			return err
		}
		if !slices.Contains(reply.Deleted, tunnel.ID) && !slices.Contains(reply.Failed, tunnel.ID) {
			return &provider.UpstreamError{Message: "SakuraFrp 未确认隧道已删除"}
		}
		return nil
	}
	return nil
}

func (s *Service) DeleteTunnel(ctx context.Context, accountID, remoteID string) error {
	token, err := s.token(accountID)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(strings.TrimSpace(remoteID), 10, 64)
	if err != nil || id <= 0 {
		return &provider.ValidationError{Message: "SakuraFrp 隧道 ID 不合法"}
	}
	tunnels, err := s.listTunnels(ctx, token)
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
	var reply struct {
		Deleted []int64 `json:"deleted"`
		Failed  []int64 `json:"failed"`
	}
	if err := s.request(ctx, http.MethodPost, "/tunnel/delete", token, map[string]string{"ids": strconv.FormatInt(id, 10)}, &reply); err != nil {
		return err
	}
	if slices.Contains(reply.Deleted, id) {
		return nil
	}
	if slices.Contains(reply.Failed, id) {
		return &provider.UpstreamError{Message: "SakuraFrp 删除隧道失败"}
	}
	return &provider.UpstreamError{Message: "SakuraFrp 未确认隧道已删除"}
}
