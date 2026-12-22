package httpapi

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"frpc-go/internal/store"
)

func adminServer(t *testing.T, data *store.Store, handler http.Handler) http.Handler {
	t.Helper()
	const password = "test-password-only"
	if data.NeedsSetup() {
		if _, err := data.SaveUser("", "", store.UserInput{Username: "admin", Password: password, Admin: true}); err != nil {
			t.Fatal(err)
		}
	}
	token, _, err := data.Login("admin", password)
	if err != nil {
		t.Fatal(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		handler.ServeHTTP(w, r)
	})
}

func TestConsoleScopeEnforcement(t *testing.T) {
	data := store.New()
	var buf bytes.Buffer
	gate := newLoginGate()
	router := newRouter(data, log.New(&buf, "", 0), "", nil, nil, nil, nil, gate)
	words := strings.Fields(buf.String())
	code := words[len(words)-1]
	call := func(cookie *http.Cookie, method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		if path == "auth/login" {
			id, _, ok := gate.issue("192.0.2.1", time.Now())
			if !ok {
				t.Fatal("captcha unavailable")
			}
			body = strings.TrimSuffix(body, "}") + fmt.Sprintf(`,"captchaId":"%s","captcha":"%s"}`, id, gate.challenges[id].answer)
		}
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want || strings.Contains(res.Body.String(), "example-password") {
			t.Fatalf("%s %s expected %d, got %d %s", method, path, want, res.Code, res.Body.String())
		}
		return res
	}
	call(nil, "GET", "health", "", 200)
	call(nil, "GET", "tunnels", "", 401)
	call(nil, "GET", "selections/live", "", 401)
	setup := `{"username":"admin","password":"example-password","code":"%s"}`
	call(nil, "POST", "auth/setup", fmt.Sprintf(setup, "no"), 403)
	admin := call(nil, "POST", "auth/setup", fmt.Sprintf(setup, code), 200).Result().Cookies()[0]
	if !admin.HttpOnly || admin.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	call(nil, "POST", "auth/setup", fmt.Sprintf(setup, code), 409)
	call(admin, "POST", "users", `{"username":"staff","password":"example-password","scopes":["users"]}`, 400)
	call(admin, "POST", "users", `{"username":"staff","password":"example-password","scopes":["notifications"]}`, 201)
	call(admin, "GET", "users", "", 200)
	var staffID string
	for _, u := range data.Users() {
		if !u.Admin {
			staffID = u.ID
		} else {
			call(admin, "DELETE", "users/"+u.ID, "", 409)
		}
	}
	login := `{"username":"staff","password":"example-password"}`
	cookie := call(nil, "POST", "auth/login", login, 200).Result().Cookies()[0]
	call(cookie, "GET", "notification-channels", "", 200)
	for _, path := range []string{"users", "security/login-risks", "settings", "providers", "tunnels", "options/providers", "domains", "domains/id/records", "selections/live", "process/logs", "service-status", "rules", "dashboard/live", "clients"} {
		call(cookie, "GET", path, "", 403)
	}
	call(cookie, "POST", "users", "{}", 403)
	call(cookie, "POST", "providers/id/tunnels/foo/start", "{}", 403)
	call(admin, "PUT", "users/"+staffID, `{"username":"staff","scopes":["records"]}`, 200)
	call(cookie, "GET", "notification-channels", "", 401)
	cookie = call(nil, "POST", "auth/login", login, 200).Result().Cookies()[0]
	call(cookie, "GET", "options/domains", "", 200)
	call(cookie, "GET", "domains", "", 403)
	call(cookie, "POST", "auth/logout", "", 204)
	call(cookie, "GET", "options/domains", "", 401)
	call(admin, "PUT", "users/"+staffID, `{"username":"staff","disabled":true,"scopes":["records"]}`, 200)
	call(nil, "POST", "auth/login", login, 401)
	call(admin, "DELETE", "users/"+staffID, "", 204)
}

func TestConsoleRouteProtection(t *testing.T) {
	data := store.New()
	router := New(data, log.New(&bytes.Buffer{}, "", 0), "", nil, nil, nil, nil)
	RegisterUpdates(router, nil)
	for _, route := range router.Routes() {
		switch route.Path {
		case "/api/health", "/api/auth/captcha", "/api/auth/session", "/api/auth/login", "/api/auth/setup":
			continue
		}
		req := httptest.NewRequest(route.Method, route.Path, nil)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != 401 {
			t.Errorf("%s %s is not protected: %d", route.Method, route.Path, res.Code)
		}
	}
	for _, tc := range []struct {
		origin string
		status int
	}{
		{"http://127.0.0.1:5173", 200}, {"http://127.0.0.1:8050", 200}, {"https://example.org", 403}, {"http://localhost:5173", 403}, {"null", 403},
	} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:8050/api/auth/session", nil)
		req.Header.Set("Origin", tc.origin)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Errorf("origin %s: %d", tc.origin, res.Code)
		}
		if res.Code == 200 && (res.Header().Get("Access-Control-Allow-Origin") != tc.origin || res.Header().Get("Access-Control-Allow-Credentials") != "true") {
			t.Fatal("missing credential policy")
		}
	}
	for i := 0; i <= store.LoginFailureLimit; i++ {
		req := httptest.NewRequest("POST", "/api/auth/setup", strings.NewReader("{}"))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if i >= store.LoginFailureLimit-1 && res.Code != 429 {
			t.Errorf("attempt limit not enforced: %d", res.Code)
		}
	}
}
