package dns

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type podTransport func(*http.Request) string

func (reply podTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(reply(req)))}, nil
}

func mockPod(kind string, reply podTransport) dnspod {
	return dnspod{client{kind: kind, id: "42", secret: "sample-key", http: &http.Client{Transport: reply}}}
}

func TestDNSPodTC3Signature(t *testing.T) {
	p := mockPod("tencent", nil)
	req, err := http.NewRequest(http.MethodPost, "https://dnspod.tencentcloudapi.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 以 UTC+8 的凌晨时间确认签名日期按 UTC 取值。期望值通过独立的 crypto 实现计算。
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("UTC+8", 8*60*60))
	p.sign(req, "DescribeDomainList", []byte(`{"Limit":100,"Offset":0}`), now)
	const want = "TC3-HMAC-SHA256 Credential=42/2026-01-01/dnspod/tc3_request, SignedHeaders=content-type;host;x-tc-action, Signature=441313e18617700d018e5c9fbed4b63548579f812cff38b9b4f53a5c40d06d63"
	if req.Header.Get("Authorization") != want || req.Header.Get("X-TC-Timestamp") != "1767294245" {
		t.Fatal("incorrect TC3 signature or timestamp")
	}
}

func TestDNSPodTencent(t *testing.T) {
	var actions []string
	p := mockPod("tencent", func(req *http.Request) string {
		if req.Method != "POST" || req.URL.String() != "https://dnspod.tencentcloudapi.com/" || req.Header.Get("X-TC-Version") != "2021-03-23" || req.Header.Get("Authorization") == "" {
			t.Fatal("unexpected Tencent endpoint or headers")
		}
		var params map[string]any
		if err := json.NewDecoder(req.Body).Decode(&params); err != nil {
			t.Fatal(err)
		}
		action := req.Header.Get("X-TC-Action")
		actions = append(actions, action)
		switch action {
		case "DescribeDomainList":
			if params["Offset"] == float64(1) {
				return `{"Response":{"DomainCountInfo":{"DomainTotal":2},"DomainList":[{"DomainId":20,"Name":"example.net"}]}}`
			}
			return `{"Response":{"DomainCountInfo":{"DomainTotal":2},"DomainList":[{"DomainId":10,"Name":"Example.COM."}]}}`
		case "DescribeRecordList":
			if params["Domain"] != "example.com" || params["SubDomain"] != "app.dev" || params["ErrorOnEmpty"] != "no" {
				t.Fatal("expected exact nested record name")
			}
			return `{"Response":{"RecordCountInfo":{"TotalCount":4},"RecordList":[
				{"RecordId":21,"Name":"app.dev","Type":"A","LineId":"0","Status":"ENABLE","Remark":"frpc-go:test","Value":"192.0.2.1"},
				{"RecordId":22,"Name":"app.dev","Type":"A","LineId":"10=0"},
				{"RecordId":23,"Name":"app.dev","Type":"A","LineId":"0","Status":"DISABLE"},
				{"RecordId":24,"Name":"app","Type":"A","LineId":"0"}]}}`
		case "CreateRecord", "ModifyRecord":
			if params["Domain"] != "example.com" || params["SubDomain"] != "app.dev" || params["Value"] != "node.example.net." || params["RecordLineId"] != "0" || params["Remark"] != "frpc-go:test" {
				t.Fatalf("unexpected params %v", params)
			}
			if action == "CreateRecord" && params["RecordId"] != nil || action == "ModifyRecord" && params["RecordId"] != float64(21) {
				t.Fatal("unexpected record ID")
			}
			return `{"Response":{"RecordId":21}}`
		}
		t.Fatalf("unexpected Tencent action %s", action)
		return ""
	})
	zones, err := p.zones(t.Context())
	if err != nil || len(zones) != 2 || zones[0].Name != "example.com" || zones[1].ID != "20" {
		t.Fatalf("zones: %v, error %v", zones, err)
	}
	records, err := p.records(t.Context(), zones[0], "app.dev.example.com")
	if err != nil || len(records) != 3 || records[0].Comment != "frpc-go:test" || records[0].Conflict || !records[1].Conflict || !records[2].Conflict {
		t.Fatalf("records: %v, error %v", records, err)
	}
	desired := records[0]
	desired.Type, desired.Content = "CNAME", "node.example.net"
	if err := p.write(t.Context(), zones[0], desired); err != nil {
		t.Fatal(err)
	}
	desired.ID = ""
	if err := p.write(t.Context(), zones[0], desired); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions, ",") != "DescribeDomainList,DescribeDomainList,DescribeRecordList,ModifyRecord,CreateRecord" {
		t.Errorf("actions: %v", actions)
	}
}

func TestDNSPodLegacy(t *testing.T) {
	var actions []string
	p := mockPod("dnspod", func(req *http.Request) string {
		if req.Method != "POST" || req.URL.Host != "dnsapi.cn" || req.URL.RawQuery != "" || req.PostFormValue("login_token") != "42,sample-key" {
			t.Fatal("unexpected legacy DNSPod request")
		}
		actions = append(actions, req.URL.Path)
		switch req.URL.Path {
		case "/Domain.List":
			return `{"status":{"code":"1"},"info":{"domain_total":1},"domains":[{"id":10,"name":"example.net"}]}`
		case "/Record.List":
			if req.PostFormValue("sub_domain") != "@" {
				t.Fatal("expected apex record")
			}
			if req.PostFormValue("offset") == "1" {
				return `{"status":{"code":"1"},"info":{"record_total":"2"},"records":[{"id":"5","name":"@","line_id":"0","enabled":"0","type":"A"}]}`
			}
			return `{"status":{"code":"1"},"info":{"record_total":"2"},"records":[{"id":"4","name":"@","line_id":"0","enabled":"1","type":"A","remark":"frpc-go:test"}]}`
		case "/Record.Modify", "/Record.Create":
			if req.PostFormValue("sub_domain") != "@" || req.PostFormValue("record_line_id") != "0" || req.PostFormValue("value") != "2001:db8::1" {
				t.Fatal("incorrect record parameters")
			}
			return `{"status":{"code":1},"record":{"id":"4"}}`
		case "/Record.Remark":
			if req.PostFormValue("record_id") != "4" || req.PostFormValue("remark") != "frpc-go:test" {
				t.Fatal("incorrect record remark")
			}
			return `{"status":{"code":"1"}}`
		}
		t.Fatalf("unexpected DNSPod path %s", req.URL.Path)
		return ""
	})
	zones, err := p.zones(t.Context())
	if err != nil || len(zones) != 1 || zones[0].ID != "10" {
		t.Fatalf("zones: %v, error %v", zones, err)
	}
	records, err := p.records(t.Context(), zones[0], "example.net")
	if err != nil || len(records) != 2 || records[0].Conflict || !records[1].Conflict {
		t.Fatalf("records: %v, error %v", records, err)
	}
	r := records[0]
	r.Type, r.Content = "AAAA", "2001:db8::1"
	if err := p.write(t.Context(), zones[0], r); err != nil {
		t.Fatal(err)
	}
	r.ID = ""
	if err := p.write(t.Context(), zones[0], r); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions, ",") != "/Domain.List,/Record.List,/Record.List,/Record.Modify,/Record.Create,/Record.Remark" {
		t.Errorf("actions: %v", actions)
	}
}

func TestDNSPodErrors(t *testing.T) {
	for _, test := range []struct{ kind, reply string }{
		{"dnspod", `{"status":{"code":"-1","message":"sample-key"}}`},
		{"tencent", `{"Response":{"Error":{"Code":"AuthFailure","Message":"sample-key"}}}`},
		{"tencent", `{"Response":{"RecordCountInfo":{"TotalCount":1},"RecordList":[]}}`},
		{"dnspod", `{"status":{"code":"1"}}`},
	} {
		p := mockPod(test.kind, func(*http.Request) string { return test.reply })
		_, err := p.records(t.Context(), zone{Name: "example.com"}, "app.example.com")
		if err == nil || strings.Contains(err.Error(), "sample-key") {
			t.Error("expected a redacted error for invalid response")
		}
	}
}

func TestDNSPodRemarkFailure(t *testing.T) {
	p := mockPod("dnspod", func(req *http.Request) string {
		switch req.URL.Path {
		case "/Record.Create":
			return `{"status":{"code":"1"},"record":{"id":45}}`
		case "/Record.Remark":
			return `{"status":{"code":"-7","message":"sample-key"}}`
		default:
			t.Fatalf("unexpected call %s", req.URL.Path)
			return ""
		}
	})
	r := record{Name: "app.example.com", Type: "A", Content: "192.0.2.1", Comment: "frpc-go-test"}
	err := p.write(t.Context(), zone{Name: "example.com"}, r)
	if err == nil || !strings.Contains(err.Error(), r.Comment) || strings.Contains(err.Error(), "sample-key") {
		t.Fatal("a failed remark must report partial success and show only the missing ownership marker")
	}
}

func TestDNSPodAllAndDelete(t *testing.T) {
	var actions []string
	p := mockPod("tencent", func(req *http.Request) string {
		var params map[string]any
		if err := json.NewDecoder(req.Body).Decode(&params); err != nil {
			t.Fatal(err)
		}
		action := req.Header.Get("X-TC-Action")
		actions = append(actions, action)
		switch action {
		case "DescribeRecordList":
			if params["Domain"] != "example.com" {
				t.Fatal("unexpected domain")
			}
			if _, exists := params["SubDomain"]; exists {
				t.Fatal("list-all should not filter SubDomain")
			}
			return `{"Response":{"RecordCountInfo":{"TotalCount":3},"RecordList":[
				{"RecordId":31,"Name":"www","Type":"A","LineId":"0","Status":"ENABLE","Value":"192.0.2.1"},
				{"RecordId":32,"Name":"@","Type":"TXT","LineId":"0","Status":"ENABLE","Value":"verification"},
				{"RecordId":33,"Name":"mail","Type":"MX","LineId":"0","Status":"ENABLE","Value":"mx.example.com"}
			]}}`
		case "DeleteRecord":
			if params["Domain"] != "example.com" || params["RecordId"] != float64(31) {
				t.Fatalf("unexpected delete params %v", params)
			}
			return `{"Response":{}}`
		default:
			t.Fatalf("unexpected action %s", action)
			return ""
		}
	})
	z := zone{ID: "10", Name: "example.com"}
	records, err := p.all(t.Context(), z)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[0].Name != "www.example.com" || records[1].Name != "example.com" || records[2].Content != "mx.example.com" {
		t.Fatalf("all records = %+v", records)
	}
	if err := p.delete(t.Context(), z, records[0]); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions, ",") != "DescribeRecordList,DeleteRecord" {
		t.Fatalf("actions = %v", actions)
	}
}

func TestDNSPodLegacyDelete(t *testing.T) {
	p := mockPod("dnspod", func(req *http.Request) string {
		if req.URL.Path != "/Record.Remove" || req.PostFormValue("domain") != "example.com" || req.PostFormValue("record_id") != "7" {
			t.Fatal("unexpected legacy delete request")
		}
		return `{"status":{"code":"1"}}`
	})
	if err := p.delete(t.Context(), zone{Name: "example.com"}, record{ID: "7"}); err != nil {
		t.Fatal(err)
	}
}
