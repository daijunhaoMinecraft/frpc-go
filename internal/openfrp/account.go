package openfrp

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

// AccountDetail 读取 OpenFrp 账户的最新资料。traffic 与 monthlyTrafficLimit 单位为 MiB，
// inLimit/outLimit 按面板使用的 0.01 Mbps 单位换算。读取成功后会刷新本地账户摘要，
// 让账户列表尽早显示最新流量和上限。
func (s *Service) AccountDetail(ctx context.Context, providerID string) (provider.AccountDetail, error) {
	session, ok := s.accountByProviderID(providerID)
	if !ok {
		return provider.AccountDetail{}, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	account, token, updatedAuthorization, err := s.client.getUserInfo(ctx, session.Authorization)
	if err != nil {
		return provider.AccountDetail{}, err
	}
	s.updateSession(providerID, session, updatedAuthorization, token, &account)

	detail := provider.AccountDetail{
		ProviderID:     providerID,
		Kind:           providerKind,
		AccountID:      account.ID,
		Username:       account.Username,
		Email:          account.Email,
		Group:          strings.TrimSpace(account.FriendlyGroup),
		RealName:       account.RealName,
		RealNameStatus: realNameLabel(account.RealName),
		RegisteredAt:   strings.TrimSpace(account.RegTime),
		Traffic:        provider.AccountTraffic{LeftMiB: int64Pointer(account.Traffic)},
		Limits:         accountLimits(account),
		FetchedAt:      time.Now().UTC(),
	}
	if detail.Group == "" {
		detail.Group = strings.TrimSpace(account.Group)
	}
	if limit := int64(account.MonthlyTrafficLimit); limit > 0 {
		detail.Traffic.LimitMiB = int64Pointer(limit)
	}

	if updated := providerFromAccount(account); updated.ID == providerID {
		if _, err := s.accounts.SaveProviderSession(updated, nil); err != nil {
			s.logger.Printf("刷新 OpenFrp 账户摘要失败 (%s): %v", providerID, err)
		}
	}
	return detail, nil
}

// accountLimits 汇总 OpenFrp 账户的带宽与隧道数量配额。
// 登录、账户摘要刷新和账户详情共用该映射，列表与详情展示的限制项保持一致。
func accountLimits(account Account) []model.ProviderLimit {
	limits := make([]model.ProviderLimit, 0, 3)
	if account.InLimit > 0 {
		limits = append(limits, model.ProviderLimit{Label: "下行带宽", Value: formatBandwidth(account.InLimit)})
	}
	if account.OutLimit > 0 {
		limits = append(limits, model.ProviderLimit{Label: "上行带宽", Value: formatBandwidth(account.OutLimit)})
	}
	if account.Proxies > 0 || account.Used > 0 {
		limits = append(limits, model.ProviderLimit{
			Label: "隧道数量",
			Value: fmt.Sprintf("%d / %d 条", account.Used, account.Proxies),
		})
	}
	return limits
}

// TrafficHistory 读取 OpenFrp 账户最近一段时间的每日流量消耗。
// 服务商返回日期到字节数的映射，这里按日期升序整理成统一数据点。
func (s *Service) TrafficHistory(ctx context.Context, providerID string, days int) (provider.AccountTrafficHistory, error) {
	session, ok := s.accountByProviderID(providerID)
	if !ok {
		return provider.AccountTrafficHistory{}, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	if days < 1 {
		days = 7
	}
	history, updatedAuthorization, err := s.client.getTrafficHistory(ctx, session.Authorization, days)
	if err != nil {
		return provider.AccountTrafficHistory{}, err
	}
	s.updateAuthorization(providerID, session, updatedAuthorization)

	dates := make([]string, 0, len(history))
	for date := range history {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	points := make([]provider.TrafficPoint, 0, len(dates))
	for _, date := range dates {
		points = append(points, provider.TrafficPoint{Date: date, UsedBytes: history[date]})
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

// realNameLabel 返回 OpenFrp 实名状态的展示文案。
func realNameLabel(realName bool) string {
	if realName {
		return "已实名"
	}
	return "未实名"
}

const accountRefreshTimeout = 10 * time.Second

// RefreshAccounts 重新读取已保存的 OpenFrp 账户资料，刷新流量、用户组、实名状态
// 以及带宽和隧道数量摘要，供账户列表展示。由后端启动时在后台调用。
// 单个账户失败只写入后端日志，不影响其他账户。
func (s *Service) RefreshAccounts(ctx context.Context) {
	for _, item := range s.accounts.Providers() {
		if ctx.Err() != nil {
			return
		}
		if item.Kind != providerKind {
			continue
		}
		requestCtx, cancel := context.WithTimeout(ctx, accountRefreshTimeout)
		_, err := s.AccountDetail(requestCtx, item.ID)
		cancel()
		if err != nil && ctx.Err() == nil {
			s.logger.Printf("刷新 OpenFrp 账户资料失败 (%s): %v", item.ID, err)
		}
	}
}

// formatBandwidth 把 OpenFrp 的 inLimit/outLimit 换算成 Mbps。
// 面板以 0.01 Mbps 为单位返回，例如 1536 表示 15.36 Mbps。
func formatBandwidth(hundredths int) string {
	if hundredths <= 0 {
		return ""
	}
	text := strconv.FormatFloat(float64(hundredths)/100, 'f', 2, 64)
	text = strings.TrimRight(text, "0")
	text = strings.TrimRight(text, ".")
	return text + " Mbps"
}

func int64Pointer(value int64) *int64 { return &value }
