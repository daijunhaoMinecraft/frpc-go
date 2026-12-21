package tunnels

import (
	"slices"
	"sync"
	"time"

	"frpc-go/internal/model"
)

// 受管部署由 Service.mu 串行化。独立保存进行中的快照，读取进度不需要等待部署锁。
type selectionProgress struct {
	mu      sync.Mutex
	version uint64
	stage   string
	record  model.SelectionRecord
}

type SelectionProgress struct {
	Version uint64                 `json:"version"`
	Stage   string                 `json:"stage"`
	Record  *model.SelectionRecord `json:"record"`
}

func (p *selectionProgress) publish(stage string, record model.SelectionRecord, entries []*candidate) {
	record.Probes = buildProbes(entries, nil)
	if record.SpeedProbe == model.RuleSpeedProbePing {
		for i, entry := range entries {
			record.Probes[i].Address = entry.host
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stage == "" {
		record.CreatedAt = time.Now().UTC()
	} else {
		record.CreatedAt = p.record.CreatedAt
	}
	p.stage, p.record = stage, record
	p.version++
}

func (p *selectionProgress) measured(indices []int, latency int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, index := range indices {
		probe := &p.record.Probes[index]
		probe.LatenciesMs = append(probe.LatenciesMs, latency)
	}
	p.version++
}

func (p *selectionProgress) clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stage != "" {
		p.stage, p.record = "", model.SelectionRecord{}
		p.version++
	}
}

// SelectionProgress 只复制变化过的结果，未完成的轮次不填充超时值。
func (s *Service) SelectionProgress(version uint64) SelectionProgress {
	p := &s.progress
	p.mu.Lock()
	defer p.mu.Unlock()
	result := SelectionProgress{Version: p.version, Stage: p.stage}
	if p.stage != "" && version != p.version {
		record := p.record
		record.Probes = slices.Clone(record.Probes)
		for i := range record.Probes {
			record.Probes[i].LatenciesMs = slices.Clone(record.Probes[i].LatenciesMs)
		}
		result.Record = &record
	}
	return result
}
