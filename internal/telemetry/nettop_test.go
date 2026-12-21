package telemetry

import "testing"

func TestParseNettopCSV(t *testing.T) {
	socketOutput := []byte(`time,,interface,state,bytes_in,bytes_out,rx_dupe
17:30:01,,en0,Established,1000,2500,0
17:30:01,,lo0,Established,500,300,0
`)
	total, ok := parseNettopCSV(socketOutput)
	if !ok || total != 4300 {
		t.Fatalf("socket CSV 解析 = (%d, %v), want (4300, true)", total, ok)
	}

	processOutput := []byte("process,pid,bytes_in,bytes_out\nfrpc,1234,1024,2048\n")
	total, ok = parseNettopCSV(processOutput)
	if !ok || total != 3072 {
		t.Fatalf("进程 CSV 解析 = (%d, %v), want (3072, true)", total, ok)
	}

	if _, ok := parseNettopCSV([]byte("没有统计列\n")); ok {
		t.Fatal("缺少 bytes_in/bytes_out 列时不应解析成功")
	}
}
