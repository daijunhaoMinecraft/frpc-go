package telemetry

import (
	"context"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

type testAdapter struct {
	processes []provider.ProcessStatus
}

func (a *testAdapter) Kind() string                       { return "test" }
func (a *testAdapter) Name() string                       { return "Test" }
func (a *testAdapter) AuthMethods() []provider.AuthMethod { return nil }
func (a *testAdapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{Nodes: true, Process: true}
}
func (a *testAdapter) ProcessStatus() provider.ProcessStatus {
	return provider.ProcessStatus{State: provider.ProcessRunning, Running: true}
}
func (a *testAdapter) Processes() []provider.ProcessStatus { return a.processes }
func (a *testAdapter) Login(context.Context, string, map[string]string) (model.Provider, error) {
	return model.Provider{}, nil
}
func (a *testAdapter) BeginAuth(context.Context, string, map[string]string) (provider.AuthChallenge, error) {
	return provider.AuthChallenge{}, nil
}
func (a *testAdapter) PollAuth(context.Context, string) (provider.AuthResult, error) {
	return provider.AuthResult{}, nil
}
func (a *testAdapter) CancelAuth(string) {}
func (a *testAdapter) Tunnels(context.Context, string) ([]provider.Tunnel, error) {
	return nil, nil
}
func (a *testAdapter) Nodes(context.Context, string) ([]provider.Node, error) {
	return nil, nil
}
func (a *testAdapter) StartProcess(context.Context, string, []string, provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	return provider.ProcessStatus{}, nil
}
func (a *testAdapter) StopProcess(string) error { return nil }
func (a *testAdapter) Logs(provider.LogQuery) provider.LogPage {
	return provider.LogPage{}
}
func (a *testAdapter) ClearLogs() {}

func TestSnapshotConnectionsAndAccountRates(t *testing.T) {
	data := store.New()
	for _, account := range []model.Provider{
		{ID: "acc-a", Name: "daijunhao", Kind: "test"},
		{ID: "acc-b", Name: "other", Kind: "test"},
	} {
		if _, err := data.UpsertProvider(account); err != nil {
			t.Fatal(err)
		}
	}
	runningTunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "RDP_TCP", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := data.SaveTunnelRuntime(model.Tunnel{
		ID: runningTunnel.ID, Status: "running",
		ProviderID: "acc-a", ProviderName: "daijunhao",
		RemoteID: "remote-1",
	}); err != nil {
		t.Fatal(err)
	}
	stoppedTunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "Web", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatal(err)
	}
	udpTunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "Game", Protocol: "udp", LocalIP: "127.0.0.1", LocalPort: 9000,
	})
	if err != nil {
		t.Fatal(err)
	}

	manager := provider.NewManager(data)
	adapter := &testAdapter{processes: []provider.ProcessStatus{{
		ProviderID: "acc-a",
		PID:        101,
		State:      provider.ProcessRunning,
		Running:    true,
		TunnelIDs:  []string{"remote-1"},
	}}}
	manager.Register(adapter)
	service := New(data, manager)

	counters := map[int]uint64{
		101: 1000,
	}
	service.readBytes = func(pid int) (uint64, error) {
		return counters[pid], nil
	}
	connCalls := 0
	service.countConnections = func(_ context.Context, ports []int) (map[int]int, error) {
		connCalls++
		counts := make(map[int]int, len(ports))
		for _, port := range ports {
			counts[port] = 0
		}
		if _, ok := counts[3389]; ok {
			counts[3389] = 3
		}
		return counts, nil
	}

	base := time.Now()
	clock := base
	service.now = func() time.Time { return clock }
	service.sampleProcessIO()
	if status := service.Snapshot(context.Background()); status.Accounts[0].RateBytesPerSec != nil {
		t.Fatalf("首次采样不应立刻给出速率: %+v", status.Accounts[0])
	}
	clock = base.Add(2 * time.Second)
	counters[101] = 6000
	service.sampleProcessIO()

	status := service.Snapshot(context.Background())
	if len(status.Tunnels) != 3 {
		t.Fatalf("隧道数量 = %d", len(status.Tunnels))
	}
	byName := make(map[string]DashboardTunnel, len(status.Tunnels))
	for _, tunnel := range status.Tunnels {
		byName[tunnel.Name] = tunnel
	}
	tcp := byName["RDP_TCP"]
	if !tcp.Running || !tcp.ConnectionsSupported || tcp.Connections != 3 {
		t.Fatalf("运行中 TCP 隧道 = %+v", tcp)
	}
	if stopped := byName["Web"]; stopped.Running || stopped.Connections != 0 {
		t.Fatalf("已停止隧道 = %+v", stopped)
	}
	if udp := byName["Game"]; udp.ConnectionsSupported || udp.ConnectionsError == "" {
		t.Fatalf("UDP 隧道应标记不支持连接计数: %+v", udp)
	}
	if status.RunningTunnels != 1 || status.TotalConnections != 3 {
		t.Fatalf("连接汇总 = %+v", status)
	}

	accounts := make(map[string]DashboardAccount, len(status.Accounts))
	for _, account := range status.Accounts {
		accounts[account.ProviderID] = account
	}
	accountA, accountB := accounts["acc-a"], accounts["acc-b"]
	if accountA.ProviderID != "acc-a" || !accountA.Running || accountA.ProcessCount != 1 {
		t.Fatalf("账户 A 状态 = %+v", accountA)
	}
	// (6000-1000) / 2 / 2s = 1250 B/s
	if accountA.RateBytesPerSec == nil || *accountA.RateBytesPerSec != 1250 {
		t.Fatalf("账户 A 速率 = %v", accountA.RateBytesPerSec)
	}
	if accountB.ProviderID != "acc-b" || accountB.Running || accountB.RateBytesPerSec != nil {
		t.Fatalf("未运行账户状态 = %+v", accountB)
	}
	if status.TotalRateBytesPerSec == nil || *status.TotalRateBytesPerSec != 1250 {
		t.Fatalf("总速率 = %v", status.TotalRateBytesPerSec)
	}

	_ = service.Snapshot(context.Background())
	if connCalls != 1 {
		t.Fatalf("连接数缓存未生效，netstat 调用 %d 次", connCalls)
	}
	_ = stoppedTunnel
	_ = udpTunnel
}
