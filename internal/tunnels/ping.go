package tunnels

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var pingTimePattern = regexp.MustCompile(`(?i)(?:time|时间)\s*[=<]\s*(\d+(?:\.\d+)?)\s*ms`)

// probePing 调用系统 Ping 命令探测主机，返回单次往返延迟（毫秒）。
func probePing(ctx context.Context, host string) (int, error) {
	command, args := pingCommand(runtime.GOOS, host)
	probeCtx, cancel := context.WithTimeout(ctx, selectionDialTimeout)
	defer cancel()
	started := time.Now()
	output, err := exec.CommandContext(probeCtx, command, args...).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("ping %s 失败: %w", host, err)
	}
	if latency, ok := parsePingLatency(string(output)); ok {
		return latency, nil
	}
	elapsed := time.Since(started).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	return int(elapsed), nil
}

// pingCommand 根据系统生成 Ping 命令和参数。Windows、macOS 与 Linux 的等待时间单位不同。
func pingCommand(goos, host string) (string, []string) {
	ipv6 := false
	if parsed := net.ParseIP(host); parsed != nil && parsed.To4() == nil {
		ipv6 = true
	}
	switch goos {
	case "windows":
		args := []string{"-n", "1", "-w", strconv.Itoa(int(selectionDialTimeout.Milliseconds()))}
		if ipv6 {
			args = append(args, "-6")
		}
		return "ping", append(args, host)
	case "darwin":
		if ipv6 {
			return "ping6", []string{"-c", "1", "-W", strconv.Itoa(int(selectionDialTimeout.Milliseconds())), host}
		}
		return "ping", []string{"-c", "1", "-W", strconv.Itoa(int(selectionDialTimeout.Milliseconds())), host}
	default:
		args := []string{"-c", "1", "-W", "2"}
		if ipv6 {
			args = append([]string{"-6"}, args...)
		}
		return "ping", append(args, host)
	}
}

// parsePingLatency 从 Ping 输出中解析延迟，兼容英文和中文系统的 time=/时间= 与 <1ms 写法。
func parsePingLatency(output string) (int, bool) {
	match := pingTimePattern.FindStringSubmatch(output)
	if len(match) != 2 {
		return 0, false
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}
	if value < 0 {
		value = 0
	}
	latency := int(value)
	if strings.Contains(match[0], "<") && latency == 0 {
		latency = 1
	}
	return latency, true
}
