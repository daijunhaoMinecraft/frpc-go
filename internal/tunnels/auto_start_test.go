package tunnels

import (
	"context"
	"testing"
)

func TestStartAutoStartTunnels(t *testing.T) {
	service, data, _, tunnelID := setupFallbackService(t, nil, nil)
	updated, err := service.SetAutoStart(tunnelID, true)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.AutoStart || updated.Recovering {
		t.Fatalf("仅设置自启动不应改变运行/恢复状态: %+v", updated)
	}

	service.startAutoStartTunnels(context.Background())
	if data.ActiveTunnelID() != tunnelID {
		t.Fatalf("活动隧道 = %q, want %q", data.ActiveTunnelID(), tunnelID)
	}
	running, ok := service.Get(tunnelID)
	if !ok || running.Status != "running" || !running.AutoStart || !running.Recovering {
		t.Fatalf("自启动后的隧道 = %+v", running)
	}
}

func TestStartAutoStartClearsStaleRecoveryWhenDisabled(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	if err := data.SetActiveTunnelID(tunnelID); err != nil {
		t.Fatal(err)
	}
	service.startAutoStartTunnels(context.Background())
	if data.ActiveTunnelID() != "" {
		t.Fatalf("未开启自启动时不应恢复活动隧道，活动隧道 = %q", data.ActiveTunnelID())
	}
	if adapter.startCalls != 0 {
		t.Fatalf("未开启自启动时不应启动 frpc，启动次数 = %d", adapter.startCalls)
	}
	stopped, _ := service.Get(tunnelID)
	if stopped.Recovering || stopped.Status == "running" {
		t.Fatalf("旧活动隧道应处于停止状态 = %+v", stopped)
	}
}

func TestManualStopKeepsAutoStartPreference(t *testing.T) {
	service, data, _, tunnelID := setupFallbackService(t, nil, nil)
	if _, err := service.SetAutoStart(tunnelID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(context.Background(), tunnelID); err != nil {
		t.Fatal(err)
	}
	stopped, err := service.Stop(tunnelID)
	if err != nil {
		t.Fatal(err)
	}
	if !stopped.AutoStart || stopped.Recovering {
		t.Fatalf("手动停止应保留自启动偏好且清除当前恢复意图 = %+v", stopped)
	}
	if data.ActiveTunnelID() != "" {
		t.Fatalf("手动停止后活动隧道 = %q", data.ActiveTunnelID())
	}
}
