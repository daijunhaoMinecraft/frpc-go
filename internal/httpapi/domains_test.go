package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/store"
	"frpc-go/internal/telemetry"
	"frpc-go/internal/tunnels"
)

func domainRequests(t *testing.T, data *store.Store) func(string, string, string, int, any) {
	t.Helper()
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	manager := provider.NewManager(data)
	server := adminServer(t, data, New(data, logger, "", manager, rules.New(data, manager, logger), tunnels.New(data, manager, logger), telemetry.New(data, manager)))
	return func(method, path, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		for _, marker := range []string{"private-test-", "8012345679", `"apiToken"`, `"credentialId"`, `"credentialSecret"`} {
			if strings.Contains(response.Body.String(), marker) || strings.Contains(logs.String(), marker) {
				t.Fatalf("%s %s leaked credentials in the response or logs", method, path)
			}
		}
		if response.Code != status {
			t.Fatalf("%s %s got %d, expected %d: %s", method, path, response.Code, status, response.Body)
		}
		if out != nil {
			if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDomainProvidersAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "domains.sqlite")
	data, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	call := domainRequests(t, data)
	var cf model.Domain
	call("POST", "domains", `{"name":"Cloudflare.example.","apiToken":"private-test-cf","dnsProxied":true}`, 201, &cf)
	if cf.Provider != "cloudflare" || !cf.DNSProxied || !cf.AutoSwitch || cf.Name != "cloudflare.example" {
		t.Fatal("legacy Cloudflare defaults or domain normalization changed")
	}
	call("PATCH", "domains/"+cf.ID, `{"apiToken":"private-test-new-cf"}`, 200, nil)
	expected := map[string]model.DNSCredentials{cf.ID: {Secret: "private-test-new-cf"}}
	for _, kind := range []string{"aliyun", "tencent", "dnspod", "huawei", "esa"} {
		id := "private-test-id-" + kind
		if kind == "dnspod" {
			id = "8012345679"
		}
		name := kind + ".example"
		input := model.CreateDomainRequest{
			Provider: kind, Name: name, CredentialID: id, CredentialSecret: "private-test-" + kind,
		}
		if kind == "huawei" {
			input.ZoneID = "2c9eb155587194ec01587224c9f90149"
		}
		if kind == "esa" {
			input.ZoneID, input.DNSProxied = "1234567", true
		}
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var d model.Domain
		call("POST", "domains", string(body), 201, &d)
		if d.ID == "" || d.Provider != kind || d.Name != name || !d.AutoSwitch || d.DNSProxied != input.DNSProxied || d.ZoneID != input.ZoneID {
			t.Fatalf("incorrect %s settings", kind)
		}
		call("POST", "domains", string(body), 409, nil)
		resource := "domains/" + d.ID
		call("PATCH", resource, `{"autoSwitch":false}`, 200, nil)
		saved, creds, found := data.DomainDNSConfig(d.ID)
		if !found || saved.AutoSwitch || creds.ID != id || creds.Secret != input.CredentialSecret {
			t.Fatalf("settings-only update changed credentials for %s", kind)
		}
		call("PATCH", resource, `{"credentialId":"`+id+`","credentialSecret":"private-test-rotated-`+kind+`"}`, 200, nil)
		expected[d.ID] = model.DNSCredentials{ID: id, Secret: "private-test-rotated-" + kind}
		var detail model.Domain
		call("GET", resource, "", 200, &detail)
		if detail.Provider != kind || detail.Name != name || detail.AutoSwitch {
			t.Fatalf("invalid %s detail", kind)
		}
		var tunnel model.Tunnel
		call("POST", "tunnels", `{"protocol":"http","localIp":"127.0.0.1","localPort":8080,"name":"`+kind+`","domainId":"`+d.ID+`","subdomain":"app"}`, 201, &tunnel)
		if tunnel.DomainID != d.ID || tunnel.Hostname != "app."+name {
			t.Fatalf("incorrect HTTP tunnel binding for %s", kind)
		}
		call("DELETE", resource, "", 409, nil)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}

	// 旧配置没有 provider 字段，独立凭据列为原始 Token 字节。
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`INSERT INTO records (kind,id,payload,secret) VALUES ('domain','legacy',?,?)`,
		[]byte(`{"id":"legacy","name":"legacy.example","autoSwitch":true}`), []byte("private-test-legacy"))
	if err != nil {
		t.Fatal(err)
	}
	expected["legacy"] = model.DNSCredentials{Secret: "private-test-legacy"}
	var leaked int
	if err := db.QueryRow(`SELECT count(*) FROM records WHERE CAST(payload AS TEXT) LIKE '%private-test-%' OR CAST(payload AS TEXT) LIKE '%8012345679%'`).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("unexpected credentials in ordinary SQLite payloads: %d, %v", leaked, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	opened, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	call = domainRequests(t, opened)
	var items []model.Domain
	call("GET", "domains", "", 200, &items)
	if len(items) != len(expected) {
		t.Fatalf("got %d domains, expected %d", len(items), len(expected))
	}
	for id, want := range expected {
		d, got, ok := opened.DomainDNSConfig(id)
		if !ok || got != want || (id == "legacy" && d.Provider != "cloudflare") {
			t.Fatalf("cannot reload saved credentials for %s", id)
		}
	}
	call("DELETE", "domains/legacy", "", 204, nil)
	call("GET", "domains/legacy", "", 404, nil)
}

type dnsTestTransport func(*http.Request) (*http.Response, error)

func (f dnsTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestDomainCredentialIsolation(t *testing.T) {
	data := store.New()
	call := domainRequests(t, data)
	const zoneID = "2c9eb155587194ec01587224c9f90149"
	var domain model.Domain
	call("POST", "domains", `{"provider":"huawei","name":"example.com","zoneId":"`+zoneID+`","credentialId":"private-test-id","credentialSecret":"private-test-key"}`, 201, &domain)

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	calls := 0
	http.DefaultTransport = dnsTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.Host != "dns.cn-north-4.myhuaweicloud.com" {
			t.Fatal("wrong provider or mutation attempted during read-only checks")
		}
		auth := req.Header.Get("Authorization")
		status := http.StatusOK
		var body string
		switch {
		case strings.Contains(auth, "Access=private-test-override,"):
			status, body = http.StatusForbidden, `{"error":"private-test-override"}`
		case !strings.Contains(auth, "Access=private-test-id,"):
			t.Fatal("request signed with unexpected credentials")
		case req.URL.Path == "/v2/zones":
			body = `{"zones":[{"id":"` + zoneID + `","name":"example.com.","description":"private-test-ignored"}]}`
		case req.URL.Path == "/v2.1/zones/"+zoneID+"/recordsets":
			body = `{"recordsets":[]}`
		default:
			t.Fatal("unexpected DNS request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	for _, body := range []string{
		`{"name":"invalid.example","provider":"unknown"}`,
		`{"name":"invalid.example","provider":"cloudflare","credentialSecret":"private-test-secret"}`,
		`{"name":"invalid.example","provider":"aliyun","apiToken":"private-test-token"}`,
		`{"name":"invalid.example","provider":"huawei","credentialId":"private-test-id"}`,
		`{"name":"invalid.example","provider":"dnspod","credentialId":"not-a-number","credentialSecret":"private-test-key"}`,
		`{"name":"invalid.example","provider":"tencent","credentialId":"private-test-id","credentialSecret":"private-test-key","dnsProxied":true}`,
	} {
		call("POST", "domains", body, 400, nil)
	}
	for _, path := range []string{"domains/zones", "domains/verify"} {
		call("POST", path, `{"domainId":"`+domain.ID+`","provider":"aliyun"}`, 400, nil)
		call("POST", path, `{"domainId":"`+domain.ID+`","apiToken":"private-test-token"}`, 400, nil)
		call("POST", path, `{"domainId":"`+domain.ID+`","credentialId":"private-test-id"}`, 400, nil)
		call("POST", path, `{"domainId":"missing"}`, 404, nil)
	}
	call("PATCH", "domains/"+domain.ID, `{"credentialSecret":"private-test-incomplete","autoSwitch":false}`, 400, nil)
	if calls != 0 {
		t.Fatal("invalid credential input should fail before contacting a provider")
	}

	var zones []struct{ ID, Name string }
	call("POST", "domains/zones", `{"domainId":"`+domain.ID+`"}`, 200, &zones)
	if len(zones) != 1 || zones[0].ID != zoneID || zones[0].Name != domain.Name {
		t.Fatal("unexpected zone list")
	}
	var report struct {
		DomainID string `json:"domainId"`
		Checks   []struct {
			Status string `json:"status"`
		} `json:"checks"`
	}
	call("POST", "domains/verify", `{"domainId":"`+domain.ID+`","credentialId":"private-test-override","credentialSecret":"private-test-override-key"}`, 200, &report)
	if len(report.Checks) == 0 || report.Checks[0].Status != "failed" {
		t.Fatal("invalid temporary credentials should produce a failed check")
	}
	call("POST", "domains/verify", `{"domainId":"`+domain.ID+`"}`, 200, &report)
	if report.DomainID != domain.ID || len(report.Checks) < 2 || report.Checks[0].Status != "ok" || report.Checks[1].Status == "ok" {
		t.Fatal("read-only permission check should verify read access without claiming write access")
	}
	saved, creds, ok := data.DomainDNSConfig(domain.ID)
	if !ok || !saved.AutoSwitch || creds.ID != "private-test-id" || creds.Secret != "private-test-key" || calls != 3 {
		t.Fatal("temporary credentials or invalid edits changed stored settings")
	}
}
