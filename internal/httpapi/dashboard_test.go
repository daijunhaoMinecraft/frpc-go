package httpapi

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/store"
	"frpc-go/internal/telemetry"
	"frpc-go/internal/tunnels"
)

func TestDashboardLiveEndpoint(t *testing.T) {
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "acc", Name: "daijunhao", Kind: "test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "RDP", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	}); err != nil {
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

	request := httptest.NewRequest(http.MethodGet, "/api/dashboard/live", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/dashboard/live = %d: %s", response.Code, response.Body)
	}
	var live telemetry.DashboardLive
	if err := json.Unmarshal(response.Body.Bytes(), &live); err != nil {
		t.Fatal(err)
	}
	if len(live.Tunnels) != 1 || live.Tunnels[0].Name != "RDP" || live.Tunnels[0].Running {
		t.Fatalf("实时隧道列表 = %+v", live.Tunnels)
	}
	if len(live.Accounts) != 1 || live.Accounts[0].ProviderName != "daijunhao" || live.Accounts[0].Running {
		t.Fatalf("实时账户列表 = %+v", live.Accounts)
	}
}
