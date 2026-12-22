package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLoginRiskWindowPersistenceAndRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "risk.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	const ip = "2001:db8::1"
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	fail := func(at time.Time) time.Time {
		t.Helper()
		until, err := s.RecordLoginFailure(ip, "账户验证失败", at)
		if err != nil {
			t.Fatal(err)
		}
		return until
	}
	fail(now.Add(-LoginFailureWindow))
	for range LoginFailureLimit - 1 {
		if !fail(now).IsZero() {
			t.Fatal("blocked too early")
		}
	}
	if err := s.ResetLoginFailures(ip); err != nil {
		t.Fatal(err)
	}
	for range LoginFailureLimit - 1 {
		if !fail(now).IsZero() {
			t.Fatal("success did not reset counter")
		}
	}
	until := fail(now)
	if !until.Equal(now.Add(LoginBlockDuration)) {
		t.Fatal("wrong ban duration")
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if end, err := s.LoginBlockedUntil(ip); err != nil || !end.Equal(until) {
		t.Fatal("lost block")
	}
	if !fail(now.Add(time.Minute)).Equal(until) {
		t.Fatal("blocked request extended duration")
	}
	if end, _ := s.LoginBlockedUntil("192.0.2.5"); !end.IsZero() {
		t.Fatal("other IP blocked")
	}
	if !fail(until).IsZero() {
		t.Fatal("expired block")
	}
	for range LoginFailureLimit - 1 {
		fail(until)
	}
	if err = s.UnbanLogin(ip, until.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	records, err := s.LoginRisks(until.Add(time.Hour))
	if err != nil || len(records) != 1 || records[0].ReleasedAt.IsZero() || !records[0].BlockedUntil.IsZero() {
		t.Fatal("lost manual release", err)
	}
	records, err = s.LoginRisks(until.Add(8 * 24 * time.Hour))
	if err != nil || len(records) != 0 {
		t.Fatal("retention", err)
	}
}
