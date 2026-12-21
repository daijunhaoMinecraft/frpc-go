package telemetry

import (
	"context"
	"math"
	"sync"
	"time"

	"frpc-go/internal/localports"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

const (
	processSampleInterval = time.Second
	connectionCacheTTL    = 900 * time.Millisecond
)

type ioSample struct {
	bytes uint64
	at    time.Time
}

// DashboardTunnel 是仪表盘实时区域展示的一条隧道连接信息。
type DashboardTunnel struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Protocol             string `json:"protocol"`
	LocalIP              string `json:"localIp"`
	LocalPort            int    `json:"localPort"`
	ProviderID           string `json:"providerId,omitempty"`
	ProviderName         string `json:"providerName,omitempty"`
	NodeName             string `json:"nodeName,omitempty"`
	RemoteAddress        string `json:"remoteAddress,omitempty"`
	Status               string `json:"status"`
	Running              bool   `json:"running"`
	Connections          int    `json:"connections"`
	ConnectionsSupported bool   `json:"connectionsSupported"`
	ConnectionsError     string `json:"connectionsError,omitempty"`
}

// DashboardAccount 是仪表盘实时区域展示的一个用户（服务商账户）速率。
// RateBytesPerSec 来自该账户正在运行的 frpc 进程网络流量采样：所有 TCP 连接收发字节增量之和
// 除以二折算为双向总吞吐。
// 账户没有运行中的 frpc 进程或尚无采样基线时为 null。
type DashboardAccount struct {
	ProviderID      string `json:"providerId"`
	ProviderName    string `json:"providerName"`
	Kind            string `json:"kind"`
	KindName        string `json:"kindName,omitempty"`
	ProcessCount    int    `json:"processCount"`
	Running         bool   `json:"running"`
	RateBytesPerSec *int64 `json:"rateBytesPerSec,omitempty"`
}

// DashboardLive 是 GET /api/dashboard/live 的响应。
type DashboardLive struct {
	UpdatedAt            time.Time          `json:"updatedAt"`
	Tunnels              []DashboardTunnel  `json:"tunnels"`
	Accounts             []DashboardAccount `json:"accounts"`
	RunningTunnels       int                `json:"runningTunnels"`
	TotalConnections     int                `json:"totalConnections"`
	TotalRateBytesPerSec *int64             `json:"totalRateBytesPerSec,omitempty"`
}

// Service 采样各账户 frpc 进程的网络速率，并按需统计本地隧道的实时连接数。
type Service struct {
	store     *store.Store
	providers *provider.Manager

	readBytes        func(int) (uint64, error)
	countConnections func(context.Context, []int) (map[int]int, error)

	mu           sync.RWMutex
	pidIO        map[int]ioSample
	accountRates map[string]float64
	now          func() time.Time

	connMu       sync.Mutex
	connCache    map[int]int
	connPorts    map[int]bool
	connCachedAt time.Time
}

// New 创建仪表盘实时遥测服务。
func New(data *store.Store, providers *provider.Manager) *Service {
	return &Service{
		store:            data,
		providers:        providers,
		readBytes:        readProcessNetworkBytes,
		countConnections: localports.CountInboundConnectionsForPorts,
		pidIO:            make(map[int]ioSample),
		accountRates:     make(map[string]float64),
		now:              time.Now,
	}
}

// Run 每秒读取一次正在运行的 frpc 进程网络字节计数，计算账户实时速率并保留内存缓存。
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(processSampleInterval)
	defer ticker.Stop()
	s.sampleProcessIO()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sampleProcessIO()
		}
	}
}

func (s *Service) sampleProcessIO() {
	runs := s.providers.ProcessStatus().Runs
	nextPID := make(map[int]ioSample, len(runs))
	accountRates := make(map[string]float64)

	s.mu.RLock()
	previous := make(map[int]ioSample, len(s.pidIO))
	for pid, sample := range s.pidIO {
		previous[pid] = sample
	}
	s.mu.RUnlock()

	for _, run := range runs {
		if run.PID <= 0 {
			continue
		}
		current, err := s.readBytes(run.PID)
		if err != nil {
			continue
		}
		sampledAt := s.now()
		if prev, ok := previous[run.PID]; ok {
			elapsed := sampledAt.Sub(prev.at).Seconds()
			if elapsed > 0.05 {
				delta := counterDelta(prev.bytes, current)
				rate := float64(delta) / 2 / elapsed
				if rate < 0 {
					rate = 0
				}
				accountRates[run.ProviderID] += rate
			}
		}
		nextPID[run.PID] = ioSample{bytes: current, at: sampledAt}
	}

	s.mu.Lock()
	s.pidIO = nextPID
	s.accountRates = accountRates
	s.mu.Unlock()
}

func counterDelta(previous, current uint64) uint64 {
	if current < previous {
		return 0
	}
	return current - previous
}

// Snapshot 汇总当前隧道连接数与各账户 frpc 进程实时速率。
func (s *Service) Snapshot(ctx context.Context) DashboardLive {
	now := time.Now().UTC()
	runs := s.providers.ProcessStatus().Runs
	providerProcessCounts := make(map[string]int)
	runByTunnel := make(map[string]provider.ProcessRun)
	for _, run := range runs {
		providerProcessCounts[run.ProviderID]++
		for _, tunnelID := range run.TunnelIDs {
			runByTunnel[run.ProviderID+"\x00"+tunnelID] = run
		}
	}

	tunnels := s.store.Tunnels()
	resultTunnels := make([]DashboardTunnel, 0, len(tunnels))
	ports := make([]int, 0, len(tunnels))
	for _, tunnel := range tunnels {
		entry := DashboardTunnel{
			ID:                   tunnel.ID,
			Name:                 tunnel.Name,
			Protocol:             tunnel.Protocol,
			LocalIP:              tunnel.LocalIP,
			LocalPort:            tunnel.LocalPort,
			ProviderID:           tunnel.ProviderID,
			ProviderName:         tunnel.ProviderName,
			NodeName:             tunnel.NodeName,
			RemoteAddress:        tunnel.RemoteAddress,
			Status:               "stopped",
			ConnectionsSupported: tunnel.Protocol != "udp",
		}
		if tunnel.Protocol == "udp" {
			entry.ConnectionsError = "UDP 隧道是无连接的，无法统计当前连接数"
		}
		if tunnel.RemoteID != "" {
			if run, ok := runByTunnel[tunnel.ProviderID+"\x00"+tunnel.RemoteID]; ok {
				entry.Running = true
				entry.Status = run.State
				if entry.Status == "" {
					entry.Status = provider.ProcessRunning
				}
			}
		}
		if entry.Running {
			resultTunnels = append(resultTunnels, entry)
			if entry.ConnectionsSupported {
				ports = append(ports, entry.LocalPort)
			}
			continue
		}
		resultTunnels = append(resultTunnels, entry)
	}

	counts, connErr := s.connectionCounts(ctx, ports)
	runningTunnels, totalConnections := 0, 0
	for index := range resultTunnels {
		tunnel := &resultTunnels[index]
		if !tunnel.Running {
			continue
		}
		runningTunnels++
		if !tunnel.ConnectionsSupported {
			continue
		}
		if connErr != nil {
			tunnel.ConnectionsError = connErr.Error()
			continue
		}
		tunnel.Connections = counts[tunnel.LocalPort]
		totalConnections += tunnel.Connections
	}

	kindNames := make(map[string]string)
	for _, item := range s.providers.Catalog() {
		kindNames[item.Kind] = item.Name
	}
	s.mu.RLock()
	rates := make(map[string]float64, len(s.accountRates))
	for providerID, rate := range s.accountRates {
		rates[providerID] = rate
	}
	s.mu.RUnlock()

	accounts := make([]DashboardAccount, 0)
	var totalRate float64
	hasTotalRate := false
	for _, account := range s.store.Providers() {
		processCount := providerProcessCounts[account.ID]
		entry := DashboardAccount{
			ProviderID:   account.ID,
			ProviderName: account.Name,
			Kind:         account.Kind,
			KindName:     kindNames[account.Kind],
			ProcessCount: processCount,
			Running:      processCount > 0,
		}
		if processCount > 0 {
			if rate, ok := rates[account.ID]; ok {
				value := int64(math.Round(rate))
				if value < 0 {
					value = 0
				}
				entry.RateBytesPerSec = &value
				totalRate += rate
				hasTotalRate = true
			}
		}
		accounts = append(accounts, entry)
	}

	result := DashboardLive{
		UpdatedAt:        now,
		Tunnels:          resultTunnels,
		Accounts:         accounts,
		RunningTunnels:   runningTunnels,
		TotalConnections: totalConnections,
	}
	if hasTotalRate {
		value := int64(math.Round(totalRate))
		if value < 0 {
			value = 0
		}
		result.TotalRateBytesPerSec = &value
	}
	return result
}

func (s *Service) connectionCounts(ctx context.Context, ports []int) (map[int]int, error) {
	targets := make(map[int]bool, len(ports))
	uniquePorts := make([]int, 0, len(ports))
	for _, port := range ports {
		if port < 1 || port > 65535 || targets[port] {
			continue
		}
		targets[port] = true
		uniquePorts = append(uniquePorts, port)
	}
	if len(uniquePorts) == 0 {
		return map[int]int{}, nil
	}

	s.connMu.Lock()
	defer s.connMu.Unlock()
	if s.connCache != nil && time.Since(s.connCachedAt) < connectionCacheTTL && portsCached(s.connPorts, targets) {
		return copyCounts(s.connCache), nil
	}
	counts, err := s.countConnections(ctx, uniquePorts)
	if err != nil {
		return nil, err
	}
	s.connCache = copyCounts(counts)
	s.connPorts = targets
	s.connCachedAt = time.Now()
	return counts, nil
}

func portsCached(cached, requested map[int]bool) bool {
	for port := range requested {
		if !cached[port] {
			return false
		}
	}
	return true
}

func copyCounts(counts map[int]int) map[int]int {
	copied := make(map[int]int, len(counts))
	for port, count := range counts {
		copied[port] = count
	}
	return copied
}
