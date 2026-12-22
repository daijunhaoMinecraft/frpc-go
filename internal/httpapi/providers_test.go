package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/store"
	"frpc-go/internal/telemetry"
	"frpc-go/internal/tunnels"
)

type accountAdapter struct {
	provider.Adapter
	kind      string
	detail    provider.AccountDetail
	detailErr error
	status    provider.ProcessStatus
}

func (a *accountAdapter) Kind() string { return a.kind }

func (a *accountAdapter) ProcessStatus() provider.ProcessStatus { return a.status }

func (a *accountAdapter) AccountDetail(context.Context, string) (provider.AccountDetail, error) {
	if a.detailErr != nil {
		return provider.AccountDetail{}, a.detailErr
	}
	return a.detail, nil
}

type existingTunnelAdapter struct {
	accountAdapter
	tunnels   []provider.Tunnel
	deleted   []string
	running   bool
	tunnelIDs []string
}

func (a *existingTunnelAdapter) Tunnels(context.Context, string) ([]provider.Tunnel, error) {
	return append([]provider.Tunnel(nil), a.tunnels...), nil
}

func (a *existingTunnelAdapter) DeleteTunnel(_ context.Context, accountID, remoteID string) error {
	a.deleted = append(a.deleted, accountID+"|"+remoteID)
	return nil
}

func (a *existingTunnelAdapter) StartProcess(_ context.Context, providerID string, tunnelIDs []string, _ provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	a.running = true
	a.tunnelIDs = append([]string(nil), tunnelIDs...)
	return a.status(), nil
}

func (a *existingTunnelAdapter) StopProcess(string) error {
	a.running = false
	return nil
}

func (a *existingTunnelAdapter) ProcessStatus() provider.ProcessStatus {
	return a.status()
}

func (a *existingTunnelAdapter) status() provider.ProcessStatus {
	status := provider.ProcessStatus{State: provider.ProcessStopped, TunnelIDs: []string{}}
	if a.running {
		status.State = provider.ProcessRunning
		status.Running = true
		status.ProviderID = "prv_test_7"
		status.TunnelIDs = append([]string(nil), a.tunnelIDs...)
	}
	return status
}

type plainAdapter struct {
	provider.Adapter
	kind   string
	status provider.ProcessStatus
}

func (a *plainAdapter) Kind() string { return a.kind }

func (a *plainAdapter) ProcessStatus() provider.ProcessStatus { return a.status }

type trafficAdapter struct {
	accountAdapter
	history provider.AccountTrafficHistory
}

func (a *trafficAdapter) TrafficHistory(context.Context, string, int) (provider.AccountTrafficHistory, error) {
	return a.history, nil
}

func newProviderTestServer(t *testing.T, adapters ...provider.Adapter) (*store.Store, http.Handler) {
	t.Helper()
	data := store.New()
	manager := provider.NewManager(data)
	for _, adapter := range adapters {
		manager.Register(adapter)
	}
	logger := log.New(io.Discard, "", 0)
	return data, adminServer(t, data, New(data, logger, "", manager, rules.New(data, manager, logger), tunnels.New(data, manager, logger), telemetry.New(data, manager)))
}

func request(t *testing.T, server http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, req)
	return response
}

func TestProviderProfile(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 6, 7, 8, 9, 0, time.UTC)
	adapter := &accountAdapter{
		kind: "test",
		detail: provider.AccountDetail{
			AccountID: 7,
			Username:  "demo",
			Group:     "普通用户",
			RealName:  true,
			Limits:    []provider.AccountLimit{{Label: "下行带宽", Value: "1.5 Mbps"}},
			FetchedAt: fetchedAt,
		},
	}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_test_7", Name: "demo", Kind: "test", AccountName: "demo", Email: "demo@example.com",
	}, []byte("secret")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	response := request(t, server, http.MethodGet, "/api/providers/prv_test_7/profile")
	if response.Code != http.StatusOK {
		t.Fatalf("profile 返回 %d: %s", response.Code, response.Body)
	}
	var detail provider.AccountDetail
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatalf("解析账户资料失败: %v", err)
	}
	if detail.ProviderID != "prv_test_7" || detail.Kind != "test" {
		t.Fatalf("账户资料标识 = %+v", detail)
	}
	if detail.Email != "demo@example.com" {
		t.Fatalf("账户资料应回退到已保存的邮箱，实际 %q", detail.Email)
	}
	if !detail.FetchedAt.Equal(fetchedAt) {
		t.Fatalf("读取时间 = %v", detail.FetchedAt)
	}
	if len(detail.Limits) != 1 || detail.Limits[0].Value != "1.5 Mbps" {
		t.Fatalf("带宽限制 = %+v", detail.Limits)
	}

	if response := request(t, server, http.MethodGet, "/api/providers/missing/profile"); response.Code != http.StatusNotFound {
		t.Fatalf("不存在的账户返回 %d", response.Code)
	}
}

func TestProviderProfileRequiresInformer(t *testing.T) {
	adapter := &plainAdapter{kind: "plain"}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{ID: "prv_plain_1", Name: "plain", Kind: "plain"}, nil); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	response := request(t, server, http.MethodGet, "/api/providers/prv_plain_1/profile")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("不支持账户资料的服务商应返回 400，实际 %d: %s", response.Code, response.Body)
	}
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || failure.Error.Code != "validation_error" {
		t.Fatalf("错误响应 = %s", response.Body)
	}
}

func TestProviderExistingTunnelsLifecycle(t *testing.T) {
	adapter := &existingTunnelAdapter{
		accountAdapter: accountAdapter{kind: "test"},
		tunnels: []provider.Tunnel{
			{ID: "managed", Name: "frp0123456789ab", Managed: true, Enabled: true},
			{ID: "user-1", Name: "Office RDP", Type: "tcp", Enabled: true},
		},
	}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_test_7", Name: "demo", Kind: "test",
	}, []byte("secret")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	list := request(t, server, http.MethodGet, "/api/providers/prv_test_7/tunnels")
	if list.Code != http.StatusOK {
		t.Fatalf("原有隧道列表返回 %d: %s", list.Code, list.Body)
	}
	var tunnels []provider.Tunnel
	if err := json.Unmarshal(list.Body.Bytes(), &tunnels); err != nil {
		t.Fatalf("解析原有隧道失败: %v", err)
	}
	if len(tunnels) != 1 || tunnels[0].ID != "user-1" {
		t.Fatalf("原有隧道 = %+v", tunnels)
	}

	started := request(t, server, http.MethodPost, "/api/providers/prv_test_7/tunnels/user-1/start")
	if started.Code != http.StatusOK {
		t.Fatalf("启动原有隧道返回 %d: %s", started.Code, started.Body)
	}
	if !adapter.running || len(adapter.tunnelIDs) != 1 || adapter.tunnelIDs[0] != "user-1" {
		t.Fatalf("启动状态 = running:%v ids:%v", adapter.running, adapter.tunnelIDs)
	}

	stopped := request(t, server, http.MethodPost, "/api/providers/prv_test_7/tunnels/user-1/stop")
	if stopped.Code != http.StatusOK || adapter.running {
		t.Fatalf("停止原有隧道返回 %d，running=%v: %s", stopped.Code, adapter.running, stopped.Body)
	}

	removed := request(t, server, http.MethodDelete, "/api/providers/prv_test_7/tunnels/user-1")
	if removed.Code != http.StatusNoContent {
		t.Fatalf("删除原有隧道返回 %d: %s", removed.Code, removed.Body)
	}
	if len(adapter.deleted) != 1 || adapter.deleted[0] != "prv_test_7|user-1" {
		t.Fatalf("删除调用 = %v", adapter.deleted)
	}

	managed := request(t, server, http.MethodDelete, "/api/providers/prv_test_7/tunnels/managed")
	if managed.Code != http.StatusNotFound {
		t.Fatalf("删除受管隧道应返回 404，实际 %d: %s", managed.Code, managed.Body)
	}
	if len(adapter.deleted) != 1 {
		t.Fatalf("受管隧道不应被删除: %v", adapter.deleted)
	}
}

func TestBatchStartProviderTunnelsEndpoint(t *testing.T) {
	adapter := &existingTunnelAdapter{
		accountAdapter: accountAdapter{kind: "test"},
		tunnels: []provider.Tunnel{
			{ID: "user-1", Name: "One", Type: "tcp", Enabled: true},
			{ID: "user-2", Name: "Two", Type: "udp", Enabled: true},
		},
	}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_test_7", Name: "demo", Kind: "test",
	}, []byte("secret")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/providers/prv_test_7/tunnels/batch/start",
		strings.NewReader(`{"tunnelIds":["user-1","user-2"]}`),
	)
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("批量启动原有隧道返回 %d: %s", response.Code, response.Body)
	}
	if !adapter.running || len(adapter.tunnelIDs) != 2 || adapter.tunnelIDs[0] != "user-1" || adapter.tunnelIDs[1] != "user-2" {
		t.Fatalf("批量启动状态 = running:%v ids:%v", adapter.running, adapter.tunnelIDs)
	}
}

func TestDeleteProvider(t *testing.T) {
	adapter := &accountAdapter{kind: "test"}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{ID: "prv_test_7", Name: "demo", Kind: "test"}, []byte("secret")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	if response := request(t, server, http.MethodDelete, "/api/providers/prv_test_7"); response.Code != http.StatusNoContent {
		t.Fatalf("删除账户返回 %d: %s", response.Code, response.Body)
	}
	if len(data.Providers()) != 0 {
		t.Fatalf("删除后仍有账户: %+v", data.Providers())
	}
	if response := request(t, server, http.MethodDelete, "/api/providers/prv_test_7"); response.Code != http.StatusNotFound {
		t.Fatalf("重复删除返回 %d", response.Code)
	}
}

func TestProviderTraffic(t *testing.T) {
	adapter := &trafficAdapter{
		accountAdapter: accountAdapter{kind: "test"},
		history: provider.AccountTrafficHistory{
			Granularity: "day",
			Unit:        "bytes",
			Points:      []provider.TrafficPoint{{Date: "2026-12-06", UsedBytes: 1024}},
		},
	}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{ID: "prv_test_7", Name: "demo", Kind: "test"}, nil); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	response := request(t, server, http.MethodGet, "/api/providers/prv_test_7/traffic?days=7")
	if response.Code != http.StatusOK {
		t.Fatalf("traffic 返回 %d: %s", response.Code, response.Body)
	}
	var history provider.AccountTrafficHistory
	if err := json.Unmarshal(response.Body.Bytes(), &history); err != nil {
		t.Fatalf("解析流量历史失败: %v", err)
	}
	if history.ProviderID != "prv_test_7" || history.Kind != "test" {
		t.Fatalf("流量历史标识 = %+v", history)
	}
	if len(history.Points) != 1 || history.Points[0].UsedBytes != 1024 {
		t.Fatalf("流量历史数据点 = %+v", history.Points)
	}

	for _, days := range []string{"0", "33", "abc"} {
		response := request(t, server, http.MethodGet, "/api/providers/prv_test_7/traffic?days="+days)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("days=%s 返回 %d", days, response.Code)
		}
	}
}

func TestDeleteProviderRejectsRunningProcess(t *testing.T) {
	adapter := &accountAdapter{
		kind:   "test",
		status: provider.ProcessStatus{State: provider.ProcessRunning, Running: true, ProviderID: "prv_test_7"},
	}
	data, server := newProviderTestServer(t, adapter)
	if _, err := data.SaveProviderSession(model.Provider{ID: "prv_test_7", Name: "demo", Kind: "test"}, []byte("secret")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	response := request(t, server, http.MethodDelete, "/api/providers/prv_test_7")
	if response.Code != http.StatusConflict {
		t.Fatalf("运行中的账户应返回 409，实际 %d: %s", response.Code, response.Body)
	}
	if _, ok := data.ProviderByID("prv_test_7"); !ok {
		t.Fatal("删除被拒绝后账户不应消失")
	}
}
