package sakurafrp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

func TestTunnelsMarksManagedAndDeleteTunnel(t *testing.T) {
	deletedIDs := make([]string, 0)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 7, "name": "Office RDP", "type": "tcp", "node": 1, "local_ip": "127.0.0.1", "local_port": 3389, "remote": "20001", "status": 0, "online": true},
				{"id": 8, "name": "frp0123456789ab", "type": "tcp", "node": 1, "local_ip": "127.0.0.1", "local_port": 8080, "remote": "20002", "status": 0},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/nodes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"1": map[string]any{"name": "Node 1", "host": "node.example.com", "flag": 0},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnel/delete":
			var payload struct {
				IDs string `json:"ids"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("解析删除请求失败: %v", err)
			}
			deletedIDs = append(deletedIDs, payload.IDs)
			_ = json.NewEncoder(w).Encode(map[string]any{"deleted": []int{7}, "failed": []int{}})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	tunnels, err := service.Tunnels(context.Background(), "prv_sakurafrp_10")
	if err != nil {
		t.Fatalf("读取隧道失败: %v", err)
	}
	if len(tunnels) != 2 || tunnels[0].Managed || !tunnels[1].Managed {
		t.Fatalf("受管隧道标记 = %+v", tunnels)
	}
	if err := service.DeleteTunnel(context.Background(), "prv_sakurafrp_10", "7"); err != nil {
		t.Fatalf("删除原有隧道失败: %v", err)
	}
	if err := service.DeleteTunnel(context.Background(), "prv_sakurafrp_10", "999"); err != nil {
		t.Fatalf("删除不存在的隧道应幂等: %v", err)
	}
	if !reflect.DeepEqual(deletedIDs, []string{"7"}) {
		t.Fatalf("删除请求 = %v, want [7]", deletedIDs)
	}
}

func TestEnsureTunnelClassifiesTunnelLimit(t *testing.T) {
	const limitMessage = "您的隧道数量已到达上限 (当前 2 + 创建 1 > 2), 请删除不必要的隧道后重试"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 10, "name": "demo", "tunnels": 10})
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnels":
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 403, "msg": limitMessage})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	_, err = service.EnsureTunnel(context.Background(), "prv_sakurafrp_10", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "Node 1"},
	})
	var limit *provider.TunnelLimitError
	if !errors.As(err, &limit) {
		t.Fatalf("期望 TunnelLimitError，实际 %T %v", err, err)
	}
	if limit.Error() != limitMessage {
		t.Fatalf("错误消息 = %q, want %q", limit.Error(), limitMessage)
	}
}

func TestEnsureTunnelChecksTunnelLimitBeforeCreate(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 10, "name": "demo", "tunnels": 2})
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 1, "name": "existing-a", "type": "tcp", "node": 1, "local_ip": "127.0.0.1", "local_port": 8000},
				{"id": 2, "name": "existing-b", "type": "tcp", "node": 1, "local_ip": "127.0.0.1", "local_port": 8001},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnels":
			creates++
			t.Error("隧道已满时不应再请求创建接口")
			http.Error(w, "unexpected create", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	_, err = service.EnsureTunnel(context.Background(), "prv_sakurafrp_10", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "Node 1"},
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
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 10, "name": "demo", "tunnels": 2})
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": 7, "name": "frpabc123", "type": "tcp", "node": 1,
					"local_ip": "127.0.0.1", "local_port": 8080, "remote": "20001", "status": 0,
				},
				{"id": 2, "name": "existing-b", "type": "tcp", "node": 1, "local_ip": "127.0.0.1", "local_port": 8001},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnels":
			creates++
			t.Error("同配置隧道已存在时不应再请求创建接口")
			http.Error(w, "unexpected create", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	existing, err := service.EnsureTunnel(context.Background(), "prv_sakurafrp_10", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "Node 1", Hostname: "node.example.com"},
	})
	if err != nil {
		t.Fatalf("隧道已满但同配置隧道已存在时应复用: %v", err)
	}
	if existing.ID != "7" || creates != 0 {
		t.Fatalf("复用结果 = %+v, creates=%d", existing, creates)
	}
}

func TestEnsureTunnelStopsWhenQuotaCheckFails(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 500, "msg": "user info unavailable"})
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnels":
			creates++
			t.Error("额度预检失败时不应请求创建接口")
			http.Error(w, "unexpected create", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	if _, err := service.EnsureTunnel(context.Background(), "prv_sakurafrp_10", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 8080, Protocol: "tcp",
		Node: provider.Node{ID: "1", Name: "Node 1"},
	}); err == nil {
		t.Fatal("额度预检失败时应返回错误")
	}
	if creates != 0 {
		t.Fatalf("创建接口调用次数 = %d, want 0", creates)
	}
}

func TestIsTunnelLimitMessage(t *testing.T) {
	cases := []struct {
		message string
		want    bool
	}{
		{"您的隧道数量已到达上限 (当前 2 + 创建 1 > 2), 请删除不必要的隧道后重试", true},
		{"隧道数量已达到限制", true},
		{"最多只能创建 2 条隧道", true},
		{"tunnel limit reached", true},
		{"节点已满载", false},
		{"隧道端口不在节点允许范围内", false},
		{"KYC required", false},
	}
	for _, item := range cases {
		if got := provider.IsTunnelLimitMessage(item.message); got != item.want {
			t.Fatalf("IsTunnelLimitMessage(%q) = %v, want %v", item.message, got, item.want)
		}
	}
}

func TestEnsureTunnelSendsExtraOptions(t *testing.T) {
	expectedExtra := strings.Join([]string{
		"bandwidth_limit = 10",
		"auto_https = auto",
		"auto_https_mode = http",
		"auto_https_policy = exist",
		"auth_pass = Test",
		"force_https = 301",
		`__natfrp__mux = {"profile":"moonlight","key":"secret"}`,
	}, "\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 10, "name": "demo", "tunnels": 10})
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnels":
			var payload struct {
				Name      string `json:"name"`
				Type      string `json:"type"`
				Node      int    `json:"node"`
				LocalIP   string `json:"local_ip"`
				LocalPort int    `json:"local_port"`
				Remote    string `json:"remote"`
				Extra     string `json:"extra"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatalf("解析创建请求失败: %v", err)
			}
			if payload.Extra != expectedExtra {
				t.Fatalf("extra = %q\nwant %q", payload.Extra, expectedExtra)
			}
			if payload.Remote != "20001" || payload.Node != 1 {
				t.Fatalf("创建请求 = %+v", payload)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 9, "name": "frpabc123", "type": "tcp", "node": 1,
				"local_ip": "127.0.0.1", "local_port": 3389, "remote": "20001",
				"extra": payload.Extra, "status": 0, "online": true,
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	_, err = service.EnsureTunnel(context.Background(), "prv_sakurafrp_10", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 3389, Protocol: "tcp", RemotePort: 20001,
		Options: model.TunnelOptions{
			AutoHTTPS: "auto", AutoHTTPSMode: "http", AutoHTTPSPolicy: "exist",
			AccessPassword: "Test", SakuraForceHTTPS: 301,
			SakuraMuxProfile: "moonlight", SakuraMuxKey: "secret",
			Extra: "bandwidth_limit = 10",
		},
		Node: provider.Node{ID: "1", Name: "Node 1", Hostname: "node.example.com"},
	})
	if err != nil {
		t.Fatalf("创建带扩展选项的 SakuraFrp 隧道失败: %v", err)
	}
}

func TestEnsureTunnelRejectsExistingWithDifferentExtra(t *testing.T) {
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tunnels":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 7, "name": "frpabc123", "type": "tcp", "node": 1,
				"local_ip": "127.0.0.1", "local_port": 3389, "remote": "20001",
				"extra": "auth_pass = old", "status": 0,
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/tunnels":
			creates++
			http.Error(w, "unexpected create", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: providerKind,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	_, err = service.EnsureTunnel(context.Background(), "prv_sakurafrp_10", provider.TunnelSpec{
		Name: "frpabc123", LocalIP: "127.0.0.1", LocalPort: 3389, Protocol: "tcp", RemotePort: 20001,
		Options: model.TunnelOptions{AccessPassword: "new"},
		Node:    provider.Node{ID: "1", Name: "Node 1"},
	})
	var conflict *provider.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("extra 不一致时应返回 ConflictError，实际 %T %v", err, err)
	}
	if creates != 0 {
		t.Fatalf("冲突时不应请求创建，creates=%d", creates)
	}
}

func TestBuildSakuraExtraNormalizesAndOverrides(t *testing.T) {
	first := buildSakuraExtra(model.TunnelOptions{
		Extra:          "custom = keep\nauto_https = old",
		AutoHTTPS:      "auto",
		AccessPassword: "pass",
	})
	second := buildSakuraExtra(model.TunnelOptions{
		Extra:          "auto_https=auto\ncustom=keep",
		AccessPassword: "pass",
	})
	if first != "custom = keep\nauto_https = auto\nauth_pass = pass" {
		t.Fatalf("extra = %q", first)
	}
	if !equalSakuraExtra(first, second) {
		t.Fatalf("相同配置应视为相等:\n%q\n%q", first, second)
	}
}
