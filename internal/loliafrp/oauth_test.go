package loliafrp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"frpc-go/internal/model"
)

func TestDeviceAuthFlow(t *testing.T) {
	var mu sync.Mutex
	pollCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/device/code":
			if err := r.ParseForm(); err != nil {
				t.Errorf("解析设备授权表单失败: %v", err)
			}
			if got := r.Form.Get("client_id"); got != "client-1" {
				t.Errorf("client_id = %q, want client-1", got)
			}
			if got := r.Form.Get("client_secret"); got != "secret-1" {
				t.Errorf("client_secret = %q, want secret-1", got)
			}
			scope := r.Form.Get("scope")
			for _, required := range []string{"user:read", "tunnel:read", "tunnel:write", "traffic:read", "node:read"} {
				if !strings.Contains(scope, required) {
					t.Errorf("scope %q 缺少 %s", scope, required)
				}
			}
			writeTestJSON(t, w, http.StatusOK, map[string]any{
				"device_code":               "device-123",
				"user_code":                 "BCDF-GHJK",
				"verification_uri":          "https://dash.lolia.example/oauth/device",
				"verification_uri_complete": "https://dash.lolia.example/oauth/device?user_code=BCDF-GHJK",
				"expires_in":                900,
				"interval":                  5,
			})
		case "/oauth2/token":
			if err := r.ParseForm(); err != nil {
				t.Errorf("解析令牌表单失败: %v", err)
			}
			if got := r.Form.Get("client_secret"); got != "secret-1" {
				t.Errorf("token client_secret = %q, want secret-1", got)
			}
			mu.Lock()
			pollCount++
			current := pollCount
			mu.Unlock()
			switch current {
			case 1:
				writeTestJSON(t, w, http.StatusBadRequest, map[string]any{
					"error":             "authorization_pending",
					"error_description": "等待用户授权",
				})
			case 2:
				writeTestJSON(t, w, http.StatusBadRequest, map[string]any{
					"error":             "slow_down",
					"error_description": "轮询过于频繁",
					"interval":          10,
				})
			default:
				if got := r.Form.Get("grant_type"); got != "urn:ietf:params:oauth:grant-type:device_code" {
					t.Errorf("grant_type = %q", got)
				}
				writeTestJSON(t, w, http.StatusOK, map[string]any{
					"access_token":  "access-1",
					"token_type":    "Bearer",
					"expires_in":    86400,
					"refresh_token": "refresh-1",
					"scope":         defaultScope,
				})
			}
		case "/user/info":
			if got := r.Header.Get("Authorization"); got != "Bearer access-1" {
				t.Errorf("authorization = %q, want Bearer access-1", got)
			}
			writeTestJSON(t, w, http.StatusOK, testEnvelope(testUserData()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "env-client", "secret-1")
	challenge, err := service.BeginAuth(context.Background(), "device", map[string]string{"client_id": "client-1"})
	if err != nil {
		t.Fatalf("发起设备授权失败: %v", err)
	}
	if challenge.Action.Type != "openUrl" || !strings.Contains(challenge.Action.URL, "user_code=BCDF-GHJK") {
		t.Fatalf("授权动作 = %+v", challenge.Action)
	}
	if !strings.Contains(challenge.Action.Message, "BCDF-GHJK") {
		t.Fatalf("授权提示未展示用户码: %q", challenge.Action.Message)
	}
	if time.Until(challenge.ExpiresAt) < 14*time.Minute {
		t.Fatalf("授权有效期过短: %v", challenge.ExpiresAt)
	}

	expireNextPoll := func() {
		service.challengesMu.Lock()
		if current, ok := service.challenges[challenge.RequestID]; ok {
			current.nextPoll = time.Now().UTC().Add(-time.Second)
		}
		service.challengesMu.Unlock()
	}

	expireNextPoll()
	pending, err := service.PollAuth(context.Background(), challenge.RequestID)
	if err != nil {
		t.Fatalf("首次轮询失败: %v", err)
	}
	if pending.Status != "pending" {
		t.Fatalf("首次轮询状态 = %q", pending.Status)
	}

	expireNextPoll()
	slow, err := service.PollAuth(context.Background(), challenge.RequestID)
	if err != nil {
		t.Fatalf("slow_down 应继续等待，实际错误: %v", err)
	}
	if slow.Status != "pending" {
		t.Fatalf("slow_down 状态 = %q", slow.Status)
	}
	service.challengesMu.Lock()
	interval := service.challenges[challenge.RequestID].interval
	nextPoll := service.challenges[challenge.RequestID].nextPoll
	service.challengesMu.Unlock()
	if interval != 10*time.Second || time.Until(nextPoll) < 9*time.Second {
		t.Fatalf("slow_down 后应退避到 10 秒，interval=%v nextPoll=%v", interval, nextPoll)
	}

	expireNextPoll()
	authorized, err := service.PollAuth(context.Background(), challenge.RequestID)
	if err != nil {
		t.Fatalf("授权完成失败: %v", err)
	}
	if authorized.Status != "authorized" || authorized.Provider == nil {
		t.Fatalf("授权结果 = %+v", authorized)
	}
	account := authorized.Provider
	if account.ID != "prv_loliafrp_7" || account.Name != "lolia-user" || account.Kind != providerKind {
		t.Fatalf("账户映射 = %+v", account)
	}
	if account.FriendlyGroup != "赞助者" || !account.RealName || account.Traffic != 9216 || account.TrafficLimit != 10240 {
		t.Fatalf("账户摘要字段 = %+v", account)
	}
	stored, ok := data.ProviderByID("prv_loliafrp_7")
	if !ok || stored.Name != "lolia-user" {
		t.Fatalf("账户未保存: %+v", stored)
	}
	var session accountSession
	if err := json.Unmarshal(data.ProviderSession("prv_loliafrp_7"), &session); err != nil {
		t.Fatalf("解析账户会话失败: %v", err)
	}
	if session.ClientID != "client-1" || session.AccessToken != "access-1" || session.RefreshToken != "refresh-1" {
		t.Fatalf("账户会话 = %+v", session)
	}
	if session.TokenExpiresAt.Before(time.Now().UTC().Add(23 * time.Hour)) {
		t.Fatalf("访问令牌过期时间异常: %v", session.TokenExpiresAt)
	}
	if _, err := service.PollAuth(context.Background(), challenge.RequestID); err == nil {
		t.Fatal("已完成设备码不应继续轮询")
	}
}

func TestBeginAuthUsesConfiguredClientIDAndValidatesMissing(t *testing.T) {
	service, _ := newTestService(t, "http://127.0.0.1:1", "", "")
	if _, err := service.BeginAuth(context.Background(), "device", nil); err == nil {
		t.Fatal("缺少 Client ID 时应失败")
	}

	var gotClientID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotClientID = r.Form.Get("client_id")
		writeTestJSON(t, w, http.StatusOK, map[string]any{
			"device_code":               "device-env",
			"user_code":                 "BCDF-GHKJ",
			"verification_uri":          "https://dash.lolia.example/oauth/device",
			"verification_uri_complete": "https://dash.lolia.example/oauth/device?user_code=BCDF-GHKJ",
			"expires_in":                900,
			"interval":                  5,
		})
	}))
	defer server.Close()
	configured, _ := newTestService(t, server.URL, "configured-client", "")
	if _, err := configured.BeginAuth(context.Background(), "device", nil); err != nil {
		t.Fatalf("使用后端配置的 Client ID 失败: %v", err)
	}
	if gotClientID != "configured-client" {
		t.Fatalf("请求 client_id = %q", gotClientID)
	}
}

func TestAuthorizedRequestRefreshesAfterUnauthorized(t *testing.T) {
	var mu sync.Mutex
	refreshCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/token":
			_ = r.ParseForm()
			if got := r.Form.Get("grant_type"); got != "refresh_token" {
				t.Errorf("grant_type = %q", got)
			}
			if got := r.Form.Get("refresh_token"); got != "refresh-old" {
				t.Errorf("refresh_token = %q", got)
			}
			if got := r.Form.Get("client_id"); got != "client-1" {
				t.Errorf("client_id = %q", got)
			}
			if got := r.Form.Get("client_secret"); got != "secret-x" {
				t.Errorf("client_secret = %q", got)
			}
			mu.Lock()
			refreshCount++
			mu.Unlock()
			writeTestJSON(t, w, http.StatusOK, map[string]any{
				"access_token":  "access-new",
				"token_type":    "Bearer",
				"expires_in":    86400,
				"refresh_token": "refresh-old",
				"scope":         defaultScope,
			})
		case "/user/info":
			switch r.Header.Get("Authorization") {
			case "Bearer access-new":
				writeTestJSON(t, w, http.StatusOK, testEnvelope(testUserData()))
			default:
				writeTestJSON(t, w, http.StatusUnauthorized, map[string]any{"code": 401, "msg": "invalid token"})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "secret-x")
	saveTestSession(t, data, model.Provider{
		ID: "prv_loliafrp_7", Name: "lolia-user", Kind: providerKind,
	}, accountSession{
		ClientID:       "client-1",
		AccessToken:    "access-old",
		RefreshToken:   "refresh-old",
		TokenExpiresAt: time.Now().UTC().Add(20 * time.Hour),
	})

	detail, err := service.AccountDetail(context.Background(), "prv_loliafrp_7")
	if err != nil {
		t.Fatalf("401 后刷新重试失败: %v", err)
	}
	if detail.Username != "lolia-user" {
		t.Fatalf("账户资料 = %+v", detail)
	}
	if refreshCount != 1 {
		t.Fatalf("刷新次数 = %d, want 1", refreshCount)
	}
	var session accountSession
	if err := json.Unmarshal(data.ProviderSession("prv_loliafrp_7"), &session); err != nil {
		t.Fatalf("解析刷新后的会话失败: %v", err)
	}
	if session.AccessToken != "access-new" || session.RefreshToken != "refresh-old" {
		t.Fatalf("刷新后的会话 = %+v", session)
	}

	if _, err := service.AccountDetail(context.Background(), "prv_loliafrp_7"); err != nil {
		t.Fatalf("使用刷新后的令牌失败: %v", err)
	}
	if refreshCount != 1 {
		t.Fatalf("有效新令牌不应再次刷新，次数 = %d", refreshCount)
	}
}

func TestRefreshInvalidGrantReturnsUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/token":
			writeTestJSON(t, w, http.StatusBadRequest, map[string]any{
				"error":             "invalid_grant",
				"error_description": "刷新令牌已过期",
			})
		case "/user/info":
			writeTestJSON(t, w, http.StatusUnauthorized, map[string]any{"code": 401, "msg": "invalid token"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveTestSession(t, data, model.Provider{
		ID: "prv_loliafrp_7", Name: "lolia-user", Kind: providerKind,
	}, accountSession{
		ClientID:       "client-1",
		AccessToken:    "access-old",
		RefreshToken:   "refresh-old",
		TokenExpiresAt: time.Now().UTC().Add(20 * time.Hour),
	})

	_, err := service.AccountDetail(context.Background(), "prv_loliafrp_7")
	var unauthorized *UnauthorizedError
	if !errors.As(err, &unauthorized) {
		t.Fatalf("刷新令牌过期应返回 UnauthorizedError，实际 %T %v", err, err)
	}
}

func TestConcurrentUnauthorizedCallsShareRefresh(t *testing.T) {
	var mu sync.Mutex
	refreshCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/token":
			mu.Lock()
			refreshCount++
			mu.Unlock()
			writeTestJSON(t, w, http.StatusOK, map[string]any{
				"access_token":  "access-new",
				"token_type":    "Bearer",
				"expires_in":    86400,
				"refresh_token": "refresh-old",
				"scope":         defaultScope,
			})
		case "/user/info":
			if r.Header.Get("Authorization") == "Bearer access-new" {
				writeTestJSON(t, w, http.StatusOK, testEnvelope(testUserData()))
				return
			}
			writeTestJSON(t, w, http.StatusUnauthorized, map[string]any{"code": 401, "msg": "invalid token"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, data := newTestService(t, server.URL, "", "")
	saveTestSession(t, data, model.Provider{
		ID: "prv_loliafrp_7", Name: "lolia-user", Kind: providerKind,
	}, accountSession{
		ClientID:       "client-1",
		AccessToken:    "access-old",
		RefreshToken:   "refresh-old",
		TokenExpiresAt: time.Now().UTC().Add(20 * time.Hour),
	})

	var wait sync.WaitGroup
	errCh := make(chan error, 4)
	for range 4 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := service.AccountDetail(context.Background(), "prv_loliafrp_7")
			errCh <- err
		}()
	}
	wait.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("并发请求失败: %v", err)
		}
	}
	if refreshCount != 1 {
		t.Fatalf("并发 401 应只刷新一次，实际 %d 次", refreshCount)
	}
}

func TestPollAuthAccessDeniedClearsChallenge(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/device/code":
			writeTestJSON(t, w, http.StatusOK, map[string]any{
				"device_code":               "device-123",
				"user_code":                 "BCDF-GHJK",
				"verification_uri":          "https://dash.lolia.example/oauth/device",
				"verification_uri_complete": "https://dash.lolia.example/oauth/device?user_code=BCDF-GHJK",
				"expires_in":                900,
				"interval":                  5,
			})
		case "/oauth2/token":
			writeTestJSON(t, w, http.StatusBadRequest, map[string]any{
				"error":             "access_denied",
				"error_description": "用户拒绝授权",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service, _ := newTestService(t, server.URL, "client-1", "")
	challenge, err := service.BeginAuth(context.Background(), "device", nil)
	if err != nil {
		t.Fatal(err)
	}
	service.challengesMu.Lock()
	service.challenges[challenge.RequestID].nextPoll = time.Now().UTC().Add(-time.Second)
	service.challengesMu.Unlock()
	if _, err := service.PollAuth(context.Background(), challenge.RequestID); err == nil {
		t.Fatal("用户拒绝授权应返回错误")
	}
	if _, err := service.PollAuth(context.Background(), challenge.RequestID); err == nil {
		t.Fatal("拒绝后的授权请求应被清除")
	}
}
