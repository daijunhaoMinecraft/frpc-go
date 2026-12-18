package rules

import (
	"context"
	"io"
	"log"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

type testNodeSource struct {
	nodes []provider.NodeWithProvider
	calls int
}

func (s *testNodeSource) RuleNodes(context.Context, string) ([]provider.NodeWithProvider, error) {
	s.calls++
	return s.nodes, nil
}

func TestRefreshDueUsesRuleCron(t *testing.T) {
	ctx := context.Background()
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	source := &testNodeSource{}
	service := New(data, source, log.New(io.Discard, "", 0))
	rule, err := service.Create(ctx, model.CreateRuleRequest{
		Name: "dynamic", Cron: "0 0 */2 * * *", Strategy: model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Pattern: "^HK"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, model.CreateRuleRequest{
		Name: "manual", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{ProviderID: "account", NodeID: "1", NodeName: "fixed"}},
	}); err != nil {
		t.Fatal(err)
	}
	source.nodes = []provider.NodeWithProvider{{
		ProviderID: "account", Node: provider.Node{ID: "2", Name: "hk-new"},
	}}
	retryAfter := make(map[string]time.Time)
	due := NextRefresh(rule, *rule.NodesRefreshedAt)
	if due.IsZero() {
		t.Fatal("cron schedule should produce a next refresh time")
	}
	service.refreshDue(ctx, due.Add(-time.Second), retryAfter)
	if source.calls != 1 {
		t.Fatalf("unexpected provider fetch before due time: %d", source.calls)
	}
	service.refreshDue(ctx, due, retryAfter)
	updated, _ := data.RuleByID(rule.ID)
	if source.calls != 2 || len(updated.Nodes) != 1 || updated.Nodes[0].NodeName != "hk-new" {
		t.Fatalf("scheduled refresh returned %+v after %d fetches", updated.Nodes, source.calls)
	}
}

func TestRefreshDoesNotOverwriteEditedRule(t *testing.T) {
	ctx := context.Background()
	data := store.New()
	if _, err := data.UpsertProvider(model.Provider{ID: "account", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	source := &testNodeSource{nodes: []provider.NodeWithProvider{
		{ProviderID: "account", Node: provider.Node{ID: "1", Name: "HK"}},
		{ProviderID: "account", Node: provider.Node{ID: "2", Name: "JP"}},
	}}
	service := New(data, source, log.New(io.Discard, "", 0))
	input := model.CreateRuleRequest{
		Name: "dynamic", Cron: "@daily", Strategy: model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Pattern: "HK"},
	}
	old, err := service.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Cron = "@every 30s"
	input.NodeSelector = &model.RuleNodeSelector{Pattern: "JP"}
	if _, err := service.Update(ctx, old.ID, input); err != nil {
		t.Fatal(err)
	}
	if _, err := service.refresh(ctx, old); err != nil {
		t.Fatal(err)
	}
	rule, _ := data.RuleByID(old.ID)
	if len(rule.Nodes) != 1 || rule.Nodes[0].NodeID != "2" {
		t.Fatalf("stale refresh overwrote edited node pool: %+v", rule.Nodes)
	}
}
