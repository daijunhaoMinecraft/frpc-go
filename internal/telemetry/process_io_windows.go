//go:build windows

package telemetry

import (
	"encoding/binary"
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

const (
	processQueryLimitedInformation = 0x1000
	afInet                         = 2
	afInet6                        = 23
	tcpTableOwnerPIDAll            = 5
	tcpConnectionEstatsData        = 1
	tcpStateListen                 = 2
	errorInsufficientBuffer        = 122
)

var (
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	iphlpapi                       = syscall.NewLazyDLL("iphlpapi.dll")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procGetProcessIOCounters       = kernel32.NewProc("GetProcessIoCounters")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procGetExtendedTcpTable        = iphlpapi.NewProc("GetExtendedTcpTable")
	procGetPerTcpConnectionEStats  = iphlpapi.NewProc("GetPerTcpConnectionEStats")
	procSetPerTcpConnectionEStats  = iphlpapi.NewProc("SetPerTcpConnectionEStats")
	procGetPerTcp6ConnectionEStats = iphlpapi.NewProc("GetPerTcp6ConnectionEStats")
	procSetPerTcp6ConnectionEStats = iphlpapi.NewProc("SetPerTcp6ConnectionEStats")
)

// windowsIOCounters 对应 IO_COUNTERS，必须保留完整的 6 个字段（48 字节）。
type windowsIOCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type windowsTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPID  uint32
}

type windowsTCP6RowOwnerPID struct {
	LocalAddr     [16]byte
	LocalScopeID  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeID uint32
	RemotePort    uint32
	State         uint32
	OwningPID     uint32
}

// windowsTCPDataROD 对应 TCP_ESTATS_DATA_ROD_v0（96 字节）。
type windowsTCPDataROD struct {
	DataBytesOut      uint64
	DataSegsOut       uint64
	DataBytesIn       uint64
	DataSegsIn        uint64
	SegsOut           uint64
	SegsIn            uint64
	SoftErrors        uint32
	SoftErrorReason   uint32
	SndUna            uint32
	SndNxt            uint32
	SndMax            uint32
	ThruBytesAcked    uint64
	RcvNxt            uint32
	ThruBytesReceived uint64
}

type windowsTCPConnKey struct {
	pid           uint32
	family        uint8
	localAddr     [16]byte
	remoteAddr    [16]byte
	localScopeID  uint32
	remoteScopeID uint32
	localPort     uint32
	remotePort    uint32
}

type windowsNetworkState struct {
	mu           sync.Mutex
	connections  map[windowsTCPConnKey]uint64
	totals       map[uint32]uint64
	initialized  map[uint32]bool
	fallbackLast map[uint32]uint64
}

var networkState = &windowsNetworkState{
	connections:  make(map[windowsTCPConnKey]uint64),
	totals:       make(map[uint32]uint64),
	initialized:  make(map[uint32]bool),
	fallbackLast: make(map[uint32]uint64),
}

// readProcessNetworkBytes 返回指定进程自采样器启动以来累计观察到的网络字节数。
// Windows 的进程 I/O 计数不统计 socket 传输，因此通过 TCP ESTATS 逐连接读取实际收发字节；
// 每次只把相对上次采样增长的字节累加到单调计数，避免连接关闭造成速率回落。
func readProcessNetworkBytes(pid int) (uint64, error) {
	if pid <= 0 {
		return 0, fmt.Errorf("无效的进程 PID %d", pid)
	}
	pidKey := uint32(pid)
	state := networkState
	state.mu.Lock()
	defer state.mu.Unlock()

	seen := make(map[windowsTCPConnKey]struct{})
	estatsOK := false
	listed := false
	firstSample := !state.initialized[pidKey]

	if buffer, err := listTCPRows(afInet); err == nil {
		listed = true
		for _, row := range parseIPv4TCPRows(buffer) {
			if row.OwningPID != pidKey || row.State == tcpStateListen {
				continue
			}
			key := ipv4ConnectionKey(row)
			seen[key] = struct{}{}
			if total, ok := readConnectionStats4(row); ok {
				estatsOK = true
				state.addLocked(key, total, !firstSample)
			}
		}
	}
	if buffer, err := listTCPRows(afInet6); err == nil {
		listed = true
		for _, row := range parseIPv6TCPRows(buffer) {
			if row.OwningPID != pidKey || row.State == tcpStateListen {
				continue
			}
			key := ipv6ConnectionKey(row)
			seen[key] = struct{}{}
			if total, ok := readConnectionStats6(row); ok {
				estatsOK = true
				state.addLocked(key, total, !firstSample)
			}
		}
	}
	if !listed {
		return 0, fmt.Errorf("读取 PID %d 的 TCP 连接表失败", pid)
	}
	state.initialized[pidKey] = true

	for key := range state.connections {
		if key.pid != pidKey {
			continue
		}
		if _, ok := seen[key]; !ok {
			delete(state.connections, key)
		}
	}

	if estatsOK {
		delete(state.fallbackLast, pidKey)
	} else if len(seen) > 0 {
		// 非管理员进程无法启用 ESTATS，退化到系统进程 I/O 计数。
		if current, err := processIOCounterBytes(pid); err == nil {
			if previous, ok := state.fallbackLast[pidKey]; ok && current >= previous {
				state.totals[pidKey] += current - previous
			}
			state.fallbackLast[pidKey] = current
		}
	}
	return state.totals[pidKey], nil
}

func (state *windowsNetworkState) addLocked(key windowsTCPConnKey, total uint64, countNew bool) {
	if previous, ok := state.connections[key]; ok {
		if total >= previous {
			state.totals[key.pid] += total - previous
		}
	} else if countNew {
		// 进程已建立采样基线后新建的连接，完整计入本次新增流量。
		state.totals[key.pid] += total
	}
	state.connections[key] = total
}

func listTCPRows(family uint32) ([]byte, error) {
	var size uint32
	status, _, _ := procGetExtendedTcpTable.Call(
		0,
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(family),
		tcpTableOwnerPIDAll,
		0,
	)
	if status != 0 && status != errorInsufficientBuffer {
		return nil, syscall.Errno(status)
	}
	if size == 0 {
		return nil, nil
	}
	buffer := make([]byte, size)
	status, _, _ = procGetExtendedTcpTable.Call(
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(unsafe.Pointer(&size)),
		0,
		uintptr(family),
		tcpTableOwnerPIDAll,
		0,
	)
	if status != 0 {
		return nil, syscall.Errno(status)
	}
	return buffer, nil
}

func parseIPv4TCPRows(buffer []byte) []windowsTCPRowOwnerPID {
	const rowSize = 24
	if len(buffer) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(buffer[:4]))
	if count > (len(buffer)-4)/rowSize {
		count = (len(buffer) - 4) / rowSize
	}
	rows := make([]windowsTCPRowOwnerPID, 0, count)
	for index := 0; index < count; index++ {
		offset := 4 + index*rowSize
		rows = append(rows, windowsTCPRowOwnerPID{
			State:      binary.LittleEndian.Uint32(buffer[offset:]),
			LocalAddr:  binary.LittleEndian.Uint32(buffer[offset+4:]),
			LocalPort:  binary.LittleEndian.Uint32(buffer[offset+8:]),
			RemoteAddr: binary.LittleEndian.Uint32(buffer[offset+12:]),
			RemotePort: binary.LittleEndian.Uint32(buffer[offset+16:]),
			OwningPID:  binary.LittleEndian.Uint32(buffer[offset+20:]),
		})
	}
	return rows
}

func parseIPv6TCPRows(buffer []byte) []windowsTCP6RowOwnerPID {
	const rowSize = 56
	if len(buffer) < 4 {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(buffer[:4]))
	if count > (len(buffer)-4)/rowSize {
		count = (len(buffer) - 4) / rowSize
	}
	rows := make([]windowsTCP6RowOwnerPID, 0, count)
	for index := 0; index < count; index++ {
		offset := 4 + index*rowSize
		var row windowsTCP6RowOwnerPID
		copy(row.LocalAddr[:], buffer[offset:offset+16])
		row.LocalScopeID = binary.LittleEndian.Uint32(buffer[offset+16:])
		row.LocalPort = binary.LittleEndian.Uint32(buffer[offset+20:])
		copy(row.RemoteAddr[:], buffer[offset+24:offset+40])
		row.RemoteScopeID = binary.LittleEndian.Uint32(buffer[offset+40:])
		row.RemotePort = binary.LittleEndian.Uint32(buffer[offset+44:])
		row.State = binary.LittleEndian.Uint32(buffer[offset+48:])
		row.OwningPID = binary.LittleEndian.Uint32(buffer[offset+52:])
		rows = append(rows, row)
	}
	return rows
}

func ipv4ConnectionKey(row windowsTCPRowOwnerPID) windowsTCPConnKey {
	var local, remote [16]byte
	binary.LittleEndian.PutUint32(local[:4], row.LocalAddr)
	binary.LittleEndian.PutUint32(remote[:4], row.RemoteAddr)
	return windowsTCPConnKey{
		pid:        row.OwningPID,
		family:     4,
		localAddr:  local,
		remoteAddr: remote,
		localPort:  row.LocalPort,
		remotePort: row.RemotePort,
	}
}

func ipv6ConnectionKey(row windowsTCP6RowOwnerPID) windowsTCPConnKey {
	return windowsTCPConnKey{
		pid:           row.OwningPID,
		family:        6,
		localAddr:     row.LocalAddr,
		remoteAddr:    row.RemoteAddr,
		localScopeID:  row.LocalScopeID,
		remoteScopeID: row.RemoteScopeID,
		localPort:     row.LocalPort,
		remotePort:    row.RemotePort,
	}
}

func readConnectionStats4(row windowsTCPRowOwnerPID) (uint64, bool) {
	enable := byte(1)
	status, _, _ := procSetPerTcpConnectionEStats.Call(
		uintptr(unsafe.Pointer(&row)),
		tcpConnectionEstatsData,
		uintptr(unsafe.Pointer(&enable)),
		0,
		1,
		0,
	)
	if status != 0 {
		return 0, false
	}
	return readConnectionStatsFields(
		procGetPerTcpConnectionEStats,
		uintptr(unsafe.Pointer(&row)),
	)
}

func readConnectionStats6(row windowsTCP6RowOwnerPID) (uint64, bool) {
	enable := byte(1)
	status, _, _ := procSetPerTcp6ConnectionEStats.Call(
		uintptr(unsafe.Pointer(&row)),
		tcpConnectionEstatsData,
		uintptr(unsafe.Pointer(&enable)),
		0,
		1,
		0,
	)
	if status != 0 {
		return 0, false
	}
	return readConnectionStatsFields(
		procGetPerTcp6ConnectionEStats,
		uintptr(unsafe.Pointer(&row)),
	)
}

func readConnectionStatsFields(getProc *syscall.LazyProc, rowPointer uintptr) (uint64, bool) {
	var enabled byte
	var stats windowsTCPDataROD
	status, _, _ := getProc.Call(
		rowPointer,
		tcpConnectionEstatsData,
		uintptr(unsafe.Pointer(&enabled)),
		0,
		1,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&stats)),
		0,
		unsafe.Sizeof(stats),
	)
	if status != 0 || enabled == 0 {
		return 0, false
	}
	return stats.DataBytesIn + stats.DataBytesOut, true
}

func processIOCounterBytes(pid int) (uint64, error) {
	handle, _, callErr := procOpenProcess.Call(
		processQueryLimitedInformation,
		0,
		uintptr(pid),
	)
	if handle == 0 {
		return 0, fmt.Errorf("打开进程 %d 失败: %w", pid, callErr)
	}
	defer procCloseHandle.Call(handle)
	var counters windowsIOCounters
	ok, _, callErr := procGetProcessIOCounters.Call(
		handle,
		uintptr(unsafe.Pointer(&counters)),
	)
	if ok == 0 {
		return 0, fmt.Errorf("读取进程 %d I/O 计数失败: %w", pid, callErr)
	}
	return counters.ReadTransferCount + counters.WriteTransferCount + counters.OtherTransferCount, nil
}
