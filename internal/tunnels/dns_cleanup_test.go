package tunnels

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

func TestEditWebTunnelRecreatesAndOnlyCleansChangedHostname(t *testing.T) {
	const zoneID = "0123456789abcdef0123456789abcdef"
	const recordID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const node = "192.0.2.8"
	const oldHost = "app.example.com"
	for _, test := range []struct {
		name, hostname                       string
		stopped, shared, failRemote, failDNS bool
		want                                 []string
	}{
		{name: "changed", hostname: "new.example.com", want: []string{"read old", "delete", "read new", "write"}},
		{name: "same", hostname: "APP.Example.com.", want: []string{"read old"}},
		{name: "previously stopped", hostname: oldHost, stopped: true, want: []string{"read old"}},
		{name: "shared", hostname: "new.example.com", shared: true, want: []string{"read new", "write"}},
		{name: "remove failed", hostname: "new.example.com", failRemote: true},
		{name: "cleanup failed", hostname: "new.example.com", failDNS: true, want: []string{"read old", "delete"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			service, data, adapter, _ := setupFallbackService(t, nil, nil)
			adapter.nodes["acc-a"][0].Protocols = []string{"http", "https"}
			adapter.nodes["acc-a"][0].Hostname = node
			domain, err := data.CreateDomain(model.CreateDomainRequest{
				Provider: "cloudflare", Name: "example.com", ZoneID: zoneID, APIToken: "token",
			})
			if err != nil {
				t.Fatal(err)
			}
			req := model.CreateTunnelRequest{
				Name: "web", Protocol: "http", LocalIP: "127.0.0.1", LocalPort: 8080,
				DomainID: domain.ID, Hostname: oldHost, NodeMode: model.NodeModeManual,
				ProviderID: "acc-a", NodeID: "node-1",
			}
			old, err := data.CreateTunnel(req)
			if err != nil {
				t.Fatal(err)
			}
			if test.shared {
				other := req
				other.Protocol, other.Name = "https", "other"
				if _, err := data.CreateTunnel(other); err != nil {
					t.Fatal(err)
				}
			}
			old.RemoteID, old.RemoteName = "old-remote", "old-name"
			if err := data.SaveTunnelRuntime(old); err != nil {
				t.Fatal(err)
			}
			if !test.stopped {
				if _, err := service.providers.StartProcess(t.Context(), old.ProviderID, []string{old.RemoteID}, provider.ProcessStartOptions{}); err != nil {
					t.Fatal(err)
				}
				if err := data.SetActiveTunnelID(old.ID); err != nil {
					t.Fatal(err)
				}
			}
			if test.failRemote {
				adapter.failRemove = map[string]error{"acc-a|node-1": errors.New("remove failed")}
			}
			starts := adapter.startCalls
			var calls []string
			original := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = original })
			http.DefaultTransport = tunnelDNSTransport(func(r *http.Request) (int, string) {
				if adapter.ProcessStatus().Running || len(adapter.removeCalls) != 1 {
					t.Fatal("DNS 操作必须发生在停止进程和删除旧远端隧道之后、启动新进程之前")
				}
				base := "/client/v4/zones/" + zoneID + "/dns_records"
				switch {
				case r.Method == http.MethodGet && r.URL.Path == base:
					if len(adapter.ensureCalls) != 0 {
						t.Fatal("旧记录清理与新记录检查应先于远端创建")
					}
					if r.URL.Query().Get("name.exact") == oldHost {
						calls = append(calls, "read old")
						return 200, `{"success":true,"result":[{"id":"` + recordID + `","name":"app.example.com","type":"A","content":"` + node + `","comment":"frpc-go:` + domain.ID + `"}]}`
					}
					if r.URL.Query().Get("name.exact") != test.hostname {
						t.Fatalf("域名错误 %s", r.URL)
					}
					calls = append(calls, "read new")
					return 200, `{"success":true,"result":[]}`
				case r.Method == http.MethodDelete && r.URL.Path == base+"/"+recordID:
					calls = append(calls, "delete")
					if test.failDNS {
						return 403, `{"success":false}`
					}
				case r.Method == http.MethodPost && r.URL.Path == base:
					var body struct{ Name, Content string }
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name != test.hostname || body.Content != node || len(adapter.ensureCalls) != 1 {
						t.Fatalf("应在创建新远端后同步新域名，收到 %+v, %v", body, err)
					}
					calls = append(calls, "write")
				default:
					t.Fatalf("意外请求 %s %s", r.Method, r.URL)
				}
				return 200, `{"success":true,"result":{}}`
			})

			req.Protocol, req.Hostname, req.LocalPort = "https", test.hostname, 8443
			updated, err := service.Update(t.Context(), old.ID, req)
			if !slices.Equal(calls, test.want) || len(adapter.removeCalls) != 1 {
				t.Fatalf("调用顺序 %v，期望 %v，远端删除 %v，错误 %v", calls, test.want, adapter.removeCalls, err)
			}
			saved, _ := data.TunnelByID(old.ID)
			if test.failRemote || test.failDNS {
				if err == nil || saved.Hostname != oldHost || data.ActiveTunnelID() != old.ID || len(adapter.ensureCalls) > 0 || adapter.startCalls != starts {
					t.Fatalf("清理失败后必须保留原配置及恢复意图，得到 %+v, %v", saved, err)
				}
				return
			}
			if err != nil || updated.Status != "running" || saved.RemoteID == old.RemoteID || saved.NodeHostname != node ||
				saved.LocalPort != 8443 || data.ActiveTunnelID() != old.ID || len(adapter.ensureCalls) != 1 || adapter.startCalls != starts+1 {
				t.Fatalf("重建后未按新配置启动 %+v, %v", updated, err)
			}
		})
	}
}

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
