package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/provider"
)

// 华为云公网 DNS 为全局资源，官方指定通过华北北京四调用。
const huaweiDNSEndpoint = "https://dns.cn-north-4.myhuaweicloud.com"

var huaweiResourceID = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)

type huawei struct{ client }

type huaweiResource struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Type        string           `json:"type"`
	Records     []string         `json:"records"`
	Description string           `json:"description"`
	Line        string           `json:"line"`
	Default     bool             `json:"default"`
	Status      string           `json:"status"`
	AliasTarget *json.RawMessage `json:"alias_target"`
	HealthCheck string           `json:"health_check_id"`
}

func (h huawei) zones(ctx context.Context) ([]zone, error) {
	items, err := h.list(ctx, "/v2/zones", url.Values{"type": {"public"}})
	if err != nil {
		return nil, err
	}
	result := make([]zone, 0, len(items))
	for _, item := range items {
		result = append(result, zone{ID: item.ID, Name: canonicalName(item.Name)})
	}
	return result, nil
}

func (h huawei) records(ctx context.Context, z zone, hostname string) ([]record, error) {
	if !huaweiResourceID.MatchString(z.ID) {
		return nil, &provider.ValidationError{Message: "华为云 DNS 域名 ID 格式无效"}
	}
	hostname = canonicalName(hostname)
	if hostname == "" {
		hostname = z.Name
	}
	query := url.Values{"name": {hostname + "."}, "search_mode": {"equal"}}
	items, err := h.list(ctx, "/v2.1/zones/"+z.ID+"/recordsets", query)
	if err != nil {
		return nil, err
	}
	return convertHuaweiRecords(items, z, hostname)
}

func (h huawei) all(ctx context.Context, z zone) ([]record, error) {
	if !huaweiResourceID.MatchString(z.ID) {
		return nil, &provider.ValidationError{Message: "华为云 DNS 域名 ID 格式无效"}
	}
	items, err := h.list(ctx, "/v2.1/zones/"+z.ID+"/recordsets", url.Values{})
	if err != nil {
		return nil, err
	}
	return convertHuaweiRecords(items, z, "")
}

func convertHuaweiRecords(items []huaweiResource, z zone, hostname string) ([]record, error) {
	var result []record
	for _, item := range items {
		if item.Type == "" {
			return nil, &provider.UpstreamError{Message: "华为云返回了缺少类型的 DNS 记录"}
		}
		name := canonicalName(item.Name)
		if hostname != "" {
			if name != hostname {
				continue
			}
			// 主域名默认存在 NS 和 SOA，华为云允许其与公网解析记录并存。
			if item.Default && hostname == z.Name && (item.Type == "NS" || item.Type == "SOA") {
				continue
			}
		} else if item.Type == "NS" || item.Type == "SOA" {
			continue
		}
		current := record{ID: item.ID, Name: name, Type: item.Type, Comment: item.Description}
		if len(item.Records) > 0 {
			current.Content = strings.Join(item.Records, ", ")
		}
		// 更新会整体替换记录集，须保留多值、别名、特殊线路和停用的记录。
		if item.Type == "A" || item.Type == "AAAA" || item.Type == "CNAME" {
			current.Conflict = item.Default || len(item.Records) != 1 || item.AliasTarget != nil || item.HealthCheck != "" ||
				(item.Line != "" && item.Line != "default_view") || (item.Status != "" && item.Status != "ACTIVE")
			if len(item.Records) == 1 {
				current.Content = canonicalName(item.Records[0])
			}
		}
		result = append(result, current)
	}
	return result, nil
}

// 公网域名和记录集共用分页契约。用上一页末项 ID 构造下一页，避免将签名发往返回的链接。
func (h huawei) list(ctx context.Context, path string, query url.Values) ([]huaweiResource, error) {
	const pageSize = 500
	query.Set("limit", strconv.Itoa(pageSize))
	var items []huaweiResource
	seen := make(map[string]bool)
	for {
		var response struct {
			Zones      []huaweiResource `json:"zones"`
			RecordSets []huaweiResource `json:"recordsets"`
			Links      struct {
				Next string `json:"next"`
			} `json:"links"`
			Metadata struct {
				Total *int `json:"total_count"`
			} `json:"metadata"`
		}
		if err := h.request(ctx, http.MethodGet, path+"?"+query.Encode(), nil, &response); err != nil {
			return nil, err
		}
		page := response.RecordSets
		if path == "/v2/zones" {
			page = response.Zones
		}
		if page == nil {
			return nil, &provider.UpstreamError{Message: "华为云返回了无效的 DNS 列表"}
		}
		for _, item := range page {
			if !huaweiResourceID.MatchString(item.ID) || canonicalName(item.Name) == "" || seen[item.ID] {
				return nil, &provider.UpstreamError{Message: "华为云返回了无效或重复的 DNS 资源"}
			}
			seen[item.ID] = true
		}
		items = append(items, page...)
		more := response.Links.Next != "" || len(page) == pageSize
		if total := response.Metadata.Total; total != nil {
			more = len(items) < *total
		}
		if !more {
			return items, nil
		}
		if len(page) == 0 {
			return nil, &provider.UpstreamError{Message: "华为云返回的 DNS 列表不完整"}
		}
		query.Set("marker", page[len(page)-1].ID)
	}
}

func (h huawei) write(ctx context.Context, z zone, r record) error {
	if !huaweiResourceID.MatchString(z.ID) || (r.ID != "" && !huaweiResourceID.MatchString(r.ID)) {
		return &provider.ValidationError{Message: "华为云 DNS 资源 ID 格式无效"}
	}
	target := r.Content
	if r.Type == "CNAME" {
		target = canonicalName(target) + "."
	}
	payload := map[string]any{
		"name":        canonicalName(r.Name) + ".",
		"type":        r.Type,
		"records":     []string{target},
		"description": r.Comment,
	}
	method := http.MethodPost
	path := "/v2.1/zones/" + z.ID + "/recordsets"
	if r.ID == "" {
		payload["line"] = "default_view"
	} else {
		method = http.MethodPut
		path += "/" + r.ID
	}
	var saved huaweiResource
	if err := h.request(ctx, method, path, payload, &saved); err != nil {
		return err
	}
	if saved.ID == "" || (r.ID != "" && r.ID != saved.ID) || saved.Status == "ERROR" {
		return &provider.UpstreamError{Message: "华为云未确认 DNS 记录保存成功"}
	}
	return nil
}

func (h huawei) delete(ctx context.Context, z zone, r record) error {
	if !huaweiResourceID.MatchString(z.ID) || !huaweiResourceID.MatchString(r.ID) {
		return &provider.ValidationError{Message: "华为云 DNS 资源 ID 格式无效"}
	}
	return h.request(ctx, http.MethodDelete, "/v2.1/zones/"+z.ID+"/recordsets/"+r.ID, nil, nil)
}

func (h huawei) request(ctx context.Context, method, path string, body any, output any) error {
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return &provider.UpstreamError{Message: "无法编码华为云 DNS 请求"}
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, huaweiDNSEndpoint+path, bytes.NewReader(data))
	if err != nil {
		return &provider.UpstreamError{Message: "无法构建华为云 DNS 请求"}
	}
	h.sign(req, data, time.Now())
	return h.do(req, output)
}

func (h huawei) sign(req *http.Request, payload []byte, now time.Time) {
	const signedHeaders = "content-type;host;x-sdk-date"
	date := now.UTC().Format("20060102T150405Z")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Sdk-Date", date)
	// SDK-HMAC-SHA256 要求签名路径以斜杠结尾，实际请求路径保持原样。
	canonical := strings.Join([]string{
		req.Method, strings.TrimSuffix(req.URL.EscapedPath(), "/") + "/",
		strings.ReplaceAll(req.URL.Query().Encode(), "+", "%20"),
		"content-type:application/json", "host:" + req.URL.Host, "x-sdk-date:" + date,
		"", signedHeaders, sha256Hex(payload),
	}, "\n")
	message := "SDK-HMAC-SHA256\n" + date + "\n" + sha256Hex([]byte(canonical))
	signature := hmacSHA256([]byte(h.secret), message)
	req.Header.Set("Authorization", fmt.Sprintf("SDK-HMAC-SHA256 Access=%s, SignedHeaders=%s, Signature=%x", h.id, signedHeaders, signature))
}
