package dns

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

type recordTestTransport func(*http.Request) (int, string)

func (f recordTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := f(req)
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}, nil
}

func useRecordTestTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	original := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = original })
}

func cloudflareTestDomain() model.Domain {
	return model.Domain{
		ID: "dom-1", Provider: "cloudflare", Name: "example.com",
		ZoneID: "0123456789abcdef0123456789abcdef", AutoSwitch: true,
	}
}

func TestCloudflareRecordsListMarksManaged(t *testing.T) {
	zone := "0123456789abcdef0123456789abcdef"
	autoID := strings.Repeat("a", 32)
	manualID := strings.Repeat("b", 32)
	nsID := strings.Repeat("c", 32)
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		if req.Method != http.MethodGet || req.URL.Path != "/client/v4/zones/"+zone+"/dns_records" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		if req.URL.Query().Get("page") != "1" || req.URL.Query().Get("per_page") != "100" {
			t.Fatal("unexpected pagination")
		}
		return http.StatusOK, `{"success":true,"result":[
			{"id":"` + manualID + `","name":"aaa.example.com","type":"CNAME","content":"target.example.com","proxied":true,"comment":""},
			{"id":"` + autoID + `","name":"zzz.example.com","type":"A","content":"192.0.2.1","proxied":false,"comment":"frpc-go:dom-1"},
			{"id":"` + nsID + `","name":"example.com","type":"NS","content":"ns1.example.net","comment":""}
		]}`
	}))

	records, err := ListRecords(t.Context(), cloudflareTestDomain(), model.DNSCredentials{Secret: "token"})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v", records)
	}
	if records[0].Name != "zzz.example.com" || !records[0].Managed || !records[0].Editable {
		t.Fatalf("managed record = %+v", records[0])
	}
	if records[1].Name != "aaa.example.com" || records[1].Managed || !records[1].Proxied || !records[1].Editable {
		t.Fatalf("manual record = %+v", records[1])
	}
}

func TestDeleteManagedRecordRejected(t *testing.T) {
	zone := "0123456789abcdef0123456789abcdef"
	autoID := strings.Repeat("a", 32)
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		if req.Method == http.MethodDelete {
			t.Fatal("managed record must not be deleted")
		}
		if req.Method != http.MethodGet || req.URL.Path != "/client/v4/zones/"+zone+"/dns_records" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		return http.StatusOK, `{"success":true,"result":[{
			"id":"` + autoID + `","name":"app.example.com","type":"A","content":"192.0.2.1",
			"comment":"frpc-go:dom-1"
		}]}`
	}))
	err := DeleteRecord(t.Context(), cloudflareTestDomain(), model.DNSCredentials{Secret: "token"}, autoID)
	var conflict *provider.ConflictError
	if !errors.As(err, &conflict) || !strings.Contains(err.Error(), "隧道管理") {
		t.Fatalf("expected managed delete conflict, got %T %v", err, err)
	}
}

func TestCloudflareRecordsSaveDeleteAndCleanup(t *testing.T) {
	zone := "0123456789abcdef0123456789abcdef"
	autoID := strings.Repeat("a", 32)
	manualID := strings.Repeat("b", 32)
	createdID := strings.Repeat("d", 32)
	deletes := make([]string, 0)
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		base := "/client/v4/zones/" + zone + "/dns_records"
		switch {
		case req.Method == http.MethodGet && req.URL.Path == base:
			if req.URL.Query().Has("name.exact") {
				return http.StatusOK, `{"success":true,"result":[
					{"id":"` + autoID + `","name":"app.example.com","type":"A","content":"192.0.2.1","comment":"frpc-go:dom-1"},
					{"id":"` + manualID + `","name":"app.example.com","type":"A","content":"192.0.2.2","comment":""}
				]}`
			}
			return http.StatusOK, `{"success":true,"result":[
				{"id":"` + manualID + `","name":"www.example.com","type":"A","content":"192.0.2.2","comment":""}
			]}`
		case req.Method == http.MethodGet && req.URL.Path == base+"/"+autoID:
			return http.StatusOK, `{"success":true,"result":{
				"id":"` + autoID + `","name":"app.example.com","type":"A","content":"192.0.2.1","comment":"frpc-go:dom-1"
			}}`
		case req.Method == http.MethodPost && req.URL.Path == base:
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["name"] != "new.example.com" || payload["type"] != "A" || payload["content"] != "198.51.100.2" {
				t.Fatalf("unexpected create payload %v", payload)
			}
			return http.StatusOK, `{"success":true,"result":{
				"id":"` + createdID + `","name":"new.example.com","type":"A","content":"198.51.100.2","proxied":false,"comment":""
			}}`
		case req.Method == http.MethodPatch && req.URL.Path == base+"/"+autoID:
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["comment"] != "frpc-go:dom-1" || payload["content"] != "198.51.100.9" {
				t.Fatalf("update did not preserve ownership comment: %v", payload)
			}
			return http.StatusOK, `{"success":true,"result":{
				"id":"` + autoID + `","name":"app.example.com","type":"A","content":"198.51.100.9","proxied":false,"comment":"frpc-go:dom-1"
			}}`
		case req.Method == http.MethodDelete && strings.HasPrefix(req.URL.Path, base+"/"):
			id := strings.TrimPrefix(req.URL.Path, base+"/")
			deletes = append(deletes, id)
			return http.StatusOK, `{"success":true,"result":{"id":"` + id + `"}}`
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{"success":false}`
		}
	}))

	domain := cloudflareTestDomain()
	creds := model.DNSCredentials{Secret: "token"}
	created, err := SaveRecord(t.Context(), domain, creds, RecordInput{
		Name: "new", Type: "A", Content: "198.51.100.2",
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != createdID || created.Name != "new.example.com" || created.Managed {
		t.Fatalf("created = %+v", created)
	}
	updated, err := SaveRecord(t.Context(), domain, creds, RecordInput{
		Name: "app", Type: "A", Content: "198.51.100.9",
	}, autoID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Managed || updated.Content != "198.51.100.9" {
		t.Fatalf("updated = %+v", updated)
	}
	if err := DeleteRecord(t.Context(), domain, creds, manualID); err != nil {
		t.Fatal(err)
	}
	if err := RemoveManagedRecord(t.Context(), domain, creds, "app.example.com"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(deletes, ",") != manualID+","+autoID {
		t.Fatalf("deleted = %v", deletes)
	}
}

func TestCloudflarePrepareOverwritesExistingRecord(t *testing.T) {
	zone := "0123456789abcdef0123456789abcdef"
	existingID := strings.Repeat("b", 32)
	patched := false
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		base := "/client/v4/zones/" + zone + "/dns_records"
		switch {
		case req.Method == http.MethodGet && req.URL.Path == base:
			if req.URL.Query().Get("name.exact") != "app.example.com" {
				t.Fatalf("unexpected query: %s", req.URL)
			}
			return http.StatusOK, `{"success":true,"result":[
				{"id":"` + existingID + `","name":"app.example.com","type":"A","content":"192.0.2.1","comment":""}
			]}`
		case req.Method == http.MethodPatch && req.URL.Path == base+"/"+existingID:
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["name"] != "app.example.com" || payload["type"] != "A" ||
				payload["content"] != "198.51.100.9" || payload["comment"] != "frpc-go:dom-1" {
				t.Fatalf("unexpected overwrite payload: %v", payload)
			}
			patched = true
			return http.StatusOK, `{"success":true,"result":{"id":"` + existingID + `"}}`
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{"success":false}`
		}
	}))
	apply, err := Prepare(t.Context(), cloudflareTestDomain(), model.DNSCredentials{Secret: "token"}, "", "app.example.com", "198.51.100.9")
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if apply == nil {
		t.Fatal("目标变化时应生成更新操作")
	}
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if !patched {
		t.Fatal("未覆盖已有的同名记录")
	}
}

func TestCloudflarePrepareKeepsMultipleRecordConflict(t *testing.T) {
	zone := "0123456789abcdef0123456789abcdef"
	firstID := strings.Repeat("b", 32)
	secondID := strings.Repeat("c", 32)
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		if req.Method != http.MethodGet || req.URL.Path != "/client/v4/zones/"+zone+"/dns_records" {
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
		}
		return http.StatusOK, `{"success":true,"result":[
			{"id":"` + firstID + `","name":"app.example.com","type":"A","content":"192.0.2.1"},
			{"id":"` + secondID + `","name":"app.example.com","type":"A","content":"192.0.2.2"}
		]}`
	}))
	_, err := Prepare(t.Context(), cloudflareTestDomain(), model.DNSCredentials{Secret: "token"}, "", "app.example.com", "198.51.100.9")
	var conflict *provider.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("多条同名地址记录应返回冲突，实际 %T %v", err, err)
	}
}

func TestGenericPrepareOverwritesExistingRecord(t *testing.T) {
	updated := false
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/v2.1/zones/zone1/recordsets":
			if req.URL.Query().Get("name") != "app.example.com." || req.URL.Query().Get("search_mode") != "equal" {
				t.Fatalf("unexpected query: %s", req.URL)
			}
			return http.StatusOK, `{"recordsets":[
				{"id":"r1","name":"app.example.com.","type":"A","records":["192.0.2.1"],"description":"manual","line":"default_view","status":"ACTIVE"}
			]}`
		case req.Method == http.MethodPut && req.URL.Path == "/v2.1/zones/zone1/recordsets/r1":
			var payload struct {
				Name        string   `json:"name"`
				Records     []string `json:"records"`
				Description string   `json:"description"`
			}
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload.Name != "app.example.com." || len(payload.Records) != 1 ||
				payload.Records[0] != "198.51.100.9" || payload.Description != "frpc-go-dom-1" {
				t.Fatalf("unexpected overwrite payload: %+v", payload)
			}
			updated = true
			return http.StatusOK, `{"id":"r1","status":"PENDING_UPDATE"}`
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{}`
		}
	}))
	domain := model.Domain{
		ID: "dom-1", Provider: "huawei", Name: "example.com", ZoneID: "zone1", AutoSwitch: true,
	}
	apply, err := Prepare(t.Context(), domain, model.DNSCredentials{ID: "ak", Secret: "sk"}, "", "app.example.com", "198.51.100.9")
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if apply == nil {
		t.Fatal("目标变化时应生成更新操作")
	}
	if err := apply(t.Context()); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if !updated {
		t.Fatal("未覆盖已有的同名记录")
	}
}

func TestRecordInputValidation(t *testing.T) {
	domain := cloudflareTestDomain()
	for _, input := range []RecordInput{
		{Name: "app", Type: "TXT", Content: "value"},
		{Name: "app", Type: "A", Content: "2001:db8::1"},
		{Name: "app", Type: "AAAA", Content: "192.0.2.1"},
		{Name: "app", Type: "CNAME", Content: "app.example.com"},
		{Name: "app", Type: "CNAME", Content: "not a host"},
	} {
		if _, err := buildRecord(domain.Provider, domain.Name, input); err == nil {
			t.Fatalf("expected validation error for %+v", input)
		} else {
			var validation *provider.ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("expected ValidationError, got %T %v", err, err)
			}
		}
	}
}

func TestGenericRemoveManagedRecordPreservesManual(t *testing.T) {
	deleted := make([]string, 0)
	useRecordTestTransport(t, recordTestTransport(func(req *http.Request) (int, string) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/v2.1/zones/zone1/recordsets":
			if req.URL.Query().Get("name") != "app.example.com." {
				t.Fatalf("unexpected Huawei query: %s", req.URL)
			}
			return http.StatusOK, `{"recordsets":[
				{"id":"r1","name":"app.example.com.","type":"A","records":["192.0.2.1"],"description":"frpc-go-dom-1"},
				{"id":"r2","name":"app.example.com.","type":"A","records":["192.0.2.2"],"description":"manual"}
			]}`
		case req.Method == http.MethodDelete && strings.HasPrefix(req.URL.Path, "/v2.1/zones/zone1/recordsets/"):
			deleted = append(deleted, strings.TrimPrefix(req.URL.Path, "/v2.1/zones/zone1/recordsets/"))
			return http.StatusOK, `{}`
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL)
			return http.StatusNotFound, `{}`
		}
	}))
	domain := model.Domain{
		ID: "dom-1", Provider: "huawei", Name: "example.com", ZoneID: "zone1",
	}
	if err := RemoveManagedRecord(t.Context(), domain, model.DNSCredentials{ID: "ak", Secret: "sk"}, "app.example.com"); err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 1 || deleted[0] != "r1" {
		t.Fatalf("deleted = %v, want [r1]", deleted)
	}
}
