package tunnels

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

type tunnelDNSTransport func(*http.Request) (int, string)

func (f tunnelDNSTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := f(req)
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func TestDeleteHTTPTunnelRemovesManagedDNSRecord(t *testing.T) {
	const zoneID = "0123456789abcdef0123456789abcdef"
	const recordID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	service, data, _, _ := setupFallbackService(t, nil, nil)
	domain, err := data.CreateDomain(model.CreateDomainRequest{
		Provider: "cloudflare", Name: "example.com", ZoneID: zoneID,
		APIToken: "token",
	})
	if err != nil {
		t.Fatalf("创建测试域名失败: %v", err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "http", LocalIP: "127.0.0.1", LocalPort: 8080,
		DomainID: domain.ID, Subdomain: "app",
	})
	if err != nil {
		t.Fatalf("创建测试 HTTP 隧道失败: %v", err)
	}

	deleted := make([]string, 0)
	original := http.DefaultTransport
	http.DefaultTransport = tunnelDNSTransport(func(req *http.Request) (int, string) {
		base := "/client/v4/zones/" + zoneID + "/dns_records"
		switch {
		case req.Method == http.MethodGet && req.URL.Path == base:
			if req.URL.Query().Get("name.exact") != "app.example.com" {
				t.Fatalf("unexpected DNS query: %s", req.URL)
			}
			return http.StatusOK, `{"success":true,"result":[{
				"id":"` + recordID + `","name":"app.example.com","type":"A","content":"192.0.2.1",
				"comment":"frpc-go:` + domain.ID + `"
			}]}`
		case req.Method == http.MethodDelete && req.URL.Path == base+"/"+recordID:
			deleted = append(deleted, recordID)
			return http.StatusOK, `{"success":true,"result":{"id":"` + recordID + `"}}`
		default:
			t.Fatalf("unexpected DNS request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{"success":false}`
		}
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	if err := service.Delete(context.Background(), tunnel.ID); err != nil {
		t.Fatalf("删除 HTTP 隧道失败: %v", err)
	}
	if len(deleted) != 1 || deleted[0] != recordID {
		t.Fatalf("DNS 删除调用 = %v, want [%s]", deleted, recordID)
	}
	if _, ok := data.TunnelByID(tunnel.ID); ok {
		t.Fatal("删除后本地隧道记录仍存在")
	}
}

func TestDeleteHTTPTunnelPreservesManualDNSRecord(t *testing.T) {
	const zoneID = "0123456789abcdef0123456789abcdef"
	const recordID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	service, data, _, _ := setupFallbackService(t, nil, nil)
	domain, err := data.CreateDomain(model.CreateDomainRequest{
		Provider: "cloudflare", Name: "example.com", ZoneID: zoneID,
		APIToken: "token",
	})
	if err != nil {
		t.Fatalf("创建测试域名失败: %v", err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "http", LocalIP: "127.0.0.1", LocalPort: 8080,
		DomainID: domain.ID, Subdomain: "app",
	})
	if err != nil {
		t.Fatalf("创建测试 HTTP 隧道失败: %v", err)
	}

	deleted := 0
	original := http.DefaultTransport
	http.DefaultTransport = tunnelDNSTransport(func(req *http.Request) (int, string) {
		if req.Method == http.MethodDelete {
			deleted++
		}
		base := "/client/v4/zones/" + zoneID + "/dns_records"
		if req.Method == http.MethodGet && req.URL.Path == base {
			return http.StatusOK, `{"success":true,"result":[{
				"id":"` + recordID + `","name":"app.example.com","type":"A","content":"192.0.2.1",
				"comment":"manual"
			}]}`
		}
		t.Fatalf("unexpected DNS request %s %s", req.Method, req.URL)
		return http.StatusNotFound, `{"success":false}`
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	if err := service.Delete(context.Background(), tunnel.ID); err != nil {
		t.Fatalf("删除 HTTP 隧道失败: %v", err)
	}
	if deleted != 0 {
		t.Fatalf("不应删除手工 DNS 记录，实际删除 %d 次", deleted)
	}
}

func TestDeleteTunnelStopsProcessBeforeRemovingDNS(t *testing.T) {
	const zoneID = "0123456789abcdef0123456789abcdef"
	const recordID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	domain, err := data.CreateDomain(model.CreateDomainRequest{
		Provider: "cloudflare", Name: "example.com", ZoneID: zoneID,
		APIToken: "token",
	})
	if err != nil {
		t.Fatalf("创建测试域名失败: %v", err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "http", LocalIP: "127.0.0.1", LocalPort: 8080,
		DomainID: domain.ID, Subdomain: "app",
	})
	if err != nil {
		t.Fatalf("创建测试 HTTP 隧道失败: %v", err)
	}
	tunnel.ProviderID, tunnel.ProviderName = "acc-a", "Account A"
	tunnel.NodeID, tunnel.NodeName = "node-1", "Node 1"
	tunnel.RemoteID, tunnel.RemoteName = "remote-id", "frp123456789abc"
	tunnel.Status = "running"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatalf("保存运行绑定失败: %v", err)
	}
	if _, err := service.providers.StartProcess(context.Background(), "acc-a", []string{tunnel.RemoteID}, provider.ProcessStartOptions{}); err != nil {
		t.Fatalf("启动测试 frpc 状态失败: %v", err)
	}
	if !adapter.ProcessStatus().Running {
		t.Fatal("测试进程应处于运行状态")
	}

	dnsRemovedWhileRunning := false
	original := http.DefaultTransport
	http.DefaultTransport = tunnelDNSTransport(func(req *http.Request) (int, string) {
		base := "/client/v4/zones/" + zoneID + "/dns_records"
		switch {
		case req.Method == http.MethodGet && req.URL.Path == base:
			return http.StatusOK, `{"success":true,"result":[{
				"id":"` + recordID + `","name":"app.example.com","type":"A","content":"192.0.2.1",
				"comment":"frpc-go:` + domain.ID + `"
			}]}`
		case req.Method == http.MethodDelete && req.URL.Path == base+"/"+recordID:
			dnsRemovedWhileRunning = adapter.ProcessStatus().Running
			return http.StatusOK, `{"success":true,"result":{"id":"` + recordID + `"}}`
		default:
			t.Fatalf("unexpected DNS request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{"success":false}`
		}
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	if err := service.Delete(context.Background(), tunnel.ID); err != nil {
		t.Fatalf("删除隧道失败: %v", err)
	}
	if dnsRemovedWhileRunning {
		t.Fatal("删除解析记录时 frpc 仍未停止")
	}
	if adapter.ProcessStatus().Running {
		t.Fatal("删除隧道后 frpc 仍在运行")
	}
	if _, ok := data.TunnelByID(tunnel.ID); ok {
		t.Fatal("删除后本地隧道记录仍存在")
	}
}
