//go:build linux

package telemetry

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func readProcessNetworkBytes(pid int) (uint64, error) {
	if pid <= 0 {
		return 0, fmt.Errorf("无效的进程 PID %d", pid)
	}
	file, err := os.Open(fmt.Sprintf("/proc/%d/io", pid))
	if err != nil {
		return 0, fmt.Errorf("打开进程 %d I/O 统计失败: %w", pid, err)
	}
	defer file.Close()

	var readBytes, writeBytes uint64
	readFound, writeFound := false, false
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		value, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "rchar:":
			readBytes = value
			readFound = true
		case "wchar:":
			writeBytes = value
			writeFound = true
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, fmt.Errorf("读取进程 %d I/O 统计失败: %w", pid, err)
	}
	if !readFound || !writeFound {
		return 0, fmt.Errorf("进程 %d 的 I/O 统计不完整", pid)
	}
	return readBytes + writeBytes, nil
}
