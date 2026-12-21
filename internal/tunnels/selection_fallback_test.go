package tunnels

import (
	"context"
	"errors"
	"io"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

func testCandidate(providerID, nodeID string, latencies ...int) *candidate {
	return &candidate{
		node: provider.NodeWithProvider{
			ProviderID:   providerID,
			ProviderName: providerID,
			ProviderKind: "fake",
			Node: provider.Node{
				ID:        nodeID,
				Name:      nodeID,
				Status:    "online",
				Protocols: []string{"tcp"},
			},
		},
		latencies: latencies,
	}
}

func TestRankCandidateGroupsByMedianAndAccount(t *testing.T) {
	candidates := []*candidate{
		testCandidate("acc-a", "node-1", 100, 110, 90),
		testCandidate("acc-b", "node-1", 90, 90, 90),
		testCandidate("acc-a", "node-2", 120, 120, 120),
		testCandidate("acc-b", "node-2", 80, 80, 80),
	}

	groups, err := rankCandidateGroups(model.Tunnel{}, model.RuleStrategySpeed, candidates)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	if got := groups[0].key; got != "fake\x00node-2" {
		t.Fatalf("first group = %q, want node-2", got)
	}
	if len(groups[0].candidates) != 2 || groups[0].candidates[0].node.ProviderID != "acc-b" ||
		groups[0].candidates[1].node.ProviderID != "acc-a" {
		t.Fatalf("node-2 account order = %+v", groupProviders(groups[0]))
	}
	if len(groups[1].candidates) != 2 || groups[1].candidates[0].node.ProviderID != "acc-b" ||
		groups[1].candidates[1].node.ProviderID != "acc-a" {
		t.Fatalf("node-1 account order = %+v", groupProviders(groups[1]))
	}
}

func TestRankCandidateGroupsStrategyPreference(t *testing.T) {
	candidates := []*candidate{
		testCandidate("acc-a", "node-1", 100, 100, 100),
		testCandidate("acc-a", "node-2", 92, 92, 92),
	}
	nearCandidates := append([]*candidate(nil), candidates...)
	farCandidates := append(append([]*candidate(nil), candidates...), testCandidate("acc-a", "node-3", 80, 80, 80))
	tunnel := model.Tunnel{ProviderID: "acc-a", NodeID: "node-1"}

	near, err := rankCandidateGroups(tunnel, model.RuleStrategySpeed, nearCandidates)
	if err != nil {
		t.Fatal(err)
	}
	if near[0].key != "fake\x00node-1" {
		t.Fatalf("15ms 内应保留当前节点，实际首组 = %q", near[0].key)
	}

	far, err := rankCandidateGroups(tunnel, model.RuleStrategySpeed, farCandidates)
	if err != nil {
		t.Fatal(err)
	}
	// node-3 比当前节点快 20ms，超过切换阈值，应排在最前。
	if far[0].key != "fake\x00node-3" {
		t.Fatalf("超出阈值应选择最低中位数节点，实际首组 = %q", far[0].key)
	}

}

func TestRandomCandidateGroupsKeepPhysicalNodeGrouping(t *testing.T) {
	candidates := []*candidate{
		testCandidate("acc-a", "node-1"),
		testCandidate("acc-b", "node-1"),
		testCandidate("acc-a", "node-2"),
		testCandidate("acc-b", "node-2"),
		testCandidate("acc-a", "node-3"),
	}
	for attempt := 0; attempt < 20; attempt++ {
		groups, err := randomCandidateGroups(candidates)
		if err != nil {
			t.Fatal(err)
		}
		if len(groups) != 3 {
			t.Fatalf("groups = %d, want 3", len(groups))
		}
		seen := map[string]bool{}
		for _, group := range groups {
			if seen[group.key] {
				t.Fatalf("duplicate physical node group %q", group.key)
			}
			seen[group.key] = true
			if group.key == "fake\x00node-1" || group.key == "fake\x00node-2" {
				if len(group.candidates) != 2 {
					t.Fatalf("physical node %q accounts = %d, want 2", group.key, len(group.candidates))
				}
			}
		}
	}
}

func TestRankCandidateGroupsFallbackWithoutLatency(t *testing.T) {
	candidates := []*candidate{
		testCandidate("acc-a", "node-1"),
		testCandidate("acc-a", "node-2"),
		testCandidate("acc-b", "node-1"),
		testCandidate("acc-b", "node-2"),
	}
	groups, err := rankCandidateGroups(model.Tunnel{}, model.RuleStrategySpeed, candidates)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	if got := groupProviders(groups[0]); len(got) != 2 || got[0] != "acc-a" || got[1] != "acc-b" {
		t.Fatalf("first node accounts = %v", got)
	}
	if groups[0].key != "fake\x00node-1" || groups[1].key != "fake\x00node-2" {
		t.Fatalf("fallback order = %q, %q", groups[0].key, groups[1].key)
	}
}

func groupProviders(group candidateGroup) []string {
	result := make([]string, 0, len(group.candidates))
	for _, entry := range group.candidates {
		result = append(result, entry.node.ProviderID)
	}
	return result
}

type fakeProvisionAdapter struct {
	mu                 sync.Mutex
	nodes              map[string][]provider.Node
	failEnsure         map[string]error
	failRemove         map[string]error
	ensureCalls        []string
	ensurePorts        []int
	removeCalls        []string
	deleteCalls        []string
	remotes            map[string][]provider.Tunnel
	remoteName         string
	running            bool
	providerID         string
	tunnelIDs          []string
	startCalls         int
	processes          map[string][]string
	noNodeOptimization bool
	trafficLeft        map[string]int64
}

func (f *fakeProvisionAdapter) Kind() string                       { return "fake" }
func (f *fakeProvisionAdapter) Name() string                       { return "Fake" }
func (f *fakeProvisionAdapter) AuthMethods() []provider.AuthMethod { return nil }
func (f *fakeProvisionAdapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{
		Nodes: true, NodeOptimization: !f.noNodeOptimization, Tunnels: true, Process: true,
	}
}
func (f *fakeProvisionAdapter) Login(context.Context, string, map[string]string) (model.Provider, error) {
	return model.Provider{}, errors.New("not implemented")
}
func (f *fakeProvisionAdapter) BeginAuth(context.Context, string, map[string]string) (provider.AuthChallenge, error) {
	return provider.AuthChallenge{}, errors.New("not implemented")
}
func (f *fakeProvisionAdapter) PollAuth(context.Context, string) (provider.AuthResult, error) {
	return provider.AuthResult{}, errors.New("not implemented")
}
func (f *fakeProvisionAdapter) CancelAuth(string) {}
func (f *fakeProvisionAdapter) Tunnels(_ context.Context, accountID string) ([]provider.Tunnel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]provider.Tunnel(nil), f.remotes[accountID]...), nil
}
func (f *fakeProvisionAdapter) Nodes(_ context.Context, providerID string) ([]provider.Node, error) {
	return append([]provider.Node(nil), f.nodes[providerID]...), nil
}
func (f *fakeProvisionAdapter) AccountDetail(_ context.Context, providerID string) (provider.AccountDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	detail := provider.AccountDetail{ProviderID: providerID, Kind: "fake"}
	if left, ok := f.trafficLeft[providerID]; ok {
		detail.Traffic.LeftMiB = &left
	}
	return detail, nil
}
func (f *fakeProvisionAdapter) StartProcess(_ context.Context, providerID string, tunnelIDs []string, _ provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.startCalls++
	if f.processes == nil {
		f.processes = make(map[string][]string)
	}
	for _, id := range tunnelIDs {
		if !slices.Contains(f.processes[providerID], id) {
			f.processes[providerID] = append(f.processes[providerID], id)
		}
	}
	f.syncStatusLocked()
	return f.statusLocked(), nil
}
func (f *fakeProvisionAdapter) StopProcess(providerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.processes, providerID)
	f.syncStatusLocked()
	return nil
}
func (f *fakeProvisionAdapter) StopTunnels(providerID string, tunnelIDs []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	targets := make(map[string]bool, len(tunnelIDs))
	for _, id := range tunnelIDs {
		targets[id] = true
	}
	remaining := make([]string, 0, len(f.processes[providerID]))
	for _, id := range f.processes[providerID] {
		if !targets[id] {
			remaining = append(remaining, id)
		}
	}
	if len(remaining) == 0 {
		delete(f.processes, providerID)
	} else {
		f.processes[providerID] = remaining
	}
	f.syncStatusLocked()
	return nil
}
func (f *fakeProvisionAdapter) ProcessStatus() provider.ProcessStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusLocked()
}
func (f *fakeProvisionAdapter) Processes() []provider.ProcessStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	providers := make([]string, 0, len(f.processes))
	for providerID := range f.processes {
		providers = append(providers, providerID)
	}
	slices.Sort(providers)
	result := make([]provider.ProcessStatus, 0, len(providers))
	for _, providerID := range providers {
		result = append(result, f.providerStatusLocked(providerID, f.processes[providerID]))
	}
	return result
}
func (f *fakeProvisionAdapter) syncStatusLocked() {
	providers := make([]string, 0, len(f.processes))
	for providerID := range f.processes {
		providers = append(providers, providerID)
	}
	slices.Sort(providers)
	f.running = len(providers) > 0
	f.providerID = ""
	f.tunnelIDs = nil
	for _, providerID := range providers {
		if f.providerID == "" {
			f.providerID = providerID
		}
		f.tunnelIDs = append(f.tunnelIDs, f.processes[providerID]...)
	}
}
func (f *fakeProvisionAdapter) providerStatusLocked(providerID string, tunnelIDs []string) provider.ProcessStatus {
	status := provider.ProcessStatus{
		State:         provider.ProcessRunning,
		Running:       true,
		ProviderID:    providerID,
		TunnelIDs:     append([]string(nil), tunnelIDs...),
		ClientReady:   true,
		ClientVersion: "test",
	}
	return status
}
func (f *fakeProvisionAdapter) statusLocked() provider.ProcessStatus {
	status := provider.ProcessStatus{
		State:         provider.ProcessStopped,
		TunnelIDs:     []string{},
		ProviderID:    f.providerID,
		ClientReady:   true,
		ClientVersion: "test",
	}
	if f.running {
		status.State = provider.ProcessRunning
		status.Running = true
		status.ProviderID = f.providerID
		status.TunnelIDs = append([]string(nil), f.tunnelIDs...)
	}
	return status
}
func (f *fakeProvisionAdapter) Logs(provider.LogQuery) provider.LogPage {
	return provider.LogPage{Entries: []provider.LogEntry{}}
}
func (f *fakeProvisionAdapter) ClearLogs() {}
func (f *fakeProvisionAdapter) EnsureTunnel(_ context.Context, accountID string, spec provider.TunnelSpec) (provider.Tunnel, error) {
	key := accountID + "|" + spec.Node.ID
	f.mu.Lock()
	f.ensureCalls = append(f.ensureCalls, key)
	f.ensurePorts = append(f.ensurePorts, spec.RemotePort)
	remotePort := spec.RemotePort
	if remotePort == 0 {
		remotePort = 20000 + len(f.ensureCalls)
	}
	err := f.failEnsure[key]
	f.mu.Unlock()
	if err != nil {
		return provider.Tunnel{}, err
	}
	name := spec.Name
	if f.remoteName != "" {
		name = f.remoteName
	}
	return provider.Tunnel{
		ID:            "remote-" + accountID + "-" + spec.Node.ID,
		Name:          name,
		Type:          spec.Protocol,
		Node:          spec.Node.Name,
		RemoteAddress: "remote.example.com:" + strconv.Itoa(remotePort),
		RemotePort:    remotePort,
		Enabled:       true,
	}, nil
}
func (f *fakeProvisionAdapter) RemoveTunnel(_ context.Context, accountID string, spec provider.TunnelSpec, _ string) error {
	key := accountID + "|" + spec.Node.ID
	f.mu.Lock()
	f.removeCalls = append(f.removeCalls, key)
	err := f.failRemove[key]
	f.mu.Unlock()
	return err
}

func (f *fakeProvisionAdapter) DeleteTunnel(_ context.Context, accountID, remoteID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls = append(f.deleteCalls, accountID+"|"+remoteID)
	return nil
}

func setupFallbackService(t *testing.T, failEnsure, failRemove map[string]error) (*Service, *store.Store, *fakeProvisionAdapter, string) {
	t.Helper()
	data := store.New()
	for _, item := range []model.Provider{
		{ID: "acc-a", Name: "Account A", Kind: "fake"},
		{ID: "acc-b", Name: "Account B", Kind: "fake"},
	} {
		if _, err := data.SaveProviderSession(item, []byte("token")); err != nil {
			t.Fatalf("保存测试账户失败: %v", err)
		}
	}
	nodes := []provider.Node{
		{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp"}},
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp"}},
	}
	adapter := &fakeProvisionAdapter{
		nodes: map[string][]provider.Node{
			"acc-a": nodes,
			"acc-b": nodes,
		},
		failEnsure: failEnsure,
		failRemove: failRemove,
	}
	manager := provider.NewManager(data)
	manager.Register(adapter)
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "test", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatalf("创建测试隧道失败: %v", err)
	}
	service := New(data, manager, log.New(io.Discard, "", 0))
	return service, data, adapter, tunnel.ID
}

func TestDeploySavesProviderGeneratedRemoteName(t *testing.T) {
	service, _, adapter, tunnelID := setupFallbackService(t, nil, nil)
	adapter.remoteName = "3f2a9c1e0b7d4e6fa1c2d3e4f5a6b7c8"

	started, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("启动隧道失败: %v", err)
	}
	if started.RemoteName != adapter.remoteName {
		t.Fatalf("远端名称 = %q, want %q", started.RemoteName, adapter.remoteName)
	}
}

func TestManualNodeModeUsesSelectedNodeWithoutSelectionRecord(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	manual, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "manual", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8081,
		NodeMode:   model.NodeModeManual,
		ProviderID: "acc-b", ProviderName: "Account B",
		NodeID: "node-2", NodeName: "Node 2",
	})
	if err != nil {
		t.Fatalf("创建普通隧道失败: %v", err)
	}
	started, err := service.Start(context.Background(), manual.ID)
	if err != nil {
		t.Fatalf("启动普通隧道失败: %v", err)
	}
	if started.ProviderID != "acc-b" || started.NodeID != "node-2" {
		t.Fatalf("普通隧道节点 = %s / %s", started.ProviderID, started.NodeID)
	}
	if !slices.Equal(adapter.ensureCalls, []string{"acc-b|node-2"}) {
		t.Fatalf("创建调用 = %v, want [acc-b|node-2]", adapter.ensureCalls)
	}
	if records := data.SelectionSummaries(); len(records) != 0 {
		t.Fatalf("普通创建不应生成优选记录: %+v", records)
	}
}

func TestScheduledTunnelExcludesNonOptimizableProvider(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	adapter.noNodeOptimization = true
	ruleNodes, err := service.providers.RuleNodes(context.Background(), "acc-a")
	if err != nil {
		t.Fatalf("读取规则节点失败: %v", err)
	}
	if len(ruleNodes) != 0 {
		t.Fatalf("不支持优选的服务商不应进入规则节点池: %+v", ruleNodes)
	}
	_, err = service.Start(context.Background(), tunnelID)
	if err == nil || !strings.Contains(err.Error(), "普通创建") {
		t.Fatalf("调度启动应提示改用普通创建，实际 %v", err)
	}
	if len(adapter.ensureCalls) != 0 {
		t.Fatalf("不支持优选的服务商不应被调度创建: %v", adapter.ensureCalls)
	}
	if records := data.SelectionSummaries(); len(records) != 0 {
		t.Fatalf("被跳过的服务商不应生成优选记录: %+v", records)
	}
}

func TestDeployFallsBackToAnotherAccountForSameNode(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t,
		map[string]error{"acc-a|node-1": errors.New("节点已满载")},
		map[string]error{"acc-a|node-1": errors.New("清理接口不可用")},
	)

	started, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("切换到其他账户后应创建成功: %v", err)
	}
	if started.ProviderID != "acc-b" || started.NodeID != "node-1" {
		t.Fatalf("最终绑定 = %s / %s, want acc-b / node-1", started.ProviderID, started.NodeID)
	}
	if want := []string{"acc-a|node-1", "acc-b|node-1"}; !equalStrings(adapter.ensureCalls, want) {
		t.Fatalf("创建顺序 = %v, want %v", adapter.ensureCalls, want)
	}
	var cleanupCalls []string
	for _, call := range adapter.removeCalls {
		if call == "acc-a|node-1" {
			cleanupCalls = append(cleanupCalls, call)
		}
	}
	if len(cleanupCalls) == 0 {
		t.Fatal("创建失败后应尝试清理失败账户上的同名隧道")
	}

	record := latestSelection(t, data)
	if record.ChosenNodeID != "node-1" || record.ChosenName != "Node 1" || record.Error != "" {
		t.Fatalf("优选记录 = %+v", record)
	}
	if record.Strategy != model.RuleStrategySpeed {
		t.Fatalf("未绑定规则应默认按连接速度优选，实际策略 = %q", record.Strategy)
	}
	var failed, chosen int
	for _, probe := range record.Probes {
		if probe.ProviderID == "acc-a" && probe.NodeID == "node-1" {
			if probe.Excluded != model.ExcludeCreateFailed || !strings.Contains(probe.ExcludeReason, "节点已满载") {
				t.Fatalf("失败账户探针 = %+v", probe)
			}
			failed++
		}
		if probe.ProviderID == "acc-b" && probe.NodeID == "node-1" && probe.Chosen {
			chosen++
		}
	}
	if failed != 1 || chosen != 1 {
		t.Fatalf("失败探针 = %d, 最终探针 = %d", failed, chosen)
	}
}

func TestDeployFallsBackToNextNodeAfterAllAccountsFail(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, map[string]error{
		"acc-a|node-1": errors.New("节点不可创建"),
		"acc-b|node-1": errors.New("节点不可创建"),
	}, nil)

	started, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("切换下一个节点后应创建成功: %v", err)
	}
	if started.ProviderID != "acc-a" || started.NodeID != "node-2" {
		t.Fatalf("最终绑定 = %s / %s, want acc-a / node-2", started.ProviderID, started.NodeID)
	}
	want := []string{"acc-a|node-1", "acc-b|node-1", "acc-a|node-2"}
	if !equalStrings(adapter.ensureCalls, want) {
		t.Fatalf("创建顺序 = %v, want %v", adapter.ensureCalls, want)
	}
	record := latestSelection(t, data)
	if record.ChosenNodeID != "node-2" || record.Error != "" {
		t.Fatalf("优选记录 = %+v", record)
	}
}

func TestDeployRecordsFailureWhenAllCandidatesCannotBeCreated(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, map[string]error{
		"acc-a|node-1": errors.New("创建失败"),
		"acc-b|node-1": errors.New("创建失败"),
		"acc-a|node-2": errors.New("创建失败"),
		"acc-b|node-2": errors.New("创建失败"),
	}, nil)

	if _, err := service.Start(context.Background(), tunnelID); err == nil {
		t.Fatal("所有候选创建失败时应返回错误")
	}
	if len(adapter.ensureCalls) != 4 {
		t.Fatalf("尝试次数 = %d, want 4", len(adapter.ensureCalls))
	}
	record := latestSelection(t, data)
	if record.Error == "" || record.ChosenNodeID != "" {
		t.Fatalf("失败优选记录 = %+v", record)
	}
	for _, probe := range record.Probes {
		if probe.Excluded != model.ExcludeCreateFailed {
			t.Fatalf("所有候选都应记录创建失败: %+v", probe)
		}
	}
}

func TestDeploySkipsExhaustedAccountForItsOtherNodes(t *testing.T) {
	const limitMessage = "您的隧道数量已到达上限 (当前 2 + 创建 1 > 2), 请删除不必要的隧道后重试"
	service, data, adapter, tunnelID := setupFallbackService(t, map[string]error{
		"acc-a|node-1": &provider.TunnelLimitError{Message: limitMessage},
	}, nil)
	adapter.nodes["acc-b"] = []provider.Node{
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp"}},
	}

	started, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("切换下一个账号后应创建成功: %v", err)
	}
	if started.ProviderID != "acc-b" || started.NodeID != "node-2" {
		t.Fatalf("最终绑定 = %s / %s, want acc-b / node-2", started.ProviderID, started.NodeID)
	}
	if want := []string{"acc-a|node-1", "acc-b|node-2"}; !equalStrings(adapter.ensureCalls, want) {
		t.Fatalf("创建顺序 = %v, want %v", adapter.ensureCalls, want)
	}
	record := latestSelection(t, data)
	for _, probe := range record.Probes {
		if probe.ProviderID != "acc-a" || probe.NodeID != "node-2" {
			continue
		}
		if probe.Excluded != model.ExcludeCreateFailed || !strings.Contains(probe.ExcludeReason, "隧道数量已达上限") {
			t.Fatalf("同账号其余节点应被标记跳过: %+v", probe)
		}
		return
	}
	t.Fatal("缺少 acc-a / node-2 的优选探针")
}

func TestDeploySkipsAllNodesWhenOnlyAccountHitsTunnelLimit(t *testing.T) {
	const limitMessage = "您的隧道数量已到达上限 (当前 2 + 创建 1 > 2), 请删除不必要的隧道后重试"
	service, data, adapter, tunnelID := setupFallbackService(t, map[string]error{
		"acc-a|node-1": &provider.TunnelLimitError{Message: limitMessage},
	}, nil)
	if err := data.DeleteProvider("acc-b"); err != nil {
		t.Fatalf("删除测试账户失败: %v", err)
	}

	_, err := service.Start(context.Background(), tunnelID)
	if err == nil || !strings.Contains(err.Error(), limitMessage) {
		t.Fatalf("没有其他账号时应返回隧道上限错误，实际 %v", err)
	}
	if want := []string{"acc-a|node-1"}; !equalStrings(adapter.ensureCalls, want) {
		t.Fatalf("创建顺序 = %v, want %v", adapter.ensureCalls, want)
	}
	record := latestSelection(t, data)
	for _, probe := range record.Probes {
		if probe.Excluded != model.ExcludeCreateFailed {
			t.Fatalf("全部节点都应标记为创建失败或跳过: %+v", probe)
		}
	}
}

func TestDeploySkipsAllNodesWhenAllAccountsHitTunnelLimit(t *testing.T) {
	const limitMessage = "您的隧道数量已到达上限 (当前 2 + 创建 1 > 2), 请删除不必要的隧道后重试"
	service, _, adapter, tunnelID := setupFallbackService(t, map[string]error{
		"acc-a|node-1": &provider.TunnelLimitError{Message: limitMessage},
		"acc-b|node-1": &provider.TunnelLimitError{Message: limitMessage},
	}, nil)

	_, err := service.Start(context.Background(), tunnelID)
	if err == nil || !strings.Contains(err.Error(), limitMessage) {
		t.Fatalf("所有账号达到隧道上限时应返回上限错误，实际 %v", err)
	}
	if want := []string{"acc-a|node-1", "acc-b|node-1"}; !equalStrings(adapter.ensureCalls, want) {
		t.Fatalf("创建顺序 = %v, want %v", adapter.ensureCalls, want)
	}
}

func TestAutoRemotePortIsRerandomizedOnEveryStart(t *testing.T) {
	service, _, adapter, tunnelID := setupFallbackService(t, nil, nil)

	first, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("首次启动失败: %v", err)
	}
	if first.RemotePort != 20001 {
		t.Fatalf("首次分配的随机端口 = %d, want 20001", first.RemotePort)
	}
	if want := []int{0}; !equalInts(adapter.ensurePorts, want) {
		t.Fatalf("首次创建请求端口 = %v, want %v（由服务商随机分配）", adapter.ensurePorts, want)
	}

	if _, err := service.Stop(tunnelID); err != nil {
		t.Fatalf("停止隧道失败: %v", err)
	}
	second, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("再次启动失败: %v", err)
	}
	if second.RemotePort == first.RemotePort {
		t.Fatalf("每次启动都应重新随机端口，实际仍为 %d", second.RemotePort)
	}
	if want := []int{0, 0}; !equalInts(adapter.ensurePorts, want) {
		t.Fatalf("再次创建请求端口 = %v, want %v", adapter.ensurePorts, want)
	}
	if !slices.Contains(adapter.removeCalls, "acc-a|node-1") {
		t.Fatalf("随机端口模式重启前应清理旧的远程隧道，清理记录 = %v", adapter.removeCalls)
	}
}

func TestFixedRemotePortKeepsBindingAcrossRestarts(t *testing.T) {
	service, data, adapter, tunnelID := setupFallbackService(t, nil, nil)
	if _, err := data.UpdateTunnel(tunnelID, model.EditTunnelRequest{
		Name: "test", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 23456,
	}); err != nil {
		t.Fatalf("更新固定端口隧道失败: %v", err)
	}

	if _, err := service.Start(context.Background(), tunnelID); err != nil {
		t.Fatalf("首次启动固定端口隧道失败: %v", err)
	}
	if _, err := service.Stop(tunnelID); err != nil {
		t.Fatalf("停止固定端口隧道失败: %v", err)
	}
	started, err := service.Start(context.Background(), tunnelID)
	if err != nil {
		t.Fatalf("再次启动固定端口隧道失败: %v", err)
	}
	if started.RemotePort != 23456 {
		t.Fatalf("固定端口 = %d, want 23456", started.RemotePort)
	}
	if want := []int{23456, 23456}; !equalInts(adapter.ensurePorts, want) {
		t.Fatalf("固定端口创建请求 = %v, want %v", adapter.ensurePorts, want)
	}
	if len(adapter.removeCalls) != 0 {
		t.Fatalf("同一节点重启固定端口隧道不应删除绑定，清理记录 = %v", adapter.removeCalls)
	}
}

func TestDeployNodeFollowUsesTargetBoundNode(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
	})
	if err != nil {
		t.Fatalf("创建目标隧道失败: %v", err)
	}
	target.ProviderID, target.ProviderName = "acc-b", "Account B"
	target.NodeID, target.NodeName = "node-2", "Node 2"
	target.RemotePort = 25000
	if err := data.SaveTunnelRuntime(target); err != nil {
		t.Fatalf("保存目标节点绑定失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 8081,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
	})
	if err != nil {
		t.Fatalf("创建节点跟随隧道失败: %v", err)
	}

	started, err := service.Start(context.Background(), follower.ID)
	if err != nil {
		t.Fatalf("启动节点跟随隧道失败: %v", err)
	}
	if started.ProviderID != "acc-b" || started.NodeID != "node-2" {
		t.Fatalf("最终节点 = %s / %s, want acc-b / node-2", started.ProviderID, started.NodeID)
	}
	if want := []string{"acc-b|node-2", "acc-b|node-2"}; !equalStrings(adapter.ensureCalls, want) {
		t.Fatalf("创建顺序 = %v, want %v（只使用目标隧道节点，并同时启动目标隧道）", adapter.ensureCalls, want)
	}
	startedTarget, ok := service.Get(target.ID)
	if !ok || startedTarget.Status != "running" || startedTarget.ProviderID != "acc-b" || startedTarget.NodeID != "node-2" {
		t.Fatalf("目标隧道应随节点跟随隧道一起启动: %+v", startedTarget)
	}
}

func TestStartNodeFollowStartsUnboundTargetTogether(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{
		{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp", "udp"}},
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp", "udp"}},
	}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "固定节点", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{ProviderID: "acc-b", NodeID: "node-2", NodeName: "Node 2"}},
	})
	if err != nil {
		t.Fatalf("创建测试规则失败: %v", err)
	}
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "tcp", Protocol: "tcp", RuleID: rule.ID, LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
	})
	if err != nil {
		t.Fatalf("创建未启动的目标隧道失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp", Protocol: "udp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
	})
	if err != nil {
		t.Fatalf("创建节点跟随隧道失败: %v", err)
	}

	started, err := service.Start(context.Background(), follower.ID)
	if err != nil {
		t.Fatalf("启动节点跟随隧道时应同时启动未运行的目标隧道: %v", err)
	}
	if started.Status != "running" || started.ProviderID != "acc-b" || started.NodeID != "node-2" || started.RemotePort != 25001 {
		t.Fatalf("跟随隧道绑定 = %+v", started)
	}
	startedTarget, _ := service.Get(target.ID)
	if startedTarget.Status != "running" || startedTarget.ProviderID != "acc-b" || startedTarget.NodeID != "node-2" || startedTarget.RemotePort != 25000 {
		t.Fatalf("目标隧道绑定 = %+v", startedTarget)
	}
	if data.ActiveTunnelID() != target.ID {
		t.Fatalf("节点跟随组的活动隧道 = %q, want %q", data.ActiveTunnelID(), target.ID)
	}
}

func TestStartNodeFollowGroupWhileTargetRunning(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{
		{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp", "udp"}},
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp", "udp"}},
	}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "固定节点", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{ProviderID: "acc-b", NodeID: "node-2", NodeName: "Node 2"}},
	})
	if err != nil {
		t.Fatalf("创建测试规则失败: %v", err)
	}
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "tcp", Protocol: "tcp", RuleID: rule.ID, LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
	})
	if err != nil {
		t.Fatalf("创建目标 TCP 隧道失败: %v", err)
	}
	if _, err := service.Start(context.Background(), target.ID); err != nil {
		t.Fatalf("启动目标 TCP 隧道失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp", Protocol: "udp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
	})
	if err != nil {
		t.Fatalf("创建节点跟随 UDP 隧道失败: %v", err)
	}

	started, err := service.Start(context.Background(), follower.ID)
	if err != nil {
		t.Fatalf("目标运行时启动节点跟随隧道失败: %v", err)
	}
	if started.Status != "running" || started.RemotePort != 25001 || started.NodeID != "node-2" {
		t.Fatalf("UDP 绑定 = status=%s port=%d node=%s", started.Status, started.RemotePort, started.NodeID)
	}
	startedTarget, _ := service.Get(target.ID)
	if startedTarget.Status != "running" || startedTarget.RemotePort != 25000 {
		t.Fatalf("目标 TCP 应保持运行与原端口: %+v", startedTarget)
	}

	for _, reselect := range []bool{false, true} {
		restarted, err := service.Restart(t.Context(), follower.ID, reselect)
		leader, _ := service.Get(target.ID)
		if err != nil || restarted.Status != "running" || restarted.RemotePort != 25001 ||
			leader.Status != "running" || leader.RemotePort != 25000 || data.ActiveTunnelID() != target.ID {
			t.Fatalf("从跟随成员重启后应保持组长和组员配置，重新优选=%t，组长=%+v，组员=%+v，错误=%v", reselect, leader, restarted, err)
		}
	}

	stopped, err := service.Stop(follower.ID)
	if err != nil {
		t.Fatalf("停止节点跟随组失败: %v", err)
	}
	if stopped.Status != "stopped" {
		t.Fatalf("停止后 UDP 状态 = %q", stopped.Status)
	}
	stoppedTarget, _ := service.Get(target.ID)
	if stoppedTarget.Status != "stopped" {
		t.Fatalf("停止组内成员后目标隧道也应停止，实际状态 = %q", stoppedTarget.Status)
	}
	if data.ActiveTunnelID() != "" {
		t.Fatalf("停止节点跟随组后活动隧道 ID = %q", data.ActiveTunnelID())
	}
}

func TestStartManyManagedGroupAndRejectCrossGroup(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{
		{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp", "udp"}},
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp", "udp"}},
	}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "tcp", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
	})
	if err != nil {
		t.Fatalf("创建目标 TCP 隧道失败: %v", err)
	}
	target.ProviderID, target.ProviderName = "acc-a", "Account A"
	target.NodeID, target.NodeName = "node-1", "Node 1"
	target.RemotePort = 25000
	if err := data.SaveTunnelRuntime(target); err != nil {
		t.Fatalf("保存目标节点绑定失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp", Protocol: "udp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
	})
	if err != nil {
		t.Fatalf("创建节点跟随 UDP 隧道失败: %v", err)
	}
	other, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "other", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25002,
	})
	if err != nil {
		t.Fatalf("创建独立隧道失败: %v", err)
	}

	started, err := service.StartMany(context.Background(), []string{target.ID, follower.ID})
	if err != nil {
		t.Fatalf("批量启动同一跟随组失败: %v", err)
	}
	if len(started) != 2 || started[0].Status != "running" || started[1].Status != "running" {
		t.Fatalf("批量启动结果 = %+v", started)
	}
	if adapter.startCalls != 1 {
		t.Fatalf("同一跟随组应只部署一次，实际启动 %d 次", adapter.startCalls)
	}
	if data.ActiveTunnelID() != target.ID {
		t.Fatalf("活动隧道 = %q, want %q", data.ActiveTunnelID(), target.ID)
	}
	if _, err := service.StartMany(context.Background(), []string{target.ID, follower.ID}); err != nil {
		t.Fatalf("再次启动已运行组应直接返回: %v", err)
	}
	if adapter.startCalls != 1 {
		t.Fatalf("已运行的组不应重新部署，启动次数 = %d", adapter.startCalls)
	}

	_, err = service.StartMany(context.Background(), []string{follower.ID, other.ID})
	var validation *provider.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("跨组批量启动应返回校验错误，实际 %T %v", err, err)
	}

	stopped, err := service.StopMany([]string{follower.ID})
	if err != nil {
		t.Fatalf("批量停止受管隧道失败: %v", err)
	}
	if len(stopped) != 1 || stopped[0].Status != "stopped" {
		t.Fatalf("批量停止结果 = %+v", stopped)
	}
	stoppedTarget, _ := service.Get(target.ID)
	if stoppedTarget.Status != "stopped" {
		t.Fatalf("停止组内成员后目标隧道应停止，实际 %q", stoppedTarget.Status)
	}
	if data.ActiveTunnelID() != "" {
		t.Fatalf("停止后活动隧道 ID = %q", data.ActiveTunnelID())
	}
}

func TestStartNodeFollowRerandomizesAutoFollower(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{
		{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp", "udp"}},
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp", "udp"}},
	}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
	})
	if err != nil {
		t.Fatalf("创建目标隧道失败: %v", err)
	}
	target.ProviderID, target.ProviderName = "acc-a", "Account A"
	target.NodeID, target.NodeName = "node-1", "Node 1"
	target.RemotePort = 25000
	if err := data.SaveTunnelRuntime(target); err != nil {
		t.Fatalf("保存目标节点绑定失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp", Protocol: "udp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatalf("创建自动端口节点跟随隧道失败: %v", err)
	}

	first, err := service.Start(context.Background(), follower.ID)
	if err != nil {
		t.Fatalf("首次启动节点跟随组失败: %v", err)
	}
	if want := []int{25000, 0}; !equalInts(adapter.ensurePorts, want) {
		t.Fatalf("首次创建请求端口 = %v, want %v", adapter.ensurePorts, want)
	}
	if _, err := service.Stop(follower.ID); err != nil {
		t.Fatalf("停止节点跟随组失败: %v", err)
	}
	second, err := service.Start(context.Background(), follower.ID)
	if err != nil {
		t.Fatalf("再次启动节点跟随组失败: %v", err)
	}
	if second.RemotePort == first.RemotePort {
		t.Fatalf("节点跟随的随机端口隧道每次启动应重新随机，实际仍为 %d", second.RemotePort)
	}
	if want := []int{25000, 0, 25000, 0}; !equalInts(adapter.ensurePorts, want) {
		t.Fatalf("再次创建请求端口 = %v, want %v", adapter.ensurePorts, want)
	}
	if len(adapter.removeCalls) == 0 {
		t.Fatal("随机端口跟随隧道重新启动前应清理旧远端隧道")
	}
}

func TestDeployNodeFollowDoesNotStartWithoutAvailableTarget(t *testing.T) {
	t.Run("目标无法启动", func(t *testing.T) {
		service, data, adapter, _ := setupFallbackService(t, nil, nil)
		adapter.nodes = map[string][]provider.Node{"acc-a": {}, "acc-b": {}}
		target, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
			RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
		})
		if err != nil {
			t.Fatalf("创建目标隧道失败: %v", err)
		}
		follower, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
			LocalIP: "127.0.0.1", LocalPort: 8081,
			RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
		})
		if err != nil {
			t.Fatalf("创建节点跟随隧道失败: %v", err)
		}
		if _, err := service.Start(context.Background(), follower.ID); err == nil {
			t.Fatal("目标隧道无法启动时，跟随隧道也不应启动")
		}
		if len(adapter.ensureCalls) != 0 {
			t.Fatalf("不应创建远端隧道，实际调用: %v", adapter.ensureCalls)
		}
	})

	t.Run("目标已删除", func(t *testing.T) {
		service, data, adapter, _ := setupFallbackService(t, nil, nil)
		target, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		})
		if err != nil {
			t.Fatalf("创建目标隧道失败: %v", err)
		}
		follower, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
			LocalIP: "127.0.0.1", LocalPort: 8081,
			RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
		})
		if err != nil {
			t.Fatalf("创建节点跟随隧道失败: %v", err)
		}
		if err := data.DeleteTunnel(target.ID); err != nil {
			t.Fatalf("删除目标隧道失败: %v", err)
		}
		if _, err := service.Start(context.Background(), follower.ID); err == nil || !strings.Contains(err.Error(), "没有可用的指定隧道") {
			t.Fatalf("目标隧道不存在时不应启动，实际错误: %v", err)
		}
		if len(adapter.ensureCalls) != 0 {
			t.Fatalf("不应创建远端隧道，实际调用: %v", adapter.ensureCalls)
		}
	})

	t.Run("目标节点离线", func(t *testing.T) {
		service, data, adapter, _ := setupFallbackService(t, nil, nil)
		adapter.nodes["acc-b"] = []provider.Node{{
			ID: "node-2", Name: "Node 2", Status: "offline", Protocols: []string{"tcp"},
		}}
		target, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		})
		if err != nil {
			t.Fatalf("创建目标隧道失败: %v", err)
		}
		target.ProviderID, target.ProviderName = "acc-b", "Account B"
		target.NodeID, target.NodeName = "node-2", "Node 2"
		if err := data.SaveTunnelRuntime(target); err != nil {
			t.Fatalf("保存目标节点绑定失败: %v", err)
		}
		follower, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
			LocalIP: "127.0.0.1", LocalPort: 8081,
		})
		if err != nil {
			t.Fatalf("创建节点跟随隧道失败: %v", err)
		}
		if _, err := service.Start(context.Background(), follower.ID); err == nil || !strings.Contains(err.Error(), "跟随的节点不可用") {
			t.Fatalf("目标节点离线时不应启动，实际错误: %v", err)
		}
		if len(adapter.ensureCalls) != 0 {
			t.Fatalf("不应创建远端隧道，实际调用: %v", adapter.ensureCalls)
		}
	})

	t.Run("目标节点出现相同协议端口", func(t *testing.T) {
		service, data, adapter, _ := setupFallbackService(t, nil, nil)
		target, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		})
		if err != nil {
			t.Fatalf("创建目标隧道失败: %v", err)
		}
		follower, err := data.CreateTunnel(model.CreateTunnelRequest{
			Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
			LocalIP: "127.0.0.1", LocalPort: 8081,
			RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25001,
		})
		if err != nil {
			t.Fatalf("创建节点跟随隧道失败: %v", err)
		}
		target.ProviderID, target.ProviderName = "acc-b", "Account B"
		target.NodeID, target.NodeName = "node-2", "Node 2"
		target.RemotePort = 25001
		if err := data.SaveTunnelRuntime(target); err != nil {
			t.Fatalf("保存目标节点绑定失败: %v", err)
		}
		if _, err := service.Start(context.Background(), follower.ID); err == nil || !strings.Contains(err.Error(), "相同") {
			t.Fatalf("协议、外网端口和节点相同时不应启动，实际错误: %v", err)
		}
		if len(adapter.ensureCalls) != 0 {
			t.Fatalf("不应创建远端隧道，实际调用: %v", adapter.ensureCalls)
		}
	})
}

func TestStartPortFollowGroupWhileTargetRunning(t *testing.T) {
	service, data, adapter, _ := setupFallbackService(t, nil, nil)
	nodes := []provider.Node{
		{ID: "node-1", Name: "Node 1", Status: "online", Protocols: []string{"tcp", "udp"}},
		{ID: "node-2", Name: "Node 2", Status: "online", Protocols: []string{"tcp", "udp"}},
	}
	adapter.nodes = map[string][]provider.Node{"acc-a": nodes, "acc-b": nodes}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "固定节点", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{ProviderID: "acc-b", NodeID: "node-2", NodeName: "Node 2"}},
	})
	if err != nil {
		t.Fatalf("创建测试规则失败: %v", err)
	}
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "tcp", Protocol: "tcp", RuleID: rule.ID, LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 25000,
	})
	if err != nil {
		t.Fatalf("创建目标 TCP 隧道失败: %v", err)
	}
	if _, err := service.Start(context.Background(), target.ID); err != nil {
		t.Fatalf("启动目标 TCP 隧道失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp", Protocol: "udp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 3389,
		RemotePortMode: model.RemotePortMatch,
	})
	if err != nil {
		t.Fatalf("创建跟随端口 UDP 隧道失败: %v", err)
	}

	started, err := service.Start(context.Background(), follower.ID)
	if err != nil {
		t.Fatalf("目标 TCP 运行时启动同端口 UDP 隧道失败: %v", err)
	}
	if started.Protocol != "udp" || started.ProviderID != "acc-b" || started.NodeID != "node-2" {
		t.Fatalf("UDP 绑定 = protocol=%s provider=%s node=%s", started.Protocol, started.ProviderID, started.NodeID)
	}
	if started.RemotePort != 25000 {
		t.Fatalf("UDP 公网端口 = %d, want 25000", started.RemotePort)
	}
	if started.Status != "running" {
		t.Fatalf("UDP 状态 = %q, want running", started.Status)
	}
}

func equalInts(first, second []int) bool {
	if len(first) != len(second) {
		return false
	}
	for index := range first {
		if first[index] != second[index] {
			return false
		}
	}
	return true
}

func latestSelection(t *testing.T, data *store.Store) model.SelectionRecord {
	t.Helper()
	summaries := data.SelectionSummaries()
	if len(summaries) == 0 {
		t.Fatal("没有保存优选记录")
	}
	record, ok := data.SelectionByID(summaries[0].ID)
	if !ok {
		t.Fatal("优选摘要对应的完整记录不存在")
	}
	return record
}

func equalStrings(first, second []string) bool {
	if len(first) != len(second) {
		return false
	}
	for index := range first {
		if first[index] != second[index] {
			return false
		}
	}
	return true
}
