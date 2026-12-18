package dns

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/provider"
)

type aliyun struct{ client }

// 云解析 DNS 的记录 ID 是数字字符串，ESA 的记录 ID 和站点 ID 是 int64。
// json.Number 保持原始十进制精度，避免把长 ID 转成浮点数。
type aliyunItem struct {
	DomainID, DomainName, RR, Type, Value, Remark, Line, Status string
	Locked, LbaStatus                                           bool
	RecordID, SiteID                                            json.Number
	SiteName, RecordName, RecordType, RecordSourceType, Comment string
	Proxied                                                     bool
	Data                                                        struct{ Value string }
}

type aliyunResponse struct {
	Code, RequestID string
	RecordID        json.Number
	PageNumber      int
	TotalCount      *int
	Domains         struct{ Domain []aliyunItem }
	DomainRecords   struct{ Record []aliyunItem }
	SiteModel       aliyunItem
	Sites, Records  []aliyunItem
}

func (a aliyun) zones(ctx context.Context) ([]zone, error) {
	action := "DescribeDomains"
	if a.kind == "esa" {
		action = "ListSites"
	}
	items, err := a.list(ctx, action, url.Values{})
	if err != nil {
		return nil, err
	}
	result := make([]zone, 0, len(items))
	for _, item := range items {
		z := zone{ID: item.DomainID, Name: canonicalName(item.DomainName)}
		if a.kind == "esa" {
			z = zone{ID: item.SiteID.String(), Name: canonicalName(item.SiteName)}
		}
		if z.Name == "" || z.ID == "" {
			return nil, &provider.UpstreamError{Message: "阿里云返回了不完整的域名信息"}
		}
		result = append(result, z)
	}
	return result, nil
}

func (a aliyun) records(ctx context.Context, z zone, hostname string) ([]record, error) {
	hostname = canonicalName(hostname)
	if hostname == "" {
		hostname = z.Name
	}
	// 仅 COMBINATION 对 RRKeyWord 做精确匹配。保留所有类型以识别 CNAME 冲突。
	action := "DescribeDomainRecords"
	rr := relativeName(hostname, z.Name)
	params := url.Values{"DomainName": {z.Name}, "RRKeyWord": {rr}, "SearchMode": {"COMBINATION"}}
	if a.kind == "esa" {
		action = "ListRecords"
		params = url.Values{"SiteId": {z.ID}}
		if hostname == z.Name {
			// 创建根域记录时 ESA 要求传 @。先确认用户填入的 SiteId 确实指向当前域名。
			site, err := a.request(ctx, http.MethodGet, "GetSite", params)
			if err != nil {
				return nil, err
			}
			if site.SiteModel.SiteID.String() != z.ID || canonicalName(site.SiteModel.SiteName) != z.Name {
				return nil, &provider.ValidationError{Message: "ESA 站点 ID 与域名不匹配"}
			}
		} else {
			params.Set("RecordName", hostname)
			params.Set("RecordMatchType", "exact")
		}
	}
	items, err := a.list(ctx, action, params)
	if err != nil {
		return nil, err
	}
	return a.convertRecords(z, items, hostname)
}

func (a aliyun) all(ctx context.Context, z zone) ([]record, error) {
	if a.kind == "esa" {
		if z.ID == "" {
			return nil, &provider.ValidationError{Message: "ESA 站点 ID 为必填项"}
		}
		items, err := a.list(ctx, "ListRecords", url.Values{"SiteId": {z.ID}})
		if err != nil {
			return nil, err
		}
		return a.convertRecords(z, items, "")
	}
	items, err := a.list(ctx, "DescribeDomainRecords", url.Values{"DomainName": {z.Name}})
	if err != nil {
		return nil, err
	}
	return a.convertRecords(z, items, "")
}

func (a aliyun) convertRecords(z zone, items []aliyunItem, hostname string) ([]record, error) {
	exact := hostname != ""
	rr := relativeName(hostname, z.Name)
	var result []record
	for _, item := range items {
		current := record{ID: item.RecordID.String(), Name: hostname}
		if a.kind == "esa" {
			if item.RecordName == "" || (item.SiteID != "" && item.SiteID.String() != z.ID) || (item.SiteName != "" && canonicalName(item.SiteName) != z.Name) {
				return nil, &provider.UpstreamError{Message: "ESA 返回了不匹配的站点或记录"}
			}
			name := canonicalName(item.RecordName)
			if item.RecordName == "@" {
				name = z.Name
			}
			if exact && name != hostname {
				continue
			}
			current.Name = name
			current.Type = strings.ToUpper(item.RecordType)
			current.Content = item.Data.Value
			current.Comment, current.Proxied = item.Comment, item.Proxied
			switch current.Type {
			case "A/AAAA":
				// ESA 将多个 IP 存放在同一条记录中，按单值修改会清掉其余 IP。
				ip, err := netip.ParseAddr(current.Content)
				current.Conflict = err != nil || !ip.Is4()
				if strings.Contains(current.Content, ",") {
					current.Type = "A/AAAA"
				} else if err == nil && ip.Is6() {
					current.Type = "AAAA"
				} else {
					current.Type = "A"
				}
			case "CNAME":
				current.Conflict = item.RecordSourceType != "" && !strings.EqualFold(item.RecordSourceType, "Domain")
			}
		} else {
			if item.DomainName != "" && canonicalName(item.DomainName) != z.Name {
				return nil, &provider.UpstreamError{Message: "阿里云返回了不匹配的域名或主机记录"}
			}
			name := hostname
			if exact {
				if !strings.EqualFold(item.RR, rr) {
					return nil, &provider.UpstreamError{Message: "阿里云返回了不匹配的域名或主机记录"}
				}
			} else {
				if item.RR == "" {
					return nil, &provider.UpstreamError{Message: "阿里云返回了不完整的 DNS 记录"}
				}
				if item.RR == "@" {
					name = z.Name
				} else {
					name = canonicalName(item.RR + "." + z.Name)
				}
			}
			current.Name = name
			current.Type, current.Content, current.Comment = strings.ToUpper(item.Type), item.Value, item.Remark
			if current.Type == "A" || current.Type == "AAAA" || current.Type == "CNAME" {
				current.Conflict = item.Locked || item.LbaStatus || (item.Line != "" && item.Line != "default") ||
					(item.Status != "" && !strings.EqualFold(item.Status, "ENABLE"))
			}
		}
		if current.ID == "" || current.Type == "" {
			return nil, &provider.UpstreamError{Message: "阿里云返回了不完整的 DNS 记录"}
		}
		result = append(result, current)
	}
	return result, nil
}

func (a aliyun) list(ctx context.Context, action string, params url.Values) ([]aliyunItem, error) {
	params.Set("PageSize", "100")
	var result []aliyunItem
	for page := 1; ; page++ {
		params.Set("PageNumber", strconv.Itoa(page))
		response, err := a.request(ctx, http.MethodGet, action, params)
		if err != nil {
			return nil, err
		}
		var items []aliyunItem
		switch action {
		case "DescribeDomains":
			items = response.Domains.Domain
		case "DescribeDomainRecords":
			items = response.DomainRecords.Record
		case "ListSites":
			items = response.Sites
		case "ListRecords":
			items = response.Records
		}
		result = append(result, items...)
		if response.PageNumber != page || response.TotalCount == nil || len(result) > *response.TotalCount ||
			(len(items) == 0 && len(result) < *response.TotalCount) {
			return nil, &provider.UpstreamError{Message: "阿里云返回的 DNS 分页数据不完整"}
		}
		if len(result) == *response.TotalCount {
			return result, nil
		}
	}
}

func (a aliyun) write(ctx context.Context, z zone, r record) error {
	if a.kind == "esa" {
		return a.writeESA(ctx, z, r)
	}
	params := url.Values{"RR": {relativeName(r.Name, z.Name)}, "Type": {r.Type}, "Value": {r.Content}}
	action := "AddDomainRecord"
	if r.ID == "" {
		params.Set("DomainName", z.Name)
	} else {
		action = "UpdateDomainRecord"
		params.Set("RecordId", r.ID)
	}
	saved, err := a.request(ctx, http.MethodPost, action, params)
	if err != nil {
		return err
	}
	if saved.RecordID == "" || (r.ID != "" && saved.RecordID.String() != r.ID) {
		return &provider.UpstreamError{Message: "阿里云未确认 DNS 记录保存成功"}
	}
	if r.ID != "" {
		return nil
	}
	if r.Comment == "" {
		return nil
	}
	// AddDomainRecord 不支持备注。只给本次创建的记录打标，禁止认领已有的手工解析。
	remark := url.Values{"RecordId": {saved.RecordID.String()}, "Remark": {r.Comment}}
	if _, err := a.request(ctx, http.MethodPost, "UpdateDomainRecordRemark", remark); err != nil {
		return &provider.UpstreamError{Message: "阿里云已创建解析记录，但写入备注失败。请核对新记录后将备注设为 " + r.Comment}
	}
	return nil
}

func (a aliyun) delete(ctx context.Context, z zone, r record) error {
	if strings.TrimSpace(r.ID) == "" {
		return &provider.ValidationError{Message: "DNS 记录 ID 为空"}
	}
	action := "DeleteDomainRecord"
	if a.kind == "esa" {
		action = "DeleteRecord"
	}
	_, err := a.request(ctx, http.MethodPost, action, url.Values{"RecordId": {r.ID}})
	return err
}

func (a aliyun) writeESA(ctx context.Context, z zone, r record) error {
	data, err := json.Marshal(map[string]string{"Value": r.Content})
	if err != nil {
		return err
	}
	params := url.Values{"Ttl": {"1"}, "Data": {string(data)}, "Proxied": {strconv.FormatBool(r.Proxied)}}
	if r.Comment != "" {
		params.Set("Comment", r.Comment)
	}
	switch r.Type {
	case "A":
		params.Set("Type", "A/AAAA")
	case "CNAME":
		params.Set("Type", "CNAME")
		params.Set("SourceType", "Domain")
	default:
		return &provider.ValidationError{Message: "ESA 需要 IPv4 地址或域名作为目标"}
	}
	if r.Proxied {
		params.Set("BizName", "web")
		if r.Type == "CNAME" {
			params.Set("HostPolicy", "follow_hostname")
		}
	}
	action := "CreateRecord"
	if r.ID == "" {
		params.Set("SiteId", z.ID)
		name := r.Name
		if name == z.Name {
			name = "@"
		}
		params.Set("RecordName", name)
	} else {
		action = "UpdateRecord"
		params.Set("RecordId", r.ID)
	}
	saved, err := a.request(ctx, http.MethodPost, action, params)
	if err != nil {
		return err
	}
	if r.ID == "" && saved.RecordID == "" {
		return &provider.UpstreamError{Message: "ESA 未确认 DNS 记录创建成功"}
	}
	return nil
}

func (a aliyun) request(ctx context.Context, method, action string, params url.Values) (*aliyunResponse, error) {
	host, version := "alidns.aliyuncs.com", "2015-01-09"
	if a.kind == "esa" {
		host, version = "esa.cn-hangzhou.aliyuncs.com", "2024-09-10"
	}
	query := strings.ReplaceAll(params.Encode(), "+", "%20")
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+"/?"+query, nil)
	if err != nil {
		return nil, &provider.UpstreamError{Message: "无法构建阿里云 DNS 请求"}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-acs-action", action)
	req.Header.Set("x-acs-version", version)
	req.Header.Set("x-acs-date", time.Now().UTC().Format(time.RFC3339))
	req.Header.Set("x-acs-signature-nonce", rand.Text())
	a.sign(req)
	var result aliyunResponse
	if err := a.do(req, &result); err != nil {
		return nil, err
	}
	if result.Code != "" || result.RequestID == "" {
		return nil, &provider.UpstreamError{Message: "阿里云未确认 " + action + " 请求成功"}
	}
	return &result, nil
}

// 两个产品均为 RPC 接口，参数位于查询字符串，签名使用 ACS3 和空请求体摘要。
func (a aliyun) sign(req *http.Request) {
	const algorithm = "ACS3-HMAC-SHA256"
	payload := sha256Hex(nil)
	req.Header.Set("x-acs-content-sha256", payload)
	headers := []string{"x-acs-action", "x-acs-content-sha256", "x-acs-date", "x-acs-signature-nonce", "x-acs-version"}
	signedHeaders := "host;" + strings.Join(headers, ";")
	canonical := req.Method + "\n/\n" + req.URL.RawQuery + "\nhost:" + req.URL.Host + "\n"
	for _, key := range headers {
		canonical += key + ":" + req.Header.Get(key) + "\n"
	}
	canonical += "\n" + signedHeaders + "\n" + payload
	toSign := algorithm + "\n" + sha256Hex([]byte(canonical))
	signature := hex.EncodeToString(hmacSHA256([]byte(a.secret), toSign))
	req.Header.Set("Authorization", algorithm+" Credential="+a.id+",SignedHeaders="+signedHeaders+",Signature="+signature)
}
