package loliafrp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

func providerFromUser(user User) model.Provider {
	name := strings.TrimSpace(user.Username)
	if name == "" {
		name = strings.TrimSpace(user.Email)
	}
	if name == "" {
		name = fmt.Sprintf("LoliaFrp 账户 %d", int(user.ID))
	}
	item := model.Provider{
		ID:             fmt.Sprintf("prv_loliafrp_%d", int(user.ID)),
		Name:           name,
		Kind:           providerKind,
		Endpoint:       "api.lolia.link",
		Region:         "LoliaFrp 托管",
		Status:         "online",
		AccountID:      int(user.ID),
		AccountName:    strings.TrimSpace(user.Username),
		Email:          strings.TrimSpace(user.Email),
		FriendlyGroup:  roleLabel(user.Role),
		RealName:       kycVerified(user),
		RealNameStatus: kycStatusLabel(user),
		Limits:         accountLimits(user),
	}
	if bool(user.IsBanned) {
		item.Status = "offline"
	}
	if limit := int64(user.TrafficLimit); limit > 0 {
		item.Traffic = remainingTrafficMiB(limit, int64(user.TrafficUsed))
		item.TrafficLimit = bytesToMiB(limit)
	}
	return item
}

func accountLimits(user User) []model.ProviderLimit {
	limits := make([]model.ProviderLimit, 0, 2)
	if bandwidth := int64(user.BandwidthLimit); bandwidth > 0 {
		limits = append(limits, model.ProviderLimit{
			Label: "带宽限制",
			Value: fmt.Sprintf("%d MB/s", bandwidth),
		})
	}
	if tunnels := int(user.MaxTunnelCount); tunnels > 0 {
		limits = append(limits, model.ProviderLimit{
			Label: "隧道数量上限",
			Value: fmt.Sprintf("%d 条", tunnels),
		})
	}
	return limits
}

const bytesPerMiB = int64(1 << 20)

func bytesToMiB(value int64) int64 {
	if value <= 0 {
		return 0
	}
	quotient := value / bytesPerMiB
	if value%bytesPerMiB >= bytesPerMiB/2 {
		quotient++
	}
	return quotient
}

func remainingTrafficMiB(limit, used int64) int64 {
	if limit <= 0 {
		return 0
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	return bytesToMiB(remaining)
}

func roleLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "user":
		return "普通用户"
	case "sponsor":
		return "赞助者"
	case "admin":
		return "管理员"
	default:
		return strings.TrimSpace(role)
	}
}

func kycVerified(user User) bool {
	if bool(user.HasKYC) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(user.KYCStatus), "success")
}

func kycStatusLabel(user User) string {
	if kycVerified(user) {
		return "已实名"
	}
	switch strings.ToLower(strings.TrimSpace(user.KYCStatus)) {
	case "certifying":
		return "认证中"
	case "failed":
		return "认证失败"
	case "init":
		return "未实名"
	default:
		return "未实名"
	}
}

func formatRegisteredAt(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.In(time.Local).Format("2006-01-02 15:04:05")
	}
	return value
}

// AccountDetail 读取 LoliaFrp 账户的最新资料。traffic_limit/traffic_used 以字节返回，
// 这里按 1024 换算成 MiB；bandwidth_limit 以 MB/s 展示。
func (s *Service) AccountDetail(ctx context.Context, providerID string) (provider.AccountDetail, error) {
	user, err := s.getUserInfo(ctx, providerID)
	if err != nil {
		return provider.AccountDetail{}, err
	}
	detail := provider.AccountDetail{
		ProviderID:     providerID,
		Kind:           providerKind,
		AccountID:      int(user.ID),
		Username:       strings.TrimSpace(user.Username),
		Email:          strings.TrimSpace(user.Email),
		Group:          roleLabel(user.Role),
		RealName:       kycVerified(user),
		RealNameStatus: kycStatusLabel(user),
		RegisteredAt:   formatRegisteredAt(user.CreatedAt),
		Limits:         accountLimits(user),
		FetchedAt:      time.Now().UTC(),
	}
	if limit := int64(user.TrafficLimit); limit > 0 {
		left := remainingTrafficMiB(limit, int64(user.TrafficUsed))
		limitMiB := bytesToMiB(limit)
		detail.Traffic.LeftMiB = &left
		detail.Traffic.LimitMiB = &limitMiB
	}

	if updated := providerFromUser(user); updated.ID == providerID {
		if _, err := s.accounts.SaveProviderSession(updated, nil); err != nil {
			s.logger.Printf("刷新 LoliaFrp 账户摘要失败 (%s): %v", providerID, err)
		}
	}
	return detail, nil
}

// TrafficHistory 读取最近 days 天（最多 7 天）的每日流量，单位保持字节。
func (s *Service) TrafficHistory(ctx context.Context, providerID string, days int) (provider.AccountTrafficHistory, error) {
	if days <= 0 || days > 7 {
		days = 7
	}
	query := url.Values{"days": {strconv.Itoa(days)}}
	var payload struct {
		DailyStats []struct {
			Date         string    `json:"date"`
			TotalIn      flexInt64 `json:"total_in"`
			TotalOut     flexInt64 `json:"total_out"`
			TotalTraffic flexInt64 `json:"total_traffic"`
		} `json:"daily_stats"`
	}
	if err := s.authorizedJSON(ctx, providerID, http.MethodGet, "/user/traffic/daily", query, nil, &payload); err != nil {
		return provider.AccountTrafficHistory{}, err
	}
	points := make([]provider.TrafficPoint, 0, len(payload.DailyStats))
	for _, stat := range payload.DailyStats {
		date := normalizeLoliaDate(stat.Date)
		if date == "" {
			continue
		}
		total := int64(stat.TotalTraffic)
		if total == 0 && (stat.TotalIn != 0 || stat.TotalOut != 0) {
			total = int64(stat.TotalIn) + int64(stat.TotalOut)
		}
		points = append(points, provider.TrafficPoint{Date: date, UsedBytes: total})
	}
	sort.SliceStable(points, func(first, second int) bool {
		return points[first].Date < points[second].Date
	})
	return provider.AccountTrafficHistory{
		ProviderID:  providerID,
		Kind:        providerKind,
		Granularity: "day",
		Unit:        "bytes",
		Points:      points,
		FetchedAt:   time.Now().UTC(),
	}, nil
}

func normalizeLoliaDate(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Format("2006-01-02")
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return parsed.Format("2006-01-02")
		}
	}
	if index := strings.IndexAny(value, "T "); index > 0 {
		return value[:index]
	}
	return value
}

const accountRefreshTimeout = 20 * time.Second

// RefreshAccounts 重新读取已保存的 LoliaFrp 账户资料，刷新流量、用户组、
// 实名状态和配额摘要。单个账户失败只写入日志，不影响其他账户。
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
			s.logger.Printf("刷新 LoliaFrp 账户资料失败 (%s): %v", item.ID, err)
		}
	}
}
