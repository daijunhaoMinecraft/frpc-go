package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	LoginFailureLimit  = 5
	LoginFailureWindow = 5 * time.Minute
	LoginBlockDuration = 15 * time.Minute
	riskRetention      = 7 * 24 * time.Hour
)

// 每个直连 IP 保留最近一次失败信息及滚动窗口内的时间。无用户名、口令或验证码。
type LoginRisk struct {
	IP           string      `json:"ip"`
	Reason       string      `json:"reason"`
	LastFailure  time.Time   `json:"lastFailure"`
	Failures     int         `json:"failures"`
	BlockedUntil time.Time   `json:"blockedUntil"`
	ReleasedAt   time.Time   `json:"releasedAt"`
	Recent       []time.Time `json:"recent,omitempty"`
}

func (s *Store) loginRiskLocked(ip string) (LoginRisk, error) {
	if s.db == nil {
		return s.risk[ip], nil
	}
	var payload []byte
	err := s.db.QueryRow("SELECT payload FROM records WHERE kind='login_risk' AND id=?", ip).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return LoginRisk{}, nil
	}
	if err != nil {
		return LoginRisk{}, err
	}
	var r LoginRisk
	err = json.Unmarshal(payload, &r)
	return r, err
}

func (s *Store) saveLoginRiskLocked(r LoginRisk) error {
	if s.db == nil {
		s.risk[r.IP] = r
		return nil
	}
	return s.save("login_risk", r.IP, r, nil)
}

func (s *Store) LoginBlockedUntil(ip string) (time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, err := s.loginRiskLocked(ip)
	return r.BlockedUntil, err
}

func (s *Store) RecordLoginFailure(ip, reason string, now time.Time) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.loginRiskLocked(ip)
	if err != nil || r.BlockedUntil.After(now) {
		return r.BlockedUntil, err
	}
	if !now.Before(s.nextRiskCleanup) {
		if err := s.pruneRisksLocked(now); err != nil {
			return time.Time{}, err
		}
		s.nextRiskCleanup = now.Add(time.Hour)
	}
	r.Recent = slices.DeleteFunc(r.Recent, func(at time.Time) bool { return !at.After(now.Add(-LoginFailureWindow)) })
	r.Recent = append(r.Recent, now)
	r.IP, r.Reason, r.LastFailure, r.Failures = ip, reason, now, len(r.Recent)
	r.ReleasedAt = time.Time{}
	r.BlockedUntil = time.Time{}
	if r.Failures >= LoginFailureLimit {
		r.BlockedUntil = now.Add(LoginBlockDuration)
		r.Recent = nil
	}
	return r.BlockedUntil, s.saveLoginRiskLocked(r)
}

func (s *Store) ResetLoginFailures(ip string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.loginRiskLocked(ip)
	if err != nil || len(r.Recent) == 0 {
		return err
	}
	r.Recent = nil
	return s.saveLoginRiskLocked(r)
}

func (s *Store) UnbanLogin(ip string, now time.Time) error {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return &ValidationError{Message: "IP 地址无效"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.loginRiskLocked(addr.Unmap().String())
	if err != nil {
		return err
	}
	if !r.BlockedUntil.After(now) {
		return &NotFoundError{Message: "该 IP 当前未被封禁"}
	}
	r.ReleasedAt = now
	r.BlockedUntil = time.Time{}
	r.Recent = nil
	return s.saveLoginRiskLocked(r)
}

func (s *Store) pruneRisksLocked(now time.Time) error {
	cutoff := now.Add(-riskRetention)
	if s.db == nil {
		for ip, r := range s.risk {
			if r.LastFailure.Before(cutoff) {
				delete(s.risk, ip)
			}
		}
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM records WHERE kind='login_risk' AND unixepoch(json_extract(CAST(payload AS TEXT),'$.lastFailure')) < ?`, cutoff.Unix())
	return err
}

// 管理页与命令行共享同一视图。封禁优先，按最近失败时间倒序。
func (s *Store) LoginRisks(now time.Time) ([]LoginRisk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !now.Before(s.nextRiskCleanup) {
		if err := s.pruneRisksLocked(now); err != nil {
			return nil, err
		}
		s.nextRiskCleanup = now.Add(time.Hour)
	}
	result := []LoginRisk{}
	add := func(r LoginRisk) {
		if r.LastFailure.Before(now.Add(-riskRetention)) {
			return
		}
		r.Recent = nil
		result = append(result, r)
	}
	if s.db == nil {
		for _, r := range s.risk {
			add(r)
		}
	} else {
		rows, err := s.db.Query("SELECT payload FROM records WHERE kind='login_risk'")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var payload []byte
			var r LoginRisk
			if err = rows.Scan(&payload); err != nil {
				return nil, err
			}
			if err = json.Unmarshal(payload, &r); err != nil {
				return nil, err
			}
			add(r)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(result, func(a, b LoginRisk) int {
		if a.BlockedUntil.After(now) != b.BlockedUntil.After(now) {
			if a.BlockedUntil.After(now) {
				return -1
			}
			return 1
		}
		return b.LastFailure.Compare(a.LastFailure)
	})
	return result, nil
}
