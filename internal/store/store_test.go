package store

import (
	"errors"
	"path/filepath"
	"testing"

	"frpc-go/internal/model"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "frpc-go.sqlite")
	data, err := Open(path)
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = data.Close()
	})
	return data, path
}

func seedProvider(t *testing.T, data *Store, id string) {
	t.Helper()
	if _, err := data.SaveProviderSession(model.Provider{ID: id, Name: id, Kind: "test"}, []byte("secret-"+id)); err != nil {
		t.Fatalf("保存账户 %s 失败: %v", id, err)
	}
}

func TestLegacyRulesRefactorMigration(t *testing.T) {
	data, path := openTestStore(t)
	seedProvider(t, data, "a")
	oldRule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "旧规则", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{ProviderID: "a", NodeID: "1", NodeName: "node"}},
	})
	if err != nil {
		t.Fatalf("创建旧规则失败: %v", err)
	}
	oldTunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "old", Protocol: "tcp", RuleID: oldRule.ID, LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatalf("创建旧隧道失败: %v", err)
	}
	legacy := model.Rule{ID: "legacy", Name: "不可兼容规则", Strategy: "availability", Cron: "@every 5h"}
	if err := data.save("rule", legacy.ID, legacy, nil); err != nil {
		t.Fatal(err)
	}
	data.settings.RulesVersion = 0
	if err := data.saveSettings(data.settings, data.serverChanKey); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Rules()) != 0 {
		t.Fatalf("旧版规则应全部清理，实际 %+v", reopened.Rules())
	}
	unbound, ok := reopened.TunnelByID(oldTunnel.ID)
	if !ok {
		t.Fatal("清理旧规则时不应删除隧道")
	}
	if unbound.RuleID != "" || unbound.RuleName != "" {
		t.Fatalf("旧规则清理后隧道仍绑定规则: %+v", unbound)
	}
	if reopened.settings.RulesVersion != rulesRefactorVersion {
		t.Fatalf("rulesVersion = %d, want %d", reopened.settings.RulesVersion, rulesRefactorVersion)
	}

	newRule, err := reopened.CreateRule(model.CreateRuleRequest{
		Name: "新规则", Cron: "@every 30s", Strategy: model.RuleStrategyRandom,
		Nodes: []model.RuleNode{{ProviderID: "a", NodeID: "1", NodeName: "node"}},
	})
	if err != nil {
		t.Fatalf("迁移后创建新规则失败: %v", err)
	}
	newTunnel, err := reopened.CreateTunnel(model.CreateTunnelRequest{
		Name: "new", Protocol: "tcp", RuleID: newRule.ID, LocalIP: "127.0.0.1", LocalPort: 8081,
	})
	if err != nil {
		t.Fatalf("迁移后创建绑定新规则的隧道失败: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if stored, ok := again.RuleByID(newRule.ID); !ok || stored.Strategy != model.RuleStrategyRandom {
		t.Fatalf("一次性迁移不应清理新建规则: %+v", stored)
	}
	if bound, ok := again.TunnelByID(newTunnel.ID); !ok || bound.RuleID != newRule.ID {
		t.Fatalf("一次性迁移不应解除新规则绑定: %+v", bound)
	}
}

func TestRulePingCountValidationAndUpdate(t *testing.T) {
	data, _ := openTestStore(t)
	seedProvider(t, data, "a")
	created, err := data.CreateRule(model.CreateRuleRequest{
		Name: "ping", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		PingCount: 5,
		Nodes:     []model.RuleNode{{ProviderID: "a", NodeID: "1", NodeName: "node"}},
	})
	if err != nil {
		t.Fatalf("创建带 Ping 次数的规则失败: %v", err)
	}
	if created.PingCount != 5 {
		t.Fatalf("ping count = %d, want 5", created.PingCount)
	}
	if created.SpeedProbe != model.RuleSpeedProbeTCPing {
		t.Fatalf("默认速度检测方式 = %q, want tcping", created.SpeedProbe)
	}
	updated, err := data.UpdateRule(created.ID, model.CreateRuleRequest{
		Name: "ping", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		SpeedProbe: model.RuleSpeedProbePing, PingCount: 8,
		Nodes: []model.RuleNode{{ProviderID: "a", NodeID: "1", NodeName: "node"}},
	})
	if err != nil {
		t.Fatalf("修改 Ping 次数失败: %v", err)
	}
	if updated.PingCount != 8 {
		t.Fatalf("updated ping count = %d, want 8", updated.PingCount)
	}
	if updated.SpeedProbe != model.RuleSpeedProbePing {
		t.Fatalf("updated speed probe = %q, want ping", updated.SpeedProbe)
	}
	for _, invalid := range []int{-1, model.MaxRulePingCount + 1} {
		if _, err := data.CreateRule(model.CreateRuleRequest{
			Name: "invalid", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
			PingCount: invalid,
			Nodes:     []model.RuleNode{{ProviderID: "a", NodeID: "1", NodeName: "node"}},
		}); err == nil {
			t.Fatalf("Ping 次数 %d 应校验失败", invalid)
		}
	}
	if _, err := data.CreateRule(model.CreateRuleRequest{
		Name: "bad-probe", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		SpeedProbe: "icmp",
		Nodes:      []model.RuleNode{{ProviderID: "a", NodeID: "1", NodeName: "node"}},
	}); err == nil {
		t.Fatal("不支持的速度检测方式应校验失败")
	}
}

func TestTrafficThresholdSettingValidationAndPersistence(t *testing.T) {
	data, path := openTestStore(t)
	threshold := int64(512)
	settings, err := data.UpdateSettings(model.UpdateSettingsRequest{TrafficThresholdMiB: &threshold})
	if err != nil {
		t.Fatalf("保存流量阈值失败: %v", err)
	}
	if settings.TrafficThresholdMiB != 512 || data.Settings().TrafficThresholdMiB != 512 {
		t.Fatalf("流量阈值 = %d, want 512", settings.TrafficThresholdMiB)
	}
	negative := int64(-1)
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{TrafficThresholdMiB: &negative}); err == nil {
		t.Fatal("负数流量阈值应校验失败")
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.Settings().TrafficThresholdMiB != 512 {
		t.Fatalf("重新打开后流量阈值 = %d, want 512", reopened.Settings().TrafficThresholdMiB)
	}
}

func TestDeleteProviderCleansReferences(t *testing.T) {
	data, path := openTestStore(t)
	seedProvider(t, data, "a")
	seedProvider(t, data, "b")

	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name:     "regex",
		Cron:     "0 0 * * * *",
		Strategy: model.RuleStrategyRandom,
		Nodes: []model.RuleNode{
			{ProviderID: "a", NodeID: "1", NodeName: "hk-a"},
			{ProviderID: "b", NodeID: "2", NodeName: "hk-b"},
		},
		NodeSelector: &model.RuleNodeSelector{Pattern: "hk", ProviderID: "a", OnlineOnly: true},
	})
	if err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatalf("创建隧道失败: %v", err)
	}
	bound := tunnel
	bound.ProviderID, bound.ProviderName = "a", "a"
	bound.NodeID, bound.NodeName = "1", "hk-a"
	bound.RemoteID, bound.RemoteName = "77", "frpabc"
	bound.RemoteAddress, bound.RemotePort = "example.com:1000", 1000
	bound.Status = "running"
	if err := data.SaveTunnelRuntime(bound); err != nil {
		t.Fatalf("保存隧道绑定失败: %v", err)
	}

	if err := data.DeleteProvider("a"); err != nil {
		t.Fatalf("删除账户失败: %v", err)
	}

	providers := data.Providers()
	if len(providers) != 1 || providers[0].ID != "b" {
		t.Fatalf("删除后账户列表 = %+v", providers)
	}
	if len(data.ProviderSession("a")) != 0 {
		t.Fatal("删除账户后仍能读到凭据")
	}
	if string(data.ProviderSession("b")) != "secret-b" {
		t.Fatal("删除账户影响了其它账户的凭据")
	}

	updatedRule, ok := data.RuleByID(rule.ID)
	if !ok {
		t.Fatal("删除账户时丢失了规则")
	}
	if updatedRule.NodeSelector == nil || updatedRule.NodeSelector.ProviderID != "" {
		t.Fatalf("规则账户筛选未清理: %+v", updatedRule.NodeSelector)
	}
	if updatedRule.NodeSelector.Pattern != "hk" || !updatedRule.NodeSelector.OnlineOnly {
		t.Fatalf("规则筛选条件被意外修改: %+v", updatedRule.NodeSelector)
	}
	if updatedRule.NodesRefreshedAt != nil {
		t.Fatal("账户筛选变化后应清空节点刷新时间")
	}
	if len(updatedRule.Nodes) != 1 || updatedRule.Nodes[0].ProviderID != "b" {
		t.Fatalf("规则节点池未清理: %+v", updatedRule.Nodes)
	}

	updatedTunnel, ok := data.TunnelByID(tunnel.ID)
	if !ok {
		t.Fatal("删除账户时丢失了隧道")
	}
	if updatedTunnel.ProviderID != "" || updatedTunnel.ProviderName != "" ||
		updatedTunnel.NodeID != "" || updatedTunnel.NodeName != "" ||
		updatedTunnel.RemoteID != "" || updatedTunnel.RemoteAddress != "" || updatedTunnel.RemotePort != 0 {
		t.Fatalf("隧道远程绑定未解除: %+v", updatedTunnel)
	}
	if updatedTunnel.RemoteName != "frpabc" {
		t.Fatalf("受管远端名称应保留以便重新找回，实际 %q", updatedTunnel.RemoteName)
	}
	if updatedTunnel.Status != "stopped" {
		t.Fatalf("隧道状态 = %q", updatedTunnel.Status)
	}

	// 重新打开数据库，确认规则和隧道的清理结果已经持久化。
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("重新打开数据库失败: %v", err)
	}
	defer reopened.Close()
	if len(reopened.Providers()) != 1 {
		t.Fatalf("重新打开后账户列表 = %+v", reopened.Providers())
	}
	persistedRule, _ := reopened.RuleByID(rule.ID)
	if persistedRule.NodeSelector == nil || persistedRule.NodeSelector.ProviderID != "" || len(persistedRule.Nodes) != 1 {
		t.Fatalf("重新打开后规则未清理: %+v", persistedRule)
	}
	persistedTunnel, _ := reopened.TunnelByID(tunnel.ID)
	if persistedTunnel.ProviderID != "" || persistedTunnel.RemoteID != "" {
		t.Fatalf("重新打开后隧道绑定未清理: %+v", persistedTunnel)
	}
}

func TestDeleteProviderRejectsActiveTunnel(t *testing.T) {
	data, _ := openTestStore(t)
	seedProvider(t, data, "a")
	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatalf("创建隧道失败: %v", err)
	}
	tunnel.ProviderID, tunnel.ProviderName = "a", "a"
	if err := data.SaveTunnelRuntime(tunnel); err != nil {
		t.Fatalf("保存隧道绑定失败: %v", err)
	}
	if err := data.SetActiveTunnelID(tunnel.ID); err != nil {
		t.Fatalf("保存活动隧道失败: %v", err)
	}

	var conflict *ConflictError
	if err := data.DeleteProvider("a"); !errors.As(err, &conflict) {
		t.Fatalf("活动隧道所在账户应拒绝删除，实际错误: %v", err)
	}
	if _, ok := data.ProviderByID("a"); !ok {
		t.Fatal("删除被拒绝后账户不应消失")
	}

	if err := data.SetActiveTunnelID(""); err != nil {
		t.Fatalf("清除活动隧道失败: %v", err)
	}
	if err := data.DeleteProvider("a"); err != nil {
		t.Fatalf("停止隧道后删除账户失败: %v", err)
	}
}

func TestDeleteProviderNotFound(t *testing.T) {
	data, _ := openTestStore(t)
	var notFound *NotFoundError
	if err := data.DeleteProvider("missing"); !errors.As(err, &notFound) {
		t.Fatalf("删除不存在的账户应返回 NotFoundError，实际: %v", err)
	}
}

func TestCreateTunnelBindsRule(t *testing.T) {
	data, _ := openTestStore(t)
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name:         "香港节点",
		Cron:         "0 0 * * * *",
		Strategy:     model.RuleStrategySpeed,
		NodeSelector: &model.RuleNodeSelector{Pattern: "hk", OnlineOnly: true},
	})
	if err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}

	tunnel, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "web", Protocol: "tcp", RuleID: rule.ID, LocalIP: "127.0.0.1", LocalPort: 8080,
	})
	if err != nil {
		t.Fatalf("创建绑定规则的隧道失败: %v", err)
	}
	if tunnel.RuleID != rule.ID || tunnel.RuleName != rule.Name {
		t.Fatalf("新建隧道规则绑定 = %q / %q", tunnel.RuleID, tunnel.RuleName)
	}
	stored, ok := data.TunnelByID(tunnel.ID)
	if !ok || stored.RuleID != rule.ID || stored.RuleName != rule.Name {
		t.Fatalf("持久化后的规则绑定 = %+v", stored)
	}

	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "bad-rule", Protocol: "tcp", RuleID: "missing", LocalIP: "127.0.0.1", LocalPort: 8081,
	}); err == nil {
		t.Fatal("绑定不存在的规则应失败")
	} else {
		var validation *ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("错误类型 = %T: %v", err, err)
		}
	}

	updated, err := data.UpdateTunnel(tunnel.ID, model.EditTunnelRequest{
		Name: "web2", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8082,
	})
	if err != nil {
		t.Fatalf("编辑未指定规则的隧道失败: %v", err)
	}
	if updated.RuleID != rule.ID || updated.RuleName != rule.Name {
		t.Fatalf("编辑后原有规则绑定丢失: %+v", updated)
	}
}

func TestTunnelNodeFollowValidation(t *testing.T) {
	data, _ := openTestStore(t)
	target, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "target", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50000,
	})
	if err != nil {
		t.Fatalf("创建目标隧道失败: %v", err)
	}
	follower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 8081,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50001,
	})
	if err != nil {
		t.Fatalf("创建跟随节点隧道失败: %v", err)
	}
	if follower.NodeMode != model.NodeModeMatch || follower.MatchTunnelID != target.ID {
		t.Fatalf("节点跟随配置 = %+v", follower)
	}

	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "same-endpoint", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 8082,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50000,
	}); err == nil {
		t.Fatal("协议、外网端口和节点相同的目标不应可选")
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp-same-port", Protocol: "udp", NodeMode: model.NodeModeMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 8082,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50000,
	}); err != nil {
		t.Fatalf("不同协议可以复用节点与端口: %v", err)
	}

	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "chain", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: follower.ID,
		LocalIP: "127.0.0.1", LocalPort: 8083,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50002,
	}); err == nil {
		t.Fatal("不能跟随已使用指定节点或端口的隧道")
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "missing-target", Protocol: "tcp", NodeMode: model.NodeModeMatch,
		LocalIP: "127.0.0.1", LocalPort: 8084,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50003,
	}); err == nil {
		t.Fatal("节点跟随必须选择目标隧道")
	}

	portFollower, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "udp-port-follow", Protocol: "udp", RemotePortMode: model.RemotePortMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 8085,
	})
	if err != nil {
		t.Fatalf("创建跟随端口隧道失败: %v", err)
	}
	if portFollower.NodeMode != model.NodeModeMatch {
		t.Fatalf("跟随端口应同时跟随节点，实际 nodeMode = %q", portFollower.NodeMode)
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "tcp-port-follow", Protocol: "tcp", RemotePortMode: model.RemotePortMatch, MatchTunnelID: target.ID,
		LocalIP: "127.0.0.1", LocalPort: 8086,
	}); err == nil {
		t.Fatal("同协议跟随端口会形成相同协议、端口和节点，应被拒绝")
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "follow-port-follower", Protocol: "tcp", NodeMode: model.NodeModeMatch, MatchTunnelID: portFollower.ID,
		LocalIP: "127.0.0.1", LocalPort: 8087,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50004,
	}); err == nil {
		t.Fatal("不能跟随已经跟随其他隧道端口的隧道")
	}

	updated, err := data.UpdateTunnel(follower.ID, model.EditTunnelRequest{
		Name: "follower", Protocol: "tcp", NodeMode: model.NodeModeSchedule,
		LocalIP: "127.0.0.1", LocalPort: 8081,
		RemotePortMode: model.RemotePortFixed, FixedRemotePort: 50001,
	})
	if err != nil {
		t.Fatalf("切换回调度模式失败: %v", err)
	}
	if updated.NodeMode != model.NodeModeSchedule || updated.MatchTunnelID != "" {
		t.Fatalf("切换调度模式后配置 = %+v", updated)
	}
}

func TestTunnelManualNodeValidation(t *testing.T) {
	data, _ := openTestStore(t)
	if _, err := data.SaveProviderSession(model.Provider{
		ID: "acc-a", Name: "Account A", Kind: "fake",
	}, []byte("secret")); err != nil {
		t.Fatalf("保存测试账户失败: %v", err)
	}
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name: "rule", Cron: "0 0 * * * *", Strategy: model.RuleStrategySpeed,
		Nodes: []model.RuleNode{{ProviderID: "acc-a", NodeID: "node-1", NodeName: "Node 1"}},
	})
	if err != nil {
		t.Fatalf("创建规则失败: %v", err)
	}
	if _, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "missing-node", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8080,
		NodeMode: model.NodeModeManual, ProviderID: "acc-a",
	}); err == nil {
		t.Fatal("普通创建缺少节点时应失败")
	}
	manual, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "manual", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 8081,
		NodeMode: model.NodeModeManual, RuleID: rule.ID,
		ProviderID: "acc-a", ProviderName: "Account A",
		NodeID: "node-2", NodeName: "Node 2",
	})
	if err != nil {
		t.Fatalf("创建普通隧道失败: %v", err)
	}
	if manual.ProviderID != "acc-a" || manual.NodeID != "node-2" || manual.RuleID != "" {
		t.Fatalf("普通隧道配置 = %+v", manual)
	}
	if _, err := data.AssignTunnelRule(manual.ID, rule.ID); err == nil {
		t.Fatal("普通创建隧道不应绑定调度规则")
	}
}

func TestTunnelOptionsNormalizationAndPersistence(t *testing.T) {
	data, _ := openTestStore(t)
	created, err := data.CreateTunnel(model.CreateTunnelRequest{
		Name: "options", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
		Options: model.TunnelOptions{
			AutoTLS: "cert.pem", Custom: "transport.heartbeatInterval = 30\r\n",
			DataEncrypt: true, DataGzip: true, ForceHTTPS: true,
			AutoHTTPS: " auto ", AutoHTTPSMode: "HTTP", AutoHTTPSPolicy: "EXIST",
			AccessPassword: " Test ", SakuraForceHTTPS: 301,
			SakuraMuxProfile: "moonlight", SakuraMuxKey: " secret ",
			Extra: "bandwidth_limit=10\r\nauto_https = old",
		},
	})
	if err != nil {
		t.Fatalf("创建带扩展选项的隧道失败: %v", err)
	}
	options := created.Options
	if options.AutoTLS != "cert.pem" || options.AutoHTTPS != "auto" ||
		options.AutoHTTPSMode != "http" || options.AutoHTTPSPolicy != "exist" ||
		options.AccessPassword != "Test" || options.SakuraMuxProfile != "moonlight" ||
		options.SakuraMuxKey != "secret" || options.SakuraForceHTTPS != 301 ||
		!options.DataEncrypt || !options.DataGzip || !options.ForceHTTPS {
		t.Fatalf("规范化后的选项 = %+v", options)
	}
	if options.Extra != "bandwidth_limit = 10\nauto_https = old" {
		t.Fatalf("额外配置 = %q", options.Extra)
	}
	loaded, ok := data.TunnelByID(created.ID)
	if !ok || loaded.Options != created.Options {
		t.Fatalf("持久化后的选项 = %+v, want %+v", loaded.Options, created.Options)
	}
}

func TestTunnelOptionsValidation(t *testing.T) {
	data, _ := openTestStore(t)
	base := model.CreateTunnelRequest{
		Name: "options", Protocol: "tcp", LocalIP: "127.0.0.1", LocalPort: 3389,
	}
	cases := []struct {
		name    string
		options model.TunnelOptions
		udp     bool
	}{
		{name: "mux on udp", options: model.TunnelOptions{SakuraMuxProfile: "moonlight"}, udp: true},
		{name: "mux key without profile", options: model.TunnelOptions{SakuraMuxKey: "secret"}},
		{name: "auto tls path", options: model.TunnelOptions{AutoTLS: "../cert.pem"}},
		{name: "invalid extra line", options: model.TunnelOptions{Extra: "invalid-line"}},
		{name: "invalid force https", options: model.TunnelOptions{SakuraForceHTTPS: 42}},
		{name: "invalid auto https mode", options: model.TunnelOptions{AutoHTTPSMode: "ftp"}},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			request := base
			request.Options = item.options
			if item.udp {
				request.Protocol = "udp"
			}
			if _, err := data.CreateTunnel(request); err == nil {
				t.Fatalf("选项 %+v 应校验失败", item.options)
			}
		})
	}
}

func TestLegacyRuleDecodeDefaultsScheduleEnabled(t *testing.T) {
	var decoded []model.Rule
	legacyJSON := []byte(`{"id":"rul-old","name":"legacy","cron":"0 0 5 * * *","strategy":"speed","speedProbe":"tcping","pingCount":3,"nodes":[]}`)
	if err := decodeRuleRecord(&decoded, legacyJSON); err != nil {
		t.Fatalf("解码旧规则失败: %v", err)
	}
	if len(decoded) != 1 || !decoded[0].ScheduleEnabled || decoded[0].LivenessEnabled {
		t.Fatalf("旧规则默认值不符合预期: %+v", decoded)
	}

	disabledJSON := []byte(`{"id":"rul-off","name":"off","scheduleEnabled":false,"cron":"0 0 5 * * *","livenessEnabled":true,"livenessCron":"@every 1m","strategy":"speed","speedProbe":"tcping","pingCount":3,"nodes":[]}`)
	if err := decodeRuleRecord(&decoded, disabledJSON); err != nil {
		t.Fatalf("解码显式关闭定时触发规则失败: %v", err)
	}
	if decoded[1].ScheduleEnabled || !decoded[1].LivenessEnabled || decoded[1].LivenessCron != "@every 1m" {
		t.Fatalf("显式字段不应被默认值覆盖: %+v", decoded[1])
	}
}

func TestRuleTriggerValidation(t *testing.T) {
	data, _ := openTestStore(t)
	if _, err := data.UpsertProvider(model.Provider{ID: "acc", Name: "Account"}); err != nil {
		t.Fatal(err)
	}
	disabled := false
	enabled := true
	rule, err := data.CreateRule(model.CreateRuleRequest{
		Name:            "liveness-only",
		ScheduleEnabled: &disabled,
		LivenessEnabled: &enabled,
		Strategy:        model.RuleStrategySpeed,
		Nodes:           []model.RuleNode{{ProviderID: "acc", NodeID: "n1", NodeName: "Node1"}},
	})
	if err != nil {
		t.Fatalf("创建仅存活检测规则失败: %v", err)
	}
	if rule.ScheduleEnabled || !rule.LivenessEnabled || rule.LivenessCron != model.DefaultLivenessCheckCron {
		t.Fatalf("规则触发字段 = %+v", rule)
	}
	if _, err := data.CreateRule(model.CreateRuleRequest{
		Name:            "too-fast",
		ScheduleEnabled: &disabled,
		LivenessEnabled: &enabled,
		LivenessCron:    "@every 10s",
		Strategy:        model.RuleStrategySpeed,
		Nodes:           []model.RuleNode{{ProviderID: "acc", NodeID: "n1", NodeName: "Node1"}},
	}); err == nil {
		t.Fatal("低于 30 秒的存活检测间隔应校验失败")
	}
}
