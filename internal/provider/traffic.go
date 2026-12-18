package provider

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
)

const (
	defaultTrafficOverviewDays = 7
	maxTrafficOverviewDays     = 32
	trafficOverviewTimeout     = 15 * time.Second
)

// TrafficOverview 汇总所有账户最近 days 天的每日流量。
// 账户之间并行读取，单个账户失败只在该账户的 Error 中体现，
// 不影响其他账户、合计数据或整体响应。
func (m *Manager) TrafficOverview(ctx context.Context, days int) TrafficOverview {
	days = clampTrafficDays(days)
	accounts := m.store.Providers()
	now := time.Now()
	results := make([]TrafficOverviewAccount, len(accounts))

	var wait sync.WaitGroup
	for index, account := range accounts {
		wait.Add(1)
		go func(index int, account model.Provider) {
			defer wait.Done()
			results[index] = m.accountTraffic(ctx, account, days, now)
		}(index, account)
	}
	wait.Wait()

	overview := TrafficOverview{
		Days:      days,
		Points:    []TrafficPoint{},
		Accounts:  results,
		FetchedAt: time.Now().UTC(),
	}
	totals := make(map[string]int64, len(results))
	for _, account := range results {
		overview.TodayBytes += account.TodayBytes
		overview.TotalBytes += account.TotalBytes
		for _, point := range account.Points {
			totals[point.Date] += point.UsedBytes
		}
	}
	dates := make([]string, 0, len(totals))
	for date := range totals {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		overview.Points = append(overview.Points, TrafficPoint{Date: date, UsedBytes: totals[date]})
	}
	return overview
}

func (m *Manager) accountTraffic(ctx context.Context, account model.Provider, days int, now time.Time) TrafficOverviewAccount {
	result := TrafficOverviewAccount{
		ProviderID:   account.ID,
		ProviderName: strings.TrimSpace(account.AccountName),
		Kind:         account.Kind,
		Points:       []TrafficPoint{},
	}
	if result.ProviderName == "" {
		result.ProviderName = account.Name
	}
	_, adapter, err := m.adapterForProvider(account.ID)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.KindName = adapter.Name()
	reader, ok := adapter.(TrafficHistoryProvider)
	if !ok {
		result.Error = "该服务商不支持读取流量历史"
		return result
	}
	requestCtx, cancel := context.WithTimeout(ctx, trafficOverviewTimeout)
	defer cancel()
	history, err := reader.TrafficHistory(requestCtx, account.ID, days)
	if err != nil {
		result.Error = err.Error()
		return result
	}

	byDate := make(map[string]int64, len(history.Points))
	for _, point := range history.Points {
		date := normalizeTrafficDate(point.Date, now)
		if date == "" {
			continue
		}
		byDate[date] += point.UsedBytes
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	today := now.Format("2006-01-02")
	for _, date := range dates {
		used := byDate[date]
		result.Points = append(result.Points, TrafficPoint{Date: date, UsedBytes: used})
		result.TotalBytes += used
		if date == today {
			result.TodayBytes = used
		}
	}
	return result
}

func clampTrafficDays(days int) int {
	if days <= 0 {
		return defaultTrafficOverviewDays
	}
	if days > maxTrafficOverviewDays {
		return maxTrafficOverviewDays
	}
	return days
}

// normalizeTrafficDate 把服务商返回的日期统一成 YYYY-MM-DD。
// OpenFrp 返回完整日期，SakuraFrp 只返回 MM-DD，按当前年份补全；
// 无法解析的日期保持原样，交由前端按文本展示。
func normalizeTrafficDate(raw string, now time.Time) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	for _, layout := range []string{
		"2006-01-02", "2006/01/02", "2006-1-2",
		"2006-01-02 15:04:05", "2006/01/02 15:04:05",
	} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return parsed.Format("2006-01-02")
		}
	}
	for _, layout := range []string{"01-02", "1-2", "01/02", "1/2"} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			date := time.Date(now.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.Local)
			// 缺少年份时按不晚于明天的日期补全，避免跨年窗口把 12 月的数据算到下一年。
			if date.After(now.AddDate(0, 0, 1)) {
				date = date.AddDate(-1, 0, 0)
			}
			return date.Format("2006-01-02")
		}
	}
	return value
}
