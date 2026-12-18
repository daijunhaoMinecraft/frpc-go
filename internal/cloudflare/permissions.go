package cloudflare

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"frpc-go/internal/provider"
)

// 权限检查的单项状态。
const (
	PermissionOK      = "ok"
	PermissionFailed  = "failed"
	PermissionSkipped = "skipped"
	PermissionUnknown = "unknown"
)

// PermissionCheck 是权限检查中的一项结果。
type PermissionCheck struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// PermissionReport 汇总一次 Cloudflare Token 权限检查。
// Token 本身不会出现在报告里。
type PermissionReport struct {
	DomainID  string            `json:"domainId,omitempty"`
	ZoneID    string            `json:"zoneId,omitempty"`
	ZoneName  string            `json:"zoneName,omitempty"`
	OK        bool              `json:"ok"`
	Checks    []PermissionCheck `json:"checks"`
	CheckedAt time.Time         `json:"checkedAt"`
}

// Verify 检查 Token 是否具备 DNS 自动同步所需的权限：Token 有效、
// 能定位区域、能读取 DNS、能写入 DNS。单项失败不会中断后续检查，
// 结果统一通过报告返回，便于前端逐项展示。
func Verify(ctx context.Context, token, zoneID, zoneName string) PermissionReport {
	report := PermissionReport{
		ZoneID:    strings.TrimSpace(zoneID),
		ZoneName:  canonicalName(zoneName),
		CheckedAt: time.Now().UTC(),
	}

	tokenCheck := checkToken(ctx, token)
	report.Checks = append(report.Checks, tokenCheck)
	if tokenCheck.Status == PermissionFailed {
		report.Checks = append(report.Checks,
			skipped("zone", "区域访问", "Token 不可用，已跳过区域检查"),
			skipped("dns-read", "DNS 记录读取", "Token 不可用，已跳过"),
			skipped("dns-write", "DNS 记录写入", "Token 不可用，已跳过"),
		)
		return finish(report)
	}

	zone, zoneCheck := resolveZone(ctx, token, report.ZoneID, report.ZoneName)
	report.Checks = append(report.Checks, zoneCheck)
	if zone.ID != "" {
		report.ZoneID = zone.ID
	}
	if report.ZoneName == "" {
		report.ZoneName = zone.Name
	}
	if zoneCheck.Status == PermissionFailed {
		report.Checks = append(report.Checks,
			skipped("dns-read", "DNS 记录读取", "未定位到区域，已跳过"),
			skipped("dns-write", "DNS 记录写入", "未定位到区域，已跳过"),
		)
		return finish(report)
	}

	report.Checks = append(report.Checks, checkDNSRead(ctx, token, report.ZoneID))
	report.Checks = append(report.Checks, checkDNSWrite(ctx, token, report.ZoneID))
	return finish(report)
}

func finish(report PermissionReport) PermissionReport {
	report.OK = true
	for _, check := range report.Checks {
		if check.Status == PermissionFailed || check.Status == PermissionUnknown {
			report.OK = false
		}
	}
	return report
}

func checkToken(ctx context.Context, token string) PermissionCheck {
	if strings.TrimSpace(token) == "" {
		return failure("token", "Token 有效性", "请填写 Cloudflare API Token")
	}
	var result struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := request(ctx, token, http.MethodGet, "/user/tokens/verify", nil, &result); err != nil {
		return failure("token", "Token 有效性", verificationMessage(err))
	}
	if !strings.EqualFold(strings.TrimSpace(result.Status), "active") {
		return failure("token", "Token 有效性", fmt.Sprintf("Token 状态为「%s」，请重新生成", strings.TrimSpace(result.Status)))
	}
	return success("token", "Token 有效性", "Token 有效且处于启用状态")
}

// resolveZone 按保存的 Zone ID 或域名定位区域。
// 已保存 Zone ID 时不再要求 Zone Read：区域访问权限由 DNS 读写检查确认。
func resolveZone(ctx context.Context, token, zoneID, zoneName string) (Zone, PermissionCheck) {
	if zoneID != "" {
		if !resourceID.MatchString(zoneID) {
			return Zone{}, failure("zone", "区域访问", "Zone ID 应为 32 位十六进制字符")
		}
		return Zone{ID: zoneID, Name: zoneName}, skipped(
			"zone", "区域访问",
			"使用已保存的 Zone ID；DNS 读写权限由下方检查确认",
		)
	}
	if zoneName == "" {
		return Zone{}, failure("zone", "区域访问", "请填写域名或 Zone ID")
	}
	zones, err := ListZones(ctx, token)
	if err != nil {
		return Zone{}, failure("zone", "区域访问", permissionsMessage(err, "需要 Zone Read 权限才能按域名查找区域"))
	}
	var match Zone
	for _, zone := range zones {
		if canonicalName(zone.Name) == zoneName {
			if match.ID != "" {
				return Zone{}, failure("zone", "区域访问", "Token 可访问多个同名区域，请填写 Zone ID")
			}
			match = zone
		}
	}
	if match.ID == "" {
		return Zone{}, failure("zone", "区域访问",
			fmt.Sprintf("Token 可访问的区域中没有 %s，请检查 Token 的区域范围", zoneName))
	}
	return match, success("zone", "区域访问", fmt.Sprintf("已找到区域 %s", zoneName))
}

func checkDNSRead(ctx context.Context, token, zoneID string) PermissionCheck {
	status, _, err := probe(ctx, token, http.MethodGet, "/zones/"+zoneID+"/dns_records?per_page=1", nil)
	if err != nil {
		return unknown("dns-read", "DNS 记录读取", "无法连接 Cloudflare API，请稍后重试")
	}
	switch status {
	case http.StatusOK:
		return success("dns-read", "DNS 记录读取", "可以读取区域内的 DNS 记录")
	case http.StatusUnauthorized, http.StatusForbidden:
		return failure("dns-read", "DNS 记录读取", "Token 缺少该区域的 DNS 读取权限（DNS Edit 已包含读取）")
	case http.StatusNotFound:
		return failure("dns-read", "DNS 记录读取", "Zone ID 不存在或 Token 无权访问该区域")
	case http.StatusTooManyRequests:
		return unknown("dns-read", "DNS 记录读取", "请求被 Cloudflare 限流，请稍后重试")
	default:
		return failure("dns-read", "DNS 记录读取", fmt.Sprintf("Cloudflare 返回 HTTP %d", status))
	}
}

// checkDNSWrite 通过修改一个不存在的记录探测写权限：
// 缺少权限时 Cloudflare 返回 401/403；有权限时会因为记录不存在或请求体为空
// 返回 404/400，不会创建或修改任何记录。
func checkDNSWrite(ctx context.Context, token, zoneID string) PermissionCheck {
	status, _, err := probe(ctx, token, http.MethodPatch,
		"/zones/"+zoneID+"/dns_records/"+randomRecordID(), map[string]any{})
	if err != nil {
		return unknown("dns-write", "DNS 记录写入", "无法连接 Cloudflare API，请稍后重试")
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return failure("dns-write", "DNS 记录写入", "Token 缺少该区域的 DNS 写入权限（DNS Edit）")
	case status == http.StatusTooManyRequests:
		return unknown("dns-write", "DNS 记录写入", "请求被 Cloudflare 限流，请稍后重试")
	case status >= 200 && status < 300,
		status == http.StatusBadRequest,
		status == http.StatusNotFound,
		status == http.StatusUnprocessableEntity:
		return success("dns-write", "DNS 记录写入", "具备创建和修改 DNS 记录的权限（DNS Edit）")
	default:
		return unknown("dns-write", "DNS 记录写入", fmt.Sprintf("Cloudflare 返回 HTTP %d，无法确认写入权限", status))
	}
}

func success(id, label, message string) PermissionCheck {
	return PermissionCheck{ID: id, Label: label, Status: PermissionOK, Message: message}
}

func failure(id, label, message string) PermissionCheck {
	return PermissionCheck{ID: id, Label: label, Status: PermissionFailed, Message: message}
}

func skipped(id, label, message string) PermissionCheck {
	return PermissionCheck{ID: id, Label: label, Status: PermissionSkipped, Message: message}
}

func unknown(id, label, message string) PermissionCheck {
	return PermissionCheck{ID: id, Label: label, Status: PermissionUnknown, Message: message}
}

// verificationMessage 把 Token 校验接口的错误转换成权限检查的提示。
func verificationMessage(err error) string {
	var unauthorized *provider.UnauthorizedError
	if errors.As(err, &unauthorized) {
		return "Token 无效或已过期，请重新生成 API Token"
	}
	return err.Error()
}

// permissionsMessage 把上游错误转换成权限检查的提示。
func permissionsMessage(err error, hint string) string {
	var unauthorized *provider.UnauthorizedError
	if errors.As(err, &unauthorized) {
		return hint
	}
	var rateLimit *provider.RateLimitError
	if errors.As(err, &rateLimit) {
		return "请求被 Cloudflare 限流，请稍后重试"
	}
	return err.Error()
}

// probe 直接返回 Cloudflare 的 HTTP 状态码，用于按状态区分「缺少权限」与
// 「请求被拒绝」。只用于只读查询和不会产生副作用的写入探测。
func probe(ctx context.Context, token, method, route string, input any) (int, string, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return 0, "", err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+route, body)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return response.StatusCode, "", nil
	}
	var reply struct {
		Errors []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	message := ""
	if json.Unmarshal(data, &reply) == nil && len(reply.Errors) > 0 {
		message = strings.TrimSpace(reply.Errors[0].Message)
	}
	return response.StatusCode, message, nil
}

// randomRecordID 生成一个用于写入权限探测的随机记录 ID。
func randomRecordID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		// crypto/rand 不可用时退化为固定值；该 ID 只用于探测不存在的记录。
		return strings.Repeat("0", 32)
	}
	return hex.EncodeToString(buffer)
}
