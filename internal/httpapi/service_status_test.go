package httpapi

import (
	"encoding/json"
	"io"
	"log"
	"net"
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

func TestServiceStatusEndpoint(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "RDP_TCP", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := data.SaveTunnelRuntime(model.Tunnel{
		ID: tunnel.ID, Status: "running",
		ProviderID: "account", ProviderName: "Account",
		RemoteID: "remote-1", RemoteAddress: "127.0.0.1:7000",
	}); err != nil {
		t.Fatal(err)
	}
	latency := 28
	if err := data.AppendServiceCheck(
		model.ServiceTunnelMonitorKey(tunnel.ID),
		model.ServiceCheck{Time: time.Now().UTC(), Up: true, LatencyMs: &latency},
	); err != nil {
		t.Fatal(err)
	}
	logger := log.New(io.Discard, "", 0)
	manager := provider.NewManager(data)
	server := adminServer(t, data, New(
		data,
		logger,
		"",
		manager,
		rules.New(data, manager, logger),
		tunnels.New(data, manager, logger),
		telemetry.New(data, manager),
	))

	request := httptest.NewRequest(http.MethodGet, "/api/service-status", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/service-status = %d: %s", response.Code, response.Body)
	}
	var status model.ServiceStatus
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Total != 1 || len(status.Monitors) != 1 || status.UptimePercent != 100 {
		t.Fatalf("服务状态汇总 = %+v", status)
	}
	monitor := status.Monitors[0]
	if monitor.TunnelName != "RDP_TCP" || len(monitor.Checks) != 1 ||
		monitor.Status != model.MonitorStatusNotRunning {
		t.Fatalf("隧道测活状态 = %+v", monitor)
	}
}

func TestRefreshServiceStatusEndpoint(t *testing.T) {
	adapter := &existingTunnelAdapter{
		accountAdapter: accountAdapter{kind: "test"}, running: true, tunnelIDs: []string{"remote-1"},
	}
	data, server := newProviderTestServer(t, adapter)
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{Name: "tcp", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 80})
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	tunnel.ProviderID, tunnel.RemoteID, tunnel.RemoteAddress = "prv_test_7", "remote-1", l.Addr().String()
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatal(err)
	}
	post := func(body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/service-status/"+tunnel.ID+"/refresh", strings.NewReader(body))
		resp := httptest.NewRecorder()
		server.ServeHTTP(resp, req)
		if resp.Code != want {
			t.Fatalf("刷新 %s 返回 %d %s", body, resp.Code, resp.Body)
		}
		return resp
	}
	post(`{}`, 400)
	post(`{"dns":true}`, 400)
	resp := post(`{"node":true}`, 200)
	var result model.ServiceStatus
	if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Reachable != 1 || len(result.Monitors) != 1 || len(result.Monitors[0].Checks) != 1 || result.Monitors[0].DNSCheck != nil {
		t.Fatalf("检查结果未立即体现在快照 %+v", result)
	}
	adapter.running = false
	post(`{"node":true}`, 409)
}
