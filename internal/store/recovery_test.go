package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"frpc-go/internal/model"
)

func writeCorruptSettings(t *testing.T, path string, payload []byte) {
	t.Helper()
	data, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data.db.Exec(
		`INSERT INTO records (kind, id, payload, secret) VALUES ('settings', 'app', ?, ?)
		 ON CONFLICT (kind, id) DO UPDATE SET payload = excluded.payload`,
		payload, []byte(`""`),
	); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRecoversCorruptSettingsPayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frpc-go.sqlite")
	corrupt := []byte("{\"theme\":\"system\",\"startupPattern\":\"\",\r\x1b\x00\x00\x00\x00\x00\x00O\x05\x00\x00\x00\x00\x00\x00^(\x00\x00\x00:0,\"serverChanEnabled\":false,\"serverChanConfigured\":false,\"dataVersion\":1}")
	writeCorruptSettings(t, path, corrupt)

	data, err := Open(path)
	if err != nil {
		t.Fatalf("损坏的设置 JSON 不应阻止启动: %v", err)
	}
	defer data.Close()
	settings := data.Settings()
	if settings.Theme != "system" || settings.StartupPattern != model.DefaultStartupPattern ||
		settings.TrafficThresholdMiB != 0 || settings.ServerChanEnabled {
		t.Fatalf("恢复后的设置 = %+v", settings)
	}

	var stored []byte
	if err := data.db.QueryRow(`SELECT payload FROM records WHERE kind = 'settings' AND id = 'app'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(stored) || strings.ContainsRune(string(stored), '\x1b') {
		t.Fatalf("恢复后数据库中的设置 JSON 仍不合法: %q", stored)
	}
}

func TestOpenRecoversValidFieldsAroundCorruptKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frpc-go.sqlite")
	corrupt := []byte("{\"theme\":\"dark\",\"startupPattern\":\"ready\",\"\x1b\x00\x00:100,\"serverChanEnabled\":false,\"activeTunnelId\":\"tun_1\",\"dataVersion\":2}")
	writeCorruptSettings(t, path, corrupt)

	data, err := Open(path)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer data.Close()
	// 损坏字段键无法恢复时使用默认值，其余完整字段保留。
	var stored []byte
	if err := data.db.QueryRow(`SELECT payload FROM records WHERE kind = 'settings' AND id = 'app'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(stored) {
		t.Fatalf("恢复后的设置 JSON 不合法: %q", stored)
	}
	raw := data.Settings()
	if raw.Theme != "dark" || raw.StartupPattern != "ready" || raw.ServerChanEnabled ||
		raw.TrafficThresholdMiB != 0 {
		t.Fatalf("恢复后的字段 = %+v", raw)
	}
	if data.ActiveTunnelID() != "tun_1" || data.DataVersion() != 2 {
		t.Fatalf("恢复后的内部设置 = active %q version %d", data.ActiveTunnelID(), data.DataVersion())
	}
}

func TestStartupPatternStripsANSIAndControlCharacters(t *testing.T) {
	data, path := openTestStore(t)
	pattern := "\x1b[31m隧道启动成功\x1b[0m\x00"
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{StartupPattern: &pattern}); err != nil {
		t.Fatal(err)
	}
	settings := data.Settings()
	if settings.StartupPattern != "隧道启动成功" {
		t.Fatalf("启动正则清理结果 = %q", settings.StartupPattern)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := reopened.Settings().StartupPattern; got != "隧道启动成功" {
		t.Fatalf("重新打开后的启动正则 = %q", got)
	}
}
