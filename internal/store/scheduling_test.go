package store

import (
	"slices"
	"testing"

	"frpc-go/internal/model"
)

func TestSchedulingPreferencesAndAccountScope(t *testing.T) {
	data, path := openTestStore(t)
	if !data.Settings().PreferPremiumNodes {
		t.Fatal("高级节点优先应默认开启")
	}
	off := false
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{PreferPremiumNodes: &off}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c"} {
		seedProvider(t, data, id)
	}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "multi", Cron: "@every 1m", Strategy: "speed",
		NodeSelector: &model.RuleNodeSelector{ProviderIDs: []string{"a", "b"}, Pattern: "hk"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rule.NodeSelector.ProviderIDs[0] = "c"
	if err := data.DeleteProvider("a"); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	saved, ok := next.RuleByID(rule.ID)
	if !ok || next.Settings().PreferPremiumNodes || !slices.Equal(saved.NodeSelector.ProviderIDs, []string{"b"}) ||
		saved.NodeSelector.IncludesProvider("c") || !saved.NodeSelector.IncludesProvider("b") {
		t.Fatalf("优先设置或剩余账户错误 %+v %+v", next.Settings(), saved.NodeSelector)
	}
}

func TestSelectionHistoryResolvesLegacyProviderKinds(t *testing.T) {
	data, path := openTestStore(t)
	seedProvider(t, data, "a")
	seedProvider(t, data, "b")
	saved, err := data.SaveSelection(model.SelectionRecord{Probes: []model.SelectionProbe{
		{ProviderID: "a", NodeID: "1"},
		{ProviderID: "b", NodeID: "1"},
		{ProviderKind: "other", ProviderID: "c", NodeID: "1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	record, ok := reopened.SelectionByID(saved.ID)
	if !ok || len(record.Probes) != 3 || record.Probes[0].ProviderKind != "test" ||
		record.Probes[2].ProviderKind != "other" || reopened.SelectionSummaries()[0].ProbeCount != 2 {
		t.Fatalf("旧记录应按服务商去重计数并完整保留账户明细 %+v", record)
	}
}
