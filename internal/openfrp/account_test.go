package openfrp

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

func TestAccountDetailMapsUserInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/frp/api/getUserInfo" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "OPENFRPtest" {
			t.Errorf("unexpected authorization: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"flag": true,
			"msg":  "ok",
			"data": map[string]any{
				"id":                  4,
				"username":            "demo",
				"email":               "demo@example.com",
				"group":               "normal",
				"friendlyGroup":       "普通用户",
				"realname":            true,
				"traffic":             2171,
				"monthlyTrafficLimit": 512000,
				"used":                3,
				"proxies":             10,
				"inLimit":             1536,
				"outLimit":            768,
				"regTime":             "2022-04-06 11:39:01",
				"token":               "token-new",
			},
		})
	}))
	defer server.Close()

	data := store.New()
	service, err := New(Config{
		DataDir:    filepath.Join(t.TempDir(), "openfrp"),
		APIBaseURL: server.URL,
		Providers:  data,
		Logger:     log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("创建 OpenFrp 服务失败: %v", err)
	}
	defer service.Close()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_openfrp_4", Name: "demo", Kind: "openfrp",
	}, []byte(`{"authorization":"OPENFRPtest","token":"old"}`)); err != nil {
		t.Fatalf("保存账户会话失败: %v", err)
	}

	detail, err := service.AccountDetail(context.Background(), "prv_openfrp_4")
	if err != nil {
		t.Fatalf("读取账户资料失败: %v", err)
	}
	if detail.ProviderID != "prv_openfrp_4" || detail.Kind != "openfrp" {
		t.Fatalf("账户资料标识 = %+v", detail)
	}
	if detail.AccountID != 4 || detail.Username != "demo" || detail.Email != "demo@example.com" {
		t.Fatalf("账户信息 = %+v", detail)
	}
	if detail.Group != "普通用户" || !detail.RealName {
		t.Fatalf("用户组或实名状态 = %+v", detail)
	}
	if detail.RegisteredAt != "2022-04-06 11:39:01" {
		t.Fatalf("注册时间 = %q", detail.RegisteredAt)
	}
	if detail.Traffic.LeftMiB == nil || *detail.Traffic.LeftMiB != 2171 {
		t.Fatalf("剩余流量 = %+v", detail.Traffic)
	}
	if detail.Traffic.LimitMiB == nil || *detail.Traffic.LimitMiB != 512000 {
		t.Fatalf("流量上限 = %+v", detail.Traffic)
	}
	if detail.Traffic.TodayMiB != nil {
		t.Fatalf("OpenFrp 不应返回今日流量: %+v", detail.Traffic)
	}
	wantLimits := []provider.AccountLimit{
		{Label: "下行带宽", Value: "15.36 Mbps"},
		{Label: "上行带宽", Value: "7.68 Mbps"},
		{Label: "隧道数量", Value: "3 / 10 条"},
	}
	if len(detail.Limits) != len(wantLimits) {
		t.Fatalf("限制项 = %+v", detail.Limits)
	}
	for index, want := range wantLimits {
		if detail.Limits[index] != want {
			t.Fatalf("限制项 #%d = %+v, want %+v", index, detail.Limits[index], want)
		}
	}

	updated, ok := data.ProviderByID("prv_openfrp_4")
	if !ok {
		t.Fatal("账户摘要丢失")
	}
	if updated.Traffic != 2171 || updated.TrafficLimit != 512000 || updated.Proxies != 10 || updated.Used != 3 {
		t.Fatalf("账户摘要未刷新: %+v", updated)
	}
	var session accountSession
	if err := json.Unmarshal(data.ProviderSession("prv_openfrp_4"), &session); err != nil {
		t.Fatalf("解析账户会话失败: %v", err)
	}
	if session.Token != "token-new" {
		t.Fatalf("账户 Token 未刷新: %q", session.Token)
	}
	if session.Account.Username != "demo" {
		t.Fatalf("账户会话未附带最新用户信息: %+v", session.Account)
	}
}

func TestTrafficHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/frp/api/getTrafficHistory" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		var body struct {
			HistorySize int `json:"history_size"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		if body.HistorySize != 3 {
			t.Errorf("history_size = %d, want 3", body.HistorySize)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"flag": true,
			"msg":  "OK",
			"data": map[string]any{
				"2026-12-02": 1024,
				"2026-12-01": "2048",
			},
		})
	}))
	defer server.Close()

	data := store.New()
	service, err := New(Config{
		DataDir:    filepath.Join(t.TempDir(), "openfrp"),
		APIBaseURL: server.URL,
		Providers:  data,
		Logger:     log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("创建 OpenFrp 服务失败: %v", err)
	}
	defer service.Close()
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "prv_openfrp_4", Name: "demo", Kind: "openfrp",
	}, []byte(`{"authorization":"OPENFRPtest","token":"demo-token"}`)); err != nil {
		t.Fatalf("保存账户会话失败: %v", err)
	}

	history, err := service.TrafficHistory(context.Background(), "prv_openfrp_4", 3)
	if err != nil {
		t.Fatalf("读取流量历史失败: %v", err)
	}
	if history.Granularity != "day" || history.Unit != "bytes" {
		t.Fatalf("流量历史元数据 = %+v", history)
	}
	want := []provider.TrafficPoint{
		{Date: "2026-12-01", UsedBytes: 2048},
		{Date: "2026-12-02", UsedBytes: 1024},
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

func TestFormatBandwidth(t *testing.T) {
	cases := map[int]string{
		0:    "",
		100:  "1 Mbps",
		768:  "7.68 Mbps",
		1536: "15.36 Mbps",
		1550: "15.5 Mbps",
	}
	for input, want := range cases {
		if got := formatBandwidth(input); got != want {
			t.Fatalf("formatBandwidth(%d) = %q, want %q", input, got, want)
		}
	}
}
