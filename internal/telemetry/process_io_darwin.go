//go:build darwin

package telemetry

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"time"
)

const nettopTimeout = 3 * time.Second

// readProcessNetworkBytes 使用 macOS 自带的 nettop 以 CSV 模式读取进程累计收发字节。
// nettop 在未指定 -d 时输出进程启动以来的累计字节数，与 telemetry 的差值采样兼容。
func readProcessNetworkBytes(pid int) (uint64, error) {
	if pid <= 0 {
		return 0, fmt.Errorf("无效的进程 PID %d", pid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), nettopTimeout)
	defer cancel()
	command := exec.CommandContext(
		ctx,
		"/usr/bin/nettop",
		"-P",
		"-L", "1",
		"-x",
		"-n",
		"-p", strconv.Itoa(pid),
	)
	output, err := command.Output()
	if err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("读取进程 %d 网络流量超时", pid)
		}
		return 0, fmt.Errorf("读取进程 %d 网络流量失败: %w", pid, err)
	}
	total, ok := parseNettopCSV(output)
	if !ok {
		return 0, fmt.Errorf("解析进程 %d 的网络流量输出失败", pid)
	}
	return total, nil
}
