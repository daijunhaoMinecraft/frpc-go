package tunnels

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/notify"
)

const (
	// notifyTimeout 是单条推送的超时时间，也是优选记录推送的整体预算。
	notifyTimeout = 10 * time.Second
	// selectionNotifyTimeout 是一次优选记录推送的整体超时预算。
	selectionNotifyTimeout = notifyTimeout
	// notifyMaxLatencyCandidates 是推送正文中最多列出的候选延迟条数。
	notifyMaxLatencyCandidates = 5
)

// notifyEvent 向已启用、已配置且订阅了 event 的推送渠道逐条发送通知。
// 单个渠道失败只写日志，不中断其他渠道；返回推送成功的渠道数量。
func (s *Service) notifyEvent(ctx context.Context, event, title, description string) int {
	channels := s.store.NotificationChannels()
	succeeded := 0
	for _, channel := range channels {
		if !channel.Enabled || !channel.Configured || !slices.Contains(channel.Events, event) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		key := s.store.NotificationChannelSecret(channel.ID)
		if key == "" {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, notifyTimeout)
		err := notify.Send(sendCtx, channel.Kind, key, title, description)
		cancel()
		if err != nil {
			s.logger.Printf("推送渠道「%s」的%s通知发送失败: %v", channel.Name, notifyEventLabel(event), err)
			continue
		}
		succeeded++
	}
	return succeeded
}

// selectionNotification 生成一条优选记录的推送标题与正文。
func selectionNotification(record model.SelectionRecord) (string, string) {
	tunnelName := record.TunnelName
	if tunnelName == "" {
		tunnelName = record.TunnelID
	}
	title := "节点优选结果 · " + tunnelName
	if record.Error != "" {
		title = "节点优选失败 · " + tunnelName
	}

	var description strings.Builder
	description.WriteString("隧道：" + tunnelName)
	ruleName := record.RuleName
	if ruleName == "" {
		ruleName = "自动选择"
	}
	description.WriteString("\n\n规则：" + ruleName)
	description.WriteString("\n\n策略：" + strategyLabel(record.Strategy, record.SpeedProbe))
	if probe, ok := chosenProbe(record.Probes); ok {
		description.WriteString("\n\n最终节点：" + probeNodeLabel(probe))
		if probe.Address != "" {
			description.WriteString("\n\n节点地址：" + probe.Address)
		}
		if len(probe.LatenciesMs) > 0 {
			description.WriteString("\n\n各轮延迟：" + roundLatencyText(probe.LatenciesMs))
			if median := medianLatency(probe.LatenciesMs); median >= 0 {
				description.WriteString(fmt.Sprintf("（中位数 %d ms）", median))
			}
		}
	}
	if record.Error != "" {
		description.WriteString("\n\n错误：" + record.Error)
		if latencies := testedLatenciesText(record.Probes); latencies != "" {
			description.WriteString("\n\n各轮延迟：" + latencies)
		}
	}
	description.WriteString("\n\n" + probeStatistics(record.Probes))
	return title, description.String()
}

// notifyEventLabel 返回推送事件的中文名称，用于日志。
func notifyEventLabel(event string) string {
	switch event {
	case model.NotifyEventTunnelReady:
		return "隧道启动成功"
	case model.NotifyEventNodeSelected:
		return "节点优选"
	default:
		return event
	}
}

// strategyLabel 返回节点选择方式的中文名称。
func strategyLabel(strategy, speedProbe string) string {
	switch strategy {
	case model.RuleStrategySpeed:
		if speedProbe == model.RuleSpeedProbePing {
			return "连接速度（Ping）"
		}
		return "连接速度（TCPing）"
	case model.RuleStrategyRandom:
		return "随机选择"
	case "availability":
		return "节点可用性（旧版）"
	case "":
		return "连接速度（TCPing）"
	default:
		return strategy
	}
}

// chosenProbe 返回记录中被选中的探针条目。
func chosenProbe(probes []model.SelectionProbe) (model.SelectionProbe, bool) {
	for _, probe := range probes {
		if probe.Chosen {
			return probe, true
		}
	}
	return model.SelectionProbe{}, false
}

// probeNodeLabel 返回「节点（服务商账户）」格式的节点名称。
func probeNodeLabel(probe model.SelectionProbe) string {
	name := probe.NodeName
	if name == "" {
		name = probe.NodeID
	}
	if probe.ProviderName == "" {
		return name
	}
	return name + "（" + probe.ProviderName + "）"
}

// roundLatencyText 把每轮延迟格式化为中文文本，-1 表示该轮失败。
func roundLatencyText(latencies []int) string {
	parts := make([]string, 0, len(latencies))
	for index, latency := range latencies {
		if latency < 0 {
			parts = append(parts, fmt.Sprintf("第 %d 轮失败", index+1))
			continue
		}
		parts = append(parts, fmt.Sprintf("第 %d 轮 %d ms", index+1, latency))
	}
	return strings.Join(parts, "、")
}

// testedLatenciesText 列出参与探测的候选及其各轮延迟，最多列出 notifyMaxLatencyCandidates 个。
func testedLatenciesText(probes []model.SelectionProbe) string {
	parts := make([]string, 0, notifyMaxLatencyCandidates+1)
	tested := 0
	for _, probe := range probes {
		if len(probe.LatenciesMs) == 0 {
			continue
		}
		tested++
		if len(parts) >= notifyMaxLatencyCandidates {
			continue
		}
		parts = append(parts, probeNodeLabel(probe)+"（"+roundLatencyText(probe.LatenciesMs)+"）")
	}
	if tested > len(parts) {
		parts = append(parts, fmt.Sprintf("等共 %d 个候选节点", tested))
	}
	return strings.Join(parts, "、")
}

// probeStatistics 生成候选节点与排除统计的中文文本。
func probeStatistics(probes []model.SelectionProbe) string {
	excluded := 0
	counts := make(map[string]int)
	for _, probe := range probes {
		if probe.Excluded == "" {
			continue
		}
		excluded++
		counts[probe.Excluded]++
	}
	var description strings.Builder
	description.WriteString(fmt.Sprintf("候选节点：%d 个，排除 %d 个", len(probes), excluded))
	labels := []struct {
		code  string
		label string
	}{
		{model.ExcludeOffline, "离线或满载"},
		{model.ExcludeProtocol, "不支持协议"},
		{model.ExcludePortRange, "固定端口不在允许范围"},
		{model.ExcludePortBusy, "固定端口已被占用"},
		{model.ExcludeDNSTarget, "缺少 DNS 目标"},
		{model.ExcludeUnreachable, "TCP 探测均未成功"},
		{model.ExcludeCreateFailed, "创建远端隧道失败"},
	}
	parts := make([]string, 0, len(labels))
	for _, item := range labels {
		if count := counts[item.code]; count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d 个", item.label, count))
		}
	}
	if len(parts) > 0 {
		description.WriteString("\n\n排除统计：" + strings.Join(parts, "、"))
	}
	return description.String()
}
