package frpc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/provider"
)

const (
	maxLogEntries = 1000
	stopTimeout   = 8 * time.Second
	readyWait     = time.Minute
)

type Runner struct {
	mu             sync.Mutex
	cmd            *exec.Cmd
	state          string
	running        bool
	stopping       bool
	pid            int
	providerID     string
	tunnelIDs      []string
	logTunnels     []string
	startedAt      *time.Time
	stoppedAt      *time.Time
	exitCode       *int
	lastError      string
	logs           *logStore
	done           chan struct{}
	configPath     string
	readyRequired  bool
	readyConfirmed bool
}

func NewRunner() *Runner {
	return &Runner{
		state: provider.ProcessStopped,
		logs:  newLogStore(),
	}
}

func newRunnerWithLogStore(store *logStore) *Runner {
	runner := NewRunner()
	runner.logs = store
	return runner
}

func (r *Runner) Start(binaryPath, accountID string, tunnelIDs, args []string, secret string, options provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	var configPath string
	if strings.TrimSpace(options.ConfigText) != "" {
		suffix := ".toml"
		if options.ConfigFormat == "ini" {
			suffix = ".ini"
		}
		file, err := os.CreateTemp(filepath.Dir(binaryPath), "frpc-go-config-*-"+suffix)
		if err != nil {
			return provider.ProcessStatus{}, fmt.Errorf("创建 frpc 配置文件失败: %w", err)
		}
		configPath = file.Name()
		if err := file.Chmod(0o600); err != nil {
			file.Close()
			_ = os.Remove(configPath)
			return provider.ProcessStatus{}, fmt.Errorf("设置 frpc 配置权限失败: %w", err)
		}
		if _, err := file.WriteString(options.ConfigText); err != nil {
			file.Close()
			_ = os.Remove(configPath)
			return provider.ProcessStatus{}, fmt.Errorf("写入 frpc 配置失败: %w", err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(configPath)
			return provider.ProcessStatus{}, fmt.Errorf("关闭 frpc 配置文件失败: %w", err)
		}
		configFlag := strings.TrimSpace(options.ConfigFlag)
		if configFlag == "" {
			configFlag = "-c"
		}
		args = []string{configFlag, configPath}
	}
	command := exec.Command(binaryPath, args...)
	command.Dir = filepath.Dir(binaryPath)
	command.Env = append(os.Environ(), "NO_COLOR=1")

	stdout, err := command.StdoutPipe()
	if err != nil {
		return provider.ProcessStatus{}, fmt.Errorf("创建 frpc 标准输出管道失败: %w", err)
	}
	stderr, err := command.StderrPipe()
	if err != nil {
		stdout.Close()
		return provider.ProcessStatus{}, fmt.Errorf("创建 frpc 标准错误管道失败: %w", err)
	}

	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		stdout.Close()
		stderr.Close()
		return provider.ProcessStatus{}, &provider.ConflictError{Message: "frpc 已经在运行，请先停止当前进程"}
	}
	if err := command.Start(); err != nil {
		if configPath != "" {
			_ = os.Remove(configPath)
		}
		r.lastError = err.Error()
		r.exitCode = intPointer(-1)
		r.state = provider.ProcessStopped
		now := time.Now().UTC()
		r.stoppedAt = &now
		r.appendSystemLogLocked("frpc 启动失败: " + err.Error())
		r.mu.Unlock()
		return provider.ProcessStatus{}, fmt.Errorf("启动 frpc 失败: %w", err)
	}

	now := time.Now().UTC()
	r.cmd = command
	r.state = provider.ProcessRunning
	if options.ReadyPattern != nil {
		r.state = provider.ProcessStarting
	}
	r.running = true
	r.stopping = false
	r.pid = command.Process.Pid
	r.providerID = accountID
	r.tunnelIDs = append([]string(nil), tunnelIDs...)
	r.logTunnels = logTunnelNames(options.LogTunnels)
	r.startedAt = &now
	r.stoppedAt = nil
	r.exitCode = nil
	r.lastError = ""
	r.done = make(chan struct{})
	r.configPath = configPath
	r.readyRequired = options.ReadyPattern != nil
	r.readyConfirmed = false
	done := r.done
	r.appendSystemLogLocked(fmt.Sprintf("frpc 已启动（PID %d，隧道 %s）", r.pid, strings.Join(tunnelIDs, ",")))
	status := r.statusLocked()
	r.mu.Unlock()

	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		r.scanPipe(stdout, "stdout", secret, options)
	}()
	go func() {
		defer readers.Done()
		r.scanPipe(stderr, "stderr", secret, options)
	}()
	go func() {
		readers.Wait()
		waitErr := command.Wait()
		r.finish(waitErr, done)
	}()

	return status, nil
}

func (r *Runner) scanPipe(reader io.Reader, stream, secret string, options provider.ProcessStartOptions) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if secret != "" {
			line = strings.ReplaceAll(line, secret, "[已隐藏]")
			line = strings.ReplaceAll(line, url.QueryEscape(secret), "[已隐藏]")
		}
		r.mu.Lock()
		r.appendProcessLogLocked(stream, line)
		confirmed := r.state == provider.ProcessStarting && !r.stopping &&
			options.ReadyPattern != nil && options.ReadyPattern.MatchString(line)
		if confirmed {
			r.state = provider.ProcessRunning
			r.readyConfirmed = true
		}
		r.mu.Unlock()
		if confirmed && options.OnReady != nil {
			go options.OnReady()
		}
		if options.OnOutput != nil {
			options.OnOutput(line)
		}
	}
	if err := scanner.Err(); err != nil {
		r.appendSystemLog("读取 frpc 输出失败: " + err.Error())
	}
}

func (r *Runner) finish(waitErr error, done chan struct{}) {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		close(done)
		return
	}
	r.running = false
	r.cmd = nil
	configPath := r.configPath
	r.configPath = ""
	now := time.Now().UTC()
	r.stoppedAt = &now

	if r.stopping {
		r.state = provider.ProcessStopped
		r.exitCode = nil
		r.lastError = ""
		r.appendSystemLogLocked("frpc 已停止")
	} else {
		r.state = provider.ProcessExited
		code := 0
		if waitErr != nil {
			code = -1
			var exitError *exec.ExitError
			if errors.As(waitErr, &exitError) {
				code = exitError.ExitCode()
			}
			r.lastError = waitErr.Error()
		}
		r.exitCode = &code
		if waitErr != nil {
			r.appendSystemLogLocked(fmt.Sprintf("frpc 已退出（exit code %d）: %v", code, waitErr))
		} else {
			r.appendSystemLogLocked("frpc 已退出（exit code 0）")
			if r.readyRequired && !r.readyConfirmed {
				r.lastError = "frpc 在匹配启动成功日志前退出，请检查启动参数和配置文件"
			}
		}
	}
	r.stopping = false
	r.done = nil
	r.mu.Unlock()
	if configPath != "" {
		_ = os.Remove(configPath)
	}
	close(done)
}

// Stop 终止 frpc 并等待进程退出。重复调用是安全的。
func (r *Runner) Stop() error {
	r.mu.Lock()
	if !r.running || r.cmd == nil {
		r.mu.Unlock()
		return nil
	}
	r.stopping = true
	process := r.cmd.Process
	done := r.done
	r.mu.Unlock()

	if process != nil {
		if err := process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("停止 frpc 失败: %w", err)
		}
	}
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-time.After(stopTimeout):
		return fmt.Errorf("等待 frpc 退出超时")
	}
}

func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *Runner) Status() provider.ProcessStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.statusLocked()
}

func (r *Runner) statusLocked() provider.ProcessStatus {
	state := r.state
	if state == "" {
		state = provider.ProcessStopped
	}
	status := provider.ProcessStatus{
		State:      state,
		Running:    r.running,
		PID:        r.pid,
		ProviderID: r.providerID,
		TunnelIDs:  append([]string{}, r.tunnelIDs...),
		StartedAt:  copyTime(r.startedAt),
		StoppedAt:  copyTime(r.stoppedAt),
		ExitCode:   copyInt(r.exitCode),
		LastError:  r.lastError,
	}
	if state == provider.ProcessStarting && r.startedAt != nil && time.Since(*r.startedAt) >= readyWait {
		status.LastError = "frpc 尚未输出匹配的启动成功日志"
	}
	return status
}

func (r *Runner) appendSystemLog(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.appendSystemLogLocked(text)
}

func (r *Runner) appendSystemLogLocked(text string) {
	r.appendLogLocked("system", text, false)
}

// appendProcessLogLocked 把 frpc 的完整 stdout/stderr 归属到启动该进程时承载的隧道。
// 不解析输出内容，也不根据行内括号猜测隧道名称。
func (r *Runner) appendProcessLogLocked(stream, text string) {
	r.appendLogLocked(stream, text, true)
}

func (r *Runner) appendLogLocked(stream, text string, processOutput bool) {
	r.logs.append(stream, text, processOutput, r.logTunnels)
}

func (r *Runner) Logs(query provider.LogQuery) provider.LogPage {
	return r.logs.logs(query)
}

func (r *Runner) ClearLogs() {
	r.logs.clear()
}

func logTunnelNames(tunnels []provider.LogTunnel) []string {
	names := make([]string, 0, len(tunnels))
	seen := make(map[string]struct{}, len(tunnels))
	for _, tunnel := range tunnels {
		name := strings.TrimSpace(tunnel.Name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	return names
}

func copyTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyInt(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func intPointer(value int) *int {
	return &value
}
