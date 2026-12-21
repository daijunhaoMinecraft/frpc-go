package tunnels

import (
	"context"
	"fmt"
	"strings"
	"time"

	"frpc-go/internal/model"
)

const trafficCheckInterval = time.Minute

// accountBelowTrafficThreshold 检查账户剩余流量是否达到或低于设置阈值。
// 未配置阈值、服务商不提供剩余流量或读取失败时返回 false，不阻断调度。
func (s *Service) accountBelowTrafficThreshold(ctx context.Context, account model.Provider, threshold int64) (bool, int64) {
	if threshold <= 0 {
		return false, 0
	}
	detail, err := s.providers.AccountDetail(ctx, account.ID)
	if err != nil || detail.Traffic.LeftMiB == nil {
		return false, 0
	}
	left := *detail.Traffic.LeftMiB
	return left <= threshold, left
}

// checkTrafficThreshold 定期检查当前受管隧道使用的账户；剩余流量不超过阈值时
// 停止使用该账户，按当前规则重新优选并推送结果通知。
func (s *Service) checkTrafficThreshold(ctx context.Context) {
	threshold := s.store.Settings().TrafficThresholdMiB
	if threshold <= 0 || ctx.Err() != nil {
		return
	}
	activeID := s.store.ActiveTunnelID()
	if activeID == "" {
		return
	}
	tunnel, ok := s.store.TunnelByID(activeID)
	if !ok || strings.TrimSpace(tunnel.ProviderID) == "" {
		return
	}
	detail, err := s.providers.AccountDetail(ctx, tunnel.ProviderID)
	if err != nil || detail.Traffic.LeftMiB == nil {
		return
	}
	left := *detail.Traffic.LeftMiB
	if left > threshold {
		return
	}
	accountName := strings.TrimSpace(tunnel.ProviderName)
	if accountName == "" {
		accountName = strings.TrimSpace(detail.Username)
	}
	if accountName == "" {
		accountName = tunnel.ProviderID
	}

	if !s.mu.TryLock() {
		return
	}
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.store.ActiveTunnelID() != activeID {
		return
	}
	current, ok := s.store.TunnelByID(activeID)
	if !ok || current.ProviderID != tunnel.ProviderID {
		return
	}
	threshold = s.store.Settings().TrafficThresholdMiB
	if threshold <= 0 || left > threshold {
		return
	}

	s.logger.Printf("账户 %s 剩余流量 %d MiB 不超过阈值 %d MiB，停止使用该账户并重新优选（隧道 %s）",
		accountName, left, threshold, tunnelLabel(current))

	if current.EffectiveNodeMode() == model.NodeModeManual {
		reason := fmt.Sprintf("账户 %s 剩余流量 %d MiB 不超过阈值 %d MiB，普通创建隧道无法自动重新优选，已停止隧道", accountName, left, threshold)
		stopped, stopErr := s.stop(current.ID)
		if stopErr != nil {
			s.logger.Printf("停止低流量账户隧道 %s 失败: %v", current.ID, stopErr)
			reason += "（停止失败：" + stopErr.Error() + "）"
		} else {
			stopped.LastError = reason
			if saveErr := s.store.SaveTunnelRuntime(stopped); saveErr != nil {
				s.logger.Printf("保存低流量账户隧道 %s 状态失败: %v", current.ID, saveErr)
			}
		}
		s.notifyTrafficThreshold(ctx,
			"账户流量不足 · "+tunnelLabel(current),
			trafficThresholdText(accountName, left, threshold)+"\n\n"+reason,
		)
		return
	}

	s.trafficSelection = &model.SelectionRecord{}
	defer func() { s.trafficSelection = nil }()
	updated, deployErr := s.deployWithOptions(ctx, current, nil, selectionOptions{excludeAccountID: current.ProviderID})
	if ctx.Err() != nil {
		return
	}
	if deployErr != nil {
		stopped := false
		if after, exists := s.store.TunnelByID(current.ID); exists &&
			(after.ProviderID == current.ProviderID || s.providers.IsLocalTunnelRunning(current.ID)) {
			stopResult, stopErr := s.stop(current.ID)
			if stopErr != nil {
				s.logger.Printf("重新优选失败后停止原隧道 %s 失败: %v", current.ID, stopErr)
			} else {
				stopped = true
				stopResult.LastError = fmt.Sprintf("账户 %s 剩余流量达到或低于阈值，重新优选失败：%v", accountName, deployErr)
				if saveErr := s.store.SaveTunnelRuntime(stopResult); saveErr != nil {
					s.logger.Printf("保存重新优选失败状态 %s 失败: %v", current.ID, saveErr)
				}
			}
		}
		description := trafficThresholdText(accountName, left, threshold) +
			"\n\n重新优选失败：" + deployErr.Error()
		if stopped {
			description += "\n\n已停止原隧道，暂不使用该账户。"
		}
		s.notifyTrafficThreshold(ctx,
			"账户流量不足，重新优选失败 · "+tunnelLabel(current),
			description,
		)
		return
	}

	description := trafficThresholdText(accountName, left, threshold) +
		"\n\n已停止使用该账户并完成重新优选。"
	if updated.NodeName != "" || updated.ProviderName != "" {
		description += "\n\n当前节点：" + probeNodeLabel(model.SelectionProbe{
			NodeName: updated.NodeName, NodeID: updated.NodeID, ProviderName: updated.ProviderName,
		})
	}
	if updated.RemoteAddress != "" {
		description += "\n\n公网地址：" + updated.RemoteAddress
	}
	s.notifyTrafficThreshold(ctx,
		"账户流量不足，已重新优选 · "+tunnelLabel(updated),
		description,
	)
}

func (s *Service) notifyTrafficThreshold(ctx context.Context, title, description string) {
	notifyCtx, cancel := context.WithTimeout(ctx, selectionNotifyTimeout)
	defer cancel()
	if s.notifyEvent(notifyCtx, model.NotifyEventNodeSelected, title, description) > 0 &&
		s.trafficSelection != nil && s.trafficSelection.ID != "" {
		s.trafficSelection.Notified = true
		if _, err := s.store.SaveSelection(*s.trafficSelection); err != nil {
			s.logger.Printf("保存流量切换推送状态失败: %v", err)
		}
	}
}

func trafficThresholdText(accountName string, leftMiB, thresholdMiB int64) string {
	return fmt.Sprintf("账户：%s\n\n剩余流量：%d MiB（阈值：%d MiB）", accountName, leftMiB, thresholdMiB)
}
