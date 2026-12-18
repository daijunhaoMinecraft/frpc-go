package tunnels

import (
	"context"
	"errors"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

func TestPickCoveredPortPrefersSharedOpenRanges(t *testing.T) {
	ranges := []portRange{{first: 50000, last: 50009}, {first: 50005, last: 50014}}
	used := map[int]bool{50005: true, 50006: true, 50007: true, 50008: true}
	port, err := pickCoveredPort(ranges, used)
	if err != nil {
		t.Fatalf("选择端口失败: %v", err)
	}
	if port != 50009 {
		t.Fatalf("端口 = %d, want 50009（两个节点共同允许且未被占用）", port)
	}

	used[50009] = true
	port, err = pickCoveredPort(ranges, used)
	if err != nil {
		t.Fatalf("共同范围耗尽后应回退到其他可用端口: %v", err)
	}
	if port < 50000 || port > 50014 || used[port] || port >= 50005 && port <= 50008 {
		t.Fatalf("回退端口 = %d, 不在可用范围或仍占用", port)
	}
}

func TestPickCoveredPortFailsWhenAllPortsUsed(t *testing.T) {
	used := make(map[int]bool)
	for port := 50000; port <= 50001; port++ {
		used[port] = true
	}
	if _, err := pickCoveredPort([]portRange{{first: 50000, last: 50001}}, used); err == nil {
		t.Fatal("端口全部占用时应返回错误")
	}
}

func TestRandomRemotePortSkipsLocalAndRemoteOccupiedPorts(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{{
		ID: "node-1", Name: "Node 1", Status: "online",
		Protocols: []string{"tcp"}, PortRange: "50000-50002",
	}}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {{ID: "remote-1", RemotePort: 50001}},
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "fixed", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8081,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50000,
	}); err != nil {
		t.Fatalf("创建固定端口测试隧道失败: %v", err)
	}

	port, err := service.RandomRemotePort(context.Background(), "tcp", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("随机端口失败: %v", err)
	}
	if port != 50002 {
		t.Fatalf("端口 = %d, want 50002（应避开本地固定端口 50000 和远程已用端口 50001）", port)
	}

	var validation *provider.ValidationError
	if _, err := service.RandomRemotePort(context.Background(), "http", "", "", "", "", "", ""); !errors.As(err, &validation) {
		t.Fatalf("非 TCP/UDP 协议应返回 ValidationError，实际 %T %v", err, err)
	}
}

func TestRandomRemotePortUsesFollowedNodeRange(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	adapter.nodes["acc-a"] = []provider.Node{{
		ID: "node-1", Name: "Node 1", Status: "online",
		Protocols: []string{"tcp"}, PortRange: "40000-40002",
	}}
	adapter.nodes["acc-b"] = []provider.Node{{
		ID: "node-2", Name: "Node 2", Status: "online",
		Protocols: []string{"tcp"}, PortRange: "60000-60002",
	}}
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatalf("创建目标隧道失败: %v", err)
	}
	target.ProviderID, target.ProviderName = "acc-b", "Account B"
	target.NodeID, target.NodeName = "node-2", "Node 2"
	target.RemotePort = 60000
	if err := data.SaveTunnelRuntime(target); err != nil {
		t.Fatalf("保存目标绑定失败: %v", err)
	}

	port, err := service.RandomRemotePort(context.Background(), "tcp", "", "", model.NodeModeMatch, "", "", target.ID)
	if err != nil {
		t.Fatalf("跟随节点随机端口失败: %v", err)
	}
	if port < 60001 || port > 60002 {
		t.Fatalf("随机端口 = %d, 应在目标节点允许范围 60000-60002 内并避开已用 60000", port)
	}

	var validation *provider.ValidationError
	if _, err := service.RandomRemotePort(context.Background(), "tcp", "", "", model.NodeModeMatch, "", "", "missing"); !errors.As(err, &validation) {
		t.Fatalf("目标不存在应返回 ValidationError，实际 %T %v", err, err)
	}
}

func TestRandomRemotePortUsesManualSelectedNodeRange(t *testing.T) {
	service, _, adapter, _ := setupFallbackService(t, nil, nil)
	adapter.nodes["acc-b"] = []provider.Node{{
		ID: "node-2", Name: "Node 2", Status: "online",
		Protocols: []string{"tcp"}, PortRange: "60000-60002",
	}}

	port, err := service.RandomRemotePort(
		context.Background(), "tcp", "", "", model.NodeModeManual, "acc-b", "node-2", "",
	)
	if err != nil {
		t.Fatalf("普通创建随机端口失败: %v", err)
	}
	if port < 60000 || port > 60002 {
		t.Fatalf("随机端口 = %d, 应在手动选择节点的 60000-60002 范围内", port)
	}
}

func TestRandomRemotePortSeparatesTCPAndUDP(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{{
		ID: "node-1", Name: "Node 1", Status: "online",
		Protocols: []string{"tcp", "udp"}, PortRange: "50000-50000",
	}}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {{ID: "remote-1", Name: "tcp-existing", Type: "tcp", RemotePort: 50000}},
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "tcp-fixed", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8081,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50000,
	}); err != nil {
		t.Fatalf("创建 TCP 固定端口隧道失败: %v", err)
	}

	port, err := service.RandomRemotePort(context.Background(), "udp", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("UDP 随机端口不应被 TCP 已用端口阻塞: %v", err)
	}
	if port != 50000 {
		t.Fatalf("UDP 随机端口 = %d, want 50000", port)
	}
	if _, err := service.RandomRemotePort(context.Background(), "tcp", "", "", "", "", "", ""); err == nil {
		t.Fatal("TCP 端口已被同协议隧道占用时应返回错误")
	}
}
