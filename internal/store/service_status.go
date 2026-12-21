package store

import (
	"fmt"
	"strings"

	"frpc-go/internal/model"
)

// maxServiceChecks 是每条隧道保留的最近测活记录数。
const maxServiceChecks = 120

// DNS 检查只缓存当前结果。旧进程尚未结束的查询不能写入已删除或重建的隧道。
func (s *Store) SaveDNSCheck(tunnel model.Tunnel, check model.ServiceDNSCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.tunnelByIDLocked(tunnel.ID)
	if s.dnsChecks[tunnel.ID].CheckedAt.After(check.CheckedAt) {
		return
	}
	if ok && current.ProviderID == tunnel.ProviderID && current.RemoteID == tunnel.RemoteID &&
		current.Hostname == tunnel.Hostname && current.NodeHostname == tunnel.NodeHostname {
		s.dnsChecks[tunnel.ID] = check
	}
}

func (s *Store) DNSCheck(id string) (model.ServiceDNSCheck, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	check, ok := s.dnsChecks[id]
	return check, ok
}

type serviceCheckRecord struct {
	Key    string               `json:"key"`
	Checks []model.ServiceCheck `json:"checks"`
}

// AppendServiceCheck 追加一条隧道测活结果，只保留最近的 maxServiceChecks 条。
func (s *Store) AppendServiceCheck(key string, check model.ServiceCheck) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	checks := append([]model.ServiceCheck{}, s.serviceChecks[key]...)
	checks = append(checks, copyServiceCheck(check))
	if len(checks) > maxServiceChecks {
		checks = checks[len(checks)-maxServiceChecks:]
	}
	record := serviceCheckRecord{Key: key, Checks: checks}
	if err := s.save("service_check", key, record, nil); err != nil {
		return err
	}
	s.serviceChecks[key] = checks
	return nil
}

// ServiceChecks 返回某个监控对象的测活历史，按时间从旧到新排列。
func (s *Store) ServiceChecks(key string) []model.ServiceCheck {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stored := s.serviceChecks[key]
	checks := make([]model.ServiceCheck, len(stored))
	for i, check := range stored {
		checks[i] = copyServiceCheck(check)
	}
	return checks
}

// deleteServiceChecksLocked 删除匹配前缀的全部测活历史。调用方需要持有 s.mu。
func (s *Store) deleteServiceChecksLocked(prefix string) error {
	for key := range s.serviceChecks {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if err := s.deleteServiceCheckLocked(key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) deleteServiceCheckLocked(key string) error {
	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'service_check' AND id = ?`, key); err != nil {
			return fmt.Errorf("删除隧道测活记录失败: %w", err)
		}
	}
	delete(s.serviceChecks, key)
	return nil
}

func copyServiceCheck(check model.ServiceCheck) model.ServiceCheck {
	if check.LatencyMs != nil {
		latency := *check.LatencyMs
		check.LatencyMs = &latency
	}
	return check
}
