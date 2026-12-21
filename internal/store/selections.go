package store

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"frpc-go/internal/model"
)

// maxSelectionRecords 限制保留的优选历史条数，避免 SQLite 和前端列表无限增长。
const maxSelectionRecords = 300

// SelectionSummaries 返回按时间倒序排列的优选摘要，供「优选结果」左侧时间列表使用。
func (s *Store) SelectionSummaries() []model.SelectionSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	summaries := make([]model.SelectionSummary, 0, len(s.selections))
	for _, record := range s.selections {
		summaries = append(summaries, summarizeSelection(record))
	}
	return summaries
}

// SelectionSummariesForTunnel 返回某条隧道最近的 limit 条优选摘要，按时间倒序。
// 供「隧道管理」详情抽屉展示该隧道的优选历史。
func (s *Store) SelectionSummariesForTunnel(tunnelID string, limit int) []model.SelectionSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	summaries := make([]model.SelectionSummary, 0, max(limit, 0))
	for _, record := range s.selections {
		if record.TunnelID != tunnelID {
			continue
		}
		summaries = append(summaries, summarizeSelection(record))
		if limit > 0 && len(summaries) >= limit {
			break
		}
	}
	return summaries
}

// summarizeSelection 把完整优选记录裁剪成列表所需的摘要。
func summarizeSelection(record model.SelectionRecord) model.SelectionSummary {
	nodes := make(map[[2]string]struct{}, len(record.Probes))
	for _, probe := range record.Probes {
		kind := probe.ProviderKind
		if kind == "" {
			kind = probe.ProviderID
		}
		nodes[[2]string{kind, probe.NodeID}] = struct{}{}
	}
	return model.SelectionSummary{
		ID:           record.ID,
		TunnelID:     record.TunnelID,
		TunnelName:   record.TunnelName,
		RuleID:       record.RuleID,
		RuleName:     record.RuleName,
		Strategy:     record.Strategy,
		SpeedProbe:   record.SpeedProbe,
		Rounds:       record.Rounds,
		ProbeCount:   len(nodes),
		ChosenNodeID: record.ChosenNodeID,
		ChosenName:   record.ChosenName,
		Error:        record.Error,
		Notified:     record.Notified,
		CreatedAt:    record.CreatedAt,
	}
}

// SelectionRecords 返回按时间倒序排列的完整优选记录。
func (s *Store) SelectionRecords() []model.SelectionRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	records := make([]model.SelectionRecord, 0, len(s.selections))
	for _, record := range s.selections {
		records = append(records, copySelectionRecord(record))
	}
	return records
}

func (s *Store) SelectionByID(id string) (model.SelectionRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, record := range s.selections {
		if record.ID == id {
			return copySelectionRecord(record), true
		}
	}
	return model.SelectionRecord{}, false
}

// SaveSelection 写入或更新一条优选记录。ID 为空时生成新 ID，CreatedAt 为空时取当前时间。
// 新记录插入列表头部；超过 maxSelectionRecords 时从数据库和内存中删除最旧的一条。
func (s *Store) SaveSelection(record model.SelectionRecord) (model.SelectionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(record.ID) == "" {
		record.ID = newID("sel")
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	if record.Probes == nil {
		record.Probes = []model.SelectionProbe{}
	}
	if err := s.save("selection", record.ID, record, nil); err != nil {
		return model.SelectionRecord{}, err
	}
	if index := slices.IndexFunc(s.selections, func(item model.SelectionRecord) bool {
		return item.ID == record.ID
	}); index >= 0 {
		s.selections[index] = copySelectionRecord(record)
		return copySelectionRecord(record), nil
	}

	s.selections = append([]model.SelectionRecord{copySelectionRecord(record)}, s.selections...)
	for len(s.selections) > maxSelectionRecords {
		oldest := s.selections[len(s.selections)-1]
		if s.db != nil {
			if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'selection' AND id = ?`, oldest.ID); err != nil {
				return model.SelectionRecord{}, fmt.Errorf("删除过期优选记录失败: %w", err)
			}
		}
		s.selections = s.selections[:len(s.selections)-1]
	}
	return copySelectionRecord(record), nil
}

func (s *Store) ClearSelections() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'selection'`); err != nil {
			return fmt.Errorf("清空优选记录失败: %w", err)
		}
	}
	s.selections = []model.SelectionRecord{}
	return nil
}

// DeleteSelection 删除一条优选记录。
func (s *Store) DeleteSelection(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := slices.IndexFunc(s.selections, func(record model.SelectionRecord) bool {
		return record.ID == id
	})
	if index < 0 {
		return &NotFoundError{Message: "优选记录不存在"}
	}
	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'selection' AND id = ?`, id); err != nil {
			return fmt.Errorf("删除优选记录失败: %w", err)
		}
	}
	s.selections = slices.Delete(s.selections, index, index+1)
	return nil
}

func copySelectionRecord(record model.SelectionRecord) model.SelectionRecord {
	copied := record
	copied.Probes = make([]model.SelectionProbe, len(record.Probes))
	for i, probe := range record.Probes {
		copied.Probes[i] = probe
		copied.Probes[i].LatenciesMs = append([]int(nil), probe.LatenciesMs...)
	}
	return copied
}
