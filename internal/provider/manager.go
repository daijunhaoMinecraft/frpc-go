package provider

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
)

// ProviderLookup 用于根据 providerId 找到账户类型。
type ProviderLookup interface {
	ProviderByID(id string) (model.Provider, bool)
	Providers() []model.Provider
}

// Manager 管理服务商适配器，并对外提供与具体服务商无关的 API 语义。
type Manager struct {
	store ProviderLookup

	mu                sync.RWMutex
	adapters          []Adapter
	byKind            map[string]Adapter
	authKinds         map[string]string
	logSession        string
	activeKind        string
	activeLocalTunnel string
	managedBindings   map[string]*managedBinding
	processMu         sync.Mutex
}

type managedBinding struct {
	providerID string
	kind       string
	localIDs   []string
	tunnelIDs  []string
}

func NewManager(store ProviderLookup) *Manager {
	return &Manager{
		store:           store,
		byKind:          make(map[string]Adapter),
		authKinds:       make(map[string]string),
		managedBindings: make(map[string]*managedBinding),
		logSession:      rand.Text(),
	}
}

func (m *Manager) Register(adapter Adapter) {
	if adapter == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	kind := adapter.Kind()
	if _, exists := m.byKind[kind]; exists {
		return
	}
	m.adapters = append(m.adapters, adapter)
	m.byKind[kind] = adapter
}

func (m *Manager) Catalog() []CatalogItem {
	m.mu.RLock()
	defer m.mu.RUnlock()

	items := make([]CatalogItem, 0, len(m.adapters))
	for _, adapter := range m.adapters {
		items = append(items, CatalogItem{
			Kind:         adapter.Kind(),
			Name:         adapter.Name(),
			AuthMethods:  adapter.AuthMethods(),
			Capabilities: adapter.Capabilities(),
		})
	}
	return items
}

func (m *Manager) Login(ctx context.Context, kind, authType string, credentials map[string]string) (model.Provider, error) {
	adapter, ok := m.adapterForKind(kind)
	if !ok {
		return model.Provider{}, &ValidationError{Message: fmt.Sprintf("暂不支持服务商「%s」", kind)}
	}
	provider, err := adapter.Login(ctx, authType, credentials)
	if err != nil {
		return model.Provider{}, err
	}
	if provider.Kind == "" {
		provider.Kind = kind
	}
	return provider, nil
}

func (m *Manager) BeginAuth(ctx context.Context, kind, method string, credentials map[string]string) (AuthChallenge, error) {
	adapter, ok := m.adapterForKind(kind)
	if !ok {
		return AuthChallenge{}, &ValidationError{Message: fmt.Sprintf("暂不支持服务商「%s」", kind)}
	}
	challenge, err := adapter.BeginAuth(ctx, method, credentials)
	if err != nil {
		return AuthChallenge{}, err
	}
	m.mu.Lock()
	m.authKinds[challenge.RequestID] = kind
	m.mu.Unlock()
	return challenge, nil
}

func (m *Manager) PollAuth(ctx context.Context, requestID string) (AuthResult, error) {
	m.mu.RLock()
	kind, ok := m.authKinds[requestID]
	adapter := m.byKind[kind]
	m.mu.RUnlock()
	if !ok || adapter == nil {
		return AuthResult{}, &NotFoundError{Message: "登录请求不存在，请重新发起"}
	}
	result, err := adapter.PollAuth(ctx, requestID)
	if err != nil {
		return AuthResult{}, err
	}
	if result.Status == AuthStatusAuthorized {
		m.mu.Lock()
		delete(m.authKinds, requestID)
		m.mu.Unlock()
	}
	return result, nil
}

func (m *Manager) CancelAuth(requestID string) {
	m.mu.Lock()
	kind, ok := m.authKinds[requestID]
	adapter := m.byKind[kind]
	delete(m.authKinds, requestID)
	m.mu.Unlock()
	if ok && adapter != nil {
		adapter.CancelAuth(requestID)
	}
}

func (m *Manager) Tunnels(ctx context.Context, providerID string) ([]Tunnel, error) {
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return nil, err
	}
	tunnels, err := adapter.Tunnels(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if tunnels == nil {
		tunnels = []Tunnel{}
	}
	return tunnels, nil
}

func (m *Manager) Nodes(ctx context.Context, providerID string) ([]Node, error) {
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return nil, err
	}
	nodes, err := adapter.Nodes(ctx, providerID)
	if err != nil {
		return nil, err
	}
	visible := make([]Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Unavailable {
			continue
		}
		if node.Protocols == nil {
			node.Protocols = []string{}
		}
		visible = append(visible, node)
	}
	return visible, nil
}

func (m *Manager) AllNodes(ctx context.Context) ([]NodeWithProvider, error) {
	return m.collectNodes(ctx, m.store.Providers(), false)
}

// AccountDetail 读取账户的实时详细资料。适配器没有实现 AccountInformer 时返回校验错误，
// 前端会退化为提示，而不是展示过期快照。
func (m *Manager) AccountDetail(ctx context.Context, providerID string) (AccountDetail, error) {
	account, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return AccountDetail{}, err
	}
	informer, ok := adapter.(AccountInformer)
	if !ok {
		return AccountDetail{}, &ValidationError{Message: "该服务商不支持读取账户详细资料"}
	}
	detail, err := informer.AccountDetail(ctx, providerID)
	if err != nil {
		return AccountDetail{}, err
	}
	detail.ProviderID = providerID
	if detail.Kind == "" {
		detail.Kind = adapter.Kind()
	}
	if detail.Username == "" {
		detail.Username = account.AccountName
	}
	if detail.Email == "" {
		detail.Email = account.Email
	}
	if detail.Group == "" {
		detail.Group = account.FriendlyGroup
	}
	if detail.RealNameStatus == "" {
		if detail.RealName {
			detail.RealNameStatus = "已实名"
		} else {
			detail.RealNameStatus = "未实名"
		}
	}
	if detail.FetchedAt.IsZero() {
		detail.FetchedAt = time.Now().UTC()
	}
	return detail, nil
}

// AccountTrafficHistory 读取账户最近的流量消耗。适配器没有实现 TrafficHistoryProvider
// 时返回空列表，前端只隐藏趋势图。
func (m *Manager) AccountTrafficHistory(ctx context.Context, providerID string, days int) (AccountTrafficHistory, error) {
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return AccountTrafficHistory{}, err
	}
	reader, ok := adapter.(TrafficHistoryProvider)
	if !ok {
		return AccountTrafficHistory{}, &ValidationError{Message: "该服务商不支持读取流量历史"}
	}
	if days <= 0 {
		days = 30
	}
	if days > 32 {
		days = 32
	}
	history, err := reader.TrafficHistory(ctx, providerID, days)
	if err != nil {
		return AccountTrafficHistory{}, err
	}
	history.ProviderID = providerID
	if history.Kind == "" {
		history.Kind = adapter.Kind()
	}
	if history.Granularity == "" {
		history.Granularity = "day"
	}
	if history.Unit == "" {
		history.Unit = "bytes"
	}
	if history.Points == nil {
		history.Points = []TrafficPoint{}
	}
	if history.FetchedAt.IsZero() {
		history.FetchedAt = time.Now().UTC()
	}
	return history, nil
}

// RuleNodes 只返回完整的节点快照，避免将读取失败的账户从规则节点池移除。
func (m *Manager) RuleNodes(ctx context.Context, providerID string) ([]NodeWithProvider, error) {
	var nodes []NodeWithProvider
	var err error
	if providerID == "" {
		nodes, err = m.collectNodes(ctx, m.store.Providers(), true)
	} else {
		account, adapter, adapterErr := m.adapterForProvider(providerID)
		if adapterErr != nil {
			return nil, adapterErr
		}
		if !adapter.Capabilities().Nodes {
			return nil, &ValidationError{Message: "该服务商账户不支持读取节点"}
		}
		nodes, err = m.collectNodes(ctx, []model.Provider{account}, true)
	}
	if err != nil {
		return nil, err
	}
	optimizable := make([]NodeWithProvider, 0, len(nodes))
	for _, node := range nodes {
		if m.nodeOptimizationEnabled(node.ProviderID) {
			optimizable = append(optimizable, node)
		}
	}
	return optimizable, nil
}

// CanOptimizeNodes 返回账户所属服务商是否支持节点优选。
func (m *Manager) CanOptimizeNodes(providerID string) bool {
	return m.nodeOptimizationEnabled(providerID)
}

func (m *Manager) nodeOptimizationEnabled(providerID string) bool {
	_, adapter, err := m.adapterForProvider(providerID)
	return err == nil && adapter.Capabilities().NodeOptimization
}

func (m *Manager) collectNodes(ctx context.Context, accounts []model.Provider, requireComplete bool) ([]NodeWithProvider, error) {
	result := make([]NodeWithProvider, 0)
	failures := make([]string, 0)
	for _, account := range accounts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		adapter, ok := m.adapterForKind(account.Kind)
		if !ok || !adapter.Capabilities().Nodes {
			continue
		}
		nodes, err := m.Nodes(ctx, account.ID)
		if err != nil {
			failures = append(failures, account.Name)
			continue
		}
		for _, node := range nodes {
			result = append(result, NodeWithProvider{
				ProviderID:   account.ID,
				ProviderName: account.Name,
				ProviderKind: account.Kind,
				Node:         node,
			})
		}
	}
	if len(failures) > 0 && (requireComplete || len(result) == 0) {
		return nil, &UpstreamError{Message: fmt.Sprintf("节点列表读取失败：%s", strings.Join(failures, "、"))}
	}
	return result, nil
}

func (m *Manager) StartProcess(ctx context.Context, providerID string, tunnelIDs []string, options ProcessStartOptions) (ProcessStatus, error) {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	return m.startProcess(ctx, providerID, tunnelIDs, "", options)
}

func (m *Manager) startProcess(ctx context.Context, providerID string, tunnelIDs []string, localTunnelID string, options ProcessStartOptions) (ProcessStatus, error) {
	account, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return ProcessStatus{}, err
	}
	if options.OnReady != nil {
		onReady := options.OnReady
		var once sync.Once
		options.OnReady = func() { once.Do(onReady) }
	}
	useConfigFile := true
	if modeProvider, ok := adapter.(ConfigStartProvider); ok {
		useConfigFile = modeProvider.UseConfigFile()
	}
	useProcessPerTunnel := false
	if processProvider, ok := adapter.(PerTunnelProcessProvider); ok {
		useProcessPerTunnel = processProvider.UseProcessPerTunnel()
	}
	if configProvider, ok := adapter.(ConfigProvider); ok && useConfigFile && !useProcessPerTunnel {
		config, format, err := configProvider.BuildConfig(ctx, providerID, tunnelIDs)
		if err != nil {
			return ProcessStatus{}, err
		}
		options.ConfigText, options.ConfigFormat = config, format
		if flagProvider, ok := adapter.(ConfigFlagProvider); ok {
			options.ConfigFlag = flagProvider.ConfigFlag()
		}
		if options.ProxyProtocolV2 {
			options.ConfigText = AddProxyProtocolV2(options.ConfigText, options.ConfigFormat)
		}
	} else if !useConfigFile || useProcessPerTunnel {
		// 参数启动的服务商不应继承调用方或旧配置中的配置文件选项。
		// 按隧道分别启动的适配器会在内部为每条隧道构建独立配置。
		options.ConfigText = ""
		options.ConfigFormat = ""
		options.ConfigFlag = ""
	}
	status, err := adapter.StartProcess(ctx, providerID, tunnelIDs, options)
	if err != nil {
		return ProcessStatus{}, err
	}
	if status.ProviderID == "" {
		status.ProviderID = providerID
	}
	if status.ProviderName == "" {
		status.ProviderName = account.Name
	}
	if localTunnelID != "" {
		localIDs := normalizeProcessIDs(options.LocalTunnelIDs)
		if len(localIDs) == 0 {
			localIDs = []string{localTunnelID}
		} else if !slices.Contains(localIDs, localTunnelID) {
			localIDs = append([]string{localTunnelID}, localIDs...)
		}
		binding := &managedBinding{
			providerID: providerID,
			kind:       adapter.Kind(),
			localIDs:   localIDs,
			tunnelIDs:  normalizeProcessIDs(tunnelIDs),
		}
		m.mu.Lock()
		for _, id := range localIDs {
			if previous := m.managedBindings[id]; previous != nil {
				for _, previousID := range previous.localIDs {
					if m.managedBindings[previousID] == previous {
						delete(m.managedBindings, previousID)
					}
				}
			}
		}
		for _, id := range localIDs {
			m.managedBindings[id] = binding
		}
		m.activeKind = adapter.Kind()
		m.activeLocalTunnel = localTunnelID
		m.mu.Unlock()
	}
	status.LocalTunnelID = localTunnelID
	m.normalizeProcess(&status)
	return m.ProcessStatus(), nil
}

func (m *Manager) StopProcess(providerID string) error {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	return m.stopProcess(providerID)
}

// StopTunnelProcess 停止指定隧道对应的进程。支持独立进程的适配器只会停止命中的子进程，
// 不会影响同组其他仍在运行的隧道；旧适配器退化为停止整个进程。
func (m *Manager) StopTunnelProcess(providerID string, tunnelIDs []string) error {
	m.processMu.Lock()
	defer m.processMu.Unlock()
	if len(tunnelIDs) == 0 {
		return nil
	}
	if err := m.stopTunnelProcessLocked(providerID, tunnelIDs); err != nil {
		return err
	}
	m.clearBindingsForTunnels(providerID, tunnelIDs)
	return nil
}

func (m *Manager) stopTunnelProcessLocked(providerID string, tunnelIDs []string) error {
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return err
	}
	if stopper, ok := adapter.(TunnelProcessStopper); ok {
		return stopper.StopTunnels(providerID, tunnelIDs)
	}
	if m.isTunnelRunningLocked(providerID, tunnelIDs) {
		return m.stopProcessLocked(providerID)
	}
	return nil
}

// stopManagedProcessLocked 只停止受管隧道自己的进程；原有隧道及其他受管进程保持不变。
func (m *Manager) stopManagedProcessLocked(localTunnelID, providerID string, fallbackTunnelIDs []string) error {
	tunnelIDs := normalizeProcessIDs(fallbackTunnelIDs)
	if binding := m.bindingForLocal(localTunnelID); binding != nil {
		providerID = binding.providerID
		tunnelIDs = append([]string(nil), binding.tunnelIDs...)
	}
	if providerID == "" || len(tunnelIDs) == 0 {
		return nil
	}
	if err := m.stopTunnelProcessLocked(providerID, tunnelIDs); err != nil {
		return err
	}
	m.clearBindingsForTunnels(providerID, tunnelIDs)
	return nil
}

func (m *Manager) stopProcess(providerID string) error {
	if err := m.stopProcessLocked(providerID); err != nil {
		return err
	}
	m.clearBindingsForProvider(providerID)
	return nil
}

func (m *Manager) stopProcessLocked(providerID string) error {
	_, adapter, err := m.adapterForProvider(providerID)
	if err != nil {
		return err
	}
	return adapter.StopProcess(providerID)
}

func (m *Manager) ProcessStatus() ProcessStatus {
	runs, adapters, activeKind := m.collectRunningProcesses("")
	status := m.baseProcessStatus(adapters, activeKind, runs)
	status.LocalTunnelID = m.runningManagedLocalTunnelID(runs)
	m.normalizeProcess(&status)
	return status
}

func (m *Manager) baseProcessStatus(adapters []Adapter, activeKind string, runs []ProcessRun) ProcessStatus {
	var primary Adapter
	if activeKind != "" {
		if adapter, ok := m.adapterForKind(activeKind); ok && adapterHasProviderRuns(adapter, runs) {
			primary = adapter
		}
	}
	if primary == nil {
		for _, adapter := range adapters {
			if adapterHasProviderRuns(adapter, runs) {
				primary = adapter
				break
			}
		}
	}
	if primary == nil && activeKind != "" {
		primary, _ = m.adapterForKind(activeKind)
	}
	if primary == nil && len(adapters) > 0 {
		primary = adapters[0]
	}
	status := ProcessStatus{State: ProcessStopped, TunnelIDs: []string{}}
	if primary != nil {
		status = primary.ProcessStatus()
	}
	status.Runs = runs
	if len(runs) == 0 {
		status.Running = false
		if status.State == "" {
			status.State = ProcessStopped
		}
		return status
	}
	status.Running = true
	status.State = ProcessRunning
	status.TunnelIDs = make([]string, 0)
	seen := make(map[string]struct{})
	for _, run := range runs {
		if run.State == ProcessStarting {
			status.State = ProcessStarting
		}
		for _, tunnelID := range run.TunnelIDs {
			if _, exists := seen[tunnelID]; exists {
				continue
			}
			seen[tunnelID] = struct{}{}
			status.TunnelIDs = append(status.TunnelIDs, tunnelID)
		}
	}
	status.ProviderID = ""
	status.PID = 0
	for _, run := range runs {
		if status.ProviderID == "" {
			status.ProviderID = run.ProviderID
			status.PID = run.PID
		}
		if activeKind == "" {
			break
		}
		if provider, ok := m.store.ProviderByID(run.ProviderID); ok && provider.Kind == activeKind {
			status.ProviderID = run.ProviderID
			status.PID = run.PID
			break
		}
	}
	if status.ProviderID != "" {
		if provider, ok := m.store.ProviderByID(status.ProviderID); ok {
			status.ProviderName = provider.Name
		}
	}
	return status
}

func (m *Manager) collectRunningProcesses(providerID string) ([]ProcessRun, []Adapter, string) {
	m.mu.RLock()
	adapters := append([]Adapter(nil), m.adapters...)
	activeKind := m.activeKind
	m.mu.RUnlock()
	runs := make([]ProcessRun, 0)
	for _, adapter := range adapters {
		for _, process := range m.adapterProcesses(adapter) {
			if !process.Running {
				continue
			}
			if providerID != "" && process.ProviderID != providerID {
				continue
			}
			var startedAt *time.Time
			if process.StartedAt != nil {
				value := *process.StartedAt
				startedAt = &value
			}
			runs = append(runs, ProcessRun{
				ProviderID: process.ProviderID,
				PID:        process.PID,
				State:      process.State,
				StartedAt:  startedAt,
				TunnelIDs:  append([]string(nil), process.TunnelIDs...),
			})
		}
	}
	return runs, adapters, activeKind
}

func (m *Manager) adapterProcesses(adapter Adapter) []ProcessStatus {
	if lister, ok := adapter.(ProcessLister); ok {
		return lister.Processes()
	}
	return []ProcessStatus{adapter.ProcessStatus()}
}

func adapterHasProviderRuns(adapter Adapter, runs []ProcessRun) bool {
	if len(runs) == 0 {
		return false
	}
	for _, process := range runs {
		if process.ProviderID != "" {
			if _, ok := adapter.(ProcessLister); !ok {
				return adapter.ProcessStatus().Running
			}
			for _, candidate := range adapter.(ProcessLister).Processes() {
				if candidate.Running && candidate.ProviderID == process.ProviderID {
					return true
				}
			}
		}
	}
	return false
}

func (m *Manager) IsTunnelProcessRunning(providerID, tunnelID string) bool {
	if strings.TrimSpace(tunnelID) == "" {
		return false
	}
	return m.isTunnelRunningLocked(providerID, []string{tunnelID})
}

// IsProviderRunning 判断指定账户是否仍有任意独立 frpc 进程在运行。
func (m *Manager) IsProviderRunning(providerID string) bool {
	runs, _, _ := m.collectRunningProcesses(providerID)
	return len(runs) > 0
}

func (m *Manager) isTunnelRunningLocked(providerID string, tunnelIDs []string) bool {
	runs, _, _ := m.collectRunningProcesses(providerID)
	for _, run := range runs {
		for _, tunnelID := range tunnelIDs {
			if slices.Contains(run.TunnelIDs, tunnelID) {
				return true
			}
		}
	}
	return false
}

func (m *Manager) IsLocalTunnelRunning(localTunnelID string) bool {
	binding := m.bindingForLocal(localTunnelID)
	if binding == nil {
		return false
	}
	return m.isTunnelRunningLocked(binding.providerID, binding.tunnelIDs)
}

func (m *Manager) bindingForLocal(localTunnelID string) *managedBinding {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.managedBindings[localTunnelID]
}

func (m *Manager) runningManagedLocalTunnelID(runs []ProcessRun) string {
	m.mu.RLock()
	activeKind := m.activeKind
	activeLocal := m.activeLocalTunnel
	bindings := make([]struct {
		localID string
		binding *managedBinding
	}, 0, len(m.managedBindings))
	for localID, binding := range m.managedBindings {
		bindings = append(bindings, struct {
			localID string
			binding *managedBinding
		}{localID: localID, binding: binding})
	}
	m.mu.RUnlock()
	if activeLocal != "" {
		for _, entry := range bindings {
			if entry.localID == activeLocal && bindingHasRun(entry.binding, runs) {
				return activeLocal
			}
		}
	}
	for _, entry := range bindings {
		if (activeKind == "" || entry.binding.kind == activeKind) && bindingHasRun(entry.binding, runs) {
			return entry.localID
		}
	}
	for _, entry := range bindings {
		if bindingHasRun(entry.binding, runs) {
			return entry.localID
		}
	}
	return ""
}

func bindingHasRun(binding *managedBinding, runs []ProcessRun) bool {
	if binding == nil {
		return false
	}
	for _, run := range runs {
		if run.ProviderID != binding.providerID {
			continue
		}
		for _, tunnelID := range binding.tunnelIDs {
			if slices.Contains(run.TunnelIDs, tunnelID) {
				return true
			}
		}
	}
	return false
}

func (m *Manager) clearBindingsForTunnels(providerID string, tunnelIDs []string) {
	targets := make(map[string]struct{}, len(tunnelIDs))
	for _, tunnelID := range tunnelIDs {
		targets[tunnelID] = struct{}{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, binding := range m.managedBindings {
		if binding.providerID != providerID {
			continue
		}
		matched := false
		for _, tunnelID := range binding.tunnelIDs {
			if _, ok := targets[tunnelID]; ok {
				matched = true
				break
			}
		}
		if matched {
			activeMatched := m.activeLocalTunnel != "" && slices.Contains(binding.localIDs, m.activeLocalTunnel)
			for _, memberID := range binding.localIDs {
				if m.managedBindings[memberID] == binding {
					delete(m.managedBindings, memberID)
				}
			}
			if activeMatched {
				m.activeLocalTunnel = ""
			}
		}
	}
}

func (m *Manager) clearBindingsForProvider(providerID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for localID, binding := range m.managedBindings {
		if binding.providerID != providerID {
			continue
		}
		if m.activeLocalTunnel != "" && slices.Contains(binding.localIDs, m.activeLocalTunnel) {
			m.activeLocalTunnel = ""
		}
		delete(m.managedBindings, localID)
	}
}

func normalizeProcessIDs(ids []string) []string {
	result := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func (m *Manager) ProcessLogs(query LogQuery) LogPage {
	adapter, _ := m.currentAdapter()
	if adapter == nil {
		return LogPage{Entries: []LogEntry{}, Counts: map[string]int{}}
	}
	page := adapter.Logs(query)
	page.Source = m.logSession + ":" + adapter.Kind()
	if page.Entries == nil {
		page.Entries = []LogEntry{}
	}
	if page.Counts == nil {
		page.Counts = map[string]int{}
	}
	return page
}

func (m *Manager) ClearProcessLogs() {
	adapter, _ := m.currentAdapter()
	if adapter != nil {
		adapter.ClearLogs()
	}
}

func (m *Manager) normalizeProcess(status *ProcessStatus) {
	if status.TunnelIDs == nil {
		status.TunnelIDs = []string{}
	}
	if status.State == "" {
		status.State = ProcessStopped
	}
	if status.ProviderID != "" && status.ProviderName == "" {
		if account, ok := m.store.ProviderByID(status.ProviderID); ok {
			status.ProviderName = account.Name
		}
	}
}

func (m *Manager) adapterForKind(kind string) (Adapter, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	adapter, ok := m.byKind[kind]
	return adapter, ok
}

func (m *Manager) adapterForProvider(providerID string) (model.Provider, Adapter, error) {
	account, ok := m.store.ProviderByID(providerID)
	if !ok {
		return model.Provider{}, nil, &NotFoundError{Message: "提供商账户不存在"}
	}
	adapter, ok := m.adapterForKind(account.Kind)
	if !ok {
		return model.Provider{}, nil, &ValidationError{Message: fmt.Sprintf("提供商类型「%s」尚未接入", account.Kind)}
	}
	return account, adapter, nil
}

func (m *Manager) currentAdapter() (Adapter, string) {
	m.mu.RLock()
	active := m.byKind[m.activeKind]
	localTunnelID := m.activeLocalTunnel
	adapters := append([]Adapter(nil), m.adapters...)
	m.mu.RUnlock()
	if active != nil && active.ProcessStatus().Running {
		return active, localTunnelID
	}
	for _, adapter := range adapters {
		if adapter.ProcessStatus().Running {
			return adapter, ""
		}
	}
	if active != nil {
		return active, localTunnelID
	}
	if len(adapters) > 0 {
		return adapters[0], ""
	}
	return nil, ""
}
