package dns

import (
	"context"
	"regexp"
	"strings"
	"time"

	"frpc-go/internal/cloudflare"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

var (
	cfZone          = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
	numericID       = regexp.MustCompile(`^[1-9][0-9]*$`)
	zoneNamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
)

func ProviderName(kind string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return "cloudflare"
	}
	return kind
}

// Credentials 保留原 Cloudflare API 的 apiToken 字段。更换密钥必须成对提交。
func Credentials(kind, id, secret, token string) (model.DNSCredentials, error) {
	id, secret, token = strings.TrimSpace(id), strings.TrimSpace(secret), strings.TrimSpace(token)
	var empty model.DNSCredentials
	switch kind {
	case "cloudflare":
		if id != "" || secret != "" || token == "" {
			return empty, &provider.ValidationError{Message: "请填写 Cloudflare API Token"}
		}
		return model.DNSCredentials{Secret: token}, nil
	case "dnspod":
		if !numericID.MatchString(id) {
			return empty, &provider.ValidationError{Message: "DNSPod Token ID 应为正整数"}
		}
	case "aliyun", "esa", "huawei", "tencent":
	default:
		return empty, &provider.ValidationError{Message: "不支持的 DNS 服务商"}
	}
	if id == "" || secret == "" || token != "" || strings.ContainsAny(id+secret, "\r\n") {
		return empty, &provider.ValidationError{Message: "请同时填写该服务商的凭据 ID 和密钥"}
	}
	return model.DNSCredentials{ID: id, Secret: secret}, nil
}

func ValidateSettings(d model.Domain) error {
	if d.DNSProxied && d.Provider != "cloudflare" && d.Provider != "esa" {
		return &provider.ValidationError{Message: "该 DNS 服务商不支持代理开关"}
	}
	if d.ZoneID == "" {
		return nil
	}
	switch d.Provider {
	case "cloudflare":
		if !cfZone.MatchString(d.ZoneID) {
			return &provider.ValidationError{Message: "Cloudflare Zone ID 应为 32 位十六进制字符"}
		}
	case "esa":
		if !numericID.MatchString(d.ZoneID) {
			return &provider.ValidationError{Message: "ESA 站点 ID 应为正整数"}
		}
	case "huawei":
		if !huaweiResourceID.MatchString(d.ZoneID) {
			return &provider.ValidationError{Message: "华为云区域 ID 格式无效"}
		}
	default:
		return &provider.ValidationError{Message: "该服务商使用域名定位区域，请留空区域 ID"}
	}
	return nil
}

func newAdapter(kind string, credentials model.DNSCredentials) (adapter, error) {
	c := client{kind: kind, id: credentials.ID, secret: credentials.Secret, http: transport}
	switch kind {
	case "aliyun", "esa":
		return aliyun{c}, nil
	case "tencent", "dnspod":
		return dnspod{c}, nil
	case "huawei":
		return huawei{c}, nil
	default:
		return nil, &provider.ValidationError{Message: "不支持的 DNS 服务商"}
	}
}

func ListZones(ctx context.Context, kind string, credentials model.DNSCredentials) ([]zone, error) {
	if kind == "cloudflare" {
		return cloudflare.ListZones(ctx, credentials.Secret)
	}
	a, err := newAdapter(kind, credentials)
	if err != nil {
		return nil, err
	}
	zones, err := a.zones(ctx)
	if err != nil {
		return nil, err
	}
	if zones == nil {
		zones = []zone{}
	}
	return zones, nil
}

func resolve(ctx context.Context, a adapter, d model.Domain) (zone, error) {
	name := canonicalName(d.Name)
	if len(name) > 253 || !zoneNamePattern.MatchString(name) {
		return zone{}, &provider.ValidationError{Message: "请填写有效的托管域名"}
	}
	if d.ZoneID != "" || (d.Provider != "huawei" && d.Provider != "esa") {
		return zone{ID: d.ZoneID, Name: name}, nil
	}
	zones, err := a.zones(ctx)
	if err != nil {
		return zone{}, err
	}
	var found zone
	for _, item := range zones {
		if canonicalName(item.Name) != name {
			continue
		}
		if found.ID != "" {
			return zone{}, &provider.ValidationError{Message: "有多个同名区域，请选择对应的区域 ID"}
		}
		found = zone{ID: item.ID, Name: name}
	}
	if found.ID == "" {
		return zone{}, &provider.ValidationError{Message: "未找到对应的托管域名，请检查区域和凭据权限"}
	}
	return found, nil
}

// 新适配器通过读取记录验证访问能力，写入只在部署时发生。
func Verify(ctx context.Context, d model.Domain, credentials model.DNSCredentials) cloudflare.PermissionReport {
	if d.Provider == "cloudflare" {
		return cloudflare.Verify(ctx, credentials.Secret, d.ZoneID, d.Name)
	}
	report := cloudflare.PermissionReport{ZoneName: d.Name, ZoneID: d.ZoneID, CheckedAt: time.Now().UTC()}
	a, err := newAdapter(d.Provider, credentials)
	var z zone
	if err == nil {
		z, err = resolve(ctx, a, d)
	}
	if err == nil {
		report.ZoneID = z.ID
		_, err = a.records(ctx, z, z.Name)
	}
	read := cloudflare.PermissionCheck{ID: "dns-read", Label: "凭据与 DNS 读取", Status: "ok", Message: "可以读取该域名的解析记录"}
	if err != nil {
		read.Status = "failed"
		read.Message = err.Error()
	}
	report.Checks = []cloudflare.PermissionCheck{read, {ID: "dns-write", Label: "DNS 写入", Status: "unknown", Message: "仅在隧道实际同步时验证写入权限"}}
	return report
}

func HasTarget(kind, hostname, target string) bool {
	typ, _, ok := cloudflare.Target(hostname, target)
	return ok && (kind != "esa" || typ != "AAAA")
}

func Prepare(ctx context.Context, d model.Domain, credentials model.DNSCredentials, zoneName, hostname, target string) (func(context.Context) error, error) {
	if d.Provider == "cloudflare" {
		return cloudflare.Prepare(ctx, d, credentials.Secret, zoneName, hostname, target)
	}
	hostname = canonicalName(hostname)
	if !zoneNamePattern.MatchString(hostname) || hostname != d.Name && !strings.HasSuffix(hostname, "."+d.Name) {
		return nil, &provider.ValidationError{Message: "隧道域名不在所选 DNS 区域内"}
	}
	typ, content, ok := cloudflare.Target(hostname, target)
	if !ok || d.Provider == "esa" && typ == "AAAA" {
		return nil, &provider.ValidationError{Message: "节点地址不适用于该 DNS 服务商"}
	}
	a, err := newAdapter(d.Provider, credentials)
	if err != nil {
		return nil, err
	}
	z, err := resolve(ctx, a, d)
	if err != nil {
		return nil, err
	}
	desired := record{Name: hostname, Type: typ, Content: content, Proxied: d.DNSProxied, Comment: "frpc-go-" + d.ID}
	return plan(ctx, a, z, desired)
}

// 在切换隧道前检查同名记录。仅存在一条普通地址记录时自动覆盖，
// 多条地址记录、NS/SOA 与特殊状态记录仍按冲突处理。
func plan(ctx context.Context, a adapter, z zone, desired record) (func(context.Context) error, error) {
	records, err := a.records(ctx, z, desired.Name)
	if err != nil {
		return nil, err
	}
	conflict := &provider.ConflictError{Message: "已有同名 DNS 记录，请在服务商控制台核对解析或关闭自动同步"}
	var address *record
	for i := range records {
		current := &records[i]
		if canonicalName(current.Name) != desired.Name {
			continue
		}
		if current.Conflict {
			return nil, conflict
		}
		switch current.Type {
		case "A", "AAAA", "CNAME":
			if address != nil {
				return nil, conflict
			}
			address = current
		case "NS", "SOA":
			if desired.Name != z.Name {
				return nil, conflict
			}
		default:
			if desired.Type == "CNAME" {
				return nil, conflict
			}
		}
	}
	if address != nil {
		_, content, ok := cloudflare.Target(desired.Name, address.Content)
		if ok && address.Type == desired.Type && content == desired.Content && address.Proxied == desired.Proxied {
			return nil, nil
		}
		if address.ID == "" {
			return nil, conflict
		}
		desired.ID = address.ID
	}
	return func(ctx context.Context) error { return a.write(ctx, z, desired) }, nil
}
