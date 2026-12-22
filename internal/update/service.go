package update

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"frpc-go/internal/model"
)

type Status struct {
	ManualReason string     `json:"manualReason,omitempty"`
	Current      string     `json:"current"`
	Latest       string     `json:"latest,omitempty"`
	Notes        string     `json:"notes,omitempty"`
	Available    bool       `json:"available"`
	AutoUpdate   bool       `json:"autoUpdate"`
	Phase        string     `json:"phase"`
	Error        string     `json:"error,omitempty"`
	CheckedAt    *time.Time `json:"checkedAt,omitempty"`
}

type Service struct {
	current, dist string
	settings      func() model.Settings
	logger        *log.Logger
	client        *http.Client
	jobs          chan string
	mu            sync.Mutex
	status        Status
	candidate     release
	restart       func()
}

func New(current, dist string, settings func() model.Settings, logger *log.Logger) *Service {
	status := Status{Current: current, Phase: "idle"}
	if _, err := installation(dist, current); err != nil {
		status.ManualReason = err.Error()
	}
	return &Service{
		current: current, dist: dist, settings: settings, logger: logger,
		client: httpClient(), jobs: make(chan string, 1),
		status: status,
	}
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.status
	result.AutoUpdate = s.settings().AutoUpdate
	return result
}

// 空版本表示检查。安装只能选中已检查的版本，不接受客户端提供的 URL 或路径。
func (s *Service) Request(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Phase != "idle" {
		return errors.New("已有更新任务正在进行")
	}
	if version != "" && (!s.status.Available || version != s.candidate.version) {
		return errors.New("版本已变化，请重新检查更新")
	}
	s.status.Error = ""
	if version == "" {
		s.status.Phase = "checking"
	} else {
		s.status.Phase = "installing"
	}
	s.jobs <- version
	return nil
}

// 后台检查独立于浏览器。所有检查和安装在同一个 worker 串行执行。
func (s *Service) Run(ctx context.Context, stop func()) {
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		var automatic bool
		var version string
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(6 * time.Hour)
			s.mu.Lock()
			if s.status.Phase != "idle" {
				s.mu.Unlock()
				continue
			}
			s.status.Phase = "checking"
			s.status.Error = ""
			s.mu.Unlock()
			automatic = true
		case version = <-s.jobs:
		}
		err := s.execute(ctx, version, automatic)
		s.mu.Lock()
		s.status.Phase = "idle"
		if err != nil {
			s.status.Error = err.Error()
			s.logger.Printf("frpc-go 更新: %v", err)
		} else if s.restart != nil {
			s.status.Phase = "restarting"
		}
		s.mu.Unlock()
		if s.restart != nil {
			stop()
			return
		}
	}
}

func (s *Service) execute(ctx context.Context, version string, automatic bool) error {
	if version == "" {
		r, err := latest(ctx, s.client, s.current)
		now := time.Now().UTC()
		s.mu.Lock()
		s.status.CheckedAt = &now
		s.candidate = r
		s.status.Latest, s.status.Notes, s.status.Available = r.version, r.notes, r.name != ""
		if err != nil || !automatic || !s.status.Available || !s.settings().AutoUpdate {
			s.mu.Unlock()
			return err
		}
		s.status.Phase = "installing"
		s.mu.Unlock()
	}
	return s.install(ctx, s.candidate, automatic)
}

// 在 HTTP、隧道、后台任务和数据库全部关闭后调用。
func (s *Service) RestartIfReady() {
	if s.restart != nil {
		s.restart()
	}
}
