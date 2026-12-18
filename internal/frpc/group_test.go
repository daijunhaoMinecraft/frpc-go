package frpc

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"frpc-go/internal/provider"
)

func TestFrpcHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_FRPC_HELPER") != "1" {
		return
	}
	output := ""
	for index, arg := range os.Args {
		if arg == "--" && index+1 < len(os.Args) {
			output = os.Args[index+1]
			break
		}
	}
	if strings.HasPrefix(output, "hold:") {
		fmt.Fprintln(os.Stdout, output)
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	fmt.Fprintln(os.Stdout, output)
	os.Exit(0)
}

func waitForLog(t *testing.T, group *ProcessSet, tunnel, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if containsText(group.Logs(provider.LogQuery{Tunnel: tunnel}), want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("等待隧道 %s 日志 %q 超时，当前日志: %+v", tunnel, want, group.Logs(provider.LogQuery{Tunnel: tunnel}).Entries)
}

func TestProcessSetStartsIndependentProcessPerTunnel(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("读取测试可执行文件失败: %v", err)
	}
	t.Setenv("GO_WANT_FRPC_HELPER", "1")

	group := NewProcessSet()
	defer func() { _ = group.Stop() }()
	_, err = group.Start(executable, "acc", []ProcessSpec{
		{
			TunnelIDs: []string{"tcp"},
			Args:      []string{"-test.run=^TestFrpcHelperProcess$", "--", "tcp-unique-output"},
			Options: provider.ProcessStartOptions{
				LogTunnels: []provider.LogTunnel{{ID: "tcp", Name: "frpTCP"}},
			},
		},
		{
			TunnelIDs: []string{"udp"},
			Args:      []string{"-test.run=^TestFrpcHelperProcess$", "--", "udp-unique-output"},
			Options: provider.ProcessStartOptions{
				LogTunnels: []provider.LogTunnel{{ID: "udp", Name: "frpUDP"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("启动进程组失败: %v", err)
	}

	waitForLog(t, group, "frpTCP", "tcp-unique-output")
	waitForLog(t, group, "frpUDP", "udp-unique-output")

	tcpPage := group.Logs(provider.LogQuery{Tunnel: "frpTCP"})
	if containsText(tcpPage, "udp-unique-output") {
		t.Fatalf("TCP 隧道日志混入 UDP 进程输出: %+v", tcpPage.Entries)
	}
	udpPage := group.Logs(provider.LogQuery{Tunnel: "frpUDP"})
	if containsText(udpPage, "tcp-unique-output") {
		t.Fatalf("UDP 隧道日志混入 TCP 进程输出: %+v", udpPage.Entries)
	}
	status := group.Status()
	if len(status.TunnelIDs) != 2 {
		t.Fatalf("进程组隧道列表 = %+v", status.TunnelIDs)
	}
}

func TestProcessSetStopTunnelsKeepsOtherProcessesRunning(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("读取测试可执行文件失败: %v", err)
	}
	t.Setenv("GO_WANT_FRPC_HELPER", "1")

	group := NewProcessSet()
	defer func() { _ = group.Stop() }()
	_, err = group.Start(executable, "acc", []ProcessSpec{
		{
			TunnelIDs: []string{"tcp"},
			Args:      []string{"-test.run=^TestFrpcHelperProcess$", "--", "hold:tcp-unique-output"},
			Options: provider.ProcessStartOptions{
				LogTunnels: []provider.LogTunnel{{ID: "tcp", Name: "frpTCP"}},
			},
		},
		{
			TunnelIDs: []string{"udp"},
			Args:      []string{"-test.run=^TestFrpcHelperProcess$", "--", "hold:udp-unique-output"},
			Options: provider.ProcessStartOptions{
				LogTunnels: []provider.LogTunnel{{ID: "udp", Name: "frpUDP"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("启动进程组失败: %v", err)
	}
	waitForLog(t, group, "frpTCP", "hold:tcp-unique-output")
	waitForLog(t, group, "frpUDP", "hold:udp-unique-output")

	if err := group.StopTunnels([]string{"tcp"}); err != nil {
		t.Fatalf("停止指定隧道进程失败: %v", err)
	}
	status := group.Status()
	if !status.Running || len(status.TunnelIDs) != 1 || status.TunnelIDs[0] != "udp" {
		t.Fatalf("停止 TCP 后进程组状态 = %+v", status)
	}
	if containsText(group.Logs(provider.LogQuery{Tunnel: "frpTCP"}), "udp-unique-output") {
		t.Fatal("TCP 日志不应混入 UDP 输出")
	}
}

func TestProcessSetAppendsToRunningProcesses(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("读取测试可执行文件失败: %v", err)
	}
	t.Setenv("GO_WANT_FRPC_HELPER", "1")

	group := NewProcessSet()
	defer func() { _ = group.Stop() }()
	_, err = group.Start(executable, "acc", []ProcessSpec{{
		TunnelIDs: []string{"managed"},
		Args:      []string{"-test.run=^TestFrpcHelperProcess$", "--", "hold:managed-unique-output"},
		Options: provider.ProcessStartOptions{
			LogTunnels: []provider.LogTunnel{{ID: "managed", Name: "frpManaged"}},
		},
	}})
	if err != nil {
		t.Fatalf("启动受管隧道进程失败: %v", err)
	}
	waitForLog(t, group, "frpManaged", "hold:managed-unique-output")

	_, err = group.Start(executable, "acc", []ProcessSpec{{
		TunnelIDs: []string{"existing"},
		Args:      []string{"-test.run=^TestFrpcHelperProcess$", "--", "hold:existing-unique-output"},
		Options: provider.ProcessStartOptions{
			LogTunnels: []provider.LogTunnel{{ID: "existing", Name: "WindowsMstsc"}},
		},
	}})
	if err != nil {
		t.Fatalf("在已有进程运行时追加原有隧道失败: %v", err)
	}
	waitForLog(t, group, "WindowsMstsc", "hold:existing-unique-output")

	status := group.Status()
	if !status.Running || len(status.TunnelIDs) != 2 ||
		!slices.Contains(status.TunnelIDs, "managed") || !slices.Contains(status.TunnelIDs, "existing") {
		t.Fatalf("追加后进程状态 = %+v", status)
	}
	if containsText(group.Logs(provider.LogQuery{Tunnel: "frpManaged"}), "existing-unique-output") ||
		containsText(group.Logs(provider.LogQuery{Tunnel: "WindowsMstsc"}), "managed-unique-output") {
		t.Fatal("追加进程后两条隧道日志不应混合")
	}

	if err := group.StopAccountTunnels("acc", []string{"existing"}); err != nil {
		t.Fatalf("停止原有隧道进程失败: %v", err)
	}
	status = group.Status()
	if !status.Running || len(status.TunnelIDs) != 1 || status.TunnelIDs[0] != "managed" {
		t.Fatalf("停止原有隧道后受管进程应保持运行，状态 = %+v", status)
	}
}
