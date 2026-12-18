package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const apiBase = "https://api.cloudflare.com/client/v4"

var (
	resourceID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
	dnsName    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	client     = &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

type record struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied bool   `json:"proxied"`
	Comment string `json:"comment"`
}

// Zone 是当前 Cloudflare Token 可访问的 DNS 区域。
// API Token 只在后端请求期间使用，区域列表不包含凭据信息。
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListZones 返回 Token 有权读取的全部区域。Cloudflare 单次最多返回 1000 个区域，
// 对于个人账户已覆盖常见使用范围，同时避免把 Token 暴露给浏览器的查询参数。
func ListZones(ctx context.Context, token string) ([]Zone, error) {
	if strings.TrimSpace(token) == "" {
		return nil, &provider.ValidationError{Message: "请填写 Cloudflare API Token"}
	}
	zones := make([]Zone, 0)
	for page := 1; ; page++ {
		var current []Zone
		route := "/zones?" + url.Values{"page": {strconv.Itoa(page)}, "per_page": {"1000"}}.Encode()
		if err := request(ctx, token, http.MethodGet, route, nil, &current); err != nil {
			return nil, err
		}
		zones = append(zones, current...)
		if len(current) < 1000 {
			break
		}
	}
	for i := range zones {
		zones[i].ID = canonicalName(zones[i].ID)
		zones[i].Name = canonicalName(zones[i].Name)
	}
	return zones, nil
}

func canonicalName(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// Target 返回公共 DNS 记录的类型与规范化目标。
func Target(hostname, target string) (kind, content string, ok bool) {
	target = canonicalName(target)
	if ip, err := netip.ParseAddr(target); err == nil && ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.IsPrivate() {
		ip = ip.Unmap()
		if ip.Is4() {
			return "A", ip.String(), true
		}
		return "AAAA", ip.String(), true
	}
	if target != canonicalName(hostname) && len(target) <= 253 && dnsName.MatchString(target) {
		if _, err := netip.ParseAddr(target); err != nil {
			return "CNAME", target, true
		}
	}
	return "", "", false
}

func HasTarget(hostname, target string) bool {
	_, _, ok := Target(hostname, target)
	return ok
}

// Prepare checks the zone and existing records before a node switch can stop the old process.
func Prepare(ctx context.Context, domain model.Domain, token, zoneName, hostname, target string) (func(context.Context) error, error) {
	hostname = canonicalName(hostname)
	zoneName = canonicalName(zoneName)
	if zoneName == "" {
		zoneName = canonicalName(domain.Name)
	}
	if !dnsName.MatchString(hostname) || hostname != zoneName && !strings.HasSuffix(hostname, "."+zoneName) {
		return nil, &provider.ValidationError{Message: "隧道域名不在配置的 Cloudflare 域名下"}
	}
	kind, content, ok := Target(hostname, target)
	if !ok {
		return nil, &provider.ValidationError{Message: "节点没有可用于 Cloudflare DNS 的公开地址"}
	}
	if token == "" {
		return nil, &provider.ValidationError{Message: "请在域名管理填写 Cloudflare API Token"}
	}
	zoneID := domain.ZoneID
	if zoneID == "" {
		var err error
		zoneID, err = findZone(ctx, token, zoneName)
		if err != nil {
			return nil, err
		}
	}
	if !resourceID.MatchString(zoneID) {
		return nil, &provider.ValidationError{Message: "Cloudflare Zone ID 格式无效"}
	}
	route := "/zones/" + zoneID + "/dns_records"
	desired := record{Type: kind, Name: hostname, Content: content, TTL: 1, Proxied: domain.DNSProxied, Comment: "frpc-go:" + domain.ID}
	method, endpoint, err := planRecord(ctx, token, route, desired)
	if err != nil || method == "" {
		return nil, err
	}
	return func(ctx context.Context) error {
		return request(ctx, token, method, endpoint, desired, nil)
	}, nil
}

func findZone(ctx context.Context, token, name string) (string, error) {
	zones, err := ListZones(ctx, token)
	if err != nil {
		return "", err
	}
	var match Zone
	for _, zone := range zones {
		if canonicalName(zone.Name) == name {
			if match.ID != "" {
				return "", &provider.ValidationError{Message: "未找到唯一的 Cloudflare 区域，请检查域名或填写 Zone ID"}
			}
			match = zone
		}
	}
	if match.ID == "" {
		return "", &provider.ValidationError{Message: "未找到唯一的 Cloudflare 区域，请检查域名或填写 Zone ID"}
	}
	return match.ID, nil
}

func planRecord(ctx context.Context, token, route string, desired record) (method, endpoint string, err error) {
	var records []record
	query := url.Values{"name.exact": {desired.Name}, "per_page": {"100"}}
	if err := request(ctx, token, http.MethodGet, route+"?"+query.Encode(), nil, &records); err != nil {
		return "", "", err
	}
	conflict := &provider.ConflictError{Message: "Cloudflare 上已有同名 DNS 记录，请在 Cloudflare 核对记录或关闭该域名的自动同步"}
	if len(records) >= 100 {
		return "", "", conflict
	}
	var address *record
	for i := range records {
		current := &records[i]
		if canonicalName(current.Name) != desired.Name {
			continue
		}
		switch current.Type {
		case "A", "AAAA", "CNAME":
			if address != nil {
				return "", "", conflict
			}
			address = current
		case "NS":
			return "", "", conflict
		}
	}
	if address == nil {
		return http.MethodPost, route, nil
	}
	if sameDestination(*address, desired) {
		return "", "", nil
	}
	if !resourceID.MatchString(address.ID) {
		return "", "", &provider.UpstreamError{Message: "Cloudflare 返回了无效的 DNS 记录 ID"}
	}
	return http.MethodPatch, route + "/" + address.ID, nil
}

func sameDestination(current, desired record) bool {
	if current.Type != desired.Type || current.Proxied != desired.Proxied {
		return false
	}
	_, content, ok := Target(desired.Name, current.Content)
	return ok && content == desired.Content
}

func request(ctx context.Context, token, method, route string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+route, body)
	if err != nil {
		return &provider.UpstreamError{Message: "无法构建 Cloudflare API 请求"}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(req)
	if err != nil {
		return &provider.UpstreamError{Message: "无法连接 Cloudflare API"}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return &provider.UnauthorizedError{Message: "Cloudflare Token 无效或缺少指定区域的权限"}
	}
	if response.StatusCode == http.StatusTooManyRequests {
		return &provider.RateLimitError{Message: "Cloudflare API 请求过多，请稍后重试"}
	}
	const maxResponse = 2 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return &provider.UpstreamError{Message: "无法读取 Cloudflare API 响应"}
	}
	var reply struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Errors  []struct {
			Code int `json:"code"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return &provider.UpstreamError{Message: fmt.Sprintf("无法解析 Cloudflare API 响应（HTTP %d）", response.StatusCode)}
	}
	if !reply.Success || response.StatusCode < 200 || response.StatusCode >= 300 {
		if len(reply.Errors) != 0 {
			return &provider.UpstreamError{Message: fmt.Sprintf("Cloudflare 拒绝 DNS 请求（HTTP %d，错误码 %d）", response.StatusCode, reply.Errors[0].Code)}
		}
		return &provider.UpstreamError{Message: fmt.Sprintf("Cloudflare DNS 请求失败（HTTP %d）", response.StatusCode)}
	}
	if output != nil {
		if err := json.Unmarshal(reply.Result, output); err != nil || string(reply.Result) == "null" {
			return &provider.UpstreamError{Message: "Cloudflare 返回了无效的 DNS 数据"}
		}
	}
	return nil
}
