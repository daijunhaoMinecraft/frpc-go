package monitor

import (
	"context"
	"errors"
	"log"
	"math"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/schedule"
	"frpc-go/internal/store"
)

const (
	checkLoopInterval        = time.Second
	probeTimeout             = 1500 * time.Millisecond
	probeWorkers             = 24
	defaultTunnelMonitorCron = "@every 60s"
)

// Service 按绑定规则的测活间隔（未绑定时默认 60 秒）对运行中的隧道公网地址执行 TCPing，
// 并把结果写入存储；未运行、启动中或 UDP 隧道跳过探测，仅在快照中展示当前状态。
type Service struct {
	store       *store.Store
	providers   *provider.Manager
	logger      *log.Logger
	probe       func(context.Context, string) (int, error)
	onUnhealthy func(ctx context.Context, tunnelID, reason string)
}

// New 创建隧道测活服务。
func New(data *store.Store, providers *provider.Manager, logger *log.Logger) *Service {
	return &Service{store: data, providers: providers, logger: logger, probe: probeTCP}
}

// SetUnhealthyHandler 注册存活检测失败后的回调，用于触发重新优选并排除当前节点。
func (s *Service) SetUnhealthyHandler(fn func(ctx context.Context, tunnelID, reason string)) {
	s.onUnhealthy = fn
}

// Run 持续检查到期的运行中隧道，直到上下文取消。
func (s *Service) Run(ctx context.Context) {
	// DNS 查询可能等待递归服务器超时，独立调度以免推迟 TCPing 和故障切换。
	var workers sync.WaitGroup
	workers.Go(func() { runCheckLoop(ctx, s.checkDNSDue) })
	runCheckLoop(ctx, s.checkDue)
	workers.Wait()
}

func runCheckLoop(ctx context.Context, check func(context.Context, time.Time)) {
	ticker := time.NewTicker(checkLoopInterval)
	defer ticker.Stop()

	check(ctx, time.Now())
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			check(ctx, now)
		}
	}
}

type tunnelTarget struct {
	tunnel          model.Tunnel
	dnsCheck        *model.ServiceDNSCheck
	address         string
	supported       bool
	reason          string
	intervalCron    string
	livenessTrigger bool
	plan            schedule.Plan
}

type tunnelRuntimeState struct {
	running   bool
	starting  bool
	active    bool
	startedAt *time.Time
}

func (s *Service) checkDue(ctx context.Context, now time.Time) {
	rules := ruleMap(s.store.Rules())
	settings := s.store.Settings()
	runtimes := runningTunnels(s.providers)
	targets := make([]tunnelTarget, 0)
	for _, tunnel := range s.store.Tunnels() {
		runtime, ok := runtimes[tunnelRuntimeKey(tunnel)]
		if !ok || !runtime.active {
			continue
		}
		target := monitorTarget(s.store, tunnel, rules, runtime, settings)
		if !target.supported || target.address == "" {
			continue
		}
		if !s.tunnelDue(target, runtime, now) {
			continue
		}
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		return
	}

	semaphore := make(chan struct{}, probeWorkers)
	var workers sync.WaitGroup
	for _, target := range targets {
		workers.Add(1)
		go func(target tunnelTarget) {
			defer workers.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				return
			}
			if ctx.Err() != nil {
				return
			}
			if err := s.checkNode(ctx, target, target.livenessTrigger); err != nil && ctx.Err() == nil {
				s.logger.Printf("保存隧道测活结果失败（%s）: %v", target.tunnel.Name, err)
			}
		}(target)
	}
	workers.Wait()
}

func (s *Service) checkNode(ctx context.Context, target tunnelTarget, trigger bool) error {
	latency, err := s.probe(ctx, target.address)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// 编辑或切换节点期间，旧地址的结果不得覆盖新部署或触发其重新优选。
	current, ok := s.store.TunnelByID(target.tunnel.ID)
	if !ok || tunnelRuntimeKey(current) != tunnelRuntimeKey(target.tunnel) ||
		current.Hostname != target.tunnel.Hostname || current.NodeHostname != target.tunnel.NodeHostname {
		return &store.ConflictError{Message: "隧道已变更，请重新刷新"}
	}
	check := model.ServiceCheck{Time: time.Now().UTC(), Up: err == nil}
	if err == nil {
		check.LatencyMs = &latency
	} else {
		check.Error = probeErrorText(err)
	}
	saveErr := s.store.AppendServiceCheck(model.ServiceTunnelMonitorKey(current.ID), check)
	var dnsErr *net.DNSError
	if err != nil && trigger && s.onUnhealthy != nil && ctx.Err() == nil &&
		(current.Hostname == "" || !errors.As(err, &dnsErr)) {
		go s.onUnhealthy(ctx, current.ID, check.Error)
	}
	return saveErr
}

// Refresh 仅刷新一条隧道的选定项目，手动测活写入历史但不触发自动切换。
func (s *Service) Refresh(ctx context.Context, id string, dns, node bool) error {
	if !dns && !node {
		return &store.ValidationError{Message: "请至少选择一个刷新项目"}
	}
	tunnel, exists := s.store.TunnelByID(id)
	if !exists {
		return &store.NotFoundError{Message: "隧道不存在"}
	}
	runtime := runningTunnels(s.providers)[tunnelRuntimeKey(tunnel)]
	if !runtime.active || tunnel.RemoteID == "" {
		return &store.ConflictError{Message: "只能刷新运行中的隧道"}
	}
	settings := s.store.Settings()
	target := monitorTarget(s.store, tunnel, nil, runtime, settings)
	if dns && target.dnsCheck == nil {
		return &store.ValidationError{Message: "只有绑定域名的 HTTP/HTTPS 隧道支持 DNS 检查"}
	}
	if dns {
		refreshDNS(ctx, s.store, dnsResolver(settings.DNSCheckServer), tunnel, *target.dnsCheck, time.Now())
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// 隐藏节点地址的隧道可以立即使用本次解析得到的 IP。
		target = monitorTarget(s.store, tunnel, nil, runtime, settings)
	}
	if node {
		if !target.supported {
			return &store.ValidationError{Message: target.reason}
		}
		return s.checkNode(ctx, target, false)
	}
	return nil
}

// tunnelDue 根据隧道最近一次测活时间、测活间隔和本次进程启动时间判断是否需要探测。
func (s *Service) tunnelDue(target tunnelTarget, runtime tunnelRuntimeState, now time.Time) bool {
	checks := s.store.ServiceChecks(model.ServiceTunnelMonitorKey(target.tunnel.ID))
	if len(checks) == 0 {
		return true
	}
	latest := checks[len(checks)-1].Time
	if runtime.startedAt != nil && latest.Before(*runtime.startedAt) {
		return true
	}
	next := target.plan.Next(latest)
	if next.IsZero() {
		return false
	}
	return !now.Before(next)
}

func ruleMap(rules []model.Rule) map[string]model.Rule {
	result := make(map[string]model.Rule, len(rules))
	for _, rule := range rules {
		result[rule.ID] = rule
	}
	return result
}

func runningTunnels(providers *provider.Manager) map[string]tunnelRuntimeState {
	result := make(map[string]tunnelRuntimeState)
	for _, run := range providers.ProcessStatus().Runs {
		var startedAt *time.Time
		if run.StartedAt != nil {
			value := *run.StartedAt
			startedAt = &value
		}
		state := tunnelRuntimeState{
			running:   true,
			starting:  run.State == provider.ProcessStarting,
			active:    run.State == "" || run.State == provider.ProcessRunning,
			startedAt: startedAt,
		}
		for _, tunnelID := range run.TunnelIDs {
			result[run.ProviderID+"\x00"+tunnelID] = state
		}
	}
	return result
}

func tunnelRuntimeKey(tunnel model.Tunnel) string {
	return tunnel.ProviderID + "\x00" + tunnel.RemoteID
}

func monitorTarget(data *store.Store, tunnel model.Tunnel, rules map[string]model.Rule, runtime tunnelRuntimeState, settings model.Settings) tunnelTarget {
	target := buildTunnelTarget(tunnel, rules)
	if !runtime.active || !isWebTunnel(tunnel) {
		return target
	}
	check := currentDNSCheck(data, tunnel, runtime, settings.DNSCheckServer)
	target.dnsCheck = &check
	// 服务商隐藏节点地址时，只有绑定域名可用。等待第一次解析成功后再测活，
	// 后续 DNS 暂时失败时仍可使用本次部署缓存的 IP。
	host, port, err := net.SplitHostPort(target.address)
	if err == nil && check.Target == "" && strings.EqualFold(host, tunnel.Hostname) {
		if check.ResolvedIP == "" {
			target.address, target.supported, target.reason = "", false, "节点未提供地址，等待域名解析后测活"
		} else {
			target.address = net.JoinHostPort(check.ResolvedIP, port)
		}
	}
	return target
}

func buildTunnelTarget(tunnel model.Tunnel, rules map[string]model.Rule) tunnelTarget {
	target := tunnelTarget{
		tunnel:       tunnel,
		intervalCron: defaultTunnelMonitorCron,
		plan:         schedule.Plan{Cron: defaultTunnelMonitorCron},
	}
	if tunnel.RuleID != "" {
		if rule, ok := rules[tunnel.RuleID]; ok && rule.LivenessEnabled {
			target.livenessTrigger = true
			if livenessPlan := rule.LivenessPlan(); livenessPlan.Cron != "" {
				target.intervalCron = livenessPlan.Cron
				target.plan = livenessPlan
			}
		}
	}
	target.address, target.supported, target.reason = tunnelProbeAddress(tunnel)
	return target
}

// tunnelProbeAddress 从隧道记录推导可用于 TCPing 的公网地址。
// HTTP/HTTPS 优先直连本地缓存的部署节点，保留公网显式端口（缺省 80/443）。
func tunnelProbeAddress(tunnel model.Tunnel) (string, bool, string) {
	protocol := strings.ToLower(strings.TrimSpace(tunnel.Protocol))
	if protocol == "udp" {
		return "", false, "UDP 隧道不支持 TCPing，仅显示 frpc 进程状态"
	}
	remote := strings.TrimSpace(tunnel.RemoteAddress)
	if protocol == "http" || protocol == "https" {
		host, port := "", ""
		if remote != "" {
			if strings.Contains(remote, "://") {
				parsed, err := url.Parse(remote)
				if err == nil {
					host, port = parsed.Hostname(), parsed.Port()
				}
			} else {
				trimmed := strings.TrimSuffix(remote, "/")
				if parsedHost, parsedPort, err := net.SplitHostPort(trimmed); err == nil {
					host, port = parsedHost, parsedPort
				} else {
					host = trimmed
				}
			}
		}
		if cached := strings.TrimSpace(tunnel.NodeHostname); validHost(cached) {
			host = cached
		} else if host == "" {
			host = strings.TrimSpace(tunnel.Hostname)
		}
		if !validHost(host) {
			return "", false, "隧道缺少可探测的公网域名"
		}
		if port == "" {
			if protocol == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		portNumber, err := strconv.Atoi(port)
		if err != nil || portNumber < 1 || portNumber > 65535 {
			return "", false, "隧道公网端口无效"
		}
		return net.JoinHostPort(host, strconv.Itoa(portNumber)), true, ""
	}

	if remote == "" {
		return "", false, "隧道缺少可探测的公网地址"
	}
	if host, port, err := net.SplitHostPort(remote); err == nil {
		portNumber, portErr := strconv.Atoi(port)
		if !validHost(host) || portErr != nil || portNumber < 1 || portNumber > 65535 {
			return "", false, "隧道公网地址无效"
		}
		return net.JoinHostPort(host, strconv.Itoa(portNumber)), true, ""
	}
	if validHost(remote) && tunnel.RemotePort > 0 && tunnel.RemotePort <= 65535 {
		return net.JoinHostPort(remote, strconv.Itoa(tunnel.RemotePort)), true, ""
	}
	return "", false, "隧道公网地址无效"
}

// Snapshot 汇总所有本软件隧道的当前运行状态与测活结果，供「服务状态」页展示。
func Snapshot(data *store.Store, providers *provider.Manager) model.ServiceStatus {
	result := model.ServiceStatus{
		UpdatedAt: time.Now().UTC(),
		Monitors:  []model.ServiceTunnelMonitor{},
	}
	rules := ruleMap(data.Rules())
	settings := data.Settings()
	result.DNSCheckIntervalSeconds = settings.DNSCheckIntervalSeconds
	runtimes := runningTunnels(providers)
	totalChecks, reachableChecks := 0, 0
	for _, tunnel := range data.Tunnels() {
		runtime, hasRuntime := runtimes[tunnelRuntimeKey(tunnel)]
		target := monitorTarget(data, tunnel, rules, runtime, settings)
		checks := data.ServiceChecks(model.ServiceTunnelMonitorKey(tunnel.ID))
		monitor := model.ServiceTunnelMonitor{
			TunnelID:         tunnel.ID,
			TunnelName:       tunnel.Name,
			Protocol:         tunnel.Protocol,
			ProviderID:       tunnel.ProviderID,
			ProviderName:     tunnel.ProviderName,
			NodeName:         tunnel.NodeName,
			RemoteAddress:    tunnel.RemoteAddress,
			ProbeAddress:     target.address,
			DNSCheck:         target.dnsCheck,
			RuleID:           tunnel.RuleID,
			IntervalCron:     target.intervalCron,
			LivenessTrigger:  target.livenessTrigger,
			ProbingSupported: target.supported,
			Checks:           checks,
		}
		if rule, ok := rules[tunnel.RuleID]; ok {
			monitor.RuleName = rule.Name
		}

		switch {
		case tunnel.RemoteID == "":
			monitor.Status = model.MonitorStatusNotDeployed
			monitor.StatusMessage = "隧道尚未部署到服务商"
		case !hasRuntime || !runtime.running:
			monitor.Status = model.MonitorStatusNotRunning
			monitor.StatusMessage = "frpc 进程未运行"
		case runtime.starting:
			monitor.Status = model.MonitorStatusStarting
			monitor.StatusMessage = "frpc 正在等待启动成功确认"
		case strings.EqualFold(tunnel.Protocol, "udp"):
			monitor.Status = model.MonitorStatusRunning
			monitor.StatusMessage = "UDP 隧道不支持 TCPing，仅显示 frpc 进程状态"
		case !target.supported:
			monitor.Status = model.MonitorStatusUnprobeable
			monitor.StatusMessage = target.reason
		default:
			monitor.Status = model.MonitorStatusPending
			monitor.StatusMessage = "等待首次 TCPing 测活"
		}

		if len(checks) > 0 {
			last := checks[len(checks)-1]
			lastTime := last.Time
			monitor.LastCheckedAt = &lastTime
			monitor.LastError = last.Error
			upCount, latencyCount, latencySum := 0, 0, 0
			for _, check := range checks {
				if !check.Up {
					continue
				}
				upCount++
				if check.LatencyMs != nil {
					latencyCount++
					latencySum += *check.LatencyMs
				}
			}
			monitor.UptimePercent = roundPercent(float64(upCount) / float64(len(checks)) * 100)
			if latencyCount > 0 {
				average := int(math.Round(float64(latencySum) / float64(latencyCount)))
				monitor.AverageLatencyMs = &average
			}
			totalChecks += len(checks)
			reachableChecks += upCount

			if target.supported && hasRuntime && runtime.active && !runtime.starting &&
				!strings.EqualFold(tunnel.Protocol, "udp") {
				if runtime.startedAt != nil && lastTime.Before(*runtime.startedAt) {
					monitor.Status = model.MonitorStatusPending
					monitor.StatusMessage = "等待本次启动后的首次 TCPing 测活"
					monitor.LastError = ""
				} else if last.Up {
					monitor.Status = model.MonitorStatusReachable
					monitor.StatusMessage = ""
					if last.LatencyMs != nil {
						latency := *last.LatencyMs
						monitor.LatencyMs = &latency
					}
				} else {
					monitor.Status = model.MonitorStatusUnreachable
					monitor.StatusMessage = ""
				}
			}
		}

		switch monitor.Status {
		case model.MonitorStatusReachable:
			result.Reachable++
		case model.MonitorStatusUnreachable:
			result.Unreachable++
		case model.MonitorStatusPending:
			result.Pending++
		}
		result.Total++
		result.Monitors = append(result.Monitors, monitor)
	}
	if totalChecks > 0 {
		result.UptimePercent = roundPercent(float64(reachableChecks) / float64(totalChecks) * 100)
	}
	return result
}

func roundPercent(value float64) float64 {
	return math.Round(value*10) / 10
}

func validHost(host string) bool {
	if host == "" {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	return strings.IndexFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-')
	}) < 0
}

func probeTCP(ctx context.Context, address string) (int, error) {
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	dialer := net.Dialer{}
	started := time.Now()
	conn, err := dialer.DialContext(probeCtx, "tcp", address)
	if err != nil {
		return 0, err
	}
	latency := int(time.Since(started).Milliseconds())
	_ = conn.Close()
	if latency < 0 {
		latency = 0
	}
	return latency, nil
}

func probeErrorText(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return "TCPing 超时"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "TCPing 超时"
	}
	return "连接失败：" + err.Error()
}
