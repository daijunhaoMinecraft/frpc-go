package httpapi

import (
	"frpc-go/internal/store"
	"frpc-go/internal/update"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpdateEndpoints(t *testing.T) {
	data := store.New()
	router := New(data, log.Default(), "", nil, nil, nil, nil)
	RegisterUpdates(router, update.New("1.0.0", "", data.Settings, log.Default()))
	server := adminServer(t, data, router)
	for _, c := range []struct {
		method, path, body, origin string
		code                       int
	}{
		{"GET", "update", "", "", 200},
		{"POST", "update/install", "{}", "", 400},
		{"POST", "update/install", `{"version":"1.2.0","url":"https://example.com"}`, "", 400},
		{"POST", "update/install", `{"version":"1.2.0"}`, "", 409},
		{"PATCH", "settings", `{"autoUpdate":true}`, "https://evil.example", 403},
		{"POST", "update/check", "{}", "https://evil.example", 403},
		{"POST", "update/check", "{}", "", 202},
		{"POST", "update/check", "{}", "", 409},
	} {
		req := httptest.NewRequest(c.method, "/api/"+c.path, strings.NewReader(c.body))
		req.Header.Set("Origin", c.origin)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Fatalf("%s: %d %s", c.path, rec.Code, rec.Body.String())
		}
	}
	if data.Settings().AutoUpdate {
		t.Fatal("unexpected automatic upgrade")
	}
}
