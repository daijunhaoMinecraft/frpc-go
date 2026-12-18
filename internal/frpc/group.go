package frpc

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"frpc-go/internal/provider"
)

// ProcessSpec 描述部署组内一条隧道对应的独立 frpc 进程。
type ProcessSpec struct {
	TunnelIDs []string
	Args      []string
	Secret    string
	Options   provider.ProcessStartOptions
}

// ProcessSet 管理同一部署组内的多个 frpc 进程。每条隧道使用独立进程和 stdout，
// 所有进程共享一个按隧道分桶的日志存储，从根源上避免不同隧道日志互相混入。
type ProcessSet struct {
	mu       sync.Mutex
	store    *logStore
	children []*Runner
}

func NewProcessSet() *ProcessSet {
	return &ProcessSet{store: newLogStore()}
}

func (g *ProcessSet) newChild() *Runner {
	return newRunnerWithLogStore(g.store)
}

func (g *ProcessSet) Start(binaryPath, accountID string, specs []ProcessSpec) (provider.ProcessStatus, error) {
	if len(specs) == 0 {
		return provider.ProcessStatus{}, &provider.ValidationError{Message: "没有可启动的隧道进程"}
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	// 已退出的子进程不再占用隧道，保留日志缓冲但不再保留进程记录。
	active := make([]*Runner, 0, len(g.children)+len(specs))
	accountTunnels := make(map[string]struct{})
	for _, child := range g.children {
		if !child.Running() {
			continue
		}
		active = append(active, child)
		status := child.Status()
		if status.ProviderID != accountID {
			continue
		}
		for _, id := range status.TunnelIDs {
			accountTunnels[id] = struct{}{}
		}
	}
	for _, spec := range specs {
		for _, id := range spec.TunnelIDs {
			if _, exists := accountTunnels[id]; exists {
				return provider.ProcessStatus{}, &provider.ConflictError{
					Message: fmt.Sprintf("隧道 %s 的 frpc 进程已经在运行", id),
				}
			}
			accountTunnels[id] = struct{}{}
		}
	}

	started := make([]*Runner, 0, len(specs))
	for _, spec := range specs {
		child := g.newChild()
		if _, err := child.Start(binaryPath, accountID, spec.TunnelIDs, spec.Args, spec.Secret, spec.Options); err != nil {
			for _, running := range started {
				_ = running.Stop()
			}
			return provider.ProcessStatus{}, formatProcessSpecError(spec, err)
		}
		started = append(started, child)
	}
	g.children = append(active, started...)
	return aggregateProcessStatus(g.children), nil
}

func (g *ProcessSet) Stop() error {
	g.mu.Lock()
	children := append([]*Runner(nil), g.children...)
	g.mu.Unlock()
	return stopRunners(children)
}

// StopTunnels 只停止命中的子进程并移除它们，其余隧道进程继续运行。
func (g *ProcessSet) StopTunnels(tunnelIDs []string) error {
	return g.stopTunnels("", tunnelIDs)
}

// StopAccountTunnels 只停止指定账户中命中的子进程，保留同账户或其他账户的其他隧道进程。
func (g *ProcessSet) StopAccountTunnels(providerID string, tunnelIDs []string) error {
	return g.stopTunnels(providerID, tunnelIDs)
}

func (g *ProcessSet) stopTunnels(providerID string, tunnelIDs []string) error {
	targets := make(map[string]bool, len(tunnelIDs))
	for _, id := range tunnelIDs {
		if id = strings.TrimSpace(id); id != "" {
			targets[id] = true
		}
	}
	if len(targets) == 0 {
		return nil
	}
	g.mu.Lock()
	stopping := make([]*Runner, 0)
	remaining := make([]*Runner, 0, len(g.children))
	for _, child := range g.children {
		status := child.Status()
		if providerID != "" && status.ProviderID != providerID {
			remaining = append(remaining, child)
			continue
		}
		matched := false
		for _, id := range status.TunnelIDs {
			if targets[id] {
				matched = true
				break
			}
		}
		if matched {
			stopping = append(stopping, child)
		} else {
			remaining = append(remaining, child)
		}
	}
	g.children = remaining
	g.mu.Unlock()
	return stopRunners(stopping)
}

// StopProvider 停止指定账户的全部子进程，不影响其他账户的进程。
func (g *ProcessSet) StopProvider(providerID string) error {
	g.mu.Lock()
	stopping := make([]*Runner, 0)
	remaining := make([]*Runner, 0, len(g.children))
	for _, child := range g.children {
		if providerID == "" || child.Status().ProviderID == providerID {
			stopping = append(stopping, child)
		} else {
			remaining = append(remaining, child)
		}
	}
	g.children = remaining
	g.mu.Unlock()
	return stopRunners(stopping)
}

func stopRunners(children []*Runner) error {
	if len(children) == 0 {
		return nil
	}
	errs := make(chan error, len(children))
	var wait sync.WaitGroup
	for _, child := range children {
		wait.Add(1)
		go func(runner *Runner) {
			defer wait.Done()
			if err := runner.Stop(); err != nil {
				errs <- err
			}
		}(child)
	}
	wait.Wait()
	close(errs)
	var joined []error
	for err := range errs {
		joined = append(joined, err)
	}
	return errors.Join(joined...)
}

func (g *ProcessSet) Running() bool {
	g.mu.Lock()
	children := append([]*Runner(nil), g.children...)
	g.mu.Unlock()
	for _, child := range children {
		if child.Running() {
			return true
		}
	}
	return false
}

func (g *ProcessSet) Status() provider.ProcessStatus {
	g.mu.Lock()
	children := append([]*Runner(nil), g.children...)
	g.mu.Unlock()
	return aggregateProcessStatus(children)
}

// Processes 返回每个子进程的独立状态，不做跨账户聚合。
func (g *ProcessSet) Processes() []provider.ProcessStatus {
	g.mu.Lock()
	children := append([]*Runner(nil), g.children...)
	g.mu.Unlock()
	result := make([]provider.ProcessStatus, 0, len(children))
	for _, child := range children {
		result = append(result, child.Status())
	}
	return result
}

func (g *ProcessSet) Logs(query provider.LogQuery) provider.LogPage {
	return g.store.logs(query)
}

func (g *ProcessSet) ClearLogs() {
	g.store.clear()
}

func aggregateProcessStatus(children []*Runner) provider.ProcessStatus {
	result := provider.ProcessStatus{
		State:     provider.ProcessStopped,
		TunnelIDs: []string{},
	}
	if len(children) == 0 {
		return result
	}

	seenTunnels := make(map[string]struct{})
	seenErrors := make(map[string]struct{})
	errorsList := make([]string, 0, len(children))
	anyRunning := false
	anyStarting := false
	anyExited := false

	for _, child := range children {
		status := child.Status()
		if result.ProviderID == "" && status.ProviderID != "" {
			result.ProviderID = status.ProviderID
		}
		for _, id := range status.TunnelIDs {
			if _, exists := seenTunnels[id]; exists {
				continue
			}
			seenTunnels[id] = struct{}{}
			result.TunnelIDs = append(result.TunnelIDs, id)
		}
		if result.PID == 0 && status.PID != 0 {
			result.PID = status.PID
		}
		if status.Running {
			anyRunning = true
		}
		switch status.State {
		case provider.ProcessStarting:
			anyStarting = true
		case provider.ProcessExited:
			anyExited = true
		}
		if status.StartedAt != nil && (result.StartedAt == nil || status.StartedAt.Before(*result.StartedAt)) {
			result.StartedAt = copyTime(status.StartedAt)
		}
		if status.StoppedAt != nil && (result.StoppedAt == nil || status.StoppedAt.After(*result.StoppedAt)) {
			result.StoppedAt = copyTime(status.StoppedAt)
		}
		if result.ExitCode == nil && status.ExitCode != nil {
			result.ExitCode = copyInt(status.ExitCode)
		}
		if status.LastError != "" {
			if _, exists := seenErrors[status.LastError]; !exists {
				seenErrors[status.LastError] = struct{}{}
				errorsList = append(errorsList, status.LastError)
			}
		}
	}

	result.Running = anyRunning
	switch {
	case anyStarting:
		result.State = provider.ProcessStarting
	case anyRunning:
		result.State = provider.ProcessRunning
	case anyExited:
		result.State = provider.ProcessExited
	}
	if len(errorsList) > 0 {
		result.LastError = strings.Join(errorsList, "; ")
	}
	return result
}

func formatProcessSpecError(spec ProcessSpec, err error) error {
	return fmt.Errorf("启动隧道进程（%s）失败: %w", strings.Join(spec.TunnelIDs, ","), err)
}
