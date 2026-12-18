package tunnels

import (
	"context"
	"errors"
	"slices"
	"testing"

	"frpc-go/internal/provider"
)

func TestExistingRemoteTunnelsExcludesManagedAndBound(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	tunnel, ok := data.TunnelByID(tunnelID)
	if !ok {
		t.Fatal("测试隧道丢失")
	}
	tunnel.ProviderID, tunnel.ProviderName = "acc-a", "Account A"
	tunnel.RemoteID, tunnel.RemoteName = "managed-id", "saved-server-name"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatalf("保存本地绑定失败: %v", err)
	}
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {
			{ID: "managed-id", Name: "renamed-by-server"},
			{ID: "bound-by-name", Name: "saved-server-name"},
			{ID: "managed-flag", Name: "frp0123456789ab", Managed: true},
			{ID: "user-1", Name: "Office RDP", Enabled: true},
			{ID: "user-lolia", Name: "frp6a000776b6c0", Enabled: true},
		},
	}

	list, err := service.ExistingRemoteTunnels(context.Background(), "acc-a")
	if err != nil {
		t.Fatalf("读取原有隧道失败: %v", err)
	}
	ids := make([]string, 0, len(list))
	for _, item := range list {
		ids = append(ids, item.ID)
	}
	if !slices.Equal(ids, []string{"user-1", "user-lolia"}) {
		t.Fatalf("原有隧道 = %v, want [user-1 user-lolia]", ids)
	}
}

func TestStartStopAndDeleteExistingRemoteTunnel(t *testing.T) {
	service, _, adapter, _ := setupFallbackService(t, nil, nil)
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {
			{ID: "managed", Name: "frp0123456789ab", Managed: true, Enabled: true},
			{ID: "user-1", Name: "Office RDP", Enabled: true},
		},
	}
	ctx := context.Background()

	if _, err := service.StartExistingRemoteTunnel(ctx, "acc-a", "managed"); err == nil {
		t.Fatal("受管隧道不应通过原有隧道入口启动")
	} else {
		var notFound *provider.NotFoundError
		if !errors.As(err, &notFound) {
			t.Fatalf("受管隧道应返回 NotFoundError，实际 %T %v", err, err)
		}
	}

	started, err := service.StartExistingRemoteTunnel(ctx, "acc-a", "user-1")
	if err != nil {
		t.Fatalf("启动原有隧道失败: %v", err)
	}
	if !started.Running || !slices.Contains(started.TunnelIDs, "user-1") {
		t.Fatalf("启动状态 = %+v", started)
	}
	stopped, err := service.StopExistingRemoteTunnel("acc-a", "user-1")
	if err != nil {
		t.Fatalf("停止原有隧道失败: %v", err)
	}
	if stopped.Running {
		t.Fatalf("停止后仍在运行: %+v", stopped)
	}

	if _, err := service.StartExistingRemoteTunnel(ctx, "acc-a", "user-1"); err != nil {
		t.Fatalf("重新启动原有隧道失败: %v", err)
	}
	if err := service.DeleteExistingRemoteTunnel(ctx, "acc-a", "user-1"); err != nil {
		t.Fatalf("删除原有隧道失败: %v", err)
	}
	if status := service.providers.ProcessStatus(); status.Running {
		t.Fatalf("删除运行中的隧道应先停止进程: %+v", status)
	}
	if len(adapter.deleteCalls) != 1 || adapter.deleteCalls[0] != "acc-a|user-1" {
		t.Fatalf("删除调用 = %v", adapter.deleteCalls)
	}

	if err := service.DeleteExistingRemoteTunnel(ctx, "acc-a", "managed"); err == nil {
		t.Fatal("不应删除受管隧道")
	}
	if len(adapter.deleteCalls) != 1 {
		t.Fatalf("受管隧道被误删: %v", adapter.deleteCalls)
	}
}

func TestStartExistingRemoteTunnelClearsIdleRecovery(t *testing.T) {
	service, data, adapter, managedID := setupFallbackService(t, nil, nil)
	if err := data.SetActiveTunnelID(managedID); err != nil {
		t.Fatalf("设置活动隧道失败: %v", err)
	}
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {{ID: "user-1", Name: "Office RDP", Enabled: true}},
	}

	started, err := service.StartExistingRemoteTunnel(context.Background(), "acc-a", "user-1")
	if err != nil {
		t.Fatalf("等待恢复的受管隧道不应阻塞原有隧道启动: %v", err)
	}
	if data.ActiveTunnelID() != "" {
		t.Fatalf("启动原有隧道后等待恢复意图应被清除，实际 %q", data.ActiveTunnelID())
	}
	if !started.Running || !slices.Contains(started.TunnelIDs, "user-1") {
		t.Fatalf("启动状态 = %+v", started)
	}
	managed, _ := service.Get(managedID)
	if managed.AutoStart {
		t.Fatalf("受管隧道不应再保留自动恢复: %+v", managed)
	}
}

func TestStartExistingRemoteTunnelWhileManagedRunning(t *testing.T) {
	service, data, adapter, managedID := setupFallbackService(t, nil, nil)
	if _, err := service.Start(context.Background(), managedID); err != nil {
		t.Fatalf("启动受管隧道失败: %v", err)
	}
	managed, _ := service.Get(managedID)
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {{ID: "user-1", Name: "Office RDP", Enabled: true}},
	}

	started, err := service.StartExistingRemoteTunnel(context.Background(), "acc-a", "user-1")
	if err != nil {
		t.Fatalf("受管隧道运行中时应能同时启动原有隧道: %v", err)
	}
	if !started.Running || !slices.Contains(started.TunnelIDs, "user-1") || !slices.Contains(started.TunnelIDs, managed.RemoteID) {
		t.Fatalf("受管与原有隧道应同时运行，状态 = %+v", started)
	}
	if started.LocalTunnelID != managedID || data.ActiveTunnelID() != managedID {
		t.Fatalf("启动原有隧道后活动受管隧道应保持 %q，状态 = %q / %q", managedID, started.LocalTunnelID, data.ActiveTunnelID())
	}
	stillManaged, _ := service.Get(managedID)
	if stillManaged.Status != "running" {
		t.Fatalf("受管隧道应继续运行，实际状态 %q", stillManaged.Status)
	}

	if _, err := service.StopExistingRemoteTunnel("acc-a", "user-1"); err != nil {
		t.Fatalf("停止原有隧道失败: %v", err)
	}
	stillManaged, _ = service.Get(managedID)
	if stillManaged.Status != "running" {
		t.Fatalf("停止原有隧道不应影响受管隧道，实际状态 %q", stillManaged.Status)
	}
	if adapter.running && !slices.Contains(adapter.tunnelIDs, managed.RemoteID) {
		t.Fatalf("受管隧道进程不应被停止，剩余隧道 = %v", adapter.tunnelIDs)
	}
}

func TestStartManagedTunnelWhileExistingRemoteRunning(t *testing.T) {
	service, _, adapter, managedID := setupFallbackService(t, nil, nil)
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {{ID: "user-1", Name: "Office RDP", Enabled: true}},
	}
	ctx := context.Background()
	if _, err := service.StartExistingRemoteTunnel(ctx, "acc-a", "user-1"); err != nil {
		t.Fatalf("启动原有隧道失败: %v", err)
	}
	started, err := service.Start(ctx, managedID)
	if err != nil {
		t.Fatalf("原有隧道运行中时应能启动受管隧道: %v", err)
	}
	if started.Status != "running" || adapter.startCalls != 2 {
		t.Fatalf("受管隧道状态 = %q，启动次数 = %d", started.Status, adapter.startCalls)
	}
	if !slices.Contains(adapter.tunnelIDs, "user-1") {
		t.Fatalf("启动受管隧道不应停止原有隧道，当前进程隧道 = %v", adapter.tunnelIDs)
	}
	stopped, err := service.Stop(managedID)
	if err != nil {
		t.Fatalf("停止受管隧道失败: %v", err)
	}
	if stopped.Status != "stopped" || !adapter.running || !slices.Equal(adapter.tunnelIDs, []string{"user-1"}) {
		t.Fatalf("停止受管隧道应保留原有隧道，状态 = %q / %+v / %v", stopped.Status, adapter.running, adapter.tunnelIDs)
	}
}

func TestStartExistingRemoteTunnelsBatchAndStopSubset(t *testing.T) {
	service, _, adapter, _ := setupFallbackService(t, nil, nil)
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {
			{ID: "user-1", Name: "One", Enabled: true},
			{ID: "user-2", Name: "Two", Enabled: true},
			{ID: "user-3", Name: "Three", Enabled: true},
		},
	}
	ctx := context.Background()

	if _, err := service.StartExistingRemoteTunnels(ctx, "acc-a", []string{"user-1", "user-2"}); err != nil {
		t.Fatalf("批量启动原有隧道失败: %v", err)
	}
	if !slices.Equal(adapter.tunnelIDs, []string{"user-1", "user-2"}) {
		t.Fatalf("首次批量启动隧道 = %v", adapter.tunnelIDs)
	}
	if _, err := service.StartExistingRemoteTunnels(ctx, "acc-a", []string{"user-2", "user-3"}); err != nil {
		t.Fatalf("追加启动原有隧道失败: %v", err)
	}
	if !slices.Equal(adapter.tunnelIDs, []string{"user-1", "user-2", "user-3"}) {
		t.Fatalf("追加启动后应保留已运行隧道，实际 %v", adapter.tunnelIDs)
	}

	stopped, err := service.StopExistingRemoteTunnels("acc-a", []string{"user-2"})
	if err != nil {
		t.Fatalf("批量停止部分原有隧道失败: %v", err)
	}
	if !slices.Equal(stopped.TunnelIDs, []string{"user-1", "user-3"}) {
		t.Fatalf("停止 selected 隧道后其余隧道应保持运行，实际 %v", stopped.TunnelIDs)
	}

	calls := adapter.startCalls
	if _, err := service.StartExistingRemoteTunnels(ctx, "acc-a", []string{"user-1", "user-3"}); err != nil {
		t.Fatalf("再次启动已运行隧道失败: %v", err)
	}
	if adapter.startCalls != calls {
		t.Fatalf("全部隧道已运行时不应重启 frpc，启动次数 %d -> %d", calls, adapter.startCalls)
	}
}

func TestStartExistingRemoteTunnelsAcrossAccountsStayIsolated(t *testing.T) {
	service, _, adapter, _ := setupFallbackService(t, nil, nil)
	adapter.remotes = map[string][]provider.Tunnel{
		"acc-a": {{ID: "user-a", Name: "Account A RDP", Enabled: true}},
		"acc-b": {{ID: "user-b", Name: "Account B RDP", Enabled: true}},
	}
	ctx := context.Background()
	if _, err := service.StartExistingRemoteTunnel(ctx, "acc-a", "user-a"); err != nil {
		t.Fatalf("启动账户 A 原有隧道失败: %v", err)
	}
	started, err := service.StartExistingRemoteTunnel(ctx, "acc-b", "user-b")
	if err != nil {
		t.Fatalf("另一个账户运行中时应能启动账户 B 原有隧道: %v", err)
	}
	if len(started.Runs) != 2 {
		t.Fatalf("应同时存在两个账户的独立进程，runs = %+v", started.Runs)
	}
	stopped, err := service.StopExistingRemoteTunnel("acc-a", "user-a")
	if err != nil {
		t.Fatalf("停止账户 A 原有隧道失败: %v", err)
	}
	if len(stopped.Runs) != 1 || stopped.Runs[0].ProviderID != "acc-b" ||
		!slices.Equal(stopped.Runs[0].TunnelIDs, []string{"user-b"}) {
		t.Fatalf("停止账户 A 后应只保留账户 B 进程，runs = %+v", stopped.Runs)
	}
}
