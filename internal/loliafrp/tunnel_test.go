package loliafrp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"frpc-go/internal/provider"
)

type tunnelServerState struct {
	mu      sync.Mutex
	tunnels []Tunnel
	creates int
	deletes []string
}

func TestTunnelsMarksManagedByRemarkAndDeleteTunnel(t *testing.T) {
	state := &tunnelServerState{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user/tunnel" && r.Method == http.MethodGet:
			state.mu.Lock()
			list := append([]Tunnel(nil), state.tunnels...)
			state.mu.Unlock()
			data := make([]map[string]any, 0, len(list))
			for _, item := range list {
				data = append(data, map[string]any{
					"id": item.ID, "name": item.Name, "type": item.Type, "node_id": item.NodeID,
					"local_ip": item.LocalIP, "local_port": item.LocalPort, "remote_port": item.RemotePort,
					"status": item.Status, "remark": item.Remark, "node_name": item.NodeName,
					"node_address": item.NodeAddress,
				})
			}
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": data, "total": len(data), "page": 1, "limit": 100, "total_page": 1,
			}))
		case strings.HasPrefix(r.URL.Path, "/user/tunnel/") && r.Method == http.MethodDelete:
			name := strings.TrimPrefix(r.URL.Path, "/user/tunnel/")
			state.mu.Lock()
			state.deletes = append(state.deletes, name)
			state.mu.Unlock()
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{"message": "ok"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	state.tunnels = []Tunnel{
		{ID: 1, Name: "frp6a000776b6c0", Remark: "办公室 RDP", Type: "tcp", NodeID: 1, LocalIP: "127.0.0.1", LocalPort: 3389, RemotePort: 20001},
		{ID: 2, Name: "frp111111111111", Type: "tcp", NodeID: 1, LocalIP: "127.0.0.1", LocalPort: 8080, RemotePort: 20002, Remark: "frp0123456789ab"},
	}
	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)

	tunnels, err := service.Tunnels(context.Background(), "prv_loliafrp_7")
	if err != nil {
		t.Fatalf("读取隧道失败: %v", err)
	}
	if len(tunnels) != 2 || tunnels[0].Managed || !tunnels[1].Managed {
		t.Fatalf("受管隧道标记 = %+v", tunnels)
	}
	if tunnels[0].Name != "frp6a000776b6c0" || tunnels[0].DisplayName != "办公室 RDP" {
		t.Fatalf("原有隧道应保留真实名称并用 remark 展示 = %+v", tunnels[0])
	}
	if err := service.DeleteTunnel(context.Background(), "prv_loliafrp_7", "1"); err != nil {
		t.Fatalf("删除原有隧道失败: %v", err)
	}
	if err := service.DeleteTunnel(context.Background(), "prv_loliafrp_7", "999"); err != nil {
		t.Fatalf("删除不存在的隧道应幂等: %v", err)
	}
	state.mu.Lock()
	deletes := append([]string(nil), state.deletes...)
	state.mu.Unlock()
	if len(deletes) != 1 || deletes[0] != "frp6a000776b6c0" {
		t.Fatalf("删除请求 = %v", deletes)
	}
}

func TestEnsureTunnelIdempotentAndRemove(t *testing.T) {
	state := &tunnelServerState{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/user/") && r.Header.Get("Authorization") != "Bearer access-1" {
			t.Errorf("unexpected authorization: %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.URL.Path == "/user/info" && r.Method == http.MethodGet:
			writeTestJSON(t, w, http.StatusOK, testEnvelope(testUserData()))
		case r.URL.Path == "/user/tunnel" && r.Method == http.MethodGet:
			state.mu.Lock()
			list := append([]Tunnel(nil), state.tunnels...)
			state.mu.Unlock()
			data := []map[string]any{}
			for _, item := range list {
				data = append(data, map[string]any{
					"id": item.ID, "name": item.Name, "type": item.Type, "node_id": item.NodeID,
					"local_ip": item.LocalIP, "local_port": item.LocalPort, "remote_port": item.RemotePort,
					"custom_domain": item.CustomDomain, "config": item.Config, "status": item.Status,
					"remark": item.Remark, "node_name": item.NodeName, "node_address": item.NodeAddress,
				})
			}
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": data, "total": len(data), "page": 1, "limit": 100, "total_page": 1,
			}))
		case r.URL.Path == "/user/tunnel" && r.Method == http.MethodPost:
			var raw map[string]any
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Errorf("解析创建请求失败: %v", err)
			}
			remark, _ := raw["remark"].(string)
			nodeID, _ := raw["node_id"].(float64)
			localPort, _ := raw["local_port"].(float64)
			protocol, _ := raw["type"].(string)
			domain, _ := raw["custom_domain"].(string)
			if _, exists := raw["remote_port"]; exists {
				t.Errorf("自动端口或 HTTP 隧道不应传 remote_port: %v", raw["remote_port"])
			}
			if remark == "frpabc123" {
				config, _ := raw["config"].(map[string]any)
				if config["proxy_protocol_version"] != "v2" {
					t.Errorf("proxy protocol 配置 = %v", raw["config"])
				}
			}
			state.mu.Lock()
			state.creates++
			id := int64(12 + state.creates - 1)
			remotePort := 80
			nodeName, nodeAddress := "HK-01", "hk.example.com"
			if protocol == "tcp" {
				remotePort = 20001
			}
			name := fmt.Sprintf("generated-%d", id)
			created := Tunnel{
				ID: flexInt64(id), Name: name, Type: protocol, NodeID: flexInt(int(nodeID)),
				LocalIP: fmt.Sprint(raw["local_ip"]), LocalPort: flexInt(int(localPort)),
				RemotePort: flexInt(remotePort), CustomDomain: domain, Status: "inactive",
				Remark: remark, NodeName: nodeName, NodeAddress: nodeAddress,
			}
			if protocol == "tcp" {
				created.Config.ProxyProtocolVersion = "v2"
			}
			state.tunnels = append(state.tunnels, created)
			state.mu.Unlock()
			writeTestJSON(t, w, http.StatusCreated, testEnvelope(map[string]any{
				"id": id, "name": name, "type": protocol, "node_id": nodeID,
				"local_ip": raw["local_ip"], "local_port": localPort, "remote_port": remotePort,
				"custom_domain": domain, "config": created.Config, "status": "inactive",
				"remark": remark, "token": "tunnel-node-secret",
			}))
		case strings.HasPrefix(r.URL.Path, "/user/tunnel/") && r.Method == http.MethodDelete:
			name := strings.TrimPrefix(r.URL.Path, "/user/tunnel/")
			state.mu.Lock()
			state.deletes = append(state.deletes, name)
			found := false
			next := state.tunnels[:0]
			for _, item := range state.tunnels {
				if item.Name == name {
					found = true
					continue
				}
				next = append(next, item)
			}
			state.tunnels = next
			state.mu.Unlock()
			if !found {
				writeTestJSON(t, w, http.StatusNotFound, map[string]any{"code": 404, "msg": "隧道不存在"})
				return
			}
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{"message": "隧道已删除"}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)
	spec := provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 22, Protocol: "tcp",
		ProxyProtocol: true,
		Node: provider.Node{
			ID: "1", Name: "HK-01", Hostname: "hk.example.com", Protocols: []string{"tcp", "udp"},
		},
	}

	first, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", spec)
	if err != nil {
		t.Fatalf("创建隧道失败: %v", err)
	}
	if first.ID != "12" || first.Type != "tcp" || first.Node != "HK-01" || !first.Enabled || first.Online {
		t.Fatalf("创建后的隧道 = %+v", first)
	}
	if first.RemoteAddress != "hk.example.com:20001" || first.RemotePort != 20001 {
		t.Fatalf("远端地址 = %+v", first)
	}
	again, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", spec)
	if err != nil {
		t.Fatalf("幂等重试失败: %v", err)
	}
	if again.ID != first.ID || again.RemoteAddress != first.RemoteAddress {
		t.Fatalf("幂等重试结果 = %+v", again)
	}
	state.mu.Lock()
	createsAfterRetry := state.creates
	state.mu.Unlock()
	if createsAfterRetry != 1 {
		t.Fatalf("重复 EnsureTunnel 不应再次创建，creates=%d", createsAfterRetry)
	}

	mismatch := spec
	mismatch.LocalPort = 23
	_, err = service.EnsureTunnel(context.Background(), "prv_loliafrp_7", mismatch)
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("同名不同配置应返回 ConflictError，实际 %T %v", err, err)
	}

	httpSpec := spec
	httpSpec.Name = "frpweb123"
	httpSpec.Protocol = "https"
	httpSpec.Hostname = "www.example.com"
	httpSpec.ProxyProtocol = false
	httpSpec.Node.Protocols = []string{"http", "https"}
	web, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", httpSpec)
	if err != nil {
		t.Fatalf("创建 HTTPS 隧道失败: %v", err)
	}
	if web.RemoteAddress != "https://www.example.com" || web.RemotePort != 0 {
		t.Fatalf("HTTPS 远端地址 = %+v", web)
	}

	if err := service.RemoveTunnel(context.Background(), "prv_loliafrp_7", spec, first.ID); err != nil {
		t.Fatalf("删除隧道失败: %v", err)
	}
	state.mu.Lock()
	deletes := append([]string(nil), state.deletes...)
	state.mu.Unlock()
	if len(deletes) != 1 || deletes[0] != "generated-12" {
		t.Fatalf("删除请求 = %v", deletes)
	}
	if err := service.RemoveTunnel(context.Background(), "prv_loliafrp_7", spec, first.ID); err != nil {
		t.Fatalf("重复删除应幂等: %v", err)
	}

	state.mu.Lock()
	state.tunnels = append(state.tunnels, Tunnel{
		ID: 50, Name: "stale-name", Type: "tcp", NodeID: 1, LocalIP: "127.0.0.1", LocalPort: 22,
		Remark: "frpstale",
	})
	state.mu.Unlock()
	staleSpec := spec
	staleSpec.Name = "frpstale"
	if err := service.RemoveTunnel(context.Background(), "prv_loliafrp_7", staleSpec, "999"); !errors.As(err, &conflict) {
		t.Fatalf("远端 ID 不一致应返回 ConflictError，实际 %T %v", err, err)
	}
}

func testBase64(value string) string {
	return base64.StdEncoding.EncodeToString([]byte(value))
}

func TestEnsureTunnelChecksTunnelLimitBeforeCreate(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tunnel":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": []map[string]any{
					{"id": 1, "name": "existing-a", "type": "tcp", "node_id": 1},
					{"id": 2, "name": "existing-b", "type": "tcp", "node_id": 1},
				},
				"total": 2, "page": 1, "limit": 100, "total_page": 1,
			}))
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"id": 7, "username": "lolia-user", "max_tunnel_count": 2,
			}))
		case r.Method == http.MethodPost && r.URL.Path == "/user/tunnel":
			creates++
			t.Error("隧道已满时不应再请求创建接口")
			writeTestJSON(t, w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "unexpected"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)
	_, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "HK-01", Protocols: []string{"tcp"}},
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tunnel":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": []map[string]any{
					{
						"id": 7, "name": "frpabc123", "type": "tcp", "node_id": 1,
						"local_ip": "127.0.0.1", "local_port": 8080, "remote_port": 20001, "remark": "frpabc123",
					},
					{"id": 2, "name": "existing-b", "type": "tcp", "node_id": 1},
				},
				"total": 2, "page": 1, "limit": 100, "total_page": 1,
			}))
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"id": 7, "username": "lolia-user", "max_tunnel_count": 2,
			}))
		case r.Method == http.MethodPost && r.URL.Path == "/user/tunnel":
			creates++
			t.Error("同配置隧道已存在时不应再请求创建接口")
			writeTestJSON(t, w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "unexpected"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)
	existing, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "HK-01", Hostname: "hk.example.com", Protocols: []string{"tcp"}},
	})
	if err != nil {
		t.Fatalf("隧道已满但同配置隧道已存在时应复用: %v", err)
	}
	if existing.ID != "7" || creates != 0 {
		t.Fatalf("复用结果 = %+v, creates=%d", existing, creates)
	}
}

func TestEnsureTunnelClassifiesTunnelLimitResponse(t *testing.T) {
	const limitMessage = "隧道数量已达到限制"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tunnel":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": []any{}, "total": 0, "page": 1, "limit": 100, "total_page": 1,
			}))
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"id": 7, "username": "lolia-user", "max_tunnel_count": 5,
			}))
		case r.Method == http.MethodPost && r.URL.Path == "/user/tunnel":
			writeTestJSON(t, w, http.StatusForbidden, map[string]any{"code": 403, "msg": limitMessage})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)
	_, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "HK-01", Protocols: []string{"tcp"}},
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tunnel":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": []any{}, "total": 0, "page": 1, "limit": 100, "total_page": 1,
			}))
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			writeTestJSON(t, w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "user info unavailable"})
		case r.Method == http.MethodPost && r.URL.Path == "/user/tunnel":
			creates++
			t.Error("额度预检失败时不应请求创建接口")
			writeTestJSON(t, w, http.StatusInternalServerError, map[string]any{"code": 500, "msg": "unexpected"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)
	if _, err := service.EnsureTunnel(context.Background(), "prv_loliafrp_7", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "HK-01", Protocols: []string{"tcp"}},
	}); err == nil {
		t.Fatal("额度预检失败时应返回错误")
	}
	if creates != 0 {
		t.Fatalf("创建接口调用次数 = %d, want 0", creates)
	}
}

func TestBuildConfigPrefersLoliaConfigAndSupportsGroups(t *testing.T) {
	list := []map[string]any{
		{"id": 12, "name": "tun-a", "type": "tcp", "node_id": 1},
		{"id": 13, "name": "tun-b", "type": "udp", "node_id": 1},
		{"id": 14, "name": "tun-c", "type": "tcp", "node_id": 2},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/tunnel":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"list": list, "total": len(list), "page": 1, "limit": 100, "total_page": 1,
			}))
		case "/user/frpc/config":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				t.Errorf("配置接口应携带 OAuth token")
			}
			switch r.URL.Query().Get("tunnel") {
			case "tun-a":
				writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
					"config":       testBase64("standard-config"),
					"lolia_config": testBase64("lolia-config"),
				}))
			case "tun-b":
				writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
					"config":       testBase64("standard-b"),
					"lolia_config": "",
				}))
			default:
				writeTestJSON(t, w, http.StatusNotFound, map[string]any{"code": 404, "msg": "隧道不存在"})
			}
		case "/user/tunnel/tun-a":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"id": 12, "name": "tun-a", "node_id": 1, "tunnel_token": "node-token",
			}))
		case "/tunnel/frpc/config":
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("节点 Token 配置接口不应携带 Authorization: %q", got)
			}
			if got := r.URL.Query().Get("token"); got != "node-token" {
				t.Errorf("token = %q", got)
			}
			if got := r.URL.Query().Get("id"); got != "12,13" {
				t.Errorf("id = %q, want 12,13", got)
			}
			if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "LoliaFRP-CLI ") {
				t.Errorf("User-Agent = %q", got)
			}
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"config": testBase64("merged-config"),
			}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", true)

	text, format, err := service.BuildConfig(context.Background(), "prv_loliafrp_7", []string{"12"})
	if err != nil {
		t.Fatalf("单隧道配置生成失败: %v", err)
	}
	if text != "lolia-config" || format != "toml" {
		t.Fatalf("应优先使用 lolia_config: %q/%q", text, format)
	}
	text, format, err = service.BuildConfig(context.Background(), "prv_loliafrp_7", []string{"13"})
	if err != nil || text != "standard-b" || format != "toml" {
		t.Fatalf("lolia_config 为空时应回退 config: %q/%q/%v", text, format, err)
	}
	text, format, err = service.BuildConfig(context.Background(), "prv_loliafrp_7", []string{"12", "13"})
	if err != nil || text != "merged-config" || format != "toml" {
		t.Fatalf("多隧道合并配置失败: %q/%q/%v", text, format, err)
	}
	_, _, err = service.BuildConfig(context.Background(), "prv_loliafrp_7", []string{"12", "14"})
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("不同节点合并应返回 ValidationError，实际 %T %v", err, err)
	}
	if _, _, err := service.BuildConfig(context.Background(), "prv_loliafrp_7", []string{"999"}); !errors.As(err, &validation) {
		t.Fatalf("不存在隧道应返回 ValidationError，实际 %T %v", err, err)
	}
}
