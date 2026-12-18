package frpc

import (
	"testing"

	"frpc-go/internal/provider"
)

func startLogProcess(runner *Runner, names ...string) {
	tunnels := make([]provider.LogTunnel, 0, len(names))
	for _, name := range names {
		tunnels = append(tunnels, provider.LogTunnel{ID: name, Name: name})
	}
	runner.mu.Lock()
	runner.logTunnels = logTunnelNames(tunnels)
	runner.appendSystemLogLocked("frpc 已启动")
	runner.mu.Unlock()
}

func appendProcessOutput(runner *Runner, stream, text string) {
	runner.mu.Lock()
	runner.appendProcessLogLocked(stream, text)
	runner.mu.Unlock()
}

func logTexts(page provider.LogPage) []string {
	texts := make([]string, 0, len(page.Entries))
	for _, entry := range page.Entries {
		texts = append(texts, entry.Text)
	}
	return texts
}

func containsText(page provider.LogPage, want string) bool {
	for _, entry := range page.Entries {
		if entry.Text == want {
			return true
		}
	}
	return false
}

func TestRunnerLogsUseProcessTunnelsWithoutParsingOutput(t *testing.T) {
	runner := NewRunner()
	startLogProcess(runner, "WindowsMstsc", "RDP_UDP")

	outputs := []struct {
		stream string
		text   string
	}{
		{"stdout", "2026-12-16 19:41:53.675 [I] [sub/root_ext.go:59] 发行版本: OF_0.72.1_e260f95c_261204"},
		{"stdout", "2026/12/16 19:08:34 [I] [RDP_UDP] start proxy success"},
		{"stderr", "stderr 中没有隧道名的输出"},
	}
	for _, output := range outputs {
		appendProcessOutput(runner, output.stream, output.text)
	}

	for _, name := range []string{"WindowsMstsc", "RDP_UDP"} {
		page := runner.Logs(provider.LogQuery{Tunnel: name})
		if len(page.Entries) != len(outputs) {
			t.Fatalf("%s 应收到进程的全部输出，条数 = %d, want %d: %+v", name, len(page.Entries), len(outputs), page.Entries)
		}
		for _, output := range outputs {
			if !containsText(page, output.text) {
				t.Fatalf("%s 缺少进程输出 %q: %+v", name, output.text, page.Entries)
			}
		}
		if page.Counts[name] != len(outputs) || page.Counts[""] != 1 {
			t.Fatalf("%s 日志计数 = %+v", name, page.Counts)
		}
	}

	general := runner.Logs(provider.LogQuery{General: true})
	if len(general.Entries) != 1 || general.Entries[0].Stream != "system" || !containsText(general, "frpc 已启动") {
		t.Fatalf("系统日志只应包含进程生命周期事件: %+v", general.Entries)
	}
	unknown := runner.Logs(provider.LogQuery{Tunnel: "不存在"})
	if len(unknown.Entries) != 0 {
		t.Fatalf("未知隧道不应拿到日志: %+v", unknown.Entries)
	}
}

func TestRunnerLogsKeepProcessAssociationAcrossRestarts(t *testing.T) {
	runner := NewRunner()
	startLogProcess(runner, "WindowsMstsc")
	appendProcessOutput(runner, "stdout", "frpc version 0.51")
	appendProcessOutput(runner, "stdout", "输出里提到 [RDP_UDP] 也不表示归属 RDP_UDP")

	first := runner.Logs(provider.LogQuery{Tunnel: "WindowsMstsc"})
	if len(first.Entries) != 2 || first.NextCursor != 3 {
		t.Fatalf("第一段隧道日志 = %+v", first)
	}
	if other := runner.Logs(provider.LogQuery{Tunnel: "RDP_UDP"}); len(other.Entries) != 0 {
		t.Fatalf("不应根据输出文本把日志归到 RDP_UDP: %+v", other.Entries)
	}

	startLogProcess(runner, "RDP_UDP")
	appendProcessOutput(runner, "stdout", "第二条进程输出没有隧道名")
	appendProcessOutput(runner, "stderr", "输出里提到 [WindowsMstsc] 也不表示归属 WindowsMstsc")

	second := runner.Logs(provider.LogQuery{Tunnel: "RDP_UDP"})
	if len(second.Entries) != 2 ||
		!containsText(second, "第二条进程输出没有隧道名") ||
		!containsText(second, "输出里提到 [WindowsMstsc] 也不表示归属 WindowsMstsc") {
		t.Fatalf("RDP_UDP 应只拿到第二个进程的完整输出: %+v", second.Entries)
	}
	if containsText(second, "frpc version 0.51") {
		t.Fatalf("RDP_UDP 不应拿到第一个进程的输出: %+v", second.Entries)
	}
	afterFirst := runner.Logs(provider.LogQuery{Tunnel: "WindowsMstsc", After: first.NextCursor})
	if len(afterFirst.Entries) != 0 {
		t.Fatalf("第一个进程的隧道不应拿到重启后的输出: %+v", afterFirst.Entries)
	}
	if first.Counts["WindowsMstsc"] != 2 || first.Counts["RDP_UDP"] != 0 || first.Counts[""] != 1 {
		t.Fatalf("第一段计数 = %+v", first.Counts)
	}
	if second.Counts["WindowsMstsc"] != 2 || second.Counts["RDP_UDP"] != 2 || second.Counts[""] != 2 {
		t.Fatalf("重启后计数 = %+v", second.Counts)
	}
}

func TestRunnerLogsAfterCursorAndClear(t *testing.T) {
	runner := NewRunner()
	startLogProcess(runner, "WindowsMstsc")
	appendProcessOutput(runner, "stdout", "第一行")
	appendProcessOutput(runner, "stdout", "第二行")

	page := runner.Logs(provider.LogQuery{Tunnel: "WindowsMstsc"})
	if len(page.Entries) != 2 || page.NextCursor != 3 {
		t.Fatalf("初始隧道日志 = %+v", page)
	}
	appendProcessOutput(runner, "stdout", "无括号的第三行")
	next := runner.Logs(provider.LogQuery{Tunnel: "WindowsMstsc", After: page.NextCursor})
	if got := logTexts(next); len(got) != 1 || got[0] != "无括号的第三行" || next.NextCursor != 4 {
		t.Fatalf("增量隧道日志 = %+v", next)
	}

	runner.ClearLogs()
	empty := runner.Logs(provider.LogQuery{Tunnel: "WindowsMstsc"})
	if len(empty.Entries) != 0 || len(empty.Counts) != 0 {
		t.Fatalf("清空后日志 = %+v, counts=%+v", empty.Entries, empty.Counts)
	}
}

func TestProcessSetLogsStayIsolatedPerTunnelProcess(t *testing.T) {
	group := NewProcessSet()
	tcp := group.newChild()
	udp := group.newChild()
	group.children = []*Runner{tcp, udp}

	startLogProcess(tcp, "frpTCP")
	startLogProcess(udp, "frpUDP")
	appendProcessOutput(tcp, "stdout", "TCP 进程日志: 无隧道名的启动信息")
	appendProcessOutput(tcp, "stdout", "TCP 进程日志: [tcp] 隧道 [frpTCP] 启动成功")
	appendProcessOutput(udp, "stdout", "UDP 进程日志: 无隧道名的启动信息")
	appendProcessOutput(udp, "stdout", "UDP 进程日志: [udp] 隧道 [frpUDP] 启动成功")

	tcpPage := group.Logs(provider.LogQuery{Tunnel: "frpTCP"})
	if len(tcpPage.Entries) != 2 {
		t.Fatalf("TCP 隧道日志条数 = %d, want 2: %+v", len(tcpPage.Entries), tcpPage.Entries)
	}
	if !containsText(tcpPage, "TCP 进程日志: 无隧道名的启动信息") ||
		!containsText(tcpPage, "TCP 进程日志: [tcp] 隧道 [frpTCP] 启动成功") {
		t.Fatalf("TCP 隧道缺少自身完整输出: %+v", tcpPage.Entries)
	}
	if containsText(tcpPage, "UDP 进程日志: 无隧道名的启动信息") ||
		containsText(tcpPage, "UDP 进程日志: [udp] 隧道 [frpUDP] 启动成功") {
		t.Fatalf("TCP 隧道混入了 UDP 进程日志: %+v", tcpPage.Entries)
	}

	udpPage := group.Logs(provider.LogQuery{Tunnel: "frpUDP"})
	if len(udpPage.Entries) != 2 {
		t.Fatalf("UDP 隧道日志条数 = %d, want 2: %+v", len(udpPage.Entries), udpPage.Entries)
	}
	if !containsText(udpPage, "UDP 进程日志: 无隧道名的启动信息") ||
		!containsText(udpPage, "UDP 进程日志: [udp] 隧道 [frpUDP] 启动成功") {
		t.Fatalf("UDP 隧道缺少自身完整输出: %+v", udpPage.Entries)
	}
	if containsText(udpPage, "TCP 进程日志: 无隧道名的启动信息") ||
		containsText(udpPage, "TCP 进程日志: [tcp] 隧道 [frpTCP] 启动成功") {
		t.Fatalf("UDP 隧道混入了 TCP 进程日志: %+v", udpPage.Entries)
	}

	general := group.Logs(provider.LogQuery{General: true})
	if len(general.Entries) != 2 {
		t.Fatalf("系统日志条数 = %d, want 2: %+v", len(general.Entries), general.Entries)
	}
	if tcpPage.Counts["frpTCP"] != 2 || tcpPage.Counts["frpUDP"] != 2 || tcpPage.Counts[""] != 2 {
		t.Fatalf("共享日志计数 = %+v", tcpPage.Counts)
	}
}

func TestAggregateProcessStatusCombinesGroup(t *testing.T) {
	tcp := NewRunner()
	tcp.state = provider.ProcessRunning
	tcp.running = true
	tcp.pid = 101
	tcp.providerID = "acc"
	tcp.tunnelIDs = []string{"tcp"}
	udp := NewRunner()
	udp.state = provider.ProcessStarting
	udp.running = true
	udp.pid = 102
	udp.providerID = "acc"
	udp.tunnelIDs = []string{"udp"}

	status := aggregateProcessStatus([]*Runner{tcp, udp})
	if !status.Running || status.State != provider.ProcessStarting {
		t.Fatalf("聚合运行状态 = %+v", status)
	}
	if len(status.TunnelIDs) != 2 || status.TunnelIDs[0] != "tcp" || status.TunnelIDs[1] != "udp" {
		t.Fatalf("聚合隧道列表 = %+v", status.TunnelIDs)
	}
	if status.PID != 101 || status.ProviderID != "acc" {
		t.Fatalf("聚合进程信息 = %+v", status)
	}
}
