package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"frpc-go/internal/model"
)

func TestRandomTunnelPortEndpoint(t *testing.T) {
	_, server := newProviderTestServer(t)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnels/random-port", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}

	if response := post(`{"protocol":"http"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("HTTP 协议随机端口返回 %d: %s", response.Code, response.Body)
	}
	response := post(`{"protocol":"tcp"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("随机端口接口返回 %d: %s", response.Code, response.Body)
	}
	var payload struct {
		Port int `json:"port"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("解析随机端口响应失败: %v", err)
	}
	if payload.Port < 10240 || payload.Port > 65535 {
		t.Fatalf("随机端口 = %d, 不在默认高位端口范围内", payload.Port)
	}
}

func TestEditTunnelSelectAndClearRule(t *testing.T) {
	data, server := newProviderTestServer(t)
	rule, err := data.CreateRule(model.CreateRuleRequest{Name: "rule", Cron: "@every 1m", Strategy: "speed", NodeSelector: &model.RuleNodeSelector{Pattern: "test"}})
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{Name: "tcp", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 80})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ field, want string }{
		{`,"ruleId":"` + rule.ID + `"`, rule.ID},
		{"", rule.ID},
		{`,"ruleId":""`, ""},
	} {
		body := `{"name":"tcp","protocol":"tcp","localIp":"127.0.0.1","localPort":81,"nodeMode":"schedule"` + test.field + "}"
		req := httptest.NewRequest(http.MethodPut, "/api/tunnels/"+tunnel.ID, strings.NewReader(body))
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		saved, _ := data.TunnelByID(tunnel.ID)
		if response.Code != http.StatusOK || saved.RuleID != test.want {
			t.Fatalf("PUT %s 预期规则 %q，返回 %d %s", test.field, test.want, response.Code, response.Body)
		}
	}
	for _, test := range []struct {
		mode string
		code int
	}{{"current", 409}, {"reselect", 409}, {"bad", 400}} {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnels/"+tunnel.ID+"/restart", strings.NewReader(`{"mode":"`+test.mode+`"}`))
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		if response.Code != test.code {
			t.Fatalf("重启模式 %s 返回 %d", test.mode, response.Code)
		}
	}
}

func TestTunnelAutoStartEndpoint(t *testing.T) {
	data, server := newProviderTestServer(t)
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "auto", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(
		http.MethodPatch,
		"/api/tunnels/"+tunnel.ID+"/auto-start",
		strings.NewReader(`{"autoStart":true}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("PATCH auto-start 返回 %d: %s", response.Code, response.Body)
	}
	var updated model.Tunnel
	if err := json.Unmarshal(response.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if !updated.AutoStart {
		t.Fatalf("自启动设置未生效: %+v", updated)
	}

	bad := httptest.NewRequest(http.MethodPatch, "/api/tunnels/"+tunnel.ID+"/auto-start", strings.NewReader(`{}`))
	bad.Header.Set("Content-Type", "application/json")
	badResponse := httptest.NewRecorder()
	server.ServeHTTP(badResponse, bad)
	if badResponse.Code != http.StatusBadRequest {
		t.Fatalf("缺少 autoStart 应返回 400，实际 %d: %s", badResponse.Code, badResponse.Body)
	}
}

func TestCreateTunnelRuleBinding(t *testing.T) {
	data, server := newProviderTestServer(t)
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name:         "香港节点",
		Cron:         "0 0 * * * *",
		Strategy:     model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Pattern: "hk", OnlineOnly: true},
	})
	if err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnels", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}

	response := post(`{"name":"web","protocol":"tcp","localIp":"127.0.0.1","localPort":8080,"ruleId":"` + rule.ID + `"}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("创建绑定规则的隧道返回 %d: %s", response.Code, response.Body)
	}
	var tunnel model.Tunnel
	if err := json.Unmarshal(response.Body.Bytes(), &tunnel); err != nil {
		t.Fatalf("解析隧道响应失败: %v", err)
	}
	if tunnel.RuleID != rule.ID || tunnel.RuleName != rule.Name {
		t.Fatalf("隧道规则绑定 = %q / %q", tunnel.RuleID, tunnel.RuleName)
	}

	response = post(`{"name":"bad","protocol":"tcp","localIp":"127.0.0.1","localPort":8081,"ruleId":"missing"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("绑定不存在规则应返回 400，实际 %d: %s", response.Code, response.Body)
	}
}

func TestCreateTunnelNodeFollow(t *testing.T) {
	data, server := newProviderTestServer(t)
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50000,
	})
	if err != nil {
		t.Fatalf("创建目标隧道失败: %v", err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnels", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}

	response := post(`{"name":"follower","protocol":"tcp","localIp":"127.0.0.1","localPort":8081,"nodeMode":"match","matchTunnelId":"` + target.ID + `","remotePortMode":"fixed","fixedRemotePort":50001}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("创建跟随节点隧道返回 %d: %s", response.Code, response.Body)
	}
	var tunnel model.Tunnel
	if err := json.Unmarshal(response.Body.Bytes(), &tunnel); err != nil {
		t.Fatalf("解析隧道响应失败: %v", err)
	}
	if tunnel.NodeMode != model.NodeModeMatch || tunnel.MatchTunnelID != target.ID {
		t.Fatalf("节点跟随配置 = %q / %q", tunnel.NodeMode, tunnel.MatchTunnelID)
	}

	response = post(`{"name":"bad","protocol":"tcp","localIp":"127.0.0.1","localPort":8082,"nodeMode":"match","matchTunnelId":"missing","remotePortMode":"fixed","fixedRemotePort":50002}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("跟随不存在的隧道应返回 400，实际 %d: %s", response.Code, response.Body)
	}
}

func TestCreateManualTunnelWithSelectedNode(t *testing.T) {
	_, server := newProviderTestServer(t)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnels", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}

	response := post(`{
		"name":"manual",
		"protocol":"tcp",
		"localIp":"127.0.0.1",
		"localPort":8080,
		"nodeMode":"manual",
		"providerId":"prv_loliafrp_51",
		"providerName":"demo",
		"nodeId":"37",
		"nodeName":"北京阿里云-1"
	}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("普通创建隧道返回 %d: %s", response.Code, response.Body)
	}
	var tunnel model.Tunnel
	if err := json.Unmarshal(response.Body.Bytes(), &tunnel); err != nil {
		t.Fatalf("解析普通隧道响应失败: %v", err)
	}
	if tunnel.NodeMode != model.NodeModeManual || tunnel.ProviderID != "prv_loliafrp_51" ||
		tunnel.NodeID != "37" || tunnel.NodeName != "北京阿里云-1" {
		t.Fatalf("普通隧道配置 = %+v", tunnel)
	}

	response = post(`{
		"name":"missing-node",
		"protocol":"tcp",
		"localIp":"127.0.0.1",
		"localPort":8081,
		"nodeMode":"manual",
		"providerId":"prv_loliafrp_51"
	}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("普通创建缺少节点应返回 400，实际 %d: %s", response.Code, response.Body)
	}
}

func TestBatchTunnelEndpoints(t *testing.T) {
	data, server := newProviderTestServer(t)
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "batch", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50010,
	})
	if err != nil {
		t.Fatalf("创建隧道失败: %v", err)
	}
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		return response
	}

	response := post("/api/tunnels/batch/stop", `{"ids":["`+tunnel.ID+`"]}`)
	if response.Code != http.StatusOK {
		t.Fatalf("批量停止隧道返回 %d: %s", response.Code, response.Body)
	}
	var stopped []model.Tunnel
	if err := json.Unmarshal(response.Body.Bytes(), &stopped); err != nil {
		t.Fatalf("解析批量停止响应失败: %v", err)
	}
	if len(stopped) != 1 || stopped[0].ID != tunnel.ID || stopped[0].Status != "stopped" {
		t.Fatalf("批量停止结果 = %+v", stopped)
	}

	response = post("/api/tunnels/batch/start", `{"ids":[]}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("空列表批量启动应返回 400，实际 %d: %s", response.Code, response.Body)
	}
}
