package store

import (
	"path/filepath"
	"testing"
	"time"

	"frpc-go/internal/model"
)

func TestServiceCheckPersistenceAndLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	data, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	key := model.ServiceTunnelMonitorKey("tun_1")
	base := time.Now().UTC().Add(-time.Hour)
	for index := 0; index < maxServiceChecks+5; index++ {
		latency := index
		if err := data.AppendServiceCheck(key, model.ServiceCheck{
			Time:      base.Add(time.Duration(index) * time.Second),
			Up:        true,
			LatencyMs: &latency,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	checks := reopened.ServiceChecks(key)
	if len(checks) != maxServiceChecks {
		t.Fatalf("保留测活记录数 = %d，期望 %d", len(checks), maxServiceChecks)
	}
	if checks[0].LatencyMs == nil || *checks[0].LatencyMs != 5 {
		t.Fatalf("应丢弃最早的 5 条记录，首条 = %+v", checks[0])
	}
	if checks[len(checks)-1].LatencyMs == nil || *checks[len(checks)-1].LatencyMs != maxServiceChecks+4 {
		t.Fatalf("末条测活记录 = %+v", checks[len(checks)-1])
	}
}
