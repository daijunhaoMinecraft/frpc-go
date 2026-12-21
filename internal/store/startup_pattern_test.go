package store

import (
	"path/filepath"
	"testing"

	"frpc-go/internal/model"
)

func TestLegacyDefaultStartupPatternMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "frpc-go.sqlite")
	data, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := legacyDefaultStartupPattern
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{StartupPattern: &legacy}); err != nil {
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
	if got := reopened.Settings().StartupPattern; got != model.DefaultStartupPattern {
		t.Fatalf("旧默认启动正则未迁移: %q", got)
	}
}
