package monitor

import (
	"context"
	"io"
	"log"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

// 用回环 DNS 服务器切换解析结果，避免依赖外部网络和真实 TTL。
func testDNS(t *testing.T, synced *atomic.Bool) string {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil || len(msg.Questions) != 1 {
				continue
			}
			msg.Response, msg.RecursionAvailable = true, true
			q := msg.Questions[0]
			name := q.Name.String()
			if name != "web.example.com." && name != "node.example.com." {
				msg.RCode = dnsmessage.RCodeNameError
			} else if q.Type == dnsmessage.TypeA {
				ip := [4]byte{127, 0, 0, 1}
				if name == "web.example.com." && !synced.Load() {
					ip = [4]byte{192, 0, 2, 1}
				}
				msg.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class},
					Body:   &dnsmessage.AResource{A: ip},
				}}
			}
			answer, err := msg.Pack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = conn.WriteTo(answer, from)
		}
	}()
	return conn.LocalAddr().String()
}

func TestWebProbeUsesCachedNodeDuringDNSPropagation(t *testing.T) {
	var synced atomic.Bool
	server := testDNS(t, &synced)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	data := store.New()
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckServer: &server}); err != nil {
		t.Fatal(err)
	}
	domain, err := data.CreateDomain(model.CreateDomainRequest{Name: "example.com", APIToken: "token"})
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "https", DomainID: domain.ID, Subdomain: "web", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatal(err)
	}
	tunnel.NodeHostname, tunnel.ProviderID, tunnel.RemoteID = "127.0.0.1", "account", "remote"
	tunnel.RemoteAddress = "https://web.example.com:" + port + "/path"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	startedAt := now.Add(-time.Second)
	manager := provider.NewManager(data)
	adapter := &testProcessAdapter{processes: []provider.ProcessStatus{{
		ProviderID: tunnel.ProviderID, PID: 101, State: provider.ProcessRunning, Running: true,
		StartedAt: &startedAt, TunnelIDs: []string{tunnel.RemoteID},
	}}}
	manager.Register(adapter)
	service := New(data, manager, log.New(io.Discard, "", 0))
	ctx := t.Context()
	service.checkDNSDue(ctx, now)
	service.checkDue(ctx, now)
	status := Snapshot(data, manager)
	m := status.Monitors[0]
	if m.Status != model.MonitorStatusReachable || m.ProbeAddress != listener.Addr().String() || m.RemoteAddress != tunnel.RemoteAddress ||
		m.DNSCheck == nil || m.DNSCheck.Synced || m.DNSCheck.Server != server || !m.DNSCheck.CheckedAt.Equal(now) ||
		status.UptimePercent != 100 || status.DNSCheckIntervalSeconds != 60 {
		t.Fatalf("DNS 仍指向旧地址时应能直连节点测活，得到 %+v, DNS %+v", m, m.DNSCheck)
	}
	synced.Store(true)
	service.checkDNSDue(ctx, now.Add(59*time.Second))
	if check := Snapshot(data, manager).Monitors[0].DNSCheck; check.Synced || !check.CheckedAt.Equal(now) {
		t.Fatalf("提前重复检查 %+v", check)
	}
	service.checkDNSDue(ctx, now.Add(time.Minute))
	m = Snapshot(data, manager).Monitors[0]
	if !m.DNSCheck.Synced || len(m.Checks) != 1 || !m.DNSCheck.CheckedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("到期应单独刷新 DNS %+v", m.DNSCheck)
	}
	tunnel.NodeHostname = "192.0.2.2"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatal(err)
	}
	if check := Snapshot(data, manager).Monitors[0].DNSCheck; !check.CheckedAt.IsZero() || check.Synced {
		t.Fatalf("切换节点后不应沿用旧 DNS 状态 %+v", check)
	}
	service.checkDNSDue(ctx, now.Add(61*time.Second))
	if check := Snapshot(data, manager).Monitors[0].DNSCheck; check.Synced || check.CheckedAt.IsZero() {
		t.Fatalf("切换节点后应立即检查 %+v", check)
	}
	interval := 5
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckIntervalSeconds: &interval}); err != nil {
		t.Fatal(err)
	}
	service.checkDNSDue(ctx, now.Add(66*time.Second))
	if check := Snapshot(data, manager).Monitors[0].DNSCheck; !check.CheckedAt.Equal(now.Add(66 * time.Second)) {
		t.Fatalf("自定义间隔未生效 %+v", check)
	}
	adapter.processes = nil
	if Snapshot(data, manager).Monitors[0].DNSCheck != nil {
		t.Fatal("停止隧道后仍展示 DNS 状态")
	}
}

func TestDNSNodeNameAndProxiedHost(t *testing.T) {
	var synced atomic.Bool
	resolver := dnsResolver(testDNS(t, &synced))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	check := model.ServiceDNSCheck{Hostname: "web.example.com", Target: "node.example.com"}
	if ok, _ := checkDNS(ctx, resolver, &check); ok {
		t.Fatal("旧 IP 不应匹配当前节点域名")
	}
	check.Proxied = true
	if ok, message := checkDNS(ctx, resolver, &check); !ok || message == "" {
		t.Fatal("代理应仅验证域名可解析并注明限制")
	}
	check.Proxied = false
	synced.Store(true)
	if ok, message := checkDNS(ctx, resolver, &check); !ok {
		t.Fatalf("应由同一 DNS 服务器解析节点和绑定域名 %s", message)
	}
	check.Hostname = "missing.example.com"
	if ok, _ := checkDNS(ctx, resolver, &check); ok {
		t.Fatal("NXDOMAIN 不应标为已同步")
	}
}

func TestRefreshRespectsSelectedChecksAndTunnel(t *testing.T) {
	var synced atomic.Bool
	server := testDNS(t, &synced)
	data := store.New()
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckServer: &server}); err != nil {
		t.Fatal(err)
	}
	domain, err := data.CreateDomain(model.CreateDomainRequest{Name: "example.com", APIToken: "test"})
	if err != nil {
		t.Fatal(err)
	}
	web, err := data.CreateTunnel(model.CreateTunnelRequest{Name: "site", LocalIP: "127.0.0.1", LocalPort: 80, Protocol: "http", DomainID: domain.ID, Subdomain: "web"})
	if err != nil {
		t.Fatal(err)
	}
	web.NodeHostname, web.ProviderID, web.RemoteID = "127.0.0.1", "account", "site"
	if err := data.SaveTunnelRuntime(web); err != nil {
		t.Fatal(err)
	}
	tcp := newTunnel(t, data, "tcp", "tcp", "127.0.0.1:12345")
	manager := provider.NewManager(data)
	adapter := &testProcessAdapter{processes: []provider.ProcessStatus{{
		ProviderID: "account", Running: true, State: provider.ProcessRunning, TunnelIDs: []string{web.RemoteID, tcp.RemoteID},
	}}}
	manager.Register(adapter)
	service := New(data, manager, log.New(io.Discard, "", 0))
	calls := 0
	service.probe = func(_ context.Context, address string) (int, error) {
		calls++
		if address != "127.0.0.1:80" {
			t.Fatal(address)
		}
		return 28, nil
	}
	ctx := t.Context()
	if service.Refresh(ctx, web.ID, false, false) == nil || service.Refresh(ctx, tcp.ID, true, false) == nil || service.Refresh(ctx, "missing", false, true) == nil {
		t.Fatal("应拒绝空选、不支持的 DNS 和不存在的隧道")
	}
	if err := service.Refresh(ctx, web.ID, true, false); err != nil {
		t.Fatal(err)
	}
	last, ok := data.DNSCheck(web.ID)
	if !ok || last.Synced || calls != 0 || len(data.ServiceChecks(model.ServiceTunnelMonitorKey(web.ID))) != 0 {
		t.Fatal("仅 DNS 刷新误触发测活")
	}
	synced.Store(true)
	if err := service.Refresh(ctx, web.ID, false, true); err != nil {
		t.Fatal(err)
	}
	if check, _ := data.DNSCheck(web.ID); check.Synced || !last.CheckedAt.Equal(check.CheckedAt) || calls != 1 {
		t.Fatal("仅节点刷新误触发 DNS")
	}
	if err := service.Refresh(ctx, web.ID, true, true); err != nil {
		t.Fatal(err)
	}
	check, _ := data.DNSCheck(web.ID)
	if !check.Synced || calls != 2 || len(data.ServiceChecks(model.ServiceTunnelMonitorKey(web.ID))) != 2 || len(data.ServiceChecks(model.ServiceTunnelMonitorKey(tcp.ID))) != 0 {
		t.Fatal("手动刷新未绕过定时限制或影响其他隧道")
	}
	adapter.processes = nil
	if service.Refresh(ctx, web.ID, true, true) == nil {
		t.Fatal("应拒绝已停止的隧道")
	}
}

func TestHiddenWebNodeWaitsForAndReusesResolvedIP(t *testing.T) {
	data := store.New()
	var synced atomic.Bool
	synced.Store(true)
	server := testDNS(t, &synced)
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckServer: &server}); err != nil {
		t.Fatal(err)
	}
	domain, err := data.CreateDomain(model.CreateDomainRequest{Name: "example.com", APIToken: "token"})
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "hidden", Protocol: "http", DomainID: domain.ID, Subdomain: "web", LocalIP: "127.0.0.1", LocalPort: 80,
	})
	if err != nil {
		t.Fatal(err)
	}
	tunnel.ProviderID, tunnel.RemoteID = "account", "remote"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatal(err)
	}
	manager := provider.NewManager(data)
	now := time.Now()
	startedAt := now.Add(-time.Minute)
	manager.Register(&testProcessAdapter{processes: []provider.ProcessStatus{{
		ProviderID: tunnel.ProviderID, Running: true, State: provider.ProcessRunning,
		StartedAt: &startedAt, TunnelIDs: []string{tunnel.RemoteID},
	}}})
	service := New(data, manager, log.New(io.Discard, "", 0))
	var address string
	service.probe = func(_ context.Context, addr string) (int, error) {
		address = addr
		return 10, nil
	}
	service.checkDue(t.Context(), now)
	if address != "" || len(Snapshot(data, manager).Monitors[0].Checks) != 0 {
		t.Fatal("没有节点地址和 DNS 缓存时不应计入测活")
	}
	service.checkDNSDue(t.Context(), now)
	service.checkDue(t.Context(), now)
	if address != "127.0.0.1:80" {
		t.Fatalf("未使用解析缓存 %s", address)
	}
	last, _ := data.DNSCheck(tunnel.ID)
	last.Synced = false
	data.SaveDNSCheck(tunnel, last)
	if m := Snapshot(data, manager).Monitors[0]; m.ProbeAddress != address || m.DNSCheck.Synced {
		t.Fatalf("DNS 检查失败后应保留本次启动的缓存 %+v", m)
	}
	startedAt = now.Add(time.Second)
	if m := Snapshot(data, manager).Monitors[0]; m.ProbingSupported || !m.DNSCheck.CheckedAt.IsZero() {
		t.Fatalf("重启后应丢弃上次解析缓存 %+v", m)
	}
}
