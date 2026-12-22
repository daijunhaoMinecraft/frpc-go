package store

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"frpc-go/internal/dns"
	"frpc-go/internal/model"
	"frpc-go/internal/schedule"
)

// ValidationError 表示请求字段不合法，对应 HTTP 400。
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// ConflictError 表示资源冲突，对应 HTTP 409。
type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

// NotFoundError 表示资源不存在，对应 HTTP 404。
type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

type Store struct {
	userDataVersion   int64
	nextRiskCleanup   time.Time
	risk              map[string]LoginRisk
	users             []consoleAccount
	sessions          map[string]session
	mu                sync.RWMutex
	db                *sql.DB
	providers         []model.Provider
	credentials       map[string][]byte
	domains           []model.Domain
	domainCredentials map[string]model.DNSCredentials
	rules             []model.Rule
	tunnels           []model.Tunnel
	selections        []model.SelectionRecord
	serviceChecks     map[string][]model.ServiceCheck
	dnsChecks         map[string]model.ServiceDNSCheck
	channels          []model.NotificationChannel
	channelSecrets    map[string]string
	settings          savedSettings
	serverChanKey     string
	repairSettings    bool
}

var (
	domainPattern  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	hostnameSuffix = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$`)
)

func New() *Store {
	return &Store{
		risk:              make(map[string]LoginRisk),
		sessions:          make(map[string]session),
		settings:          savedSettings{Settings: model.Settings{PreferPremiumNodes: true}},
		providers:         []model.Provider{},
		credentials:       make(map[string][]byte),
		domainCredentials: make(map[string]model.DNSCredentials),
		rules:             []model.Rule{},
		selections:        []model.SelectionRecord{},
		serviceChecks:     make(map[string][]model.ServiceCheck),
		dnsChecks:         make(map[string]model.ServiceDNSCheck),
		channels:          []model.NotificationChannel{},
		channelSecrets:    make(map[string]string),
	}
}

func (s *Store) Providers() []model.Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()

	providers := make([]model.Provider, len(s.providers))
	copy(providers, s.providers)
	return providers
}

// UpsertProvider 写入或更新一个提供商账户。OpenFrp 账户重新登录时保持原 ID。
func (s *Store) UpsertProvider(provider model.Provider) (model.Provider, error) {
	return s.SaveProviderSession(provider, nil)
}

func (s *Store) SaveProviderSession(provider model.Provider, credentials []byte) (model.Provider, error) {
	if strings.TrimSpace(provider.ID) == "" {
		return model.Provider{}, &ValidationError{Message: "提供商 ID 不能为空"}
	}
	if strings.TrimSpace(provider.Name) == "" {
		return model.Provider{}, &ValidationError{Message: "提供商名称不能为空"}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.save("provider", provider.ID, provider, credentials); err != nil {
		return model.Provider{}, err
	}
	if credentials != nil {
		s.credentials[provider.ID] = bytes.Clone(credentials)
	}

	for i, existing := range s.providers {
		if existing.ID == provider.ID {
			s.providers[i] = provider
			return provider, nil
		}
	}
	s.providers = append([]model.Provider{provider}, s.providers...)
	return provider, nil
}

func (s *Store) ProviderSession(id string) []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return bytes.Clone(s.credentials[id])
}

func (s *Store) ReplaceProviderSession(id string, previous, next []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !bytes.Equal(s.credentials[id], previous) {
		return nil
	}
	if s.db != nil {
		if _, err := s.db.Exec(`UPDATE records SET secret = ? WHERE kind = 'provider' AND id = ?`, next, id); err != nil {
			return err
		}
	}
	s.credentials[id] = bytes.Clone(next)
	return nil
}

func (s *Store) ProviderByID(id string) (model.Provider, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, provider := range s.providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return model.Provider{}, false
}

// DeleteProvider 删除服务商账户及其凭据，并清理规则节点池和本地隧道中的引用。
// 服务商上的远程隧道不在本地删除范围内，客户端核心按服务商共用而不随账户删除。
// 账户上的隧道仍在运行或等待恢复时拒绝删除，避免自动恢复引用已删除的账户。
func (s *Store) DeleteProvider(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := -1
	for i, provider := range s.providers {
		if provider.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return &NotFoundError{Message: "提供商账户不存在"}
	}
	if activeID := s.settings.ActiveTunnelID; activeID != "" {
		if tunnel, ok := s.tunnelByIDLocked(activeID); ok && tunnel.ProviderID == id {
			return &ConflictError{Message: "该账户上的隧道正在运行或等待恢复，请先停止隧道"}
		}
	}

	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'provider' AND id = ?`, id); err != nil {
			return fmt.Errorf("删除 SQLite 提供商记录失败: %w", err)
		}
	}
	for i, rule := range s.rules {
		updated, changed := detachProviderFromRule(rule, id)
		if !changed {
			continue
		}
		if err := s.save("rule", updated.ID, updated, nil); err != nil {
			return err
		}
		s.rules[i] = updated
	}
	for i, tunnel := range s.tunnels {
		if tunnel.ProviderID != id {
			continue
		}
		updated := detachProviderFromTunnel(tunnel)
		if err := s.save("tunnel", updated.ID, updated, nil); err != nil {
			return err
		}
		s.tunnels[i] = updated
	}

	s.providers = slices.Delete(s.providers, index, index+1)
	delete(s.credentials, id)
	return nil
}

func (s *Store) Rules() []model.Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rules := make([]model.Rule, len(s.rules))
	for i, rule := range s.rules {
		rules[i] = copyRule(rule)
	}
	return rules
}

// AutoRuleConfigs 只读取自动匹配规则的配置，定时检查无需每秒复制整个节点池。
func (s *Store) AutoRuleConfigs() []model.Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var rules []model.Rule
	for _, rule := range s.rules {
		if rule.NodeSelector != nil {
			rule.Nodes = nil
			rules = append(rules, copyRule(rule))
		}
	}
	return rules
}

func (s *Store) RulePlan(id string) schedule.Plan {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, rule := range s.rules {
		if rule.ID == id {
			return rule.Plan()
		}
	}
	return schedule.Plan{}
}

func (s *Store) RuleByID(id string) (model.Rule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, rule := range s.rules {
		if rule.ID == id {
			return copyRule(rule), true
		}
	}
	return model.Rule{}, false
}

func (s *Store) Domains() []model.Domain {
	s.mu.RLock()
	defer s.mu.RUnlock()

	domains := make([]model.Domain, len(s.domains))
	copy(domains, s.domains)
	return domains
}

func (s *Store) DomainByID(id string) (model.Domain, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, domain := range s.domains {
		if domain.ID == id {
			return domain, true
		}
	}
	return model.Domain{}, false
}

func (s *Store) DomainDNSConfig(id string) (model.Domain, model.DNSCredentials, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, domain := range s.domains {
		if domain.ID == id {
			return domain, s.domainCredentials[id], true
		}
	}
	return model.Domain{}, model.DNSCredentials{}, false
}

func (s *Store) Tunnels() []model.Tunnel {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tunnels := make([]model.Tunnel, len(s.tunnels))
	copy(tunnels, s.tunnels)
	return tunnels
}

// TunnelsByRule 返回绑定到同一规则的隧道快照，用于固定端口隧道保持节点一致。
func (s *Store) TunnelsByRule(ruleID string) []model.Tunnel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]model.Tunnel, 0)
	for _, tunnel := range s.tunnels {
		if ruleID != "" && tunnel.RuleID == ruleID {
			result = append(result, tunnel)
		}
	}
	return result
}

func (s *Store) TunnelByID(id string) (model.Tunnel, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.tunnelByIDLocked(id)
}

func (s *Store) tunnelByIDLocked(id string) (model.Tunnel, bool) {
	for _, tunnel := range s.tunnels {
		if tunnel.ID == id {
			return tunnel, true
		}
	}
	return model.Tunnel{}, false
}

func (s *Store) DeleteTunnel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, tunnel := range s.tunnels {
		if tunnel.ID != id {
			continue
		}
		if s.settings.ActiveTunnelID == id {
			return &ConflictError{Message: "请先停止隧道再删除"}
		}
		if s.db != nil {
			if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'tunnel' AND id = ?`, id); err != nil {
				return fmt.Errorf("删除 SQLite 隧道记录失败: %w", err)
			}
		}
		if err := s.deleteServiceCheckLocked(model.ServiceTunnelMonitorKey(id)); err != nil {
			return err
		}
		delete(s.dnsChecks, id)
		s.tunnels = slices.Delete(s.tunnels, i, i+1)
		return nil
	}
	return &NotFoundError{Message: "隧道不存在"}
}

func (s *Store) saveDomain(domain model.Domain, credentials model.DNSCredentials) error {
	secret := []byte(credentials.Secret)
	if domain.Provider != "cloudflare" {
		var err error
		secret, err = json.Marshal(credentials)
		if err != nil {
			return err
		}
	}
	if err := s.save("domain", domain.ID, domain, secret); err != nil {
		return err
	}
	s.domainCredentials[domain.ID] = credentials
	return nil
}

func (s *Store) CreateDomain(req model.CreateDomainRequest) (model.Domain, error) {
	provider := dns.ProviderName(req.Provider)

	name := normalizeDomain(req.Name)
	if name == "" {
		return model.Domain{}, &ValidationError{Message: "域名为必填项"}
	}
	if len(name) > 253 || !domainPattern.MatchString(name) {
		return model.Domain{}, &ValidationError{Message: "域名格式不正确，例如 example.com"}
	}

	credentials, err := dns.Credentials(provider, req.CredentialID, req.CredentialSecret, req.APIToken)
	if err != nil {
		return model.Domain{}, &ValidationError{Message: err.Error()}
	}

	zoneID := strings.TrimSpace(req.ZoneID)
	autoSwitch := true
	if req.AutoSwitch != nil {
		autoSwitch = *req.AutoSwitch
	}

	domain := model.Domain{
		ID:         newID("dom"),
		Provider:   provider,
		Name:       name,
		ZoneID:     zoneID,
		AutoSwitch: autoSwitch,
		DNSProxied: req.DNSProxied,
		Status:     "configured",
		CreatedAt:  time.Now().UTC(),
	}
	if err := dns.ValidateSettings(domain); err != nil {
		return model.Domain{}, &ValidationError{Message: err.Error()}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.domains {
		if existing.Name == name {
			return model.Domain{}, &ConflictError{Message: "该域名已经添加过了"}
		}
	}

	if err := s.saveDomain(domain, credentials); err != nil {
		return model.Domain{}, err
	}
	s.domains = append([]model.Domain{domain}, s.domains...)
	return domain, nil
}

func (s *Store) UpdateDomain(id string, req model.UpdateDomainRequest) (model.Domain, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, domain := range s.domains {
		if domain.ID != id {
			continue
		}
		if req.ZoneID != nil {
			domain.ZoneID = strings.TrimSpace(*req.ZoneID)
		}
		if req.AutoSwitch != nil {
			domain.AutoSwitch = *req.AutoSwitch
		}
		if req.DNSProxied != nil {
			domain.DNSProxied = *req.DNSProxied
		}
		if err := dns.ValidateSettings(domain); err != nil {
			return model.Domain{}, &ValidationError{Message: err.Error()}
		}
		credentials := s.domainCredentials[id]
		if req.APIToken != nil || req.CredentialID != nil || req.CredentialSecret != nil {
			var err error
			credentials, err = dns.Credentials(domain.Provider, optionalString(req.CredentialID), optionalString(req.CredentialSecret), optionalString(req.APIToken))
			if err != nil {
				return model.Domain{}, &ValidationError{Message: err.Error()}
			}
		}
		if err := s.saveDomain(domain, credentials); err != nil {
			return model.Domain{}, err
		}
		s.domains[i] = domain
		return domain, nil
	}
	return model.Domain{}, &NotFoundError{Message: "域名不存在"}
}

func optionalString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// DeleteDomain 删除域名配置及其凭据。仍被隧道引用时拒绝删除，
// 避免 HTTP/HTTPS 隧道失去绑定域名和 DNS 自动同步配置。
func (s *Store) DeleteDomain(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := -1
	var domain model.Domain
	for i, item := range s.domains {
		if item.ID == id {
			index, domain = i, item
			break
		}
	}
	if index < 0 {
		return &NotFoundError{Message: "域名不存在"}
	}
	for _, tunnel := range s.tunnels {
		if tunnel.DomainID == id {
			return &ConflictError{Message: fmt.Sprintf("隧道「%s」仍在使用域名 %s，请先修改或删除该隧道", tunnel.Name, domain.Name)}
		}
	}
	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'domain' AND id = ?`, id); err != nil {
			return fmt.Errorf("删除 SQLite 域名记录失败: %w", err)
		}
	}
	s.domains = slices.Delete(s.domains, index, index+1)
	delete(s.domainCredentials, id)
	return nil
}

type validatedRuleFields struct {
	name            string
	scheduleEnabled bool
	cron            string
	livenessEnabled bool
	livenessCron    string
	strategy        string
	speedProbe      string
	pingCount       int
}

// validateRuleRequest 校验创建 / 修改规则共用的字段，返回规范化结果。
func validateRuleRequest(req model.CreateRuleRequest) (validatedRuleFields, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return validatedRuleFields{}, &ValidationError{Message: "规则名称为必填项"}
	}
	if utf8.RuneCountInString(name) > 80 {
		return validatedRuleFields{}, &ValidationError{Message: "规则名称不能超过 80 个字符"}
	}
	scheduleEnabled := true
	if req.ScheduleEnabled != nil {
		scheduleEnabled = *req.ScheduleEnabled
	}
	cron := strings.TrimSpace(req.Cron)
	if scheduleEnabled || cron != "" {
		if _, err := schedule.Validate(cron, time.Now()); err != nil {
			return validatedRuleFields{}, &ValidationError{Message: err.Error()}
		}
	}
	livenessEnabled := false
	if req.LivenessEnabled != nil {
		livenessEnabled = *req.LivenessEnabled
	}
	livenessCron := strings.TrimSpace(req.LivenessCron)
	if livenessEnabled && livenessCron == "" {
		livenessCron = model.DefaultLivenessCheckCron
	}
	if livenessEnabled || livenessCron != "" {
		if _, err := schedule.Validate(livenessCron, time.Now()); err != nil {
			return validatedRuleFields{}, &ValidationError{Message: "存活检测间隔不合法：" + err.Error()}
		}
	}
	strategy := strings.ToLower(strings.TrimSpace(req.Strategy))
	switch strategy {
	case model.RuleStrategyRandom, model.RuleStrategySpeed:
	default:
		return validatedRuleFields{}, &ValidationError{Message: "节点选择方式必须是 random 或 speed"}
	}
	speedProbe := strings.ToLower(strings.TrimSpace(req.SpeedProbe))
	if speedProbe == "" {
		speedProbe = model.DefaultRuleSpeedProbe
	}
	switch speedProbe {
	case model.RuleSpeedProbeTCPing, model.RuleSpeedProbePing:
	default:
		return validatedRuleFields{}, &ValidationError{Message: "速度检测方式必须是 ping 或 tcping"}
	}
	pingCount := req.PingCount
	if pingCount == 0 {
		pingCount = model.DefaultRulePingCount
	}
	if pingCount < model.MinRulePingCount || pingCount > model.MaxRulePingCount {
		return validatedRuleFields{}, &ValidationError{Message: fmt.Sprintf("探测次数必须在 %d-%d 之间", model.MinRulePingCount, model.MaxRulePingCount)}
	}
	return validatedRuleFields{
		name:            name,
		scheduleEnabled: scheduleEnabled,
		cron:            cron,
		livenessEnabled: livenessEnabled,
		livenessCron:    livenessCron,
		strategy:        strategy,
		speedProbe:      speedProbe,
		pingCount:       pingCount,
	}, nil
}

// UpdateRule 整体替换规则配置，并同步绑定隧道上显示的规则名称。
func (s *Store) UpdateRule(id string, req model.UpdateRuleRequest) (model.Rule, error) {
	fields, err := validateRuleRequest(req)
	if err != nil {
		return model.Rule{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	index := -1
	for i, existing := range s.rules {
		if existing.ID == id {
			index = i
		} else if existing.Name == fields.name {
			return model.Rule{}, &ConflictError{Message: "同名规则已经存在"}
		}
	}
	if index < 0 {
		return model.Rule{}, &NotFoundError{Message: "规则不存在"}
	}
	nodes, err := s.normalizeRuleNodes(req.Nodes, req.NodeSelector != nil)
	if err != nil {
		return model.Rule{}, err
	}

	now := time.Now().UTC()
	rule := s.rules[index]
	rule.Name, rule.Strategy, rule.SpeedProbe, rule.PingCount = fields.name, fields.strategy, fields.speedProbe, fields.pingCount
	rule.ScheduleEnabled, rule.Cron, rule.IntervalHours = fields.scheduleEnabled, fields.cron, 0
	rule.LivenessEnabled, rule.LivenessCron = fields.livenessEnabled, fields.livenessCron
	rule.Nodes = nodes
	rule.NodeSelector, rule.NodesRefreshedAt = nil, nil
	if req.NodeSelector != nil {
		selector := copySelector(*req.NodeSelector)
		refreshedAt := now
		rule.NodeSelector = &selector
		rule.NodesRefreshedAt = &refreshedAt
	}
	rule.UpdatedAt = &now
	if err := s.save("rule", rule.ID, rule, nil); err != nil {
		return model.Rule{}, err
	}
	s.rules[index] = rule

	for i, tunnel := range s.tunnels {
		if tunnel.RuleID != id || tunnel.RuleName == fields.name {
			continue
		}
		tunnel.RuleName = fields.name
		if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
			return model.Rule{}, err
		}
		s.tunnels[i] = tunnel
	}
	return copyRule(rule), nil
}

// DeleteRule 删除规则，并解除所有隧道对它的绑定（隧道回退到默认的全部节点选择）。
func (s *Store) DeleteRule(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := slices.IndexFunc(s.rules, func(rule model.Rule) bool { return rule.ID == id })
	if index < 0 {
		return &NotFoundError{Message: "规则不存在"}
	}
	for i, tunnel := range s.tunnels {
		if tunnel.RuleID != id {
			continue
		}
		tunnel.RuleID, tunnel.RuleName = "", ""
		if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
			return err
		}
		s.tunnels[i] = tunnel
	}
	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'rule' AND id = ?`, id); err != nil {
			return fmt.Errorf("删除 SQLite 规则记录失败: %w", err)
		}
	}
	if err := s.deleteServiceChecksLocked(id + "|"); err != nil {
		return err
	}
	s.rules = slices.Delete(s.rules, index, index+1)
	return nil
}

func (s *Store) CreateRule(req model.CreateRuleRequest) (model.Rule, error) {
	fields, err := validateRuleRequest(req)
	if err != nil {
		return model.Rule{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	nodes, err := s.normalizeRuleNodes(req.Nodes, req.NodeSelector != nil)
	if err != nil {
		return model.Rule{}, err
	}

	rule := model.Rule{
		ID:              newID("rul"),
		Name:            fields.name,
		ScheduleEnabled: fields.scheduleEnabled,
		Cron:            fields.cron,
		LivenessEnabled: fields.livenessEnabled,
		LivenessCron:    fields.livenessCron,
		Strategy:        fields.strategy,
		SpeedProbe:      fields.speedProbe,
		PingCount:       fields.pingCount,
		Nodes:           nodes,
		CreatedAt:       time.Now().UTC(),
	}
	if req.NodeSelector != nil {
		selector := copySelector(*req.NodeSelector)
		refreshedAt := rule.CreatedAt
		rule.NodeSelector = &selector
		rule.NodesRefreshedAt = &refreshedAt
	}

	for _, existing := range s.rules {
		if existing.Name == fields.name {
			return model.Rule{}, &ConflictError{Message: "同名规则已经存在"}
		}
	}

	if err := s.save("rule", rule.ID, rule, nil); err != nil {
		return model.Rule{}, err
	}
	s.rules = append([]model.Rule{rule}, s.rules...)
	return copyRule(rule), nil
}

func (s *Store) ReplaceRuleNodes(snapshot model.Rule, nodes []model.RuleNode) (model.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, rule := range s.rules {
		if rule.ID != snapshot.ID {
			continue
		}
		// 刷新期间规则可能被编辑过，旧条件匹配到的节点不能覆盖新节点池。
		updatedChanged := (rule.UpdatedAt == nil) != (snapshot.UpdatedAt == nil) ||
			(rule.UpdatedAt != nil && snapshot.UpdatedAt != nil && !rule.UpdatedAt.Equal(*snapshot.UpdatedAt))
		if rule.Plan() != snapshot.Plan() || rule.ScheduleEnabled != snapshot.ScheduleEnabled || updatedChanged {
			return copyRule(rule), nil
		}
		if rule.NodeSelector == nil {
			return model.Rule{}, &ValidationError{Message: "只有正则规则支持刷新节点"}
		}
		normalized, err := s.normalizeRuleNodes(nodes, true)
		if err != nil {
			return model.Rule{}, err
		}
		rule.Nodes = normalized
		refreshedAt := time.Now().UTC()
		rule.NodesRefreshedAt = &refreshedAt
		if err := s.save("rule", rule.ID, rule, nil); err != nil {
			return model.Rule{}, err
		}
		s.rules[i] = rule
		return copyRule(rule), nil
	}
	return model.Rule{}, &NotFoundError{Message: "规则不存在"}
}

func (s *Store) AssignTunnelRule(tunnelID, ruleID string) (model.Tunnel, error) {
	tunnelID = strings.TrimSpace(tunnelID)
	ruleID = strings.TrimSpace(ruleID)

	s.mu.Lock()
	defer s.mu.Unlock()

	tunnelIndex := -1
	for i, tunnel := range s.tunnels {
		if tunnel.ID == tunnelID {
			tunnelIndex = i
			break
		}
	}
	if tunnelIndex < 0 {
		return model.Tunnel{}, &NotFoundError{Message: "穿透不存在"}
	}

	tunnel := s.tunnels[tunnelIndex]
	if tunnel.EffectiveNodeMode() == model.NodeModeManual {
		return model.Tunnel{}, &ValidationError{Message: "普通创建隧道使用固定节点，不支持绑定调度规则"}
	}
	tunnel.RuleID, tunnel.RuleName = ruleID, ""
	if ruleID != "" {
		for _, rule := range s.rules {
			if rule.ID == ruleID {
				tunnel.RuleName = rule.Name
				break
			}
		}
		if tunnel.RuleName == "" {
			return model.Tunnel{}, &ValidationError{Message: "所选规则不存在，请先在规则管理中创建"}
		}
	}
	if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
		return model.Tunnel{}, err
	}
	s.tunnels[tunnelIndex] = tunnel
	return tunnel, nil
}

func (s *Store) SaveTunnelRuntime(tunnel model.Tunnel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, current := range s.tunnels {
		if current.ID != tunnel.ID {
			continue
		}
		current.Status = tunnel.Status
		current.ProviderID, current.ProviderName = tunnel.ProviderID, tunnel.ProviderName
		current.NodeID, current.NodeName = tunnel.NodeID, tunnel.NodeName
		current.NodeHostname = tunnel.NodeHostname
		current.RemoteID, current.RemoteAddress = tunnel.RemoteID, tunnel.RemoteAddress
		current.RemotePort = tunnel.RemotePort
		current.RemoteName = tunnel.RemoteName
		current.LastError = tunnel.LastError
		if err := s.save("tunnel", current.ID, current, nil); err != nil {
			return err
		}
		s.tunnels[i] = current
		return nil
	}
	return &NotFoundError{Message: "穿透不存在"}
}

func (s *Store) CreateTunnel(req model.CreateTunnelRequest) (model.Tunnel, error) {
	// 在同一把锁内校验并保存域名引用，避免并发删除后留下失效绑定。
	s.mu.Lock()
	defer s.mu.Unlock()
	tunnel, err := normalizeTunnelConfig(req, s.domains)
	if err != nil {
		return model.Tunnel{}, err
	}
	if req.AutoStart != nil {
		tunnel.AutoStart = *req.AutoStart
	}
	if tunnel.EffectiveNodeMode() != model.NodeModeManual {
		ruleID, ruleName, err := s.resolveTunnelRule(req.RuleID)
		if err != nil {
			return model.Tunnel{}, err
		}
		tunnel.RuleID, tunnel.RuleName = ruleID, ruleName
	}
	tunnel.ID = newID("tun")
	tunnel.CreatedAt = time.Now().UTC()

	if err := validateTunnelDependencies(tunnel, s.tunnels); err != nil {
		return model.Tunnel{}, err
	}
	if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
		return model.Tunnel{}, err
	}
	s.tunnels = append([]model.Tunnel{tunnel}, s.tunnels...)
	return tunnel, nil
}

// SetTunnelAutoStart 更新隧道的「程序启动时自动启动」偏好，不影响当前运行状态。
func (s *Store) SetTunnelAutoStart(id string, enabled bool) (model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, tunnel := range s.tunnels {
		if tunnel.ID != id {
			continue
		}
		if tunnel.AutoStart == enabled {
			return tunnel, nil
		}
		tunnel.AutoStart = enabled
		if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
			return model.Tunnel{}, err
		}
		s.tunnels[index] = tunnel
		return tunnel, nil
	}
	return model.Tunnel{}, &NotFoundError{Message: "隧道不存在"}
}

// ResetTunnelRuntimeStatuses 清除上次运行遗留的 running/starting 状态。
// 后端启动时不存在托管子进程，先复位可避免部署分组误把旧状态当作仍在运行的同组成员。
func (s *Store) ResetTunnelRuntimeStatuses() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.tunnels {
		if s.tunnels[index].Status != "running" && s.tunnels[index].Status != "starting" {
			continue
		}
		s.tunnels[index].Status = "stopped"
		if err := s.save("tunnel", s.tunnels[index].ID, s.tunnels[index], nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UpdateTunnel(id string, req model.EditTunnelRequest) (model.Tunnel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for index, current := range s.tunnels {
		if current.ID != id {
			continue
		}
		updated, err := normalizeTunnelConfig(req, s.domains)
		if err != nil {
			return model.Tunnel{}, err
		}
		updated.ID, updated.CreatedAt = current.ID, current.CreatedAt
		updated.AutoStart = current.AutoStart
		if req.AutoStart != nil {
			updated.AutoStart = *req.AutoStart
		}
		if err := validateTunnelDependencies(updated, s.tunnels); err != nil {
			return model.Tunnel{}, err
		}
		if updated.EffectiveNodeMode() == model.NodeModeManual {
			updated.RuleID, updated.RuleName = "", ""
		} else if !req.RuleIDProvided && strings.TrimSpace(req.RuleID) == "" {
			updated.RuleID, updated.RuleName = current.RuleID, current.RuleName
		} else {
			ruleID, ruleName, err := s.resolveTunnelRule(req.RuleID)
			if err != nil {
				return model.Tunnel{}, err
			}
			updated.RuleID, updated.RuleName = ruleID, ruleName
		}
		if err := s.save("tunnel", updated.ID, updated, nil); err != nil {
			return model.Tunnel{}, err
		}
		s.tunnels[index] = updated
		delete(s.dnsChecks, id)
		return updated, nil
	}
	return model.Tunnel{}, &NotFoundError{Message: "隧道不存在"}
}

// resolveTunnelRule 在持锁状态下校验新建或编辑隧道时指定的调度规则。
// 空规则表示自动选择，由调度时使用全部可用账户节点。
func (s *Store) resolveTunnelRule(ruleID string) (string, string, error) {
	ruleID = strings.TrimSpace(ruleID)
	if ruleID == "" {
		return "", "", nil
	}
	for _, rule := range s.rules {
		if rule.ID == ruleID {
			return rule.ID, rule.Name, nil
		}
	}
	return "", "", &ValidationError{Message: "所选规则不存在，请先在规则管理中创建"}
}

func validateTunnelDependencies(tunnel model.Tunnel, tunnels []model.Tunnel) error {
	usesPort := tunnel.RemotePortMode == model.RemotePortMatch
	usesNode := tunnel.EffectiveNodeMode() == model.NodeModeMatch
	if !usesPort && !usesNode {
		return nil
	}
	if tunnel.MatchTunnelID == "" {
		if usesPort {
			return &ValidationError{Message: "请选择要跟随端口的 TCP 或 UDP 隧道"}
		}
		return &ValidationError{Message: "请选择要跟随节点的隧道"}
	}

	var target *model.Tunnel
	for index := range tunnels {
		item := tunnels[index]
		if item.ID == tunnel.MatchTunnelID && item.ID != tunnel.ID {
			target = &item
			break
		}
	}
	if target == nil {
		if usesPort {
			return &ValidationError{Message: "跟随目标必须是已存在的其他 TCP 或 UDP 隧道"}
		}
		return &ValidationError{Message: "跟随目标必须是已存在的其他隧道"}
	}
	if usesPort && target.Protocol != "tcp" && target.Protocol != "udp" {
		return &ValidationError{Message: "跟随目标必须是已存在的其他 TCP 或 UDP 隧道"}
	}
	if target.UsesFollowedNode() {
		return &ValidationError{Message: "跟随目标不能是已跟随其他隧道节点或端口的隧道"}
	}
	if model.FollowTargetConflict(tunnel, *target) {
		return &ValidationError{Message: "跟随目标与当前隧道的协议、外网端口和节点相同，请选择其他隧道"}
	}
	return nil
}

func (s *Store) ValidateTunnel(req model.EditTunnelRequest) (model.Tunnel, error) {
	s.mu.RLock()
	domains := append([]model.Domain(nil), s.domains...)
	s.mu.RUnlock()
	return normalizeTunnelConfig(req, domains)
}

// ValidateTunnelUpdate 在停止或清理旧远端隧道之前完成配置与跟随依赖校验，
// 避免编辑失败时破坏正在使用的远端绑定。
func (s *Store) ValidateTunnelUpdate(id string, req model.EditTunnelRequest) (model.Tunnel, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tunnel, err := normalizeTunnelConfig(req, s.domains)
	if err != nil {
		return model.Tunnel{}, err
	}
	tunnel.ID = id
	if err := validateTunnelDependencies(tunnel, s.tunnels); err != nil {
		return model.Tunnel{}, err
	}
	if tunnel.EffectiveNodeMode() != model.NodeModeManual {
		if _, _, err := s.resolveTunnelRule(req.RuleID); err != nil {
			return model.Tunnel{}, err
		}
	}
	return tunnel, nil
}

func normalizeTunnelConfig(req model.CreateTunnelRequest, domains []model.Domain) (model.Tunnel, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return model.Tunnel{}, &ValidationError{Message: "名称为必填项"}
	}
	if utf8.RuneCountInString(name) > 80 {
		return model.Tunnel{}, &ValidationError{Message: "名称不能超过 80 个字符"}
	}

	description := strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(description) > 500 {
		return model.Tunnel{}, &ValidationError{Message: "详情不能超过 500 个字符"}
	}

	protocol := strings.ToLower(strings.TrimSpace(req.Protocol))
	switch protocol {
	case "tcp", "udp", "http", "https":
	default:
		return model.Tunnel{}, &ValidationError{Message: "协议必须是 tcp、udp、http 或 https"}
	}

	localIP := strings.TrimSpace(req.LocalIP)
	if localIP == "" {
		return model.Tunnel{}, &ValidationError{Message: "内网 IP 为必填项"}
	}
	if net.ParseIP(localIP) == nil {
		return model.Tunnel{}, &ValidationError{Message: "内网 IP 格式不正确"}
	}

	if req.LocalPort < 1 || req.LocalPort > 65535 {
		return model.Tunnel{}, &ValidationError{Message: "内网端口必须在 1-65535 之间"}
	}

	options, err := normalizeTunnelOptions(req.Options, protocol)
	if err != nil {
		return model.Tunnel{}, err
	}

	tunnel := model.Tunnel{
		Name:          name,
		Description:   description,
		Protocol:      protocol,
		ProxyProtocol: req.ProxyProtocol,
		Options:       options,
		LocalIP:       localIP,
		LocalPort:     req.LocalPort,
		Status:        "created",
	}
	mode := strings.ToLower(strings.TrimSpace(req.RemotePortMode))
	if mode == "" {
		mode = model.RemotePortAuto
	}
	if protocol != "tcp" && protocol != "udp" && mode != model.RemotePortAuto {
		return model.Tunnel{}, &ValidationError{Message: "只有 TCP 和 UDP 隧道支持外网端口策略"}
	}
	if mode != model.RemotePortAuto && mode != model.RemotePortFixed && mode != model.RemotePortMatch {
		return model.Tunnel{}, &ValidationError{Message: "外网端口策略无效"}
	}
	if mode == model.RemotePortFixed && (req.FixedRemotePort < 1 || req.FixedRemotePort > 65535) {
		return model.Tunnel{}, &ValidationError{Message: "固定外网端口必须在 1-65535 之间"}
	}
	nodeMode := strings.ToLower(strings.TrimSpace(req.NodeMode))
	if nodeMode == "" {
		nodeMode = model.NodeModeSchedule
	}
	if nodeMode != model.NodeModeSchedule && nodeMode != model.NodeModeMatch && nodeMode != model.NodeModeManual {
		return model.Tunnel{}, &ValidationError{Message: "节点选择方式无效"}
	}
	if mode == model.RemotePortMatch {
		nodeMode = model.NodeModeMatch
	}
	tunnel.MatchTunnelID = strings.TrimSpace(req.MatchTunnelID)
	tunnel.NodeMode = nodeMode
	tunnel.RemotePortMode = mode
	tunnel.FixedRemotePort = req.FixedRemotePort
	if mode != model.RemotePortMatch && nodeMode != model.NodeModeMatch {
		tunnel.MatchTunnelID = ""
	}
	if nodeMode == model.NodeModeManual {
		tunnel.ProviderID = strings.TrimSpace(req.ProviderID)
		tunnel.ProviderName = strings.TrimSpace(req.ProviderName)
		tunnel.NodeID = strings.TrimSpace(req.NodeID)
		tunnel.NodeName = strings.TrimSpace(req.NodeName)
		if tunnel.ProviderID == "" || tunnel.NodeID == "" {
			return model.Tunnel{}, &ValidationError{Message: "普通创建必须选择服务商账户和节点"}
		}
	}

	if protocol == "http" || protocol == "https" {
		domainID := strings.TrimSpace(req.DomainID)
		if domainID == "" {
			return model.Tunnel{}, &ValidationError{Message: "HTTP/HTTPS 穿透必须绑定域名"}
		}

		var domain model.Domain
		domainFound := false
		for _, item := range domains {
			if item.ID == domainID {
				domain = item
				domainFound = true
				break
			}
		}
		if !domainFound {
			return model.Tunnel{}, &ValidationError{Message: "请先在域名管理中添加可用域名"}
		}

		hostname, err := buildTunnelHostname(req, domain.Name)
		if err != nil {
			return model.Tunnel{}, err
		}
		tunnel.DomainID = domain.ID
		tunnel.Hostname = hostname
		tunnel.DomainName = domain.Name
		if req.DomainName != "" {
			tunnel.DomainName = normalizeDomain(req.DomainName)
			if !domainPattern.MatchString(tunnel.DomainName) || tunnel.Hostname != tunnel.DomainName && !strings.HasSuffix(tunnel.Hostname, "."+tunnel.DomainName) {
				return model.Tunnel{}, &ValidationError{Message: "绑定域名必须属于所选域名"}
			}
		}
	}

	return tunnel, nil
}

var tunnelOptionKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
var sakuraMuxProfilePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// normalizeTunnelOptions 校验并规范化服务商扩展选项。
// 字段在保存前统一整理，避免切换服务商时把空值或旧格式发送到上游。
func normalizeTunnelOptions(input model.TunnelOptions, protocol string) (model.TunnelOptions, error) {
	var result model.TunnelOptions
	hasControlOrLineBreak := func(value string) bool {
		return strings.IndexFunc(value, func(r rune) bool {
			return r < 0x20 || r == 0x7f
		}) >= 0
	}
	checkSingleLine := func(label, value string, maxRunes int) (string, error) {
		value = strings.TrimSpace(value)
		if hasControlOrLineBreak(value) {
			return "", &ValidationError{Message: label + "不能包含换行或控制字符"}
		}
		if utf8.RuneCountInString(value) > maxRunes {
			return "", &ValidationError{Message: fmt.Sprintf("%s不能超过 %d 个字符", label, maxRunes)}
		}
		return value, nil
	}

	autoTLS, err := checkSingleLine("自动 TLS", input.AutoTLS, 255)
	if err != nil {
		return model.TunnelOptions{}, err
	}
	switch strings.ToLower(autoTLS) {
	case "":
		result.AutoTLS = ""
	case "false":
		result.AutoTLS = ""
	case "true":
		result.AutoTLS = "true"
	default:
		if strings.ContainsAny(autoTLS, `/\`) || strings.Contains(autoTLS, "..") {
			return model.TunnelOptions{}, &ValidationError{Message: "自动 TLS 证书名只能是文件名，不能包含路径"}
		}
		result.AutoTLS = autoTLS
	}

	custom := strings.ReplaceAll(input.Custom, "\r\n", "\n")
	custom = strings.ReplaceAll(custom, "\r", "\n")
	if len(custom) > 16384 {
		return model.TunnelOptions{}, &ValidationError{Message: "自定义配置不能超过 16 KiB"}
	}
	result.Custom = custom

	result.DataEncrypt = input.DataEncrypt
	result.DataGzip = input.DataGzip
	result.ForceHTTPS = input.ForceHTTPS

	result.AutoHTTPS, err = checkSingleLine("自动 HTTPS", input.AutoHTTPS, 1024)
	if err != nil {
		return model.TunnelOptions{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(input.AutoHTTPSMode))
	switch mode {
	case "", "http", "passthrough", "https":
		result.AutoHTTPSMode = mode
	default:
		return model.TunnelOptions{}, &ValidationError{Message: "自动 HTTPS 模式无效"}
	}
	policy := strings.ToLower(strings.TrimSpace(input.AutoHTTPSPolicy))
	switch policy {
	case "", "loose", "exist", "strict":
		result.AutoHTTPSPolicy = policy
	default:
		return model.TunnelOptions{}, &ValidationError{Message: "自动 HTTPS 证书策略无效"}
	}
	result.AccessPassword, err = checkSingleLine("访问密码", input.AccessPassword, 128)
	if err != nil {
		return model.TunnelOptions{}, err
	}
	if input.SakuraForceHTTPS != 0 && (input.SakuraForceHTTPS < 100 || input.SakuraForceHTTPS > 599) {
		return model.TunnelOptions{}, &ValidationError{Message: "SakuraFrp 强制 HTTPS 状态码必须在 100-599 之间"}
	}
	result.SakuraForceHTTPS = input.SakuraForceHTTPS

	result.SakuraMuxProfile, err = checkSingleLine("多端口穿透模式", input.SakuraMuxProfile, 64)
	if err != nil {
		return model.TunnelOptions{}, err
	}
	if result.SakuraMuxProfile != "" {
		if protocol != "tcp" {
			return model.TunnelOptions{}, &ValidationError{Message: "多端口穿透模式仅支持 TCP 隧道"}
		}
		if !sakuraMuxProfilePattern.MatchString(result.SakuraMuxProfile) {
			return model.TunnelOptions{}, &ValidationError{Message: "多端口穿透模式只能包含字母、数字、下划线、点和短横线"}
		}
	}
	result.SakuraMuxKey, err = checkSingleLine("多端口穿透密码", input.SakuraMuxKey, 128)
	if err != nil {
		return model.TunnelOptions{}, err
	}
	if result.SakuraMuxKey != "" && result.SakuraMuxProfile == "" {
		return model.TunnelOptions{}, &ValidationError{Message: "请先选择多端口穿透模式，再填写对应的密码"}
	}

	rawExtra := strings.ReplaceAll(input.Extra, "\r\n", "\n")
	rawExtra = strings.ReplaceAll(rawExtra, "\r", "\n")
	lines := strings.Split(rawExtra, "\n")
	extraLines := make([]string, 0, len(lines))
	for index, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		separator := strings.Index(line, "=")
		if separator <= 0 {
			return model.TunnelOptions{}, &ValidationError{Message: fmt.Sprintf("额外配置第 %d 行格式应为 key = value", index+1)}
		}
		key := strings.TrimSpace(line[:separator])
		value := strings.TrimSpace(line[separator+1:])
		if !tunnelOptionKeyPattern.MatchString(key) || len(key) > 64 {
			return model.TunnelOptions{}, &ValidationError{Message: fmt.Sprintf("额外配置第 %d 行的配置项名称无效", index+1)}
		}
		if value == "" {
			return model.TunnelOptions{}, &ValidationError{Message: fmt.Sprintf("额外配置第 %d 行缺少配置值", index+1)}
		}
		if utf8.RuneCountInString(value) > 2048 || strings.ContainsRune(value, '\x00') {
			return model.TunnelOptions{}, &ValidationError{Message: fmt.Sprintf("额外配置第 %d 行的配置值无效", index+1)}
		}
		extraLines = append(extraLines, key+" = "+value)
	}
	result.Extra = strings.Join(extraLines, "\n")
	if len(result.Extra) > 8192 {
		return model.TunnelOptions{}, &ValidationError{Message: "额外配置不能超过 8 KiB"}
	}
	return result, nil
}

func buildTunnelHostname(req model.CreateTunnelRequest, domain string) (string, error) {
	custom := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(req.Hostname)), ".")
	if custom != "" {
		if !domainPattern.MatchString(custom) || custom != domain && !strings.HasSuffix(custom, "."+domain) {
			return "", &ValidationError{Message: "绑定域名必须属于所选 DNS 区域"}
		}
		return custom, nil
	}
	return buildHostname(req.Subdomain, domain)
}

func normalizeDomain(value string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
}

func buildHostname(subdomain, domain string) (string, error) {
	sub := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(subdomain)), ".")
	if sub == "" || sub == "@" {
		return domain, nil
	}

	if !hostnameSuffix.MatchString(sub) {
		return "", &ValidationError{Message: "子域名格式不正确，例如 app 或 dev.app"}
	}

	hostname := sub + "." + domain
	if len(hostname) > 253 || !domainPattern.MatchString(hostname) {
		return "", &ValidationError{Message: "绑定后的访问域名格式不正确"}
	}
	return hostname, nil
}

// normalizeRuleNodes 由已持有 s.mu 的写入方法调用。
func (s *Store) normalizeRuleNodes(nodes []model.RuleNode, allowEmpty bool) ([]model.RuleNode, error) {
	if len(nodes) == 0 && !allowEmpty {
		return nil, &ValidationError{Message: "请至少选择一个节点"}
	}
	if len(nodes) > 1000 {
		return nil, &ValidationError{Message: "单条规则最多选择 1000 个节点"}
	}

	providers := make(map[string]model.Provider, len(s.providers))
	for _, provider := range s.providers {
		providers[provider.ID] = provider
	}
	result := make([]model.RuleNode, 0, len(nodes))
	seen := make(map[string]struct{}, len(nodes))
	for _, raw := range nodes {
		providerID := strings.TrimSpace(raw.ProviderID)
		nodeID := strings.TrimSpace(raw.NodeID)
		nodeName := strings.TrimSpace(raw.NodeName)
		if providerID == "" {
			return nil, &ValidationError{Message: "节点缺少提供商 ID"}
		}
		if nodeID == "" {
			return nil, &ValidationError{Message: "节点 ID 不能为空"}
		}
		if nodeName == "" {
			return nil, &ValidationError{Message: "节点名称不能为空"}
		}
		provider, ok := providers[providerID]
		if !ok {
			return nil, &ValidationError{Message: "提供商账户 " + providerID + " 不存在"}
		}
		key := providerID + "\x00" + nodeID
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, model.RuleNode{
			ProviderKind: provider.Kind,
			ProviderID:   providerID,
			ProviderName: provider.Name,
			NodeID:       nodeID,
			NodeName:     nodeName,
			Hostname:     strings.TrimSpace(raw.Hostname),
			Port:         strings.TrimSpace(raw.Port),
		})
	}
	return result, nil
}

// detachProviderFromRule 移除规则中对已删除账户的引用。正则规则只清空账户筛选，
// 保留名称正则并按全部账户重新匹配，避免规则永久失效。
func detachProviderFromRule(rule model.Rule, providerID string) (model.Rule, bool) {
	changed := false
	if rule.NodeSelector != nil && (rule.NodeSelector.ProviderID == providerID || slices.Contains(rule.NodeSelector.ProviderIDs, providerID)) {
		selector := copySelector(*rule.NodeSelector)
		if selector.ProviderID == providerID {
			selector.ProviderID = ""
		}
		selector.ProviderIDs = slices.DeleteFunc(selector.ProviderIDs, func(id string) bool { return id == providerID })
		rule.NodeSelector = &selector
		// 账户筛选变化后按全部账户重新匹配，清空刷新时间让后台按规则间隔重新计算。
		rule.NodesRefreshedAt = nil
		changed = true
	}
	nodes := make([]model.RuleNode, 0, len(rule.Nodes))
	for _, node := range rule.Nodes {
		if node.ProviderID == providerID {
			continue
		}
		nodes = append(nodes, node)
	}
	if len(nodes) != len(rule.Nodes) {
		rule.Nodes = nodes
		changed = true
	}
	return rule, changed
}

// detachProviderFromTunnel 解除本地隧道与已删除账户的远程绑定。保留 RemoteName 这一
// 稳定名称，重新添加同一账户后可以按名称找回原有的远端隧道；公网地址和远端 ID
// 不再可信，一并清空。下次启动按规则重新选择账户。
func detachProviderFromTunnel(tunnel model.Tunnel) model.Tunnel {
	tunnel.ProviderID, tunnel.ProviderName = "", ""
	tunnel.NodeID, tunnel.NodeName = "", ""
	tunnel.NodeHostname = ""
	tunnel.RemoteID, tunnel.RemoteAddress = "", ""
	tunnel.RemotePort = 0
	tunnel.LastError = ""
	tunnel.Status = "stopped"
	return tunnel
}

func copySelector(selector model.RuleNodeSelector) model.RuleNodeSelector {
	selector.Regions = slices.Clone(selector.Regions)
	selector.ProviderIDs = slices.Clone(selector.ProviderIDs)
	return selector
}

func copyRule(rule model.Rule) model.Rule {
	copied := rule
	copied.Nodes = append([]model.RuleNode{}, rule.Nodes...)
	if rule.NodeSelector != nil {
		selector := copySelector(*rule.NodeSelector)
		copied.NodeSelector = &selector
	}
	if rule.UpdatedAt != nil {
		updatedAt := *rule.UpdatedAt
		copied.UpdatedAt = &updatedAt
	}
	if rule.NodesRefreshedAt != nil {
		refreshedAt := *rule.NodesRefreshedAt
		copied.NodesRefreshedAt = &refreshedAt
	}
	return copied
}

func newID(prefix string) string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(raw[:])
}
