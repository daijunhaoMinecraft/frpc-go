package loliafrp

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/store"
)

func newTestService(t *testing.T, apiBase, clientID, clientSecret string) (*Service, *store.Store) {
	t.Helper()
	data := store.New()
	service, err := New(Config{
		DataDir:      filepath.Join(t.TempDir(), "loliafrp"),
		APIBaseURL:   apiBase,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Providers:    data,
		Logger:       log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatalf("创建 LoliaFrp 服务失败: %v", err)
	}
	t.Cleanup(service.Close)
	return service, data
}

func saveTestSession(t *testing.T, data *store.Store, providerItem model.Provider, session accountSession) {
	t.Helper()
	if providerItem.Kind == "" {
		providerItem.Kind = providerKind
	}
	payload, err := json.Marshal(session)
	if err != nil {
		t.Fatalf("序列化测试会话失败: %v", err)
	}
	if _, err := data.SaveProviderSession(providerItem, payload); err != nil {
		t.Fatalf("保存测试账户失败: %v", err)
	}
}

func saveActiveTestAccount(t *testing.T, data *store.Store, id, name string, realName bool) {
	t.Helper()
	saveTestSession(t, data, model.Provider{
		ID:       id,
		Name:     name,
		Kind:     providerKind,
		RealName: realName,
	}, accountSession{
		ClientID:       "client-1",
		AccessToken:    "access-1",
		RefreshToken:   "refresh-1",
		TokenExpiresAt: time.Now().UTC().Add(24 * time.Hour),
	})
}

func writeTestJSON(t *testing.T, w http.ResponseWriter, status int, payload any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		t.Errorf("写入测试响应失败: %v", err)
	}
}

func testEnvelope(data any) map[string]any {
	return map[string]any{"code": 200, "msg": "success", "data": data}
}

func testUserData() map[string]any {
	return map[string]any{
		"id":               7,
		"username":         "lolia-user",
		"email":            "lolia@example.com",
		"role":             "sponsor",
		"is_banned":        false,
		"kyc_count":        1,
		"max_tunnel_count": 5,
		"bandwidth_limit":  10,
		"traffic_limit":    10737418240,
		"traffic_used":     1073741824,
		"created_at":       "2026-09-24T12:00:00+08:00",
		"has_kyc":          true,
		"kyc_status":       "success",
		"has_qq":           true,
	}
}
