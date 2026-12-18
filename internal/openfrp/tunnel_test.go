package openfrp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

func newOpenFrpTunnelService(t *testing.T, handler http.HandlerFunc) (*Service, *store.Store) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_openfrp_4", Name: "demo", Kind: "openfrp",
	}, []byte(`{"authorization":"OPENFRPtest","token":"old"}`)); err != nil {
		t.Fatalf("保存账户会话失败: %v", err)
	}
	service, err := New(Config{
		DataDir:    filepath.Join(t.TempDir(), "openfrp"),
		APIBaseURL: server.URL,
		Providers:  data,
		Logger:     log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("创建 OpenFrp 服务失败: %v", err)
	}
	t.Cleanup(service.Close)
	return service, data
}

func writeOpenFrpEnvelope(t *testing.T, w http.ResponseWriter, payload map[string]any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		t.Errorf("写入测试响应失败: %v", err)
	}
}

func TestTunnelsMarksManagedAndDeleteTunnel(t *testing.T) {
	deleted := make([]int64, 0)
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"total": 3,
					"list": []map[string]any{
						{"id": 7, "proxyName": "Office RDP", "proxyType": "tcp", "nid": 44, "localIp": "127.0.0.1", "localPort": 3389, "status": true},
						{"id": 8, "proxyName": "frp0123456789ab", "proxyType": "tcp", "nid": 44, "localIp": "127.0.0.1", "localPort": 8080, "status": true},
						{"id": 9, "proxyName": "tun-abcdef012345", "proxyType": "udp", "nid": 44, "localIp": "127.0.0.1", "localPort": 8080, "status": true},
					},
				},
			})
		case "/frp/api/removeProxy":
			var payload struct {
				ID int64 `json:"proxy_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("解析删除请求失败: %v", err)
			}
			deleted = append(deleted, payload.ID)
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": true, "msg": "已删除"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	tunnels, err := service.Tunnels(context.Background(), "prv_openfrp_4")
	if err != nil {
		t.Fatalf("读取隧道列表失败: %v", err)
	}
	if len(tunnels) != 3 || tunnels[0].Managed || !tunnels[1].Managed || !tunnels[2].Managed {
		t.Fatalf("受管隧道标记 = %+v", tunnels)
	}
	if err := service.DeleteTunnel(context.Background(), "prv_openfrp_4", "7"); err != nil {
		t.Fatalf("删除原有隧道失败: %v", err)
	}
	if err := service.DeleteTunnel(context.Background(), "prv_openfrp_4", "999"); err != nil {
		t.Fatalf("删除不存在的隧道应幂等: %v", err)
	}
	if len(deleted) != 1 || deleted[0] != 7 {
		t.Fatalf("删除请求 = %v, want [7]", deleted)
	}
}

func TestEnsureTunnelChecksTunnelLimitBeforeCreate(t *testing.T) {
	creates := 0
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"total": 2,
					"list": []map[string]any{
						{"id": 1, "proxyName": "existing-a", "proxyType": "tcp", "nid": 44, "localIp": "127.0.0.1", "localPort": 8000},
						{"id": 2, "proxyName": "existing-b", "proxyType": "tcp", "nid": 44, "localIp": "127.0.0.1", "localPort": 8001},
					},
				},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"id": 4, "username": "demo", "used": 2, "proxies": 2, "token": "token-new",
				},
			})
		case "/frp/api/newProxy":
			creates++
			t.Error("隧道已满时不应再请求创建接口")
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": false, "msg": "unexpected"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	_, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "44", Name: "Node 44", Protocols: []string{"tcp"}},
	})
	var limit *provider.TunnelLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("期望预检返回 TunnelLimitError，实际 %T %v", err, err)
	}
	if creates != 0 {
		t.Fatalf("创建接口调用次数 = %d, want 0", creates)
	}
}

func TestEnsureTunnelReturnsExistingWhenTunnelQuotaIsFull(t *testing.T) {
	creates := 0
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"total": 2,
					"list": []map[string]any{
						{
							"id": 7, "proxyName": "frpabc123", "proxyType": "tcp", "nid": 44,
							"localIp": "127.0.0.1", "localPort": 8080, "remotePort": 20001,
							"connectAddress": "node.example.com:20001", "status": true,
						},
						{"id": 2, "proxyName": "existing-b", "proxyType": "tcp", "nid": 44, "localIp": "127.0.0.1", "localPort": 8001},
					},
				},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"id": 4, "username": "demo", "used": 2, "proxies": 2, "token": "token-new",
				},
			})
		case "/frp/api/newProxy":
			creates++
			t.Error("同配置隧道已存在时不应再请求创建接口")
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": false, "msg": "unexpected"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	existing, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "44", Name: "Node 44", Hostname: "node.example.com", Protocols: []string{"tcp"}},
	})
	if err != nil {
		t.Fatalf("隧道已满但同配置隧道已存在时应复用: %v", err)
	}
	if existing.ID != "7" || creates != 0 {
		t.Fatalf("复用结果 = %+v, creates=%d", existing, creates)
	}
}

func TestEnsureTunnelClassifiesTunnelLimitResponse(t *testing.T) {
	const limitMessage = "隧道数量已达上限"
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": 0, "list": []any{}},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"id": 4, "username": "demo", "used": 1, "proxies": 2, "token": "token-new",
				},
			})
		case "/frp/api/newProxy":
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": false, "code": 403, "msg": limitMessage})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	_, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "44", Name: "Node 44", Protocols: []string{"tcp"}},
	})
	var limit *provider.TunnelLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("期望兜底识别 TunnelLimitError，实际 %T %v", err, err)
	}
	if limit.Error() != limitMessage {
		t.Fatalf("错误消息 = %q, want %q", limit.Error(), limitMessage)
	}
}

func TestEnsureTunnelStopsWhenQuotaCheckFails(t *testing.T) {
	creates := 0
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": 0, "list": []any{}},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": false, "code": 500, "msg": "user info unavailable"})
		case "/frp/api/newProxy":
			creates++
			t.Error("额度预检失败时不应请求创建接口")
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": false, "msg": "unexpected"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	if _, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "44", Name: "Node 44", Protocols: []string{"tcp"}},
	}); err == nil {
		t.Fatal("额度预检失败时应返回错误")
	}
	if creates != 0 {
		t.Fatalf("创建接口调用次数 = %d, want 0", creates)
	}
}

func TestEnsureTunnelRandomPortSkipsOccupiedPorts(t *testing.T) {
	createdPort := 0
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			list := []map[string]any{{
				"id": 1, "proxyName": "existing", "proxyType": "tcp", "nid": 44,
				"localIp": "127.0.0.1", "localPort": 8000, "remotePort": 50000, "status": true,
			}}
			if createdPort > 0 {
				list = append(list, map[string]any{
					"id": 2, "proxyName": "frpabc123", "proxyType": "tcp", "nid": 44,
					"localIp": "127.0.0.1", "localPort": 8080, "remotePort": createdPort,
					"connectAddress": "node.example.com:50001", "status": true,
				})
			}
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": len(list), "list": list},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"id": 4, "username": "demo", "used": 1, "proxies": 10, "token": "token-new",
				},
			})
		case "/frp/api/newProxy":
			var payload struct {
				RemotePort int `json:"remote_port"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("解析创建请求失败: %v", err)
			}
			if payload.RemotePort != 50001 {
				t.Errorf("自动端口 = %d, want 50001（应避开已占用的 50000）", payload.RemotePort)
			}
			createdPort = payload.RemotePort
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": true, "msg": "创建成功"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	created, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{
			ID: "44", Name: "Node 44", Hostname: "node.example.com",
			Protocols: []string{"tcp"}, PortRange: "(50000,50001)",
		},
	})
	if err != nil {
		t.Fatalf("创建隧道失败: %v", err)
	}
	if created.RemotePort != 50001 {
		t.Fatalf("返回的远端端口 = %d, want 50001", created.RemotePort)
	}
}

func TestEnsureTunnelAutoPortFailsWhenRangeExhausted(t *testing.T) {
	creates := 0
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"total": 1,
					"list": []map[string]any{{
						"id": 1, "proxyName": "existing", "proxyType": "tcp", "nid": 44,
						"localIp": "127.0.0.1", "localPort": 8000, "remotePort": 50000, "status": true,
					}},
				},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"id": 4, "username": "demo", "used": 1, "proxies": 10, "token": "token-new",
				},
			})
		case "/frp/api/newProxy":
			creates++
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": true, "msg": "unexpected"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	_, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{
			ID: "44", Name: "Node 44", Protocols: []string{"tcp"}, PortRange: "(50000,50000)",
		},
	})
	if err == nil {
		t.Fatal("端口范围已无可用端口时应返回错误")
	}
	if creates != 0 {
		t.Fatalf("端口范围已耗尽时不应请求创建接口，creates=%d", creates)
	}
}

func TestEnsureTunnelAutoPortSeparatesTCPAndUDP(t *testing.T) {
	created := false
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			list := []map[string]any{{
				"id": 1, "proxyName": "existing", "proxyType": "tcp", "nid": 44,
				"localIp": "127.0.0.1", "localPort": 8000, "remotePort": 50000, "status": true,
			}}
			if created {
				list = append(list, map[string]any{
					"id": 2, "proxyName": "frpudp123", "proxyType": "udp", "nid": 44,
					"localIp": "127.0.0.1", "localPort": 3389, "remotePort": 50000,
					"connectAddress": "node.example.com:50000", "status": true,
				})
			}
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": len(list), "list": list},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{
					"id": 4, "username": "demo", "used": 1, "proxies": 10, "token": "token-new",
				},
			})
		case "/frp/api/newProxy":
			var payload struct {
				Type       string `json:"type"`
				RemotePort int    `json:"remote_port"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("解析创建请求失败: %v", err)
			}
			if payload.Type != "udp" || payload.RemotePort != 50000 {
				t.Errorf("UDP 创建请求 = type %q port %d, want udp / 50000（应与 TCP 独立）", payload.Type, payload.RemotePort)
			}
			created = true
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": true, "msg": "创建成功"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	remote, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpudp123", LocalIP: "127.0.0.1", LocalPort: 3389, Protocol: "udp",
		Node: provider.Node{
			ID: "44", Name: "Node 44", Hostname: "node.example.com",
			Protocols: []string{"udp"}, PortRange: "(50000,50000)",
		},
	})
	if err != nil {
		t.Fatalf("UDP 同端口创建不应被 TCP 占用阻塞: %v", err)
	}
	if remote.RemotePort != 50000 {
		t.Fatalf("UDP 远端端口 = %d, want 50000", remote.RemotePort)
	}
}

func TestEnsureTunnelSendsAdvancedOptions(t *testing.T) {
	created := false
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			list := []any{}
			if created {
				list = append(list, map[string]any{
					"id": 8, "proxyName": "frpweb123", "proxyType": "http", "nid": 44,
					"localIp": "127.0.0.1", "localPort": 8080, "domain": "app.example.com",
					"autoTls": "cert.pem", "custom": "transport.heartbeatInterval = 30",
					"useEncryption": true, "useCompression": true, "forceHttps": true,
					"proxyProtocolVersion": true, "status": true,
				})
			}
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": len(list), "list": list},
			})
		case "/frp/api/getUserInfo":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"id": 4, "username": "demo", "used": 0, "proxies": 10, "token": "token-new"},
			})
		case "/frp/api/newProxy":
			var payload struct {
				AutoTLS       string   `json:"autoTls"`
				Custom        string   `json:"custom"`
				DataEncrypt   bool     `json:"dataEncrypt"`
				DataGzip      bool     `json:"dataGzip"`
				DomainBind    []string `json:"domain_bind"`
				ForceHTTPS    bool     `json:"forceHttps"`
				ProxyProtocol bool     `json:"proxyProtocolVersion"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("解析创建请求失败: %v", err)
			}
			if payload.AutoTLS != "cert.pem" || payload.Custom != "transport.heartbeatInterval = 30" ||
				!payload.DataEncrypt || !payload.DataGzip || !payload.ForceHTTPS || !payload.ProxyProtocol ||
				len(payload.DomainBind) != 1 || payload.DomainBind[0] != "app.example.com" {
				t.Fatalf("OpenFrp 扩展选项请求 = %+v", payload)
			}
			created = true
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": true, "msg": "创建成功"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	_, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpweb123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "http", Hostname: "app.example.com",
		ProxyProtocol: true,
		Options: model.TunnelOptions{
			AutoTLS: "cert.pem", Custom: "transport.heartbeatInterval = 30",
			DataEncrypt: true, DataGzip: true, ForceHTTPS: true,
		},
		Node: provider.Node{ID: "44", Name: "Node 44", Protocols: []string{"http"}},
	})
	if err != nil {
		t.Fatalf("创建带扩展选项的 OpenFrp 隧道失败: %v", err)
	}
}

func TestEnsureTunnelRejectsExistingWithDifferentOptions(t *testing.T) {
	creates := 0
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": 1, "list": []map[string]any{{
					"id": 7, "proxyName": "frpabc123", "proxyType": "tcp", "nid": 44,
					"localIp": "127.0.0.1", "localPort": 8080, "remotePort": 20001,
					"autoTls": "false", "useEncryption": false, "status": true,
				}}},
			})
		case "/frp/api/newProxy":
			creates++
			writeOpenFrpEnvelope(t, w, map[string]any{"flag": true, "msg": "unexpected"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	_, err := service.EnsureTunnel(context.Background(), "prv_openfrp_4", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp", RemotePort: 20001,
		Options: model.TunnelOptions{DataEncrypt: true},
		Node:    provider.Node{ID: "44", Name: "Node 44", Protocols: []string{"tcp"}},
	})
	var conflict *provider.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("扩展选项不一致时应返回 ConflictError，实际 %T %v", err, err)
	}
	if creates != 0 {
		t.Fatalf("冲突时不应请求创建，creates=%d", creates)
	}
}

func TestBuildConfigIncludesOpenFrpTransportOptions(t *testing.T) {
	service, _ := newOpenFrpTunnelService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/frp/api/getUserProxies":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": 1, "list": []map[string]any{{
					"id": 7, "proxyName": "frpabc123", "proxyType": "tcp", "nid": 44,
					"localIp": "127.0.0.1", "localPort": 8080, "remotePort": 20001,
					"useEncryption": true, "useCompression": true, "proxyProtocolVersion": true,
					"custom": "transport.heartbeatInterval = 30", "status": true,
				}}},
			})
		case "/frp/api/getNodeList":
			writeOpenFrpEnvelope(t, w, map[string]any{
				"flag": true, "msg": "ok",
				"data": map[string]any{"total": 1, "list": []map[string]any{{
					"id": 44, "name": "Node 44", "hostname": "node.example.com", "port": 7000, "status": 1,
					"protocolSupport": map[string]bool{"tcp": true},
				}}},
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	text, format, err := service.BuildConfig(context.Background(), "prv_openfrp_4", []string{"7"})
	if err != nil {
		t.Fatalf("生成 OpenFrp 配置失败: %v", err)
	}
	if format != "toml" {
		t.Fatalf("配置格式 = %q, want toml", format)
	}
	for _, expected := range []string{
		"transport.useEncryption = true",
		"transport.useCompression = true",
		`transport.proxyProtocolVersion = "v2"`,
		"transport.heartbeatInterval = 30",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("生成的配置缺少 %q:\n%s", expected, text)
		}
	}
}
