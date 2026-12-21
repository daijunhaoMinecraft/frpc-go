//go:build !windows && !linux && !darwin

package telemetry

import "fmt"

func readProcessNetworkBytes(pid int) (uint64, error) {
	return 0, fmt.Errorf("当前系统不支持读取进程 %d 的网络流量", pid)
}
