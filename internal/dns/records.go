package dns

import (
	"context"
	"net/netip"
	"sort"
	"strings"

	"frpc-go/internal/cloudflare"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

// Record 是解析记录管理页展示的一条 DNS 记录。
type Record struct {
	ID       string `json:"id"`
	DomainID string `json:"domainId"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	Proxied  bool   `json:"proxied"`
	Managed  bool   `json:"managed"`
	Editable bool   `json:"editable"`
}

// RecordInput 是手动新增或编辑解析记录时提交的字段。
type RecordInput struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

func managedComment(domainID string) string {
	return "frpc-go-" + domainID
}

func cloudflareManagedComment(domainID string) string {
	return "frpc-go:" + domainID
}

const managedRecordDeleteMessage = "该解析记录由本软件隧道自动创建，请前往隧道管理删除或停止对应隧道"

func isManagedComment(d model.Domain, comment string) bool {
	comment = strings.TrimSpace(comment)
	return comment == managedComment(d.ID) ||
		d.Provider == "cloudflare" && comment == cloudflareManagedComment(d.ID)
}

// ListRecords 读取域名下全部可见解析记录。NS/SOA 系统记录不进入管理页。
func ListRecords(ctx context.Context, d model.Domain, credentials model.DNSCredentials) ([]Record, error) {
	var items []record
	if d.Provider == "cloudflare" {
		remote, err := cloudflare.ListRecords(ctx, d, credentials.Secret)
		if err != nil {
			return nil, err
		}
		items = make([]record, 0, len(remote))
		for _, item := range remote {
			items = append(items, record{
				ID: item.ID, Name: item.Name, Type: item.Type, Content: item.Content,
				Comment: item.Comment, Proxied: item.Proxied,
			})
		}
	} else {
		a, err := newAdapter(d.Provider, credentials)
		if err != nil {
			return nil, err
		}
		z, err := resolve(ctx, a, d)
		if err != nil {
			return nil, err
		}
		items, err = a.all(ctx, z)
		if err != nil {
			return nil, err
		}
	}
	result := make([]Record, 0, len(items))
	for _, item := range items {
		typ := strings.ToUpper(strings.TrimSpace(item.Type))
		if typ == "NS" || typ == "SOA" {
			continue
		}
		result = append(result, publicRecord(d, item, typ))
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Managed != result[j].Managed {
			return result[i].Managed
		}
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		if result[i].Type != result[j].Type {
			return result[i].Type < result[j].Type
		}
		return result[i].Content < result[j].Content
	})
	return result, nil
}

func publicRecord(d model.Domain, item record, typ string) Record {
	return Record{
		ID: item.ID, DomainID: d.ID, Name: canonicalName(item.Name), Type: typ,
		Content: item.Content, Proxied: item.Proxied, Managed: isManagedComment(d, item.Comment),
		Editable: !item.Conflict && recordTypeEditable(d.Provider, typ),
	}
}

func recordTypeEditable(providerKind, typ string) bool {
	if typ != "A" && typ != "AAAA" && typ != "CNAME" {
		return false
	}
	return !(providerKind == "esa" && typ == "AAAA")
}

func normalizeRecordHostname(raw, domainName string) (string, error) {
	base := canonicalName(domainName)
	if base == "" || !zoneNamePattern.MatchString(base) {
		return "", &provider.ValidationError{Message: "请先在域名管理中配置有效的托管域名"}
	}
	name := canonicalName(raw)
	if name == "" || name == "@" {
		return base, nil
	}
	if name != base && !strings.HasSuffix(name, "."+base) {
		name = name + "." + base
	}
	if len(name) > 253 || !zoneNamePattern.MatchString(name) {
		return "", &provider.ValidationError{Message: "解析记录主机名格式不正确"}
	}
	return name, nil
}

func buildRecord(providerKind, domainName string, input RecordInput) (record, error) {
	typ := strings.ToUpper(strings.TrimSpace(input.Type))
	if !recordTypeEditable(providerKind, typ) {
		if providerKind == "esa" && typ == "AAAA" {
			return record{}, &provider.ValidationError{Message: "阿里云 ESA 不支持 AAAA 记录"}
		}
		return record{}, &provider.ValidationError{Message: "解析记录类型仅支持 A、AAAA、CNAME"}
	}
	name, err := normalizeRecordHostname(input.Name, domainName)
	if err != nil {
		return record{}, err
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return record{}, &provider.ValidationError{Message: "请填写解析记录值"}
	}
	switch typ {
	case "A":
		ip, err := netip.ParseAddr(content)
		if err != nil || !ip.Is4() {
			return record{}, &provider.ValidationError{Message: "A 记录需要有效的 IPv4 地址"}
		}
		content = ip.String()
	case "AAAA":
		ip, err := netip.ParseAddr(content)
		if err != nil || !ip.Is6() {
			return record{}, &provider.ValidationError{Message: "AAAA 记录需要有效的 IPv6 地址"}
		}
		content = ip.String()
	case "CNAME":
		content = canonicalName(content)
		if content == name || !zoneNamePattern.MatchString(content) {
			return record{}, &provider.ValidationError{Message: "CNAME 记录需要有效的目标域名"}
		}
	}
	if input.Proxied && providerKind != "cloudflare" && providerKind != "esa" {
		return record{}, &provider.ValidationError{Message: "该 DNS 服务商不支持代理开关"}
	}
	return record{
		Name: name, Type: typ, Content: content, Proxied: input.Proxied,
	}, nil
}

// SaveRecord 新增或修改一条手动解析记录。修改时保留已有备注。
func SaveRecord(ctx context.Context, d model.Domain, credentials model.DNSCredentials, input RecordInput, recordID string) (Record, error) {
	desired, err := buildRecord(d.Provider, d.Name, input)
	if err != nil {
		return Record{}, err
	}
	recordID = strings.TrimSpace(recordID)
	if d.Provider == "cloudflare" {
		remote, err := cloudflare.SaveRecord(ctx, d, credentials.Secret, cloudflare.DNSRecord{
			ID: recordID, Name: desired.Name, Type: desired.Type, Content: desired.Content,
			Proxied: desired.Proxied,
		})
		if err != nil {
			return Record{}, err
		}
		return publicRecord(d, record{
			ID: remote.ID, Name: remote.Name, Type: remote.Type, Content: remote.Content,
			Comment: remote.Comment, Proxied: remote.Proxied,
		}, strings.ToUpper(strings.TrimSpace(remote.Type))), nil
	}

	a, err := newAdapter(d.Provider, credentials)
	if err != nil {
		return Record{}, err
	}
	z, err := resolve(ctx, a, d)
	if err != nil {
		return Record{}, err
	}
	if recordID != "" {
		existing, err := a.all(ctx, z)
		if err != nil {
			return Record{}, err
		}
		found := false
		for _, item := range existing {
			if item.ID != recordID {
				continue
			}
			if item.Conflict || !recordTypeEditable(d.Provider, strings.ToUpper(item.Type)) {
				return Record{}, &provider.ValidationError{Message: "该记录包含多条值、非默认线路或特殊状态，请到服务商控制台修改"}
			}
			desired.Comment = item.Comment
			found = true
			break
		}
		if !found {
			return Record{}, &provider.NotFoundError{Message: "解析记录不存在"}
		}
		desired.ID = recordID
		if err := a.write(ctx, z, desired); err != nil {
			return Record{}, err
		}
		return publicRecord(d, desired, desired.Type), nil
	}

	before, _ := a.all(ctx, z)
	known := make(map[string]bool, len(before))
	for _, item := range before {
		known[item.ID] = true
	}
	if err := a.write(ctx, z, desired); err != nil {
		return Record{}, err
	}
	if after, listErr := a.all(ctx, z); listErr == nil {
		for _, item := range after {
			if known[item.ID] {
				continue
			}
			if canonicalName(item.Name) == desired.Name && strings.EqualFold(item.Type, desired.Type) {
				return publicRecord(d, item, strings.ToUpper(item.Type)), nil
			}
		}
	}
	return publicRecord(d, desired, desired.Type), nil
}

// DeleteRecord 按记录 ID 删除一条解析记录，并通过先读取记录来拒绝删除系统 NS/SOA。
func DeleteRecord(ctx context.Context, d model.Domain, credentials model.DNSCredentials, recordID string) error {
	recordID = strings.TrimSpace(recordID)
	if recordID == "" {
		return &provider.ValidationError{Message: "解析记录 ID 为必填项"}
	}
	if d.Provider == "cloudflare" {
		items, err := cloudflare.ListRecords(ctx, d, credentials.Secret)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.ID != recordID {
				continue
			}
			if item.Type == "NS" || item.Type == "SOA" {
				return &provider.ValidationError{Message: "系统 NS/SOA 记录不能在此删除"}
			}
			if isManagedComment(d, item.Comment) {
				return &provider.ConflictError{Message: managedRecordDeleteMessage}
			}
			return cloudflare.DeleteRecord(ctx, d, credentials.Secret, recordID)
		}
		return &provider.NotFoundError{Message: "解析记录不存在"}
	}
	a, err := newAdapter(d.Provider, credentials)
	if err != nil {
		return err
	}
	z, err := resolve(ctx, a, d)
	if err != nil {
		return err
	}
	items, err := a.all(ctx, z)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.ID != recordID {
			continue
		}
		if strings.EqualFold(item.Type, "NS") || strings.EqualFold(item.Type, "SOA") {
			return &provider.ValidationError{Message: "系统 NS/SOA 记录不能在此删除"}
		}
		if isManagedComment(d, item.Comment) {
			return &provider.ConflictError{Message: managedRecordDeleteMessage}
		}
		return a.delete(ctx, z, item)
	}
	return &provider.NotFoundError{Message: "解析记录不存在"}
}

// RemoveManagedRecord 清理隧道自动同步创建的主机记录，保留手工记录。
func RemoveManagedRecord(ctx context.Context, d model.Domain, credentials model.DNSCredentials, hostname string) error {
	hostname = canonicalName(hostname)
	if d.Provider == "cloudflare" {
		return cloudflare.RemoveManagedRecord(ctx, d, credentials.Secret, hostname, cloudflareManagedComment(d.ID))
	}
	a, err := newAdapter(d.Provider, credentials)
	if err != nil {
		return err
	}
	z, err := resolve(ctx, a, d)
	if err != nil {
		return err
	}
	items, err := a.records(ctx, z, hostname)
	if err != nil {
		return err
	}
	comment := managedComment(d.ID)
	for _, item := range items {
		if canonicalName(item.Name) != hostname || strings.TrimSpace(item.Comment) != comment {
			continue
		}
		typ := strings.ToUpper(strings.TrimSpace(item.Type))
		if typ != "A" && typ != "AAAA" && typ != "CNAME" {
			continue
		}
		if err := a.delete(ctx, z, item); err != nil {
			return err
		}
	}
	return nil
}
