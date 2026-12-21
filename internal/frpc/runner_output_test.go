package frpc

import (
	"strings"
	"testing"

	"frpc-go/internal/provider"
)

func TestRunnerCallsOnOutputWithoutDroppingLogs(t *testing.T) {
	runner := NewRunner()
	var received []string
	output := "第一行\n您可通过 cn-bj-3.qwq.fan:11906 访问您的服务\n"
	runner.scanPipe(strings.NewReader(output), "stdout", "", provider.ProcessStartOptions{
		OnOutput: func(line string) {
			received = append(received, line)
		},
	})
	if len(received) != 2 || !strings.Contains(received[1], "cn-bj-3.qwq.fan:11906") {
		t.Fatalf("OnOutput 回调内容 = %q", received)
	}
	if logs := runner.Logs(provider.LogQuery{General: true}); !strings.Contains(strings.Join(logTexts(logs), "\n"), "第一行") {
		t.Fatalf("日志缓冲不应因 OnOutput 丢失: %+v", logs.Entries)
	}
}
