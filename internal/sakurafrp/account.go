package sakurafrp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

// AccountDetail 读取 SakuraFrp 账户的最新资料。traffic 为
// [本日消耗流量, 总剩余流量]，单位是字节，这里换算成 MiB；限速由服务商以文本返回。
// 读取成功后会刷新本地账户摘要，让账户列表尽早显示最新流量。
func (s *Service) AccountDetail(ctx context.Context, providerID string) (provider.AccountDetail, error) {
	token, err := s.token(providerID)
	if err != nil {
		return provider.AccountDetail{}, err
	}
	info, err := s.getAccount(ctx, token)
	if err != nil {
		return provider.AccountDetail{}, err
	}

	detail := provider.AccountDetail{
		ProviderID:     providerID,
		Kind:           s.Kind(),
		AccountID:      info.ID,
		Username:       info.Name,
		Group:          strings.TrimSpace(info.Group.Name),
		GroupLevel:     info.Group.Level,
		RealName:       realNameVerified(info.RealName),
		RealNameStatus: realNameLabel(info.RealName),
		Limits:         accountLimits(info),
		FetchedAt:      time.Now().UTC(),
	}
	if len(info.Traffic) >= 2 {
		detail.Traffic.LeftMiB = int64Pointer(bytesToMiB(info.Traffic[1]))
		detail.Traffic.TodayMiB = int64Pointer(bytesToMiB(info.Traffic[0]))
	}
	if info.Group.Expires > 0 {
		expires := time.Unix(info.Group.Expires, 0).UTC()
		detail.GroupExpires = &expires
	}

	if updated := providerFromAccount(info); updated.ID == providerID {
		if _, err := s.store.SaveProviderSession(updated, nil); err != nil {
			s.logger.Printf("刷新 SakuraFrp 账户摘要失败 (%s): %v", providerID, err)
		}
	}
	return detail, nil
}

// accountLimits 汇总 SakuraFrp 账户的限速与隧道数量配额。
// 登录、账户摘要刷新和账户详情共用该映射，列表与详情展示的限制项保持一致。
func accountLimits(info account) []model.ProviderLimit {
	limits := make([]model.ProviderLimit, 0, 2)
	if speed := strings.TrimSpace(info.Speed); speed != "" {
		limits = append(limits, model.ProviderLimit{Label: "用户组限速", Value: speed})
	}
	if info.Tunnels > 0 {
		limits = append(limits, model.ProviderLimit{Label: "隧道数量上限", Value: fmt.Sprintf("%d 条", info.Tunnels)})
	}
	return limits
}

// TrafficHistory 读取 SakuraFrp 账户最近的每日流量消耗。
// /user/traffic_history?type=day 返回 [日期, 消耗字节, 剩余字节]，服务商固定提供最近 7 天。
func (s *Service) TrafficHistory(ctx context.Context, providerID string, days int) (provider.AccountTrafficHistory, error) {
	token, err := s.token(providerID)
	if err != nil {
		return provider.AccountTrafficHistory{}, err
	}
	var rows [][]json.RawMessage
	if err := s.request(ctx, http.MethodGet, "/user/traffic_history?type=day", token, nil, &rows); err != nil {
		return provider.AccountTrafficHistory{}, err
	}
	points := make([]provider.TrafficPoint, 0, len(rows))
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		var date string
		var used int64
		if json.Unmarshal(row[0], &date) != nil || json.Unmarshal(row[1], &used) != nil {
			continue
		}
		date = strings.TrimSpace(date)
		if date == "" {
			continue
		}
		points = append(points, provider.TrafficPoint{Date: date, UsedBytes: used})
	}
	return provider.AccountTrafficHistory{
		ProviderID:  providerID,
		Kind:        providerKind,
		Granularity: "day",
		Unit:        "bytes",
		Points:      points,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

func int64Pointer(value int64) *int64 { return &value }
