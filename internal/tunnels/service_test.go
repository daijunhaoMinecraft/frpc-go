package tunnels

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

func TestCheckDueAfterRuleEdit(t *testing.T) {
	data := store.New()
	input := model.CreateRuleRequest{
		Name: "dynamic", Cron: "@monthly", Strategy: model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Regions: []string{"HK"}},
	}
	rule, err := data.CreateRule(input)
	if err != nil {
		t.Fatal(err)
	}
	s := Service{store: data, plan: rule.Plan(), nextCheck: rule.Plan().Next(rule.CreatedAt)}
	input.Cron = "@every 30s"
	updated, err := data.UpdateRule(rule.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	due := updated.UpdatedAt.Truncate(time.Second).Add(30 * time.Second)
	if s.checkDue(rule.ID, due.Add(-time.Second)) || !s.checkDue(rule.ID, due) {
		t.Fatalf("next check after edit = %s, want %s", s.nextCheck, due)
	}
}

func TestPrepareSelectionUsesRulePingCount(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	node := provider.Node{
		ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp"},
		Hostname: "127.0.0.1", Port: strconv.Itoa(listener.Addr().(*net.TCPAddr).Port),
	}
	adapter.nodes = map[string][]provider.Node{"acc-a": {node}}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "ping", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		PingCount: 5,
		NodeSelector: &model.RuleNodeSelector{
			Pattern: "Node", ProviderID: "acc-a", OnlineOnly: true,
		},
	})
	if err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}
	tunnel, ok := data.TunnelByID(tunnelID)
	if !ok {
		t.Fatal("测试隧道不存在")
	}
	plan, err := service.prepareSelection(context.Background(), tunnel, rule, false, model.Domain{})
	if err != nil {
		t.Fatalf("优选失败: %v", err)
	}
	if plan.record.Rounds != 5 {
		t.Fatalf("优选轮数 = %d, want 5", plan.record.Rounds)
	}
	if len(plan.candidates) != 1 || len(plan.candidates[0].latencies) != 5 {
		t.Fatalf("候选探测轮数 = %+v, want 5", plan.candidates)
	}
	for index, latency := range plan.candidates[0].latencies {
		if latency < 0 {
			t.Fatalf("第 %d 轮探测失败: %v", index+1, plan.candidates[0].latencies)
		}
	}
}
