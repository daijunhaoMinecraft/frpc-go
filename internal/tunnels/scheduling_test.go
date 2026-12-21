package tunnels

import (
	"errors"
	"net"
	"slices"
	"testing"

	"frpc-go/internal/model"
)

func TestRestartCurrentAndReselect(t *testing.T) {
	s, data, adapter, id := setupFallbackService(t, nil, nil)
	if _, err := s.Restart(t.Context(), id, false); err == nil {
		t.Fatal("未启动的隧道不应重启")
	}
	started, err := s.Start(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Restart(t.Context(), id, false)
	if err != nil || first.RemoteID != started.RemoteID || first.RemotePort != started.RemotePort ||
		len(adapter.ensureCalls) != 1 || len(adapter.removeCalls) != 0 || adapter.startCalls != 2 ||
		len(data.SelectionRecords()) != 1 || first.Status != "running" {
		t.Fatalf("原地重启改变了绑定或重复优选 %+v %v", first, err)
	}
	same, err := s.Restart(t.Context(), id, true)
	if err != nil || same.RemoteID != started.RemoteID || adapter.startCalls != 3 || len(data.SelectionRecords()) != 2 {
		t.Fatalf("优选回原节点时也必须重启 %+v %v", same, err)
	}
	adapter.nodes["acc-a"][1].Premium = true
	changed, err := s.Restart(t.Context(), id, true)
	if err != nil || changed.NodeID != "node-2" || changed.Status != "running" || len(adapter.removeCalls) != 1 ||
		data.ActiveTunnelID() != id || adapter.startCalls != 4 || len(data.SelectionRecords()) != 3 {
		t.Fatalf("未按优先级切换到高级节点 %+v %v", changed, err)
	}
	if live := s.SelectionProgress(0); live.Record != nil || live.Stage != "" || live.Version == 0 {
		t.Fatalf("结束后不应留有优选进度 %+v", live)
	}
}

func TestMultiAccountPremiumPriorityAndFallback(t *testing.T) {
	for _, strategy := range []string{model.RuleStrategySpeed, model.RuleStrategyRandom} {
		t.Run(strategy, func(t *testing.T) {
			s, data, adapter, id := setupFallbackService(t, map[string]error{"acc-b|node-2": errors.New("quota")}, nil)
			adapter.nodes["acc-b"][1].Premium = true
			rule, err := data.CreateRule(model.CreateRuleRequest{
				Name: "scoped", Cron: "@every 1m", Strategy: strategy,
				NodeSelector: &model.RuleNodeSelector{ProviderIDs: []string{"acc-b"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := data.AssignTunnelRule(id, rule.ID); err != nil {
				t.Fatal(err)
			}
			got, err := s.Start(t.Context(), id)
			if err != nil || got.NodeID != "node-1" || !slices.Equal(adapter.ensureCalls, []string{"acc-b|node-2", "acc-b|node-1"}) {
				t.Fatalf("高级节点失败后应回退到选中账户普通节点 %v %v", adapter.ensureCalls, err)
			}
		})
	}
}

func TestSharedNodePublishesEachRoundOnce(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	entries := []*candidate{testCandidate("a", "1"), testCandidate("b", "1")}
	for _, entry := range entries {
		entry.address = listener.Addr().String()
	}
	s := &Service{}
	s.progress.publish("probing", model.SelectionRecord{Rounds: 3}, entries)
	var snapshots []SelectionProgress
	probeCandidates(t.Context(), entries, 3, model.RuleSpeedProbeTCPing, func(indices []int, ms int) {
		s.progress.measured(indices, ms)
		snapshots = append(snapshots, s.SelectionProgress(0))
	})
	if len(snapshots) != 3 {
		t.Fatalf("同一物理节点应每轮共享一次探测，实际 %d", len(snapshots))
	}
	for i, snapshot := range snapshots {
		probes := snapshot.Record.Probes
		if len(probes[0].LatenciesMs) != i+1 || probes[0].LatenciesMs[i] < 0 || !slices.Equal(probes[0].LatenciesMs, probes[1].LatenciesMs) {
			t.Fatalf("第 %d 轮快照错误 %+v", i+1, probes)
		}
	}
}

func TestPremiumPreferenceCanBeDisabled(t *testing.T) {
	s, data, adapter, id := setupFallbackService(t, nil, nil)
	adapter.nodes["acc-a"][1].Premium = true
	off := false
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{PreferPremiumNodes: &off}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Start(t.Context(), id)
	if err != nil || got.NodeID != "node-1" {
		t.Fatalf("关闭高级优先后应沿用原始排序 %v %v", got, err)
	}
}
