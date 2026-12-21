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
	plan, err := service.prepareSelection(context.Background(), tunnel, rule, false, model.Domain{}, selectionOptions{})
	if err != nil {
		t.Fatalf("优选失败: %v", err)
	}
	if plan.record.Rounds != 5 {
		t.Fatalf("优选轮数 = %d, want 5", plan.record.Rounds)
	}
	if plan.record.SpeedProbe != model.RuleSpeedProbeTCPing {
		t.Fatalf("默认速度检测方式 = %q, want tcping", plan.record.SpeedProbe)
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

func TestPrepareSelectionRandomSkipsLatencyProbe(t *testing.T) {
	service, data, _, tunnelID := setupFallbackService(t, nil, nil)
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "random", Cron: "0 0 * * * *", Strategy: model.RuleStrategyRandom,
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
	plan, err := service.prepareSelection(context.Background(), tunnel, rule, false, model.Domain{}, selectionOptions{})
	if err != nil {
		t.Fatalf("随机选择失败: %v", err)
	}
	if len(plan.groups) == 0 || len(plan.groups[0].candidates) == 0 {
		t.Fatalf("随机选择没有候选组: %+v", plan.groups)
	}
	if plan.record.Strategy != model.RuleStrategyRandom || plan.record.SpeedProbe != "" || plan.record.Rounds != 0 {
		t.Fatalf("随机选择记录 = %+v", plan.record)
	}
	for _, candidate := range plan.candidates {
		if len(candidate.latencies) != 0 {
			t.Fatalf("随机选择不应执行延迟探测: %+v", candidate.latencies)
		}
	}
}

func TestCheckDueDisabledSchedule(t *testing.T) {
	data := store.New()
	disabled := false
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "manual-only", ScheduleEnabled: &disabled, Cron: "@every 30s",
		Strategy:     model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Regions: []string{"HK"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := Service{store: data}
	if s.checkDue(rule.ID, time.Now().Add(24*time.Hour)) {
		t.Fatal("关闭定时触发后 checkDue 不应触发")
	}
	s.recheckNow = true
	if !s.checkDue(rule.ID, time.Now()) {
		t.Fatal("显式 recheckNow 应触发一次复查")
	}
}

func TestPrepareSelectionExcludesCurrentNodeOnLivenessFailure(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	adapter.nodes = map[string][]provider.Node{
		"acc-a": {
			{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp"}},
			{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp"}},
		},
	}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "failover", Cron: "0 0 5 * * *", Strategy: model.RuleStrategyRandom,
		NodeSelector: &model.RuleNodeSelector{
			Pattern: "Node", ProviderID: "acc-a", OnlineOnly: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tunnel, ok := data.TunnelByID(tunnelID)
	if !ok {
		t.Fatal("测试隧道不存在")
	}
	plan, err := service.prepareSelection(context.Background(), tunnel, rule, false, model.Domain{}, selectionOptions{
		excludeProviderID: "acc-a",
		excludeNodeID:     "node-1",
		excludeReason:     "存活检测失败，已自动排除当前节点（TCPing 超时）",
	})
	if err != nil {
		t.Fatalf("排除当前节点后应仍可选中 node-2: %v", err)
	}
	if len(plan.groups) != 1 || plan.groups[0].candidates[0].node.ID != "node-2" {
		t.Fatalf("候选结果应仅包含 node-2: %+v", plan.groups)
	}
	var excluded *candidate
	for _, entry := range plan.candidates {
		if entry.node.ID == "node-1" {
			excluded = entry
			break
		}
	}
	if excluded == nil || excluded.excluded != model.ExcludeLivenessFailed {
		t.Fatalf("node-1 应标记为 liveness_failed: %+v", excluded)
	}
}

func TestHandleLivenessFailureExcludesCurrentNode(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	adapter.nodes = map[string][]provider.Node{
		"acc-a": {
			{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp"}},
		},
	}
	livenessOn := true
	scheduleOff := false
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "only-one", ScheduleEnabled: &scheduleOff, LivenessEnabled: &livenessOn, LivenessCron: "@every 30s",
		Strategy: model.RuleStrategyRandom,
		NodeSelector: &model.RuleNodeSelector{
			Pattern: "Node", ProviderID: "acc-a", OnlineOnly: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data.AssignTunnelRule(tunnelID, rule.ID); err != nil {
		t.Fatal(err)
	}
	if err := data.SaveTunnelRuntime(model.Tunnel{
		ID: tunnelID, Status: "running",
		ProviderID: "acc-a", ProviderName: "acc-a",
		NodeID: "node-1", NodeName: "Node 1",
		RemoteID: "remote-1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := data.SetActiveTunnelID(tunnelID); err != nil {
		t.Fatal(err)
	}
	adapter.processes = map[string][]string{"acc-a": {"remote-1"}}
	adapter.syncStatusLocked()

	service.HandleLivenessFailure(context.Background(), tunnelID, "TCPing 超时")

	records := data.SelectionRecords()
	if len(records) == 0 {
		t.Fatal("HandleLivenessFailure 应记录一条优选结果")
	}
	latest := records[0]
	if len(latest.Probes) != 1 || latest.Probes[0].Excluded != model.ExcludeLivenessFailed {
		t.Fatalf("优选记录应排除当前节点 node-1 并标记 liveness_failed: %+v", latest)
	}
	if latest.Error == "" {
		t.Fatalf("仅有一个节点且被排除时应记录错误: %+v", latest)
	}
}
