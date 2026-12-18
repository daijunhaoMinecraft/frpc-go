package sakurafrp

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

func TestAccountDetailMapsUserInfo(t *testing.T) {
	expires := int64(1893456000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/info" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access-key" {
			t.Errorf("unexpected authorization: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       10,
			"name":     "demo",
			"realname": 2,
			"speed":    "10 Mbps",
			"tunnels":  10,
			"traffic":  []int64{1073741824, 10737418240},
			"group": map[string]any{
				"name":    "青铜 VIP",
				"level":   2,
				"expires": expires,
			},
		})
	}))
	defer server.Close()

	data := store.New()
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: "sakurafrp",
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}

	detail, err := service.AccountDetail(context.Background(), "prv_sakurafrp_10")
	if err != nil {
		t.Fatalf("读取账户资料失败: %v", err)
	}
	if detail.ProviderID != "prv_sakurafrp_10" || detail.Kind != "sakurafrp" {
		t.Fatalf("账户资料标识 = %+v", detail)
	}
	if detail.AccountID != 10 || detail.Username != "demo" || !detail.RealName {
		t.Fatalf("账户信息 = %+v", detail)
	}
	if detail.RealNameStatus != "已实名" {
		t.Fatalf("实名状态文案 = %q", detail.RealNameStatus)
	}
	if detail.Group != "青铜 VIP" || detail.GroupLevel != 2 {
		t.Fatalf("用户组 = %+v", detail)
	}
	if detail.GroupExpires == nil || !detail.GroupExpires.Equal(time.Unix(expires, 0).UTC()) {
		t.Fatalf("用户组到期 = %v", detail.GroupExpires)
	}
	if detail.Traffic.LeftMiB == nil || *detail.Traffic.LeftMiB != 10240 {
		t.Fatalf("剩余流量 = %+v, want 10240 MiB", detail.Traffic)
	}
	if detail.Traffic.TodayMiB == nil || *detail.Traffic.TodayMiB != 1024 {
		t.Fatalf("今日流量 = %+v, want 1024 MiB", detail.Traffic)
	}
	wantLimits := []provider.AccountLimit{
		{Label: "用户组限速", Value: "10 Mbps"},
		{Label: "隧道数量上限", Value: "10 条"},
	}
	if len(detail.Limits) != len(wantLimits) {
		t.Fatalf("限制项 = %+v", detail.Limits)
	}
	for index, want := range wantLimits {
		if detail.Limits[index] != want {
			t.Fatalf("限制项 #%d = %+v, want %+v", index, detail.Limits[index], want)
		}
	}

	updated, ok := data.ProviderByID("prv_sakurafrp_10")
	if !ok {
		t.Fatal("账户摘要丢失")
	}
	if updated.Traffic != 10240 || updated.FriendlyGroup != "青铜 VIP" || !updated.RealName {
		t.Fatalf("账户摘要未刷新: %+v", updated)
	}
	if updated.RealNameStatus != "已实名" {
		t.Fatalf("账户摘要实名状态 = %q", updated.RealNameStatus)
	}
	if string(data.ProviderSession("prv_sakurafrp_10")) != "access-key" {
		t.Fatal("刷新摘要不应改写访问密钥")
	}
}

func TestNewMigratesStoredTraffic(t *testing.T) {
	data := store.New()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: "sakurafrp", Traffic: 10737418240,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_openfrp_4", Name: "openfrp", Kind: "openfrp", Traffic: 2171,
	}, nil); err != nil {
		t.Fatalf("保存 OpenFrp 账户失败: %v", err)
	}

	logger := log.New(io.Discard, "", 0)
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), "", data, logger)
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()

	updated, ok := data.ProviderByID("prv_sakurafrp_10")
	if !ok {
		t.Fatal("账户丢失")
	}
	if updated.Traffic != 10240 {
		t.Fatalf("字节流量应换算为 MiB，实际 %d", updated.Traffic)
	}
	if string(data.ProviderSession("prv_sakurafrp_10")) != "access-key" {
		t.Fatal("迁移不应改写访问密钥")
	}
	openfrp, _ := data.ProviderByID("prv_openfrp_4")
	if openfrp.Traffic != 2171 {
		t.Fatalf("其他服务商的流量不应被换算: %d", openfrp.Traffic)
	}
	if data.DataVersion() != 1 {
		t.Fatalf("数据版本 = %d", data.DataVersion())
	}

	// 再次启动不能重复换算。
	again, err := New(filepath.Join(t.TempDir(), "sakurafrp"), "", data, logger)
	if err != nil {
		t.Fatalf("再次创建 SakuraFrp 服务失败: %v", err)
	}
	defer again.Close()
	repeated, _ := data.ProviderByID("prv_sakurafrp_10")
	if repeated.Traffic != 10240 {
		t.Fatalf("迁移被重复执行: %d", repeated.Traffic)
	}
}

func TestBytesToMiB(t *testing.T) {
	cases := map[int64]int64{
		0:           0,
		1:           0,
		512:         0,
		524288:      1,
		1048576:     1,
		1572864:     2,
		1073741824:  1024,
		10737418240: 10240,
	}
	for input, want := range cases {
		if got := bytesToMiB(input); got != want {
			t.Fatalf("bytesToMiB(%d) = %d, want %d", input, got, want)
		}
	}
}

func TestRealNameMapping(t *testing.T) {
	cases := []struct {
		code     int
		verified bool
		label    string
	}{
		{0, false, "未实名"},
		{1, false, "认证中"},
		{2, true, "已实名"},
		{5, true, "已实名"},
	}
	for _, item := range cases {
		if got := realNameVerified(item.code); got != item.verified {
			t.Fatalf("realNameVerified(%d) = %v, want %v", item.code, got, item.verified)
		}
		if got := realNameLabel(item.code); got != item.label {
			t.Fatalf("realNameLabel(%d) = %q, want %q", item.code, got, item.label)
		}
	}
}

func TestTrafficHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/traffic_history" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("type"); got != "day" {
			t.Errorf("type = %q, want day", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([][]any{
			{"12-05", int64(1024), int64(999)},
			{"12-06", int64(2048), int64(888)},
		})
	}))
	defer server.Close()

	data := store.New()
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: "sakurafrp",
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户凭据失败: %v", err)
	}

	history, err := service.TrafficHistory(context.Background(), "prv_sakurafrp_10", 30)
	if err != nil {
		t.Fatalf("读取流量历史失败: %v", err)
	}
	want := []provider.TrafficPoint{
		{Date: "12-05", UsedBytes: 1024},
		{Date: "12-06", UsedBytes: 2048},
	}
	if len(history.Points) != len(want) {
		t.Fatalf("流量历史数据点 = %+v", history.Points)
	}
	for index, point := range want {
		if history.Points[index] != point {
			t.Fatalf("数据点 #%d = %+v, want %+v", index, history.Points[index], point)
		}
	}
}

func TestRefreshAccountsFixesRealName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/info" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       10,
			"name":     "demo",
			"realname": 2,
			"speed":    "10 Mbps",
			"tunnels":  2,
			"traffic":  []int64{54180, 99535609821},
			"group":    map[string]any{"name": "普通用户", "level": 0, "expires": 0},
		})
	}))
	defer server.Close()

	data := store.New()
	service, err := New(filepath.Join(t.TempDir(), "sakurafrp"), server.URL, data, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("创建 SakuraFrp 服务失败: %v", err)
	}
	defer service.Close()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_sakurafrp_10", Name: "demo", Kind: "sakurafrp", RealName: false,
	}, []byte("access-key")); err != nil {
		t.Fatalf("保存账户失败: %v", err)
	}

	service.RefreshAccounts(context.Background())

	updated, ok := data.ProviderByID("prv_sakurafrp_10")
	if !ok {
		t.Fatal("账户丢失")
	}
	if !updated.RealName || updated.RealNameStatus != "已实名" {
		t.Fatalf("实名状态未修正: %+v", updated)
	}
	if updated.Traffic != 94925 {
		t.Fatalf("流量未按 MiB 刷新: %d", updated.Traffic)
	}
}
