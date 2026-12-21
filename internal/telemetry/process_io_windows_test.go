//go:build windows

package telemetry

import (
	"bytes"
	"io"
	"net"
	"os"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsIOStructSizes(t *testing.T) {
	if size := unsafe.Sizeof(windowsIOCounters{}); size != 48 {
		t.Fatalf("IO_COUNTERS 结构大小 = %d, want 48", size)
	}
	if size := unsafe.Sizeof(windowsTCPDataROD{}); size != 96 {
		t.Fatalf("TCP_ESTATS_DATA_ROD_v0 结构大小 = %d, want 96", size)
	}
	if size := unsafe.Sizeof(windowsTCPRowOwnerPID{}); size != 24 {
		t.Fatalf("MIB_TCPROW_OWNER_PID 结构大小 = %d, want 24", size)
	}
	if size := unsafe.Sizeof(windowsTCP6RowOwnerPID{}); size != 56 {
		t.Fatalf("MIB_TCP6ROW_OWNER_PID 结构大小 = %d, want 56", size)
	}
}

func TestReadProcessNetworkBytesWithESTATS(t *testing.T) {
	pid := os.Getpid()
	baseline, err := readProcessNetworkBytes(pid)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	const payloadSize = 256 * 1024
	serverRead := make(chan struct{})
	releaseServer := make(chan struct{})
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			close(serverRead)
			return
		}
		defer conn.Close()
		_, _ = io.ReadFull(conn, make([]byte, payloadSize))
		close(serverRead)
		<-releaseServer
	}()

	client, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		close(releaseServer)
		t.Fatal(err)
	}
	defer client.Close()
	localPort := uint32(client.LocalAddr().(*net.TCPAddr).Port)

	available := false
	if buffer, listErr := listTCPRows(afInet); listErr == nil {
		for _, row := range parseIPv4TCPRows(buffer) {
			if row.OwningPID == uint32(pid) && portHostOrder(row.LocalPort) == localPort {
				_, available = readConnectionStats4(row)
				break
			}
		}
	}
	if !available {
		close(releaseServer)
		t.Skip("当前环境无法启用 TCP ESTATS（需要管理员权限或系统支持）")
	}

	if _, err := client.Write(bytes.Repeat([]byte("x"), payloadSize)); err != nil {
		close(releaseServer)
		t.Fatal(err)
	}
	select {
	case <-serverRead:
	case <-time.After(5 * time.Second):
		close(releaseServer)
		t.Fatal("等待测试数据接收超时")
	}
	after, err := readProcessNetworkBytes(pid)
	close(releaseServer)
	if err != nil {
		t.Fatal(err)
	}
	if after <= baseline || after-baseline < payloadSize {
		t.Fatalf("ESTATS 累计网络字节未增长: baseline=%d after=%d delta=%d", baseline, after, after-baseline)
	}
}

func portHostOrder(networkOrder uint32) uint32 {
	raw := uint16(networkOrder & 0xffff)
	return uint32(raw>>8 | raw<<8)
}
