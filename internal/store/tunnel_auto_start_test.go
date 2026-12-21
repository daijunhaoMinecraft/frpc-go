package store

import (
	"path/filepath"
	"testing"

	"frpc-go/internal/model"
)

func TestTunnelAutoStartPersistence(t *testing.T) {
	data, path := openTestStore(t)
	enabled := true
	created, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "auto", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
		AutoStart: &enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created.AutoStart {
		t.Fatal("创建时未保存自启动标记")
	}

	runtime := created
	runtime.AutoStart = false
	runtime.Status = "running"
	if err := data.SaveTunnelRuntime(runtime); err != nil {
		t.Fatal(err)
	}
	stored, _ := data.TunnelByID(created.ID)
	if !stored.AutoStart {
		t.Fatal("保存运行状态不应覆盖自启动偏好")
	}
	if err := data.ResetTunnelRuntimeStatuses(); err != nil {
		t.Fatal(err)
	}
	reset, _ := data.TunnelByID(created.ID)
	if reset.Status != "stopped" || !reset.AutoStart {
		t.Fatalf("启动复位后状态 = %+v", reset)
	}

	updated, err := data.UpdateTunnel(created.ID, model.EditTunnelRequest{
		Name: "auto-renamed", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.AutoStart {
		t.Fatal("编辑隧道时省略 autoStart 应保留原偏好")
	}

	disabled := false
	updated, err = data.UpdateTunnel(created.ID, model.EditTunnelRequest{
		Name: "auto-renamed", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
		AutoStart: &disabled,
	})
	if err != nil || updated.AutoStart {
		t.Fatalf("编辑关闭自启动失败: %+v / %v", updated, err)
	}
	if _, err := data.SetTunnelAutoStart(created.ID, true); err != nil {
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
	reloaded, _ := reopened.TunnelByID(created.ID)
	if !reloaded.AutoStart {
		t.Fatal("重新打开数据库后自启动偏好丢失")
	}
}

func TestLegacyActiveTunnelMigratesAutoStartOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frpc-go.sqlite")
	data, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "legacy", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	if tunnel.AutoStart {
		t.Fatal("新隧道默认不应开启自启动")
	}
	if err := data.SetActiveTunnelID(tunnel.ID); err != nil {
		t.Fatal(err)
	}
	// 模拟升级前的数据库：当时还没有一次性迁移标记。
	data.settings.AutoStartMigrated = false
	if err := data.saveSettings(data.settings, data.serverChanKey); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	migrated, _ := reopened.TunnelByID(tunnel.ID)
	if !migrated.AutoStart {
		t.Fatal("旧版活动隧道应迁移为自启动")
	}
	if _, err := reopened.SetTunnelAutoStart(tunnel.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	kept, _ := again.TunnelByID(tunnel.ID)
	if kept.AutoStart {
		t.Fatal("用户关闭自启动后不应在下次启动被迁移重新打开")
	}
}
