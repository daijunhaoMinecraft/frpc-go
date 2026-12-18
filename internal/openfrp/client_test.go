package openfrp

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNodeListFlexiblePort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"flag": true,
			"msg":  "OK",
			"data": map[string]any{
				"total": 1,
				"list": []any{
					map[string]any{
						"id":           3,
						"name":         "测试节点",
						"hostname":     "node.example.com",
						"port":         12345,
						"classify":     1,
						"status":       200,
						"bandwidth":    50.0,
						"fullyLoaded":  false,
						"needRealname": true,
						"protocolSupport": map[string]bool{
							"tcp": true,
							"udp": true,
						},
					},
				},
			},
		})
	}))
	defer server.Close()

	client := newAPIClient(server.URL, server.URL, "test", log.New(io.Discard, "", 0))
	nodes, _, err := client.getNodeList(context.Background(), "OPENFRPtest")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(nodes))
	}
	if nodes[0].Port != "12345" {
		t.Fatalf("unexpected port: %q", nodes[0].Port)
	}
	if nodes[0].Bandwidth != "50" {
		t.Fatalf("unexpected bandwidth: %q", nodes[0].Bandwidth)
	}
	if len(nodes[0].Protocols) != 2 {
		t.Fatalf("unexpected protocols: %+v", nodes[0].Protocols)
	}
}

func TestProxyDomainBindParsing(t *testing.T) {
	for _, body := range []string{
		`{"domain":"app.example.com"}`,
		`{"domain":["app.example.com"]}`,
		`{"domain":"[\"app.example.com\"]"}`,
		`{"domain_bind":["app.example.com"]}`,
	} {
		var payload proxyPayload
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("解析 %s 失败: %v", body, err)
		}
		if got := payload.domain(); got != "app.example.com" {
			t.Fatalf("解析 %s 得到 %q", body, got)
		}
	}
}
