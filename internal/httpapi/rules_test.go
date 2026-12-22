package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/store"
	"frpc-go/internal/telemetry"
	"frpc-go/internal/tunnels"
)

type ruleNodeAdapter struct {
	provider.Adapter
	nodes    map[string][]provider.Node
	failedID string
	calls    []string
}

func (a *ruleNodeAdapter) Kind() string { return "test" }

func (a *ruleNodeAdapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{Nodes: true, NodeOptimization: true}
}

func (a *ruleNodeAdapter) Nodes(_ context.Context, id string) ([]provider.Node, error) {
	a.calls = append(a.calls, id)
	if id == a.failedID {
		return nil, errors.New("upstream unavailable")
	}
	return a.nodes[id], nil
}

func TestRegexRuleRefresh(t *testing.T) {
	data := store.New()
	for _, id := range []string{"a", "b"} {
		if _, err := data.UpsertProvider(model.Provider{ID: id, Name: id, Kind: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	adapter := &ruleNodeAdapter{nodes: map[string][]provider.Node{
		"a": {
			{ID: "1", Name: "hk-old", Status: "online"},
			{ID: "2", Name: "HK-offline", Status: "offline"},
			{ID: "3", Name: "JP", Status: "online"},
		},
		"b": {{ID: "1", Name: "HK-backup", Status: "online"}},
	}}
	manager := provider.NewManager(data)
	manager.Register(adapter)
	logger := log.New(io.Discard, "", 0)
	server := adminServer(t, data, New(data, logger, "", manager, rules.New(data, manager, logger), tunnels.New(data, manager, logger), telemetry.New(data, manager)))
	call := func(path, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("%s returned %d, want %d: %s", path, response.Code, status, response.Body)
		}
		return response.Body.Bytes()
	}
	readRule := func(body []byte) model.Rule {
		t.Helper()
		var rule model.Rule
		if err := json.Unmarshal(body, &rule); err != nil {
			t.Fatal(err)
		}
		return rule
	}
	checkNodes := func(rule model.Rule, want ...string) {
		t.Helper()
		var names []string
		for _, node := range rule.Nodes {
			names = append(names, node.NodeName)
		}
		slices.Sort(names)
		slices.Sort(want)
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("rule nodes = %v, want %v", names, want)
		}
	}

	preview := call("/api/rules/node-preview", `{"pattern":"^HK","names":["hk-old","JP"]}`, http.StatusOK)
	if string(preview) != `["hk-old"]` {
		t.Fatalf("unexpected preview: %s", preview)
	}
	call("/api/rules", `{"name":"invalid","cron":"0 0 * * * *","strategy":"speed","nodeSelector":{"pattern":"["}}`, http.StatusBadRequest)
	if len(adapter.calls) != 0 {
		t.Fatalf("preview and invalid rules should not fetch provider nodes: %v", adapter.calls)
	}

	created := readRule(call("/api/rules", `{"name":"regex","cron":"0 0 * * * *","strategy":"speed","nodeSelector":{"pattern":"^HK","onlineOnly":true}}`, http.StatusCreated))
	if created.NodeSelector == nil || created.NodeSelector.Pattern != "^HK" || created.NodesRefreshedAt == nil {
		t.Fatalf("regex configuration was not saved: %+v", created)
	}
	checkNodes(created, "hk-old", "HK-backup")
	slices.Sort(adapter.calls)
	if !reflect.DeepEqual(adapter.calls, []string{"a", "b"}) {
		t.Fatalf("creation fetches = %v, want one fetch per account", adapter.calls)
	}

	path := "/api/rules/" + created.ID + "/refresh-nodes"
	adapter.nodes["a"] = []provider.Node{{ID: "4", Name: "hk-new", Status: "online"}}
	adapter.failedID = "b"
	call(path, "", http.StatusBadGateway)
	unchanged, _ := data.RuleByID(created.ID)
	checkNodes(unchanged, "hk-old", "HK-backup")
	if !unchanged.NodesRefreshedAt.Equal(*created.NodesRefreshedAt) {
		t.Fatal("failed refresh changed the last successful refresh time")
	}

	adapter.failedID = ""
	adapter.nodes["b"] = nil
	checkNodes(readRule(call(path, "", http.StatusOK)), "hk-new")
	adapter.nodes["a"] = nil
	empty := readRule(call(path, "", http.StatusOK))
	if empty.Nodes == nil || len(empty.Nodes) > 0 {
		t.Fatalf("expected an empty JSON array after successful refresh, got %+v", empty.Nodes)
	}

	adapter.calls = nil
	scoped := readRule(call("/api/rules", `{"name":"account","cron":"0 0 * * * *","strategy":"speed","nodeSelector":{"pattern":"HK","providerId":"b"}}`, http.StatusCreated))
	if len(scoped.Nodes) != 0 || !reflect.DeepEqual(adapter.calls, []string{"b"}) {
		t.Fatalf("unexpected account-scoped selection: %+v, fetches %v", scoped.Nodes, adapter.calls)
	}
	adapter.nodes["a"] = []provider.Node{{ID: "1", Name: "shared"}}
	adapter.nodes["b"] = []provider.Node{{ID: "1", Name: "shared"}}
	adapter.calls = nil
	multi := readRule(call("/api/rules", `{"name":"multi","cron":"@every 1m","strategy":"speed","nodeSelector":{"providerIds":["a"," b ","a"]}}`, http.StatusCreated))
	if !slices.Equal(adapter.calls, []string{"a", "b"}) || len(multi.Nodes) != 2 ||
		!slices.Equal(multi.NodeSelector.ProviderIDs, []string{"a", "b"}) || multi.Nodes[0].ProviderKind != "test" {
		t.Fatalf("多账户应去重请求、保留各自的部署资格 %+v %v", multi, adapter.calls)
	}
	manual := readRule(call("/api/rules", `{"name":"manual","cron":"0 0 * * * *","strategy":"speed","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusCreated))
	call("/api/rules/"+manual.ID+"/refresh-nodes", "", http.StatusBadRequest)
	checkNodes(manual, "fixed")

	random := readRule(call("/api/rules", `{"name":"random","cron":"@every 30s","strategy":"random","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusCreated))
	if random.Strategy != model.RuleStrategyRandom || random.SpeedProbe != model.DefaultRuleSpeedProbe {
		t.Fatalf("random rule = %+v", random)
	}
	ping := readRule(call("/api/rules", `{"name":"ping","cron":"@every 30s","strategy":"speed","speedProbe":"ping","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusCreated))
	if ping.Strategy != model.RuleStrategySpeed || ping.SpeedProbe != model.RuleSpeedProbePing {
		t.Fatalf("ping speed rule = %+v", ping)
	}
	call("/api/rules", `{"name":"legacy","cron":"@every 30s","strategy":"availability","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusBadRequest)

	triggers := readRule(call("/api/rules", `{"name":"triggers","scheduleEnabled":false,"cron":"0 0 5 * * *","livenessEnabled":true,"livenessCron":"@every 2m","strategy":"speed","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusCreated))
	if triggers.ScheduleEnabled || !triggers.LivenessEnabled || triggers.LivenessCron != "@every 2m" {
		t.Fatalf("rule triggers = %+v", triggers)
	}
	defaultSchedule := readRule(call("/api/rules", `{"name":"default-schedule","cron":"0 0 5 * * *","strategy":"speed","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusCreated))
	if !defaultSchedule.ScheduleEnabled || defaultSchedule.LivenessEnabled {
		t.Fatalf("default rule triggers = %+v", defaultSchedule)
	}
	call("/api/rules", `{"name":"bad-liveness","scheduleEnabled":false,"livenessEnabled":true,"livenessCron":"@every 5s","strategy":"speed","nodes":[{"providerId":"a","nodeId":"1","nodeName":"fixed"}]}`, http.StatusBadRequest)
}
