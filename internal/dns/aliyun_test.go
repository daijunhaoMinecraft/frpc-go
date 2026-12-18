package dns

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAliyunSignature(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://alidns.aliyuncs.com/?PageNumber=1&PageSize=100", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("x-acs-action", "DescribeDomains")
	req.Header.Set("x-acs-version", "2015-01-09")
	req.Header.Set("x-acs-date", "2026-12-01T00:00:00Z")
	req.Header.Set("x-acs-signature-nonce", "ali-test")
	a := aliyun{client{id: "test-id", secret: "unit-test"}}
	a.sign(req)
	const expected = "ACS3-HMAC-SHA256 Credential=test-id,SignedHeaders=host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version,Signature=86ac9f4f1e5890fae824022552cd5e409fa9b3328fad1b38ef0aa97788b3c181"
	if req.Header.Get("Authorization") != expected {
		t.Fatal("incorrect ACS3 signature")
	}
}

type aliyunTransport func(*http.Request) string

func (reply aliyunTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply(req)))}, nil
}

func mockAliyun(t *testing.T, kind string, reply aliyunTransport) aliyun {
	host, version := "alidns.aliyuncs.com", "2015-01-09"
	if kind == "esa" {
		host, version = "esa.cn-hangzhou.aliyuncs.com", "2024-09-10"
	}
	return aliyun{client{kind: kind, id: "test-id", secret: "unit-test", http: &http.Client{
		Transport: aliyunTransport(func(req *http.Request) string {
			if req.URL.Scheme != "https" || req.URL.Host != host || req.Header.Get("x-acs-version") != version || req.Header.Get("Authorization") == "" {
				t.Fatal("unexpected endpoint, version or missing signature")
			}
			return reply(req)
		}),
	}}}
}

func TestAliyunDNS(t *testing.T) {
	var actions []string
	a := mockAliyun(t, "aliyun", func(req *http.Request) string {
		query := req.URL.Query()
		action := req.Header.Get("x-acs-action")
		actions = append(actions, action)
		switch action {
		case "DescribeDomains":
			if query.Get("PageNumber") == "1" {
				return `{"RequestId":"x","TotalCount":2,"PageNumber":1,"Domains":{"Domain":[{"DomainId":"abc","DomainName":"EXAMPLE.com."}]}}`
			}
			return `{"RequestId":"x","TotalCount":2,"PageNumber":2,"Domains":{"Domain":[{"DomainId":"def","DomainName":"example.net"}]}}`
		case "DescribeDomainRecords":
			if query.Get("SearchMode") != "COMBINATION" || query.Get("RRKeyWord") != "@" || query.Get("DomainName") != "example.com" {
				t.Fatal("unexpected root domain query")
			}
			return `{"RequestId":"x","TotalCount":3,"PageNumber":1,"DomainRecords":{"Record":[
                {"RR":"@","RecordId":"42","Type":"A","Value":"192.0.2.1","Remark":"frpc-go-test","Line":"default","Status":"ENABLE"},
                {"RR":"@","RecordId":"43","Type":"TXT","Value":"foo"},
                {"RR":"@","RecordId":"44","Type":"A","Line":"telecom"}]}}`
		case "AddDomainRecord":
			if req.Method != "POST" || query.Get("RR") != "www" || query.Get("Value") != "node.example.net" {
				t.Fatal("unexpected new record")
			}
			return `{"RequestId":"x","RecordId":"123"}`
		case "UpdateDomainRecordRemark":
			if query.Get("RecordId") != "123" || query.Get("Remark") != "frpc-go-test" {
				t.Fatal("unexpected record ownership")
			}
			return `{"RequestId":"x"}`
		case "UpdateDomainRecord":
			if query.Get("RecordId") != "123" || query.Get("Value") != "192.0.2.2" {
				t.Fatal("unexpected record update")
			}
			return `{"RequestId":"x","RecordId":"123"}`
		default:
			t.Fatalf("unexpected action: %s", action)
			return ""
		}
	})
	zones, err := a.zones(t.Context())
	if err != nil || len(zones) != 2 || zones[0].Name != "example.com" || zones[1].ID != "def" {
		t.Fatalf("zones %v: %v", zones, err)
	}
	z := zones[0]
	records, err := a.records(t.Context(), z, z.Name)
	if err != nil || len(records) != 3 || records[0].Comment != "frpc-go-test" || records[0].Conflict || records[1].Type != "TXT" || !records[2].Conflict {
		t.Fatalf("records %v: %v", records, err)
	}
	r := record{Name: "www.example.com", Type: "CNAME", Content: "node.example.net", Comment: "frpc-go-test"}
	if err := a.write(t.Context(), z, r); err != nil {
		t.Fatal(err)
	}
	r.ID, r.Type, r.Content = "123", "A", "192.0.2.2"
	if err := a.write(t.Context(), z, r); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions[3:], ",") != "AddDomainRecord,UpdateDomainRecordRemark,UpdateDomainRecord" {
		t.Fatal(actions)
	}
}

func TestAliyunESA(t *testing.T) {
	a := mockAliyun(t, "esa", func(req *http.Request) string {
		query := req.URL.Query()
		switch action := req.Header.Get("x-acs-action"); action {
		case "ListSites":
			return `{"RequestId":"x","TotalCount":1,"PageNumber":1,"Sites":[{"SiteId":9007199254740993,"SiteName":"example.com"}]}`
		case "ListRecords":
			if query.Get("SiteId") != "9007199254740993" || query.Get("RecordMatchType") != "exact" || query.Get("RecordName") != "web.example.com" {
				t.Fatal("wrong query for ESA")
			}
			return `{"RequestId":"x","TotalCount":3,"PageNumber":1,"Records":[
                {"RecordName":"web.example.com","RecordId":9,"RecordType":"A/AAAA","Data":{"Value":"192.0.2.1"},"Comment":"frpc-go-test","Proxied":true},
                {"RecordName":"web.example.com","RecordId":10,"RecordType":"A/AAAA","Data":{"Value":"192.0.2.1,192.0.2.2"}},
                {"RecordName":"web.example.com","RecordId":11,"RecordType":"CNAME","RecordSourceType":"LB"}]}`
		case "CreateRecord":
			if req.Method != "POST" || query.Get("SiteId") != "9007199254740993" || query.Get("RecordName") != "web.example.com" || query.Get("Comment") != "frpc-go-test" || query.Get("Data") != `{"Value":"192.0.2.1"}` || query.Get("Type") != "A/AAAA" || query.Get("Proxied") != "true" || query.Get("BizName") != "web" {
				t.Fatal("wrong ESA create payload")
			}
			return `{"RequestId":"x","RecordId":9}`
		case "UpdateRecord":
			if req.Method != "POST" || query.Has("SiteId") || query.Get("RecordId") != "9" || query.Get("Type") != "CNAME" || query.Get("SourceType") != "Domain" || query.Get("Data") != `{"Value":"node.example.net"}` || query.Get("Proxied") != "false" || query.Has("BizName") {
				t.Fatal("wrong ESA update payload")
			}
			return `{"RequestId":"x"}`
		default:
			t.Fatalf("unexpected action %s", action)
			return ""
		}
	})
	zones, err := a.zones(t.Context())
	if err != nil || len(zones) != 1 || zones[0].ID != "9007199254740993" {
		t.Fatalf("zones %v: %v", zones, err)
	}
	z := zones[0]
	records, err := a.records(t.Context(), z, "web.example.com")
	if err != nil || len(records) != 3 || records[0].Type != "A" || !records[0].Proxied || records[0].Conflict || !records[1].Conflict || !records[2].Conflict {
		t.Fatalf("records %v: %v", records, err)
	}
	r := records[0]
	r.ID = ""
	if err := a.write(t.Context(), z, r); err != nil {
		t.Fatal(err)
	}
	r.ID, r.Type, r.Content, r.Proxied = "9", "CNAME", "node.example.net", false
	if err := a.write(t.Context(), z, r); err != nil {
		t.Fatal(err)
	}
	r.Type = "AAAA"
	if err := a.write(t.Context(), z, r); err == nil {
		t.Fatal("accepted IPv6-only ESA target")
	}
}

func TestAliyunESAApex(t *testing.T) {
	a := mockAliyun(t, "esa", func(req *http.Request) string {
		switch req.Header.Get("x-acs-action") {
		case "GetSite":
			return `{"RequestId":"x","SiteModel":{"SiteId":456,"SiteName":"example.com"}}`
		case "ListRecords":
			return `{"RequestId":"x","TotalCount":2,"PageNumber":1,"Records":[
                {"RecordName":"@","RecordId":11,"RecordType":"TXT","Data":{"Value":"root"}},
                {"RecordName":"sub.example.com","RecordId":12,"RecordType":"CNAME"}]}`
		case "CreateRecord":
			if req.URL.Query().Get("RecordName") != "@" || req.URL.Query().Get("HostPolicy") != "follow_hostname" {
				t.Fatal("unexpected ESA apex or proxied CNAME Host policy")
			}
			return `{"RequestId":"x","RecordId":13}`
		default:
			t.Fatal("unexpected action")
			return ""
		}
	})
	z := zone{ID: "456", Name: "example.com"}
	records, err := a.records(t.Context(), z, z.Name)
	if err != nil || len(records) != 1 || records[0].Name != z.Name || records[0].Type != "TXT" {
		t.Fatalf("apex records %v: %v", records, err)
	}
	if _, err := a.records(t.Context(), zone{ID: "456", Name: "example.net"}, "example.net"); err == nil {
		t.Fatal("accepted a mismatched ESA site")
	}
	if err := a.write(t.Context(), z, record{Name: z.Name, Type: "CNAME", Content: "node.example.net", Proxied: true, Comment: "frpc-go-test"}); err != nil {
		t.Fatal(err)
	}
}

func TestAliyunIncompleteResponses(t *testing.T) {
	a := mockAliyun(t, "aliyun", func(req *http.Request) string {
		switch req.Header.Get("x-acs-action") {
		case "DescribeDomains":
			return `{"RequestId":"x","PageNumber":1,"TotalCount":1,"Domains":{}}`
		case "AddDomainRecord":
			return `{"RequestId":"x","RecordId":"123"}`
		default:
			return `{"RequestId":"x","Code":"Forbidden","Message":"secret-value"}`
		}
	})
	if _, err := a.zones(t.Context()); err == nil {
		t.Fatal("accepted incomplete pagination")
	}
	r := record{Name: "www.example.com", Type: "A", Content: "192.0.2.1", Comment: "frpc-go-test"}
	if err := a.write(t.Context(), zone{Name: "example.com"}, r); err == nil || !strings.Contains(err.Error(), r.Comment) || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("unexpected result after remark failure: %v", err)
	}
}

func TestAliyunAllAndDelete(t *testing.T) {
	a := mockAliyun(t, "aliyun", func(req *http.Request) string {
		query := req.URL.Query()
		switch action := req.Header.Get("x-acs-action"); action {
		case "DescribeDomainRecords":
			if query.Get("DomainName") != "example.com" || query.Get("RRKeyWord") != "" {
				t.Fatal("unexpected list-all query")
			}
			return `{"RequestId":"x","TotalCount":2,"PageNumber":1,"DomainRecords":{"Record":[
				{"RR":"www","RecordId":"41","Type":"A","Value":"192.0.2.1","Line":"default","Status":"ENABLE"},
				{"RR":"@","RecordId":"42","Type":"TXT","Value":"verification"}
			]}}`
		case "DeleteDomainRecord":
			if query.Get("RecordId") != "41" {
				t.Fatal("unexpected delete record ID")
			}
			return `{"RequestId":"x"}`
		default:
			t.Fatalf("unexpected action: %s", action)
			return ""
		}
	})
	z := zone{ID: "zone1", Name: "example.com"}
	records, err := a.all(t.Context(), z)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "www.example.com" || records[1].Name != "example.com" || records[1].Content != "verification" {
		t.Fatalf("all records = %+v", records)
	}
	if err := a.delete(t.Context(), z, records[0]); err != nil {
		t.Fatal(err)
	}
}

func TestAliyunESAAllAndDelete(t *testing.T) {
	a := mockAliyun(t, "esa", func(req *http.Request) string {
		query := req.URL.Query()
		switch action := req.Header.Get("x-acs-action"); action {
		case "ListRecords":
			if query.Get("SiteId") != "9007199254740993" || query.Has("RecordName") {
				t.Fatal("unexpected ESA list-all query")
			}
			return `{"RequestId":"x","TotalCount":2,"PageNumber":1,"Records":[
				{"RecordName":"www.example.com","RecordId":91,"RecordType":"A/AAAA","Data":{"Value":"192.0.2.1"}},
				{"RecordName":"@","RecordId":92,"RecordType":"TXT","Data":{"Value":"root"}}
			]}`
		case "DeleteRecord":
			if query.Get("RecordId") != "91" {
				t.Fatal("unexpected ESA delete record ID")
			}
			return `{"RequestId":"x"}`
		default:
			t.Fatalf("unexpected action: %s", action)
			return ""
		}
	})
	z := zone{ID: "9007199254740993", Name: "example.com"}
	records, err := a.all(t.Context(), z)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Name != "www.example.com" || records[1].Name != "example.com" {
		t.Fatalf("ESA records = %+v", records)
	}
	if err := a.delete(t.Context(), z, records[0]); err != nil {
		t.Fatal(err)
	}
}
