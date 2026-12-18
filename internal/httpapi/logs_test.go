package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"frpc-go/internal/provider"
)

type logQueryAdapter struct {
	accountAdapter
	queries []provider.LogQuery
}

func (a *logQueryAdapter) Logs(query provider.LogQuery) provider.LogPage {
	a.queries = append(a.queries, query)
	return provider.LogPage{
		Entries: []provider.LogEntry{{Seq: 1, Stream: "stdout", Text: "line"}},
		Counts:  map[string]int{"": 1, "WindowsMstsc": 1},
	}
}

func TestListProcessLogsQueryFilters(t *testing.T) {
	adapter := &logQueryAdapter{accountAdapter: accountAdapter{kind: "test"}}
	_, server := newProviderTestServer(t, adapter)

	response := request(t, server, http.MethodGet, "/api/process/logs?after=7&tunnel=WindowsMstsc")
	if response.Code != http.StatusOK {
		t.Fatalf("按隧道查询日志返回 %d: %s", response.Code, response.Body)
	}
	if len(adapter.queries) != 1 {
		t.Fatalf("查询次数 = %d, want 1", len(adapter.queries))
	}
	query := adapter.queries[0]
	if query.After != 7 || query.Tunnel != "WindowsMstsc" || query.General {
		t.Fatalf("透传查询条件 = %+v", query)
	}
	var page provider.LogPage
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析日志响应失败: %v", err)
	}
	if len(page.Entries) != 1 || page.Counts["WindowsMstsc"] != 1 || page.Counts[""] != 1 {
		t.Fatalf("日志响应 = %+v", page)
	}

	general := request(t, server, http.MethodGet, "/api/process/logs?after=3&general=1")
	if general.Code != http.StatusOK || len(adapter.queries) != 2 {
		t.Fatalf("系统日志查询返回 %d，查询次数 %d", general.Code, len(adapter.queries))
	}
	if q := adapter.queries[1]; q.After != 3 || !q.General || q.Tunnel != "" {
		t.Fatalf("系统日志查询条件 = %+v", q)
	}

	for _, path := range []string{
		"/api/process/logs?tunnel=WindowsMstsc&general=true",
		"/api/process/logs?after=-1",
		"/api/process/logs?general=maybe",
	} {
		bad := request(t, server, http.MethodGet, path)
		if bad.Code != http.StatusBadRequest {
			t.Fatalf("%s 返回 %d, want 400", path, bad.Code)
		}
	}
}
