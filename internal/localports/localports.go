package localports

import (
	"context"
	"encoding/csv"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Port 是当前系统上正在监听的本地端口。
// Address 保留监听地址，因此可以区分仅绑定 127.0.0.1 的服务和监听全部网卡的服务。
type Port struct {
	Protocol string `json:"protocol"`
	Address  string `json:"address"`
	Port     int    `json:"port"`
	PID      int    `json:"pid,omitempty"`
	Process  string `json:"process,omitempty"`
}

// List 读取当前计算机的 TCP/UDP 监听端口。Windows 使用系统自带 netstat 和 tasklist，
// 其他系统使用 netstat -lntup，读取失败时返回错误而不伪造端口数据。
func List(ctx context.Context) ([]Port, error) {
	if runtime.GOOS == "windows" {
		return listWindows(ctx)
	}
	return listUnix(ctx)
}

func listWindows(ctx context.Context) ([]Port, error) {
	tcp, err := commandOutput(ctx, "netstat", "-ano", "-p", "tcp")
	if err != nil {
		return nil, fmt.Errorf("读取 TCP 监听端口失败: %w", err)
	}
	udp, err := commandOutput(ctx, "netstat", "-ano", "-p", "udp")
	if err != nil {
		return nil, fmt.Errorf("读取 UDP 监听端口失败: %w", err)
	}
	ports := append(parseWindowsNetstat(tcp, "tcp"), parseWindowsNetstat(udp, "udp")...)
	processes := make(map[int]string)
	for _, port := range ports {
		if port.PID > 0 {
			if _, ok := processes[port.PID]; !ok {
				processes[port.PID] = windowsProcessName(ctx, port.PID)
			}
		}
	}
	for index := range ports {
		ports[index].Process = processes[ports[index].PID]
	}
	sortPorts(ports)
	return ports, nil
}

func listUnix(ctx context.Context) ([]Port, error) {
	output, err := commandOutput(ctx, "netstat", "-lntup")
	if err != nil {
		return nil, fmt.Errorf("读取监听端口失败: %w", err)
	}
	ports := parseUnixNetstat(output)
	sortPorts(ports)
	return ports, nil
}

func commandOutput(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	output, err := command.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return output, nil
}

// CountInboundConnections 统计当前连接到本机某个 TCP 端口的已建立连接数。
// 由于 frpc 每转发一个客户端会话都会与本机服务建立一个 TCP 连接，
// 这个数字可以作为「隧道当前连接数」的近似值。
func CountInboundConnections(ctx context.Context, port int) (int, error) {
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("端口 %d 不在 1-65535 范围内", port)
	}
	counts, err := CountInboundConnectionsForPorts(ctx, []int{port})
	if err != nil {
		return 0, err
	}
	return counts[port], nil
}

// CountInboundConnectionsForPorts 一次读取系统 TCP 连接表，返回多个端口上已建立的连接数。
// 结果会包含所有请求端口的计数，没有连接的端口为 0。
func CountInboundConnectionsForPorts(ctx context.Context, ports []int) (map[int]int, error) {
	targets := make(map[int]bool, len(ports))
	result := make(map[int]int, len(ports))
	for _, port := range ports {
		if port < 1 || port > 65535 {
			continue
		}
		targets[port] = true
		result[port] = 0
	}
	if len(targets) == 0 {
		return result, nil
	}
	if runtime.GOOS == "windows" {
		output, err := commandOutput(ctx, "netstat", "-ano", "-p", "tcp")
		if err != nil {
			return nil, fmt.Errorf("读取 TCP 连接失败: %w", err)
		}
		return countWindowsEstablishedPorts(output, targets), nil
	}
	output, err := commandOutput(ctx, "netstat", "-tn")
	if err != nil {
		return nil, fmt.Errorf("读取 TCP 连接失败: %w", err)
	}
	return countUnixEstablishedPorts(output, targets), nil
}

// countWindowsEstablished 解析 netstat -ano 的输出，统计目标端口上的已建立连接。
func countWindowsEstablished(output []byte, port int) int {
	return countWindowsEstablishedPorts(output, map[int]bool{port: true})[port]
}

func countWindowsEstablishedPorts(output []byte, targets map[int]bool) map[int]int {
	counts := make(map[int]int, len(targets))
	for port := range targets {
		counts[port] = 0
	}
	for _, raw := range strings.Split(string(output), "\n") {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 4 || strings.TrimSuffix(strings.ToLower(fields[0]), "6") != "tcp" {
			continue
		}
		if !strings.EqualFold(fields[3], "ESTABLISHED") {
			continue
		}
		if remotePort, _, ok := splitEndpoint(fields[2]); ok && targets[remotePort] {
			counts[remotePort]++
		}
	}
	return counts
}

// countUnixEstablished 解析 netstat -tn 的输出，统计目标端口上的已建立连接。
func countUnixEstablished(output []byte, port int) int {
	return countUnixEstablishedPorts(output, map[int]bool{port: true})[port]
}

func countUnixEstablishedPorts(output []byte, targets map[int]bool) map[int]int {
	counts := make(map[int]int, len(targets))
	for port := range targets {
		counts[port] = 0
	}
	for _, raw := range strings.Split(string(output), "\n") {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 6 || strings.TrimSuffix(strings.ToLower(fields[0]), "6") != "tcp" {
			continue
		}
		if !strings.EqualFold(fields[5], "ESTABLISHED") {
			continue
		}
		if remotePort, _, ok := splitEndpoint(fields[4]); ok && targets[remotePort] {
			counts[remotePort]++
		}
	}
	return counts
}

func parseWindowsNetstat(output []byte, protocol string) []Port {
	ports := make([]Port, 0)
	for _, raw := range strings.Split(string(output), "\n") {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 4 || strings.TrimSuffix(strings.ToLower(fields[0]), "6") != protocol {
			continue
		}
		localFieldIndex := 1
		pidFieldIndex := len(fields) - 1
		if protocol == "tcp" {
			if len(fields) < 5 || !strings.EqualFold(fields[3], "LISTENING") {
				continue
			}
		} else if len(fields) < 4 {
			continue
		}
		port, address, ok := splitEndpoint(fields[localFieldIndex])
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(fields[pidFieldIndex])
		if err != nil {
			pid = 0
		}
		ports = append(ports, Port{Protocol: protocol, Address: address, Port: port, PID: pid})
	}
	return ports
}

func parseUnixNetstat(output []byte) []Port {
	ports := make([]Port, 0)
	for _, raw := range strings.Split(string(output), "\n") {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 4 {
			continue
		}
		protocol := strings.ToLower(fields[0])
		if protocol != "tcp" && protocol != "udp" && protocol != "tcp6" && protocol != "udp6" {
			continue
		}
		localIndex := 3
		if len(fields) <= localIndex {
			continue
		}
		port, address, ok := splitEndpoint(fields[localIndex])
		if !ok {
			continue
		}
		baseProtocol := strings.TrimSuffix(protocol, "6")
		pid := 0
		process := ""
		if len(fields) > 6 {
			pid, process = parseUnixProcess(fields[len(fields)-1])
		}
		ports = append(ports, Port{Protocol: baseProtocol, Address: address, Port: port, PID: pid, Process: process})
	}
	return ports
}

func parseUnixProcess(value string) (int, string) {
	value = strings.TrimSpace(value)
	if value == "-" || value == "" {
		return 0, ""
	}
	parts := strings.SplitN(value, "/", 2)
	pid, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, value
	}
	if len(parts) == 2 {
		return pid, parts[1]
	}
	return pid, ""
}

func splitEndpoint(value string) (int, string, bool) {
	value = strings.TrimSpace(value)
	if value == "" || value == "*:*" || strings.HasSuffix(value, ":*") {
		return 0, "", false
	}
	if host, portText, err := net.SplitHostPort(value); err == nil {
		port, err := strconv.Atoi(portText)
		return port, strings.Trim(host, "[]"), err == nil && port > 0 && port <= 65535
	}
	index := strings.LastIndexByte(value, ':')
	if index < 0 {
		return 0, "", false
	}
	port, err := strconv.Atoi(value[index+1:])
	if err != nil || port < 1 || port > 65535 {
		return 0, "", false
	}
	return port, strings.Trim(value[:index], "[]"), true
}

func windowsProcessName(ctx context.Context, pid int) string {
	output, err := commandOutput(ctx, "tasklist", "/FO", "CSV", "/NH", "/FI", fmt.Sprintf("PID eq %d", pid))
	if err != nil {
		return fmt.Sprintf("PID %d", pid)
	}
	reader := csv.NewReader(strings.NewReader(string(output)))
	record, err := reader.Read()
	if err != nil || len(record) == 0 || strings.EqualFold(strings.TrimSpace(record[0]), "INFO: No tasks are running which match the specified criteria.") {
		return fmt.Sprintf("PID %d", pid)
	}
	return strings.TrimSpace(record[0])
}

func sortPorts(ports []Port) {
	sort.SliceStable(ports, func(i, j int) bool {
		if ports[i].Process != ports[j].Process {
			return ports[i].Process < ports[j].Process
		}
		if ports[i].Protocol != ports[j].Protocol {
			return ports[i].Protocol < ports[j].Protocol
		}
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].Address < ports[j].Address
	})
}
