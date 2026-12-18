package dns

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/provider"
)

// 腾讯云 API 3.0 和 DNSPod Token API 的认证与响应格式不同，域名、线路和记录语义相同。
type dnspod struct{ client }

const podPageSize = 100

// 传统接口的记录 ID、计数可能是字符串，腾讯云接口使用 JSON 整数。
type podEntry struct {
	ID           json.Number
	DomainID     json.Number
	RecordID     json.Number
	Name         string
	Punycode     string
	Type         string
	Value        string
	Remark       string
	Line         string
	LineID       string
	LegacyLineID string `json:"line_id"`
	Status       string
	Enabled      string
}

func (p dnspod) zones(ctx context.Context) ([]zone, error) {
	items, err := p.list(ctx, "", "")
	if err != nil {
		return nil, err
	}
	zones := make([]zone, 0, len(items))
	for _, item := range items {
		name := item.Name
		if item.Punycode != "" {
			name = item.Punycode
		}
		zones = append(zones, zone{ID: item.ID.String(), Name: canonicalName(name)})
	}
	return zones, nil
}

func (p dnspod) records(ctx context.Context, z zone, hostname string) ([]record, error) {
	sub := relativeName(hostname, z.Name)
	items, err := p.list(ctx, z.Name, sub)
	if err != nil {
		return nil, err
	}
	return p.convertRecords(z, items, hostname)
}

func (p dnspod) all(ctx context.Context, z zone) ([]record, error) {
	items, err := p.listAll(ctx, z.Name)
	if err != nil {
		return nil, err
	}
	return p.convertRecords(z, items, "")
}

func (p dnspod) convertRecords(z zone, items []podEntry, hostname string) ([]record, error) {
	exact := hostname != ""
	subFilter := relativeName(hostname, z.Name)
	var result []record
	for _, item := range items {
		sub := canonicalName(item.Name)
		name := hostname
		if exact {
			if sub != subFilter {
				continue
			}
		} else {
			if sub == "@" || sub == "" {
				name = z.Name
			} else {
				name = canonicalName(sub + "." + z.Name)
			}
		}
		if item.Type == "" {
			return nil, &provider.UpstreamError{Message: "DNSPod 返回的记录缺少类型"}
		}
		current := record{
			ID: item.ID.String(), Name: name, Type: strings.ToUpper(item.Type), Comment: item.Remark,
			Content: item.Value,
		}
		if current.Type == "CNAME" {
			current.Content = canonicalName(current.Content)
		}
		switch current.Type {
		case "A", "AAAA", "CNAME":
			lineID := item.LineID
			if p.kind == "dnspod" {
				lineID = item.LegacyLineID
			}
			defaultLine := lineID == "0" || (lineID == "" && (item.Line == "默认" || strings.EqualFold(item.Line, "Default")))
			disabled := item.Enabled == "0" || strings.HasPrefix(strings.ToLower(item.Status), "disable")
			current.Conflict = !defaultLine || disabled
		}
		result = append(result, current)
	}
	return result, nil
}

// 通过域名读取和写入，避免可选的 DomainId 参数优先级高于域名而操作其他区域。
func (p dnspod) list(ctx context.Context, domain, sub string) ([]podEntry, error) {
	return p.collect(ctx, domain, sub, false)
}

func (p dnspod) listAll(ctx context.Context, domain string) ([]podEntry, error) {
	return p.collect(ctx, domain, "", true)
}

func (p dnspod) collect(ctx context.Context, domain, sub string, all bool) ([]podEntry, error) {
	var items []podEntry
	seen := make(map[json.Number]bool)
	for {
		page, count, err := p.page(ctx, domain, sub, len(items), all)
		if err != nil {
			return nil, err
		}
		total, err := count.Int64()
		if err != nil || total < int64(len(items)+len(page)) || (len(page) == 0 && total > int64(len(items))) {
			return nil, &provider.UpstreamError{Message: "DNSPod 返回的列表不完整"}
		}
		for _, item := range page {
			if p.kind == "tencent" {
				item.ID = item.RecordID
				if domain == "" {
					item.ID = item.DomainID
				}
			}
			id, err := item.ID.Int64()
			if err != nil || id <= 0 || seen[item.ID] || canonicalName(item.Name) == "" {
				return nil, &provider.UpstreamError{Message: "DNSPod 返回了无效或重复的列表项"}
			}
			seen[item.ID] = true
			items = append(items, item)
		}
		if int64(len(items)) == total {
			return items, nil
		}
	}
}

func (p dnspod) page(ctx context.Context, domain, sub string, offset int, all bool) ([]podEntry, json.Number, error) {
	if p.kind == "dnspod" {
		params := url.Values{"offset": {strconv.Itoa(offset)}, "length": {strconv.Itoa(podPageSize)}}
		if domain == "" {
			res, err := p.legacy(ctx, "Domain.List", params)
			return res.Domains, res.Info.DomainTotal, err
		}
		params.Set("domain", domain)
		if !all {
			params.Set("sub_domain", sub)
		}
		res, err := p.legacy(ctx, "Record.List", params)
		return res.Records, res.Info.RecordTotal, err
	}
	params := map[string]any{"Offset": offset, "Limit": podPageSize}
	if domain == "" {
		res, err := p.tencent(ctx, "DescribeDomainList", params)
		return res.DomainList, res.DomainCountInfo.DomainTotal, err
	}
	params["Domain"], params["ErrorOnEmpty"] = domain, "no"
	if !all {
		params["SubDomain"] = sub
	}
	res, err := p.tencent(ctx, "DescribeRecordList", params)
	return res.RecordList, res.RecordCountInfo.TotalCount, err
}

func (p dnspod) write(ctx context.Context, z zone, r record) error {
	sub := relativeName(r.Name, z.Name)
	value := r.Content
	if r.Type == "CNAME" {
		value = canonicalName(value) + "."
	}
	if p.kind == "dnspod" {
		params := url.Values{
			"domain": {z.Name}, "sub_domain": {sub}, "record_type": {r.Type},
			"record_line_id": {"0"}, "value": {value},
		}
		if r.ID != "" {
			// 传统 API 的 Record.Modify 仅修改记录本身，保留已有的归属备注。
			params.Set("record_id", r.ID)
			saved, err := p.legacy(ctx, "Record.Modify", params)
			if err != nil {
				return err
			}
			if saved.Record.ID.String() != r.ID {
				return &provider.UpstreamError{Message: "DNSPod 未确认记录修改成功"}
			}
			return nil
		}
		saved, err := p.legacy(ctx, "Record.Create", params)
		if err != nil {
			return err
		}
		id, err := saved.Record.ID.Int64()
		if err != nil || id <= 0 {
			return &provider.UpstreamError{Message: "DNSPod 未返回新记录 ID，请核对解析记录和备注"}
		}
		if r.Comment == "" {
			return nil
		}
		_, err = p.legacy(ctx, "Record.Remark", url.Values{
			"domain": {z.Name}, "record_id": {saved.Record.ID.String()}, "remark": {r.Comment},
		})
		if err != nil {
			return &provider.UpstreamError{Message: "DNSPod 记录已创建，但归属备注写入失败，请核对记录后补充备注 " + r.Comment}
		}
		return nil
	}
	action := "CreateRecord"
	params := map[string]any{
		"Domain": z.Name, "SubDomain": sub, "RecordLine": "默认", "RecordLineId": "0",
		"RecordType": r.Type, "Value": value,
	}
	if r.Comment != "" {
		params["Remark"] = r.Comment
	}
	if r.ID != "" {
		action = "ModifyRecord"
		id, err := strconv.ParseUint(r.ID, 10, 64)
		if err != nil || id == 0 {
			return &provider.ValidationError{Message: "腾讯云 DNSPod 记录 ID 无效"}
		}
		params["RecordId"] = id
	}
	saved, err := p.tencent(ctx, action, params)
	if err != nil {
		return err
	}
	id, err := saved.RecordID.Int64()
	if err != nil || id <= 0 || r.ID != "" && saved.RecordID.String() != r.ID {
		return &provider.UpstreamError{Message: "腾讯云 DNSPod 未确认记录保存成功"}
	}
	return nil
}

func (p dnspod) delete(ctx context.Context, z zone, r record) error {
	if strings.TrimSpace(r.ID) == "" {
		return &provider.ValidationError{Message: "DNS 记录 ID 为空"}
	}
	if p.kind == "dnspod" {
		_, err := p.legacy(ctx, "Record.Remove", url.Values{"domain": {z.Name}, "record_id": {r.ID}})
		return err
	}
	id, err := strconv.ParseUint(r.ID, 10, 64)
	if err != nil || id == 0 {
		return &provider.ValidationError{Message: "腾讯云 DNSPod 记录 ID 无效"}
	}
	_, err = p.tencent(ctx, "DeleteRecord", map[string]any{"Domain": z.Name, "RecordId": id})
	return err
}

type podLegacyResponse struct {
	Status  struct{ Code json.Number }
	Domains []podEntry
	Records []podEntry
	Record  struct{ ID json.Number }
	Info    struct {
		DomainTotal json.Number `json:"domain_total"`
		RecordTotal json.Number `json:"record_total"`
	}
}

func (p dnspod) legacy(ctx context.Context, action string, params url.Values) (podLegacyResponse, error) {
	var res podLegacyResponse
	params.Set("login_token", p.id+","+p.secret)
	params.Set("format", "json")
	params.Set("error_on_empty", "no")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://dnsapi.cn/"+action, strings.NewReader(params.Encode()))
	if err != nil {
		return res, &provider.UpstreamError{Message: "无法构建 DNSPod 请求"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "frpc-go")
	if err := p.do(req, &res); err != nil {
		return res, err
	}
	switch res.Status.Code {
	case "1":
		return res, nil
	case "9":
		if action == "Domain.List" {
			res.Info.DomainTotal = "0"
			return res, nil
		}
	case "-1", "-7", "-8", "83", "85":
		return res, &provider.UnauthorizedError{Message: "请检查 DNSPod Token、主账号权限和登录限制"}
	case "-2":
		return res, &provider.RateLimitError{Message: "DNSPod 请求过多，请稍后重试"}
	}
	return res, &provider.UpstreamError{Message: "DNSPod 未完成 " + action + " 请求，请核对域名和解析设置"}
}

type podTencentResponse struct {
	Error           *struct{ Code string }
	DomainList      []podEntry
	RecordList      []podEntry
	RecordID        json.Number
	DomainCountInfo struct{ DomainTotal json.Number }
	RecordCountInfo struct{ TotalCount json.Number }
}

func (p dnspod) tencent(ctx context.Context, action string, params map[string]any) (podTencentResponse, error) {
	var reply struct{ Response podTencentResponse }
	payload, err := json.Marshal(params)
	if err != nil {
		return reply.Response, &provider.UpstreamError{Message: "无法编码腾讯云 DNSPod 请求"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://dnspod.tencentcloudapi.com/", bytes.NewReader(payload))
	if err != nil {
		return reply.Response, &provider.UpstreamError{Message: "无法构建腾讯云 DNSPod 请求"}
	}
	p.sign(req, action, payload, time.Now())
	if err := p.do(req, &reply); err != nil {
		return reply.Response, err
	}
	res := reply.Response
	if res.Error == nil {
		return res, nil
	}
	code := res.Error.Code
	if action == "DescribeRecordList" && code == "ResourceNotFound.NoDataOfRecord" {
		res.RecordCountInfo.TotalCount = "0"
		return res, nil
	}
	switch {
	case strings.HasPrefix(code, "AuthFailure"), strings.HasPrefix(code, "UnauthorizedOperation"), code == "OperationDenied.AccessDenied":
		return res, &provider.UnauthorizedError{Message: "请检查腾讯云 API 密钥、DNSPod 权限和系统时间"}
	case strings.HasPrefix(code, "RequestLimitExceeded"):
		return res, &provider.RateLimitError{Message: "腾讯云 DNSPod 请求过多，请稍后重试"}
	}
	return res, &provider.UpstreamError{Message: "腾讯云 DNSPod 未完成 " + action + " 请求，请核对域名和解析设置"}
}

func (p dnspod) sign(req *http.Request, action string, payload []byte, now time.Time) {
	const algorithm = "TC3-HMAC-SHA256"
	const signedHeaders = "content-type;host;x-tc-action"
	const contentType = "application/json; charset=utf-8"
	date := now.UTC().Format(time.DateOnly)
	timestamp := strconv.FormatInt(now.Unix(), 10)
	scope := date + "/dnspod/tc3_request"
	canonical := strings.Join([]string{
		req.Method, "/", "", "content-type:" + contentType, "host:" + req.URL.Host,
		"x-tc-action:" + strings.ToLower(action), "", signedHeaders, sha256Hex(payload),
	}, "\n")
	message := strings.Join([]string{algorithm, timestamp, scope, sha256Hex([]byte(canonical))}, "\n")
	dateKey := hmacSHA256([]byte("TC3"+p.secret), date)
	serviceKey := hmacSHA256(dateKey, "dnspod")
	signingKey := hmacSHA256(serviceKey, "tc3_request")
	signature := hmacSHA256(signingKey, message)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", "2021-03-23")
	req.Header.Set("X-TC-Timestamp", timestamp)
	req.Header.Set("Authorization", fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%x", algorithm, p.id, scope, signedHeaders, signature))
}
