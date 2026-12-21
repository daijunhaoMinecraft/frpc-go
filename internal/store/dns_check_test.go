package store

import (
	"testing"

	"frpc-go/internal/model"
)

func TestDNSCheckSettingsAndNodeCachePersist(t *testing.T) {
	data, path := openTestStore(t)
	if defaults := data.Settings(); defaults.DNSCheckIntervalSeconds != 60 || defaults.DNSCheckServer != "" {
		t.Fatalf("DNS 默认值错误 %+v", defaults)
	}
	for _, server := range []string{"dns.example.com", "1.1.1.1:0", "1.1.1.1:65536", "https://1.1.1.1", "[::1]:bad"} {
		if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckServer: &server}); err == nil {
			t.Errorf("应拒绝服务器 %q", server)
		}
	}
	for _, interval := range []int{0, -1, 86401} {
		if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckIntervalSeconds: &interval}); err == nil {
			t.Errorf("应拒绝间隔 %d", interval)
		}
	}
	server, interval := " [2001:db8::1]:5353 ", 120
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{DNSCheckServer: &server, DNSCheckIntervalSeconds: &interval}); err != nil {
		t.Fatal(err)
	}
	domain, err := data.CreateDomain(model.CreateDomainRequest{Name: "example.com", APIToken: "token"})
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "http", DomainID: domain.ID, Subdomain: "web", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatal(err)
	}
	tunnel.NodeHostname = "node.example.com"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if settings := reopened.Settings(); settings.DNSCheckServer != "[2001:db8::1]:5353" || settings.DNSCheckIntervalSeconds != interval {
		t.Fatalf("DNS 设置未持久化 %+v", settings)
	}
	if current, ok := reopened.TunnelByID(tunnel.ID); !ok || current.NodeHostname != tunnel.NodeHostname {
		t.Fatalf("节点地址未持久化 %+v", current)
	}
	server = ""
	if settings, err := reopened.UpdateSettings(model.UpdateSettingsRequest{DNSCheckServer: &server}); err != nil ||
		settings.DNSCheckServer != "" || settings.DNSCheckIntervalSeconds != interval {
		t.Fatalf("未能单独恢复系统 DNS %+v, %v", settings, err)
	}
}
