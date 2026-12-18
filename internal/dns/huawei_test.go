package dns

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHuaweiSignature(t *testing.T) {
	// 官方 API 签名指南示例的请求和时间；使用独立的固定测试密钥计算期望签名。
	const endpoint = "https://service.region.example.com/v1/77b6a44cba5143ab91d13ab9a8ff44fd/vpcs?marker=13551d6b-755d-4757-b956-536f674975c0&limit=2"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := huawei{client{id: "test-id", secret: "test-secret"}}
	h.sign(req, nil, time.Date(2019, 11, 15, 3, 36, 55, 0, time.UTC))
	const expected = "SDK-HMAC-SHA256 Access=test-id, SignedHeaders=content-type;host;x-sdk-date, Signature=746a8cad6059dbcdd891f538e39cc70ff0ab1e5cba73cb29a6892ad6ff1bccd3"
	if req.Header.Get("Authorization") != expected || req.Header.Get("X-Sdk-Date") != "20191115T033655Z" || req.URL.String() != endpoint {
		t.Fatal("unexpected Huawei signature, date or URL")
	}
}

type huaweiTransport func(*http.Request) string

func (reply huaweiTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply(req)))}, nil
}

func mockHuawei(t *testing.T, response huaweiTransport) huawei {
	return huawei{client{kind: "huawei", id: "test-id", secret: "test-secret", http: &http.Client{
		Transport: huaweiTransport(func(req *http.Request) string {
			if req.URL.Scheme != "https" || req.URL.Host != "dns.cn-north-4.myhuaweicloud.com" || req.Header.Get("Authorization") == "" {
				t.Fatal("unexpected endpoint or missing signature")
			}
			return response(req)
		}),
	}}}
}

func TestHuaweiZonesAndRecords(t *testing.T) {
	h := mockHuawei(t, func(req *http.Request) string {
		query := req.URL.Query()
		if req.Method != http.MethodGet {
			t.Fatal("unexpected DNS mutation")
		}
		switch req.URL.Path {
		case "/v2/zones":
			if query.Get("type") != "public" {
				t.Fatal("expected public zones")
			}
			if query.Get("marker") == "zone1" {
				return `{"zones":[{"id":"zone2","name":"example.net."}],"metadata":{"total_count":2}}`
			}
			return `{"zones":[{"id":"zone1","name":"EXAMPLE.com."}],"metadata":{"total_count":2}}`
		case "/v2.1/zones/zone1/recordsets":
			if query.Get("name") != "example.com." || query.Get("search_mode") != "equal" || query.Has("line_id") {
				t.Fatal("expected exact FQDN search across all lines")
			}
			if query.Get("marker") == "r2" {
				return `{"recordsets":[
					{"id":"r3","name":"example.com.","type":"CNAME","records":["Node.example.net."],"description":"frpc-go:42","line":"default_view","status":"ACTIVE"},
					{"id":"r4","name":"example.com.","type":"A","records":["192.0.2.1","192.0.2.2"]},
					{"id":"r5","name":"example.com.","type":"A","line":"other","records":["192.0.2.1"]},
					{"id":"r6","name":"example.com.","type":"AAAA","records":["2001:db8::1"],"status":"DISABLE"},
					{"id":"r7","name":"example.com.","type":"A","alias_target":{"resource_type":"website"}}
				]}`
			}
			return `{"recordsets":[{"id":"r1","name":"example.com.","type":"NS","default":true},{"id":"r2","name":"other.example.com.","type":"A"}],"links":{"next":"https://outside.invalid/"}}`
		default:
			t.Fatalf("unexpected URL %s", req.URL)
			return ""
		}
	})
	zones, err := h.zones(t.Context())
	if err != nil || len(zones) != 2 || zones[0].Name != "example.com" || zones[1].ID != "zone2" {
		t.Fatalf("unexpected zones %v, error %v", zones, err)
	}
	records, err := h.records(t.Context(), zones[0], zones[0].Name)
	if err != nil || len(records) != 5 || records[0].Comment != "frpc-go:42" || records[0].Content != "node.example.net" || records[0].Conflict {
		t.Fatalf("unexpected record sets %v, error %v", records, err)
	}
	for _, r := range records[1:] {
		if !r.Conflict {
			t.Errorf("unsafe record was editable: %v", r)
		}
	}
}

func TestHuaweiWrite(t *testing.T) {
	z := zone{ID: "zone1", Name: "example.com"}
	for _, desired := range []record{
		{Name: "www.example.com", Type: "CNAME", Content: "node.example.net", Comment: "frpc-go:42"},
		{ID: "record1", Name: "www.example.com", Type: "AAAA", Content: "2001:db8::1", Comment: "frpc-go:42"},
	} {
		h := mockHuawei(t, func(req *http.Request) string {
			var body huaweiResource
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Name != desired.Name+"." || body.Description != desired.Comment || body.Type != desired.Type || len(body.Records) != 1 {
				t.Fatalf("unexpected request %v", body)
			}
			const path = "/v2.1/zones/zone1/recordsets"
			if desired.ID == "" {
				if req.Method != http.MethodPost || req.URL.Path != path || body.Line != "default_view" || body.Records[0] != "node.example.net." {
					t.Fatal("invalid create request")
				}
			} else if req.Method != http.MethodPut || req.URL.Path != path+"/record1" || body.Line != "" || body.Records[0] != desired.Content {
				t.Fatal("invalid update request")
			}
			return `{"id":"record1","status":"PENDING_UPDATE"}`
		})
		if err := h.write(t.Context(), z, desired); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHuaweiAllAndDelete(t *testing.T) {
	h := mockHuawei(t, func(req *http.Request) string {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/v2.1/zones/zone1/recordsets":
			if req.URL.Query().Has("name") || req.URL.Query().Has("search_mode") {
				t.Fatal("list-all should not filter record name")
			}
			return `{"recordsets":[
				{"id":"r1","name":"example.com.","type":"NS","default":true},
				{"id":"r2","name":"www.example.com.","type":"A","records":["192.0.2.1"],"line":"default_view","status":"ACTIVE"},
				{"id":"r3","name":"example.com.","type":"TXT","records":["verification"]}
			]}`
		case req.Method == http.MethodDelete && req.URL.Path == "/v2.1/zones/zone1/recordsets/r2":
			return `{}`
		default:
			t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
			return ""
		}
	})
	z := zone{ID: "zone1", Name: "example.com"}
	records, err := h.all(t.Context(), z)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "www.example.com" || records[1].Name != "example.com" || records[1].Content != "verification" {
		t.Fatalf("all records = %+v", records)
	}
	if err := h.delete(t.Context(), z, records[0]); err != nil {
		t.Fatal(err)
	}
}
