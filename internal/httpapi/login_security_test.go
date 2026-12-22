package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"frpc-go/internal/store"
)

func TestCaptchaIsSingleUseAndBoundToIP(t *testing.T) {
	now := time.Now()
	gate := newLoginGate()
	const ip = "192.0.2.5"
	id, img, ok := gate.issue(ip, now)
	if !ok || !strings.HasPrefix(img, "data:image/png;base64,") {
		t.Fatal("missing image")
	}
	answer := gate.challenges[id].answer
	if len(answer) != 5 || gate.verify("192.0.2.4", id, answer, now) {
		t.Fatal("ip binding")
	}
	if !gate.verify(ip, id, answer, now) || gate.verify(ip, id, answer, now) {
		t.Fatal("replay")
	}
	id, _, _ = gate.issue(ip, now)
	answer = gate.challenges[id].answer
	if gate.verify(ip, id, "bad", now) || gate.verify(ip, id, answer, now) {
		t.Fatal("incorrect guess not consumed")
	}
	id, _, _ = gate.issue(ip, now)
	if gate.verify(ip, id, gate.challenges[id].answer, now.Add(captchaTTL)) {
		t.Fatal("expired answer accepted")
	}
}

func TestLoginBanAndAdminRelease(t *testing.T) {
	s := store.New()
	const password = "sample-password"
	admin, err := s.SaveUser("", "", store.UserInput{Username: "admin", Password: password, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveUser(admin.ID, "", store.UserInput{Username: "staff", Password: password, Scopes: []string{"settings"}}); err != nil {
		t.Fatal(err)
	}
	adminToken, _, _ := s.Login("admin", password)
	staffToken, _, _ := s.Login("staff", password)
	gate := newLoginGate()
	router := newRouter(s, log.New(io.Discard, "", 0), "", nil, nil, nil, nil, gate)
	call := func(path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.RemoteAddr = "[::ffff:192.0.2.6]:8443"
		req.Header.Set("X-Forwarded-For", "203.0.113.99")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s = %d, want %d", path, res.Code, want)
		}
		return res
	}
	var challenge struct{ ID, Image string }
	issue := func() string {
		t.Helper()
		res := call("auth/captcha", "", "", 200)
		if json.Unmarshal(res.Body.Bytes(), &challenge) != nil || !strings.HasPrefix(challenge.Image, "data:image/png;base64,") {
			t.Fatal("captcha response")
		}
		return fmt.Sprintf(`{"username":"admin","password":"%s","captchaId":"%s","captcha":"%s"}`, password, challenge.ID, gate.challenges[challenge.ID].answer)
	}
	good := issue()
	call("auth/login", good, "", 200)
	call("auth/login", good, "", 400)
	for range store.LoginFailureLimit - 2 {
		call("auth/login", "{}", "", 400)
	}
	denied := call("auth/login", "{}", "", 429)
	if denied.Header().Get("Retry-After") == "" {
		t.Fatal("missing retry delay")
	}
	call("auth/captcha", "", "", 429)
	call("auth/login", good, "", 429)
	call("security/login-risks", "", staffToken, 403)
	data := call("security/login-risks", "", adminToken, 200).Body.Bytes()
	if !bytes.Contains(data, []byte("192.0.2.6")) || bytes.Contains(data, []byte(password)) || bytes.Contains(data, []byte("203.0.113.99")) {
		t.Fatal("incorrect security record")
	}
	const unban = `{"ip":"192.0.2.6"}`
	call("security/unban", unban, staffToken, 403)
	call("security/unban", unban, adminToken, 204)
	call("auth/login", issue(), "", 200)
}
