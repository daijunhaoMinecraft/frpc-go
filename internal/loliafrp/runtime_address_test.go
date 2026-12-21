package loliafrp

import (
	"testing"

	"frpc-go/internal/model"
)

func TestParseRuntimeAddress(t *testing.T) {
	line := "2026-12-19T01:45:13+08:00 INFO <client/control.go:207> LoliaFRP-CLI: [dfeefb543e453b9d] [084d82918e144a74882b5d50e76867e3] 您可通过 cn-bj-3.qwq.fan:11906 访问您的服务"
	if got := parseRuntimeAddress(line); got != "cn-bj-3.qwq.fan:11906" {
		t.Fatalf("parseRuntimeAddress = %q", got)
	}
	if got := parseRuntimeAddress("成功启动隧道"); got != "" {
		t.Fatalf("非访问地址日志不应匹配，得到 %q", got)
	}
}

func TestUpdateRuntimeAddress(t *testing.T) {
	service, data := newTestService(t, "", "", "")
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "RDP", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := data.SaveTunnelRuntime(model.Tunnel{
		ID: tunnel.ID, Status: "running",
		ProviderID: "prv_loliafrp_7", ProviderName: "demo", RemoteID: "12",
	}); err != nil {
		t.Fatal(err)
	}
	service.updateRuntimeAddress(
		"prv_loliafrp_7",
		"12",
		"2026-12-19T01:45:13+08:00 INFO LoliaFRP-CLI: [client] 您可通过 cn-bj-3.qwq.fan:11906 访问您的服务",
	)
	updated, ok := data.TunnelByID(tunnel.ID)
	if !ok {
		t.Fatal("隧道不存在")
	}
	if updated.RemoteAddress != "cn-bj-3.qwq.fan:11906" || updated.RemotePort != 11906 {
		t.Fatalf("运行地址更新结果 = %q / %d", updated.RemoteAddress, updated.RemotePort)
	}
}
