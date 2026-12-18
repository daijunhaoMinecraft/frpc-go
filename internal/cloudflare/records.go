package cloudflare

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

// DNSRecord 是用于解析记录管理页的 Cloudflare 记录。
type DNSRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	Comment string `json:"comment,omitempty"`
	Proxied bool   `json:"proxied"`
}

func resolveZoneID(ctx context.Context, token string, domain model.Domain) (string, error) {
	if token == "" {
		return "", &provider.ValidationError{Message: "请在域名管理填写 Cloudflare API Token"}
	}
	zoneID := strings.TrimSpace(domain.ZoneID)
	if zoneID == "" {
		var err error
		zoneName := canonicalName(domain.Name)
		zoneID, err = findZone(ctx, token, zoneName)
		if err != nil {
			return "", err
		}
	}
	if !resourceID.MatchString(zoneID) {
		return "", &provider.ValidationError{Message: "Cloudflare Zone ID 格式无效"}
	}
	return zoneID, nil
}

// ListRecords 读取区域内全部 DNS 记录，供解析记录管理页展示。
func ListRecords(ctx context.Context, domain model.Domain, token string) ([]DNSRecord, error) {
	zoneID, err := resolveZoneID(ctx, token, domain)
	if err != nil {
		return nil, err
	}
	result := make([]DNSRecord, 0)
	for page := 1; ; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "per_page": {"100"}}
		var current []DNSRecord
		if err := request(ctx, token, http.MethodGet, "/zones/"+zoneID+"/dns_records?"+query.Encode(), nil, &current); err != nil {
			return nil, err
		}
		result = append(result, current...)
		if len(current) < 100 {
			return result, nil
		}
	}
}

// SaveRecord 创建或更新一条手动解析记录。更新时保留原有备注，避免改变自动同步归属。
func SaveRecord(ctx context.Context, domain model.Domain, token string, input DNSRecord) (DNSRecord, error) {
	zoneID, err := resolveZoneID(ctx, token, domain)
	if err != nil {
		return DNSRecord{}, err
	}
	desired := record{
		ID: input.ID, Type: strings.ToUpper(strings.TrimSpace(input.Type)),
		Name: canonicalName(input.Name), Content: input.Content,
		TTL: 1, Proxied: input.Proxied, Comment: input.Comment,
	}
	route := "/zones/" + zoneID + "/dns_records"
	method := http.MethodPost
	if desired.ID != "" {
		if !resourceID.MatchString(desired.ID) {
			return DNSRecord{}, &provider.ValidationError{Message: "Cloudflare 解析记录 ID 无效"}
		}
		var existing DNSRecord
		if err := request(ctx, token, http.MethodGet, route+"/"+desired.ID, nil, &existing); err != nil {
			return DNSRecord{}, err
		}
		desired.Comment = existing.Comment
		method = http.MethodPatch
		route += "/" + desired.ID
	}
	var saved record
	if err := request(ctx, token, method, route, desired, &saved); err != nil {
		return DNSRecord{}, err
	}
	id := saved.ID
	if id == "" {
		id = desired.ID
	}
	comment := saved.Comment
	if saved.ID == "" && saved.Comment == "" {
		comment = desired.Comment
	}
	return DNSRecord{
		ID: id, Name: firstNonEmptyName(saved.Name, desired.Name),
		Type: firstNonEmptyName(saved.Type, desired.Type), Content: saved.Content,
		Comment: comment, Proxied: saved.Proxied || desired.Proxied,
	}, nil
}

func firstNonEmptyName(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// DeleteRecord 按 ID 删除一条解析记录。
func DeleteRecord(ctx context.Context, domain model.Domain, token, recordID string) error {
	zoneID, err := resolveZoneID(ctx, token, domain)
	if err != nil {
		return err
	}
	if !resourceID.MatchString(recordID) {
		return &provider.ValidationError{Message: "Cloudflare 解析记录 ID 无效"}
	}
	return request(ctx, token, http.MethodDelete, "/zones/"+zoneID+"/dns_records/"+recordID, nil, nil)
}

// RemoveManagedRecord 只删除由本软件为该域名自动同步创建的主机记录。
func RemoveManagedRecord(ctx context.Context, domain model.Domain, token, hostname, comment string) error {
	zoneID, err := resolveZoneID(ctx, token, domain)
	if err != nil {
		return err
	}
	hostname = canonicalName(hostname)
	query := url.Values{"name.exact": {hostname}, "per_page": {"100"}}
	var records []DNSRecord
	if err := request(ctx, token, http.MethodGet, "/zones/"+zoneID+"/dns_records?"+query.Encode(), nil, &records); err != nil {
		return err
	}
	for _, current := range records {
		if canonicalName(current.Name) != hostname || current.Comment != comment {
			continue
		}
		if current.Type != "A" && current.Type != "AAAA" && current.Type != "CNAME" {
			continue
		}
		if !resourceID.MatchString(current.ID) {
			continue
		}
		if err := request(ctx, token, http.MethodDelete, "/zones/"+zoneID+"/dns_records/"+current.ID, nil, nil); err != nil {
			return err
		}
	}
	return nil
}
