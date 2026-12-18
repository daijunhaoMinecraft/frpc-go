package schedule

import (
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	base := time.Date(2026, 12, 13, 9, 2, 30, 0, time.UTC) // 周日
	cases := []struct{ expr, want string }{
		{"0 */30 * * * *", "2026-12-13T09:30:00Z"},
		{"0 0 9 * * 1,3", "2026-12-14T09:00:00Z"},
		{"0 30 8 1 * *", "2027-01-01T08:30:00Z"},
		{"0 0 0 * * 7", "2026-12-20T00:00:00Z"},
		{"@every 2h", "2026-12-13T11:02:30Z"},
		{"0 0 */6 * * *", "2026-12-13T12:00:00Z"},
	}
	for _, c := range cases {
		s, err := Parse(c.expr)
		if err != nil {
			t.Fatalf("%s: %v", c.expr, err)
		}
		if got := s.Next(base).Format(time.RFC3339); got != c.want {
			t.Errorf("%s: got %s want %s", c.expr, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	for _, bad := range []string{"* * * * * *", "*/10 * * * * *", "@every 5s", "0 0 0 30 2 *", "1 2 3", "0 61 * * * *"} {
		if _, err := Validate(bad, now); err == nil {
			t.Errorf("%q 应校验失败", bad)
		}
	}
	for _, ok := range []string{"*/30 * * * * *", "0 * * * * *", "@every 30s", "@daily"} {
		if _, err := Validate(ok, now); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

func TestFromHours(t *testing.T) {
	if FromHours(6) != "0 0 */6 * * *" || FromHours(5) != "@every 5h" {
		t.Fatal("FromHours 转换错误")
	}
}

func TestPlanUsesLocalCalendarAndSharedInterval(t *testing.T) {
	previous := time.Local
	time.Local = time.FixedZone("UTC+8", 8*60*60)
	t.Cleanup(func() { time.Local = previous })
	start := time.Date(2026, 12, 13, 23, 59, 52, 800000000, time.Local).UTC()
	for _, expr := range []string{"0 10 0 * * *", "0 10 0 * * 1", "0 10 0 14 * *"} {
		plan := Plan{Cron: expr, Start: start}
		want := time.Date(2026, 12, 14, 0, 10, 0, 0, time.Local)
		if got := plan.Next(start); !got.Equal(want) {
			t.Errorf("%s: got %s, want %s", expr, got, want)
		}
	}
	plan := Plan{Cron: "@every 30s", Start: start}
	want := start.Truncate(time.Second).Add(time.Minute)
	for _, delay := range []time.Duration{0, time.Second, 12 * time.Second} {
		if got := plan.Next(start.Add(30*time.Second + delay)); !got.Equal(want) {
			t.Errorf("delay %s: got %s, want %s", delay, got, want)
		}
	}
}
