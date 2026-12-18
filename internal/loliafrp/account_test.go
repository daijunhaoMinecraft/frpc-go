package loliafrp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"frpc-go/internal/provider"
)

func TestAccountDetailAndTrafficHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer access-1" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/user/info":
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"id":               7,
				"username":         "alice",
				"email":            "alice@example.com",
				"role":             "sponsor",
				"is_banned":        false,
				"max_tunnel_count": 12,
				"bandwidth_limit":  20,
				"traffic_limit":    10737418240,
				"traffic_used":     1073741824,
				"created_at":       "2026-09-24T12:00:00+08:00",
				"has_kyc":          false,
				"kyc_status":       "certifying",
				"has_qq":           false,
			}))
		case "/user/traffic/daily":
			if got := r.URL.Query().Get("days"); got != "7" {
				t.Errorf("days = %q, want 7", got)
			}
			writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
				"user_id": "7",
				"days":    7,
				"daily_stats": []map[string]any{
					{"date": "2026-12-02T00:00:00+08:00", "total_traffic": 2048},
					{"date": "2026-12-01T00:00:00+08:00", "total_in": 100, "total_out": 200, "total_traffic": 0},
					{"date": "2026-12-03T00:00:00+08:00", "total_traffic": "4096"},
				},
			}))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "alice", false)

	detail, err := service.AccountDetail(context.Background(), "prv_loliafrp_7")
	if err != nil {
		t.Fatalf("读取账户资料失败: %v", err)
	}
	if detail.AccountID != 7 || detail.Username != "alice" || detail.Email != "alice@example.com" {
		t.Fatalf("账户信息 = %+v", detail)
	}
	if detail.Group != "赞助者" || detail.RealName || detail.RealNameStatus != "认证中" {
		t.Fatalf("用户组或实名状态 = %+v", detail)
	}
	if detail.RegisteredAt == "" {
		t.Fatal("注册时间不应为空")
	}
	if detail.Traffic.LeftMiB == nil || *detail.Traffic.LeftMiB != 9216 {
		t.Fatalf("剩余流量 = %+v", detail.Traffic)
	}
	if detail.Traffic.LimitMiB == nil || *detail.Traffic.LimitMiB != 10240 {
		t.Fatalf("流量上限 = %+v", detail.Traffic)
	}
	wantLimits := []provider.AccountLimit{
		{Label: "带宽限制", Value: "20 MB/s"},
		{Label: "隧道数量上限", Value: "12 条"},
	}
	if !reflect.DeepEqual(detail.Limits, wantLimits) {
		t.Fatalf("限制项 = %+v, want %+v", detail.Limits, wantLimits)
	}
	updated, ok := data.ProviderByID("prv_loliafrp_7")
	if !ok {
		t.Fatal("账户摘要丢失")
	}
	if updated.Traffic != 9216 || updated.TrafficLimit != 10240 || updated.RealName {
		t.Fatalf("账户摘要未刷新: %+v", updated)
	}

	history, err := service.TrafficHistory(context.Background(), "prv_loliafrp_7", 30)
	if err != nil {
		t.Fatalf("读取流量历史失败: %v", err)
	}
	if history.Granularity != "day" || history.Unit != "bytes" || history.Kind != providerKind {
		t.Fatalf("流量历史元数据 = %+v", history)
	}
	wantPoints := []provider.TrafficPoint{
		{Date: "2026-12-01", UsedBytes: 300},
		{Date: "2026-12-02", UsedBytes: 2048},
		{Date: "2026-12-03", UsedBytes: 4096},
	}
	if !reflect.DeepEqual(history.Points, wantPoints) {
		t.Fatalf("流量数据点 = %+v, want %+v", history.Points, wantPoints)
	}
}

func TestAccountLabelsAndTrafficRounding(t *testing.T) {
	cases := []struct {
		role string
		want string
	}{
		{"user", "普通用户"},
		{"sponsor", "赞助者"},
		{"admin", "管理员"},
		{"other", "other"},
	}
	for _, item := range cases {
		if got := roleLabel(item.role); got != item.want {
			t.Errorf("roleLabel(%q) = %q, want %q", item.role, got, item.want)
		}
	}
	if got := kycStatusLabel(User{HasKYC: true}); got != "已实名" {
		t.Errorf("has_kyc=true 文案 = %q", got)
	}
	if got := kycStatusLabel(User{KYCStatus: "certifying"}); got != "认证中" {
		t.Errorf("认证中文案 = %q", got)
	}
	if got := kycStatusLabel(User{KYCStatus: "failed"}); got != "认证失败" {
		t.Errorf("认证失败文案 = %q", got)
	}
	if got := kycStatusLabel(User{KYCStatus: "init"}); got != "未实名" {
		t.Errorf("未实名文案 = %q", got)
	}
	if got := bytesToMiB(1<<20 + 1<<19); got != 2 {
		t.Errorf("半 MiB 应向上取整，实际 %d", got)
	}
	if got := remainingTrafficMiB(10<<20, 12<<20); got != 0 {
		t.Errorf("超额流量应截断为 0，实际 %d", got)
	}
	account := providerFromUser(User{
		ID: 9, Username: "", Email: "mail@example.com", Role: "user",
		MaxTunnelCount: 3, BandwidthLimit: 0, HasKYC: true,
	})
	if account.Name != "mail@example.com" || account.RealNameStatus != "已实名" {
		t.Fatalf("账户名称回退或实名映射 = %+v", account)
	}
	if len(account.Limits) != 1 || account.Limits[0].Label != "隧道数量上限" {
		t.Fatalf("零带宽不应写入限制项: %+v", account.Limits)
	}
}

func TestNodesMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/user/nodes" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Page  int `json:"page"`
			Limit int `json:"limit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("解析节点分页请求失败: %v", err)
		}
		if body.Page != 1 || body.Limit != 1000 {
			t.Errorf("节点分页 = %+v", body)
		}
		writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
			"nodes": []map[string]any{
				{
					"id": 1, "name": "HK-01", "region_code": "HK", "status": "online",
					"supported_protocols": []string{"http"}, "need_kyc": true, "bandwidth": 100,
					"remark": "高速", "load": 100, "ip_address": "hk.example.com", "frps_port": 7000,
				},
				{
					"id": 2, "name": "JP-01", "region_code": "JP", "status": "authenticated",
					"supported_protocols": []string{"tcp", "udp"}, "need_kyc": false, "bandwidth": 50,
				},
				{
					"id": 3, "name": "SG-01", "region_code": "SG", "status": "offline",
					"supported_protocols": nil, "need_kyc": false,
				},
			},
			"total": 3, "page": 1, "limit": 1000,
		}))
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", false)
	if service.Capabilities().NodeOptimization {
		t.Fatal("不支持直接探测节点地址的服务商不应启用节点优选")
	}
	nodes, err := service.Nodes(context.Background(), "prv_loliafrp_7")
	if err != nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("节点数量 = %d", len(nodes))
	}
	first := nodes[0]
	if first.ID != "1" || first.Status != "online" || first.Region != "HK" || first.Bandwidth != "100 Mbps" {
		t.Fatalf("首个节点 = %+v", first)
	}
	if !first.Unavailable || !first.NeedRealName || !first.Loaded {
		t.Fatalf("实名/负载标记 = %+v", first)
	}
	if first.Hostname != "hk.example.com" || first.Port != "7000" {
		t.Fatalf("节点地址 = %q:%q", first.Hostname, first.Port)
	}
	if !reflect.DeepEqual(first.Protocols, []string{"http", "https"}) {
		t.Fatalf("HTTP 节点应补齐 HTTPS 协议: %+v", first.Protocols)
	}
	if first.Comments != "高速" || first.Description != "高速" {
		t.Fatalf("节点备注 = %+v", first)
	}
	second := nodes[1]
	if second.Status != "offline" || second.Unavailable || second.Hostname != "" || second.Port != "" {
		t.Fatalf("第二节点 = %+v", second)
	}
	if !reflect.DeepEqual(second.Protocols, []string{"tcp", "udp"}) {
		t.Fatalf("第二节点协议 = %+v", second.Protocols)
	}
	if nodes[2].Protocols == nil || len(nodes[2].Protocols) != 0 {
		t.Fatalf("空协议应为空数组: %+v", nodes[2].Protocols)
	}
}

func TestNodesMappingAcceptsNumericLoadAndSkipsMalformedNode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/user/nodes" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
			"nodes": []any{
				map[string]any{"id": "not-a-number", "name": "broken"},
				map[string]any{
					"id": 37, "name": "北京阿里云-1", "region_code": "CN", "status": "online",
					"supported_protocols": []string{"tcp", "udp"}, "need_kyc": true,
					"beian_required": false, "frps_version": "LoliaFRP-CLI 0.71.4",
					"agent_version": "LolinaFRPs-Agent-v0.0.20", "sponsor": "Beibing",
					"bandwidth": 30, "high_traffic": true, "traffic_ratio": 1,
					"remark": "主机状态监控", "load": 18.65,
				},
			},
			"total": 2, "page": 1, "limit": 1000,
		}))
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_51", "demo", true)
	nodes, err := service.Nodes(context.Background(), "prv_loliafrp_51")
	if err != nil {
		t.Fatalf("读取节点失败: %v", err)
	}
	if len(nodes) != 1 {
		t.Fatalf("节点数量 = %d, want 1", len(nodes))
	}
	node := nodes[0]
	if node.ID != "37" || node.Name != "北京阿里云-1" || node.Region != "CN" {
		t.Fatalf("节点映射 = %+v", node)
	}
	if node.Status != "online" || node.Bandwidth != "30 Mbps" || node.Loaded {
		t.Fatalf("节点状态或带宽 = %+v", node)
	}
	if !node.NeedRealName || node.Unavailable {
		t.Fatalf("已实名账户应保留需要实名的节点: %+v", node)
	}
	if !reflect.DeepEqual(node.Protocols, []string{"tcp", "udp"}) {
		t.Fatalf("节点协议 = %+v", node.Protocols)
	}
}

func TestTrafficHistoryDaysZeroUsesSeven(t *testing.T) {
	var gotDays string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDays = r.URL.Query().Get("days")
		writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{"daily_stats": []any{}}))
	}))
	defer server.Close()
	service, data := newTestService(t, server.URL, "", "")
	saveActiveTestAccount(t, data, "prv_loliafrp_7", "demo", false)
	if _, err := service.TrafficHistory(context.Background(), "prv_loliafrp_7", 0); err != nil {
		t.Fatal(err)
	}
	if gotDays != "7" {
		t.Fatalf("days = %q, want 7", gotDays)
	}
}
