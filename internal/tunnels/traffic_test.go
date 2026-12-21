package tunnels

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"frpc-go/internal/model"
)

func trafficThresholdPointer(value int64) *int64 {
	return &value
}

func TestTrafficThresholdReoptimizesAndStopsWhenExhausted(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	adapter.trafficLeft = map[string]int64{"acc-a": 500, "acc-b": 500}
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{TrafficThresholdMiB: trafficThresholdPointer(100)}); err != nil {
		t.Fatalf("保存流量阈值失败: %v", err)
	}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "all", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Pattern: "Node", OnlineOnly: true},
	})
	if err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}
	if _, err := data.AssignTunnelRule(tunnelID, rule.ID); err != nil {
		t.Fatalf("绑定规则失败: %v", err)
	}
	started, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("启动隧道失败: %v", err)
	}
	if started.ProviderID != "acc-a" {
		t.Fatalf("初始账户 = %q, want acc-a", started.ProviderID)
	}

	if _, err := data.CreateNotificationChannel(model.CreateNotificationChannelRequest{
		Kind: model.NotificationKindPushPlus, Name: "test", SendKey: "test-token", Events: []string{model.NotifyEventNodeSelected},
	}); err != nil {
		t.Fatal(err)
	}
	var messages []string
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = tunnelDNSTransport(func(req *http.Request) (int, string) {
		var payload struct{ Title, Content string }
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		messages = append(messages, payload.Title+" "+payload.Content)
		return 200, `{"code":200}`
	})

	adapter.trafficLeft["acc-a"] = 100 // 到达阈值即切换，不必等下一次继续消耗。
	service.checkTrafficThreshold(context.Background())
	switched, ok := data.TunnelByID(tunnelID)
	if !ok || switched.ProviderID != "acc-b" || switched.Status != "running" {
		t.Fatalf("低流量后应切换到 acc-b 并运行，实际 %+v", switched)
	}
	if !service.providers.IsLocalTunnelRunning(tunnelID) {
		t.Fatal("重新优选后隧道进程未运行")
	}
	if len(messages) != 1 || !strings.Contains(messages[0], "100 MiB") || !strings.Contains(messages[0], "Account B") || !latestSelection(t, data).Notified {
		t.Fatalf("切换通知缺失或重复 %v", messages)
	}

	adapter.trafficLeft["acc-b"] = 5
	service.checkTrafficThreshold(context.Background())
	stopped, ok := data.TunnelByID(tunnelID)
	if !ok || stopped.Status != "stopped" || stopped.AutoStart || stopped.ProviderID != "acc-b" {
		t.Fatalf("所有账户都低于阈值时应停止原隧道，实际 %+v", stopped)
	}
	if data.ActiveTunnelID() != "" {
		t.Fatalf("停止后活动隧道 = %q, want empty", data.ActiveTunnelID())
	}
	if !strings.Contains(stopped.LastError, "剩余流量达到或低于阈值") {
		t.Fatalf("停止原因 = %q", stopped.LastError)
	}
	if len(messages) != 2 || !strings.Contains(messages[1], "重新优选失败") {
		t.Fatalf("失败通知缺失或重复 %v", messages)
	}
}

func TestTrafficThresholdNotificationText(t *testing.T) {
	text := trafficThresholdText("daijunhao", 42, 100)
	if !strings.Contains(text, "daijunhao") || !strings.Contains(text, "42 MiB") || !strings.Contains(text, "100 MiB") {
		t.Fatalf("异常通知文案 = %q", text)
	}
}
