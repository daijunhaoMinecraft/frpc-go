package monitor

import (
	"context"
	"io"
	"log"
	"net"
	"strconv"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

type testProcessAdapter struct {
	provider.Adapter
	processes []provider.ProcessStatus
}

func (a *testProcessAdapter) Kind() string                       { return "test" }
func (a *testProcessAdapter) Name() string                       { return "Test" }
func (a *testProcessAdapter) AuthMethods() []provider.AuthMethod { return nil }
func (a *testProcessAdapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{Process: true}
}
func (a *testProcessAdapter) ProcessStatus() provider.ProcessStatus {
	return provider.ProcessStatus{State: provider.ProcessRunning, Running: true}
}
func (a *testProcessAdapter) Processes() []provider.ProcessStatus { return a.processes }

func newTunnel(t *testing.T, data *store.Store, name, protocol, remoteAddress string) model.Tunnel {
	t.Helper()
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: name, Protocol: protocol, LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := data.SaveTunnelRuntime(model.Tunnel{
		ID: tunnel.ID, Status: "running",
		ProviderID: "account", ProviderName: "Account",
		NodeID: "node-1", NodeName: "节点一",
		RemoteID: "remote-" + name, RemoteAddress: remoteAddress,
	}); err != nil {
		t.Fatal(err)
	}
	updated, ok := data.TunnelByID(tunnel.ID)
	if !ok {
		t.Fatal("更新后的隧道不存在")
	}
	return updated
}

func TestCheckDueAndSnapshot(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tunnel := newTunnel(t, data, "rdp", "tcp", listener.Addr().String())
	startedAt := time.Now().Add(-time.Second).UTC()
	manager := provider.NewManager(data)
	adapter := &testProcessAdapter{processes: []provider.ProcessStatus{{
		ProviderID: "account",
		PID:        101,
		State:      provider.ProcessRunning,
		Running:    true,
		StartedAt:  &startedAt,
		TunnelIDs:  []string{tunnel.RemoteID},
	}}}
	manager.Register(adapter)
	service := New(data, manager, log.New(io.Discard, "", 0))

	now := time.Now()
	service.checkDue(context.Background(), now)
	status := Snapshot(data, manager)
	if len(status.Monitors) != 1 || status.Total != 1 {
		t.Fatalf("服务状态监控 = %+v", status)
	}
	monitor := status.Monitors[0]
	if monitor.TunnelName != "rdp" || monitor.Status != model.MonitorStatusReachable ||
		monitor.LatencyMs == nil || len(monitor.Checks) != 1 {
		t.Fatalf("首次测活结果 = %+v", monitor)
	}
	if monitor.IntervalCron != defaultTunnelMonitorCron || !monitor.ProbingSupported {
		t.Fatalf("隧道测活配置 = %+v", monitor)
	}
	if status.Reachable != 1 || status.UptimePercent != 100 {
		t.Fatalf("服务状态汇总 = %+v", status)
	}

	service.checkDue(context.Background(), now.Add(time.Second))
	key := model.ServiceTunnelMonitorKey(tunnel.ID)
	if checks := data.ServiceChecks(key); len(checks) != 1 {
		t.Fatalf("未到测活间隔不应重复探测，实际 %d 条", len(checks))
	}

	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	service.checkDue(context.Background(), now.Add(61*time.Second))
	status = Snapshot(data, manager)
	monitor = status.Monitors[0]
	if monitor.Status != model.MonitorStatusUnreachable || len(monitor.Checks) != 2 ||
		monitor.UptimePercent != 50 {
		t.Fatalf("隧道关闭后的测活结果 = %+v", monitor)
	}
	if monitor.LastError == "" || status.Unreachable != 1 {
		t.Fatalf("不可访问隧道应记录错误并计入不可访问统计: %+v", status)
	}
}

func TestSnapshotTunnelRuntimeStates(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	tcpTunnel := newTunnel(t, data, "tcp-tunnel", "tcp", "127.0.0.1:20001")
	udpTunnel := newTunnel(t, data, "udp-tunnel", "udp", "127.0.0.1:20002")
	stoppedTunnel := newTunnel(t, data, "stopped-tunnel", "tcp", "127.0.0.1:20003")
	notDeployed, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "new-tunnel", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	startingTunnel := newTunnel(t, data, "starting", "tcp", "127.0.0.1:20004")
	unprobeableTunnel := newTunnel(t, data, "unprobeable", "tcp", ":20005")
	startedAt := time.Now().Add(-time.Minute).UTC()
	manager := provider.NewManager(data)
	manager.Register(&testProcessAdapter{processes: []provider.ProcessStatus{
		{
			ProviderID: "account", PID: 201, State: provider.ProcessRunning, Running: true,
			StartedAt: &startedAt, TunnelIDs: []string{tcpTunnel.RemoteID},
		},
		{
			ProviderID: "account", PID: 202, State: provider.ProcessRunning, Running: true,
			StartedAt: &startedAt, TunnelIDs: []string{udpTunnel.RemoteID},
		},
		{
			ProviderID: "account", PID: 203, State: provider.ProcessStarting, Running: true,
			StartedAt: &startedAt, TunnelIDs: []string{startingTunnel.RemoteID},
		},
		{
			ProviderID: "account", PID: 204, State: provider.ProcessRunning, Running: true,
			StartedAt: &startedAt, TunnelIDs: []string{unprobeableTunnel.RemoteID},
		},
	}})

	status := Snapshot(data, manager)
	byID := make(map[string]model.ServiceTunnelMonitor, len(status.Monitors))
	for _, monitor := range status.Monitors {
		byID[monitor.TunnelID] = monitor
	}
	if m := byID[tcpTunnel.ID]; m.Status != model.MonitorStatusPending {
		t.Fatalf("运行中尚未测活的 TCP 隧道状态 = %+v", m)
	}
	if m := byID[udpTunnel.ID]; m.Status != model.MonitorStatusRunning || m.ProbingSupported {
		t.Fatalf("UDP 隧道状态 = %+v", m)
	}
	if m := byID[stoppedTunnel.ID]; m.Status != model.MonitorStatusNotRunning {
		t.Fatalf("未运行隧道状态 = %+v", m)
	}
	if m := byID[notDeployed.ID]; m.Status != model.MonitorStatusNotDeployed {
		t.Fatalf("未部署隧道状态 = %+v", m)
	}
	if m := byID[startingTunnel.ID]; m.Status != model.MonitorStatusStarting {
		t.Fatalf("启动中的隧道应优先显示启动中 = %+v", m)
	}
	if m := byID[unprobeableTunnel.ID]; m.Status != model.MonitorStatusUnprobeable || m.ProbingSupported {
		t.Fatalf("公网地址无效的隧道状态 = %+v", m)
	}
	if status.Total != 6 || status.Pending != 1 {
		t.Fatalf("状态汇总 = %+v", status)
	}
}

func TestTunnelProbeAddress(t *testing.T) {
	cases := []struct {
		name      string
		tunnel    model.Tunnel
		want      string
		supported bool
	}{
		{"http", model.Tunnel{Protocol: "http", RemoteAddress: "http://app.example.com"}, "app.example.com:80", true},
		{"https", model.Tunnel{Protocol: "https", RemoteAddress: "https://app.example.com/path"}, "app.example.com:443", true},
		{"https port", model.Tunnel{Protocol: "https", RemoteAddress: "https://app.example.com:8443"}, "app.example.com:8443", true},
		{"http hostname fallback", model.Tunnel{Protocol: "http", Hostname: "demo.example.com"}, "demo.example.com:80", true},
		{"tcp", model.Tunnel{Protocol: "tcp", RemoteAddress: "node.example.com:12345"}, "node.example.com:12345", true},
		{"tcp fallback port", model.Tunnel{Protocol: "tcp", RemoteAddress: "node.example.com", RemotePort: 23456}, "node.example.com:23456", true},
		{"udp", model.Tunnel{Protocol: "udp", RemoteAddress: "node.example.com:12345"}, "", false},
		{"missing", model.Tunnel{Protocol: "tcp"}, "", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			address, supported, _ := tunnelProbeAddress(test.tunnel)
			if address != test.want || supported != test.supported {
				t.Fatalf("tunnelProbeAddress = (%q, %v), want (%q, %v)", address, supported, test.want, test.supported)
			}
		})
	}
}

func TestTunnelIntervalUsesBoundRule(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	livenessOn := true
	random, err := data.CreateRule(model.CreateRuleRequest{
		Name: "随机", Cron: "@every 30s", Strategy: model.RuleStrategyRandom,
		NodeSelector: nil,
		Nodes: []model.RuleNode{{
			ProviderID: "account", ProviderName: "Account", NodeID: "n1", NodeName: "N1",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	speed, err := data.CreateRule(model.CreateRuleRequest{
		Name: "速度", Cron: "0 0 5 * * *", LivenessEnabled: &livenessOn, LivenessCron: "@every 45s",
		Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{
			ProviderID: "account", ProviderName: "Account", NodeID: "n1", NodeName: "N1",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rules := ruleMap(data.Rules())
	bound := buildTunnelTarget(model.Tunnel{Protocol: "tcp", RuleID: random.ID}, rules)
	if bound.intervalCron != defaultTunnelMonitorCron || bound.livenessTrigger {
		t.Fatalf("未开启存活检测的规则应回退默认测活间隔且不触发切换: %+v", bound)
	}
	speedBound := buildTunnelTarget(model.Tunnel{Protocol: "tcp", RuleID: speed.ID}, rules)
	if speedBound.intervalCron != "@every 45s" || !speedBound.livenessTrigger {
		t.Fatalf("开启存活检测的规则应使用 livenessCron 且启用触发: %+v", speedBound)
	}
}

func TestLivenessFailureTriggersUnhealthyHandler(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	livenessOn := true
	livenessRule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "存活", Cron: "0 0 5 * * *", LivenessEnabled: &livenessOn, LivenessCron: "@every 30s",
		Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{
			ProviderID: "account", ProviderName: "Account", NodeID: "n1", NodeName: "N1",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	passiveRule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "定时", Cron: "0 0 5 * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{
			ProviderID: "account", ProviderName: "Account", NodeID: "n1", NodeName: "N1",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	closedPort := freePort(t)
	addr := "127.0.0.1:" + strconv.Itoa(closedPort)
	activeTunnel := newTunnel(t, data, "active", "tcp", addr)
	passiveTunnel := newTunnel(t, data, "passive", "tcp", addr)
	if _, err := data.AssignTunnelRule(activeTunnel.ID, livenessRule.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := data.AssignTunnelRule(passiveTunnel.ID, passiveRule.ID); err != nil {
		t.Fatal(err)
	}
	startedAt := time.Now().Add(-time.Second).UTC()
	manager := provider.NewManager(data)
	manager.Register(&testProcessAdapter{processes: []provider.ProcessStatus{{
		ProviderID: "account", PID: 301, State: provider.ProcessRunning, Running: true,
		StartedAt: &startedAt, TunnelIDs: []string{activeTunnel.RemoteID, passiveTunnel.RemoteID},
	}}})
	service := New(data, manager, log.New(io.Discard, "", 0))
	triggered := make(chan string, 4)
	service.SetUnhealthyHandler(func(_ context.Context, tunnelID, _ string) {
		triggered <- tunnelID
	})

	service.checkDue(context.Background(), time.Now())
	select {
	case got := <-triggered:
		if got != activeTunnel.ID {
			t.Fatalf("触发回调的隧道 = %s, want %s", got, activeTunnel.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("存活检测失败应触发 unhealthy 回调")
	}
	select {
	case got := <-triggered:
		t.Fatalf("未开启存活检测的隧道不应触发回调: %s", got)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestProbeSkippedWhenStopped(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	tunnel := newTunnel(t, data, "stopped", "tcp", "127.0.0.1:"+strconv.Itoa(port))
	manager := provider.NewManager(data)
	service := New(data, manager, log.New(io.Discard, "", 0))
	service.checkDue(context.Background(), time.Now())
	if checks := data.ServiceChecks(model.ServiceTunnelMonitorKey(tunnel.ID)); len(checks) != 0 {
		t.Fatalf("未运行隧道不应执行测活，实际 %d 条", len(checks))
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
