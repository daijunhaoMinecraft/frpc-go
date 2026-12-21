package rules

import (
	"context"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
	"frpc-go/internal/store"
)

const (
	refreshCheckInterval = time.Second
	refreshRetryDelay    = 5 * time.Minute
	nodeFetchTimeout     = time.Minute
)

type nodeSource interface {
	RuleNodes(ctx context.Context, providerID string) ([]provider.NodeWithProvider, error)
}

type Service struct {
	store        *store.Store
	source       nodeSource
	logger       *log.Logger
	refreshLocks sync.Map
}

func New(data *store.Store, source nodeSource, logger *log.Logger) *Service {
	return &Service{store: data, source: source, logger: logger}
}

func (s *Service) Create(ctx context.Context, req model.CreateRuleRequest) (model.Rule, error) {
	req, err := s.resolveSelector(ctx, req)
	if err != nil {
		return model.Rule{}, err
	}
	return s.store.CreateRule(req)
}

// Update 整体替换规则配置；自动匹配规则会立即按新条件重新获取节点池。
func (s *Service) Update(ctx context.Context, id string, req model.UpdateRuleRequest) (model.Rule, error) {
	if _, ok := s.store.RuleByID(id); !ok {
		return model.Rule{}, &store.NotFoundError{Message: "规则不存在"}
	}
	req, err := s.resolveSelector(ctx, req)
	if err != nil {
		return model.Rule{}, err
	}
	return s.store.UpdateRule(id, req)
}

func (s *Service) Delete(id string) error {
	err := s.store.DeleteRule(id)
	if err == nil {
		s.refreshLocks.Delete(id)
	}
	return err
}

// resolveSelector 规范化自动匹配条件并立即匹配一次节点。
func (s *Service) resolveSelector(ctx context.Context, req model.CreateRuleRequest) (model.CreateRuleRequest, error) {
	if req.NodeSelector == nil {
		return req, nil
	}
	if len(req.Nodes) != 0 {
		return req, &store.ValidationError{Message: "请选择手动勾选或自动匹配"}
	}
	selector := normalizeSelector(*req.NodeSelector)
	nodes, err := s.matchNodes(ctx, selector)
	if err != nil {
		return req, err
	}
	req.NodeSelector = &selector
	req.Nodes = nodes
	return req, nil
}

func normalizeSelector(selector model.RuleNodeSelector) model.RuleNodeSelector {
	selector.ProviderID = strings.TrimSpace(selector.ProviderID)
	ids := make([]string, 0, len(selector.ProviderIDs))
	accounts := make(map[string]bool)
	for _, raw := range selector.ProviderIDs {
		id := strings.TrimSpace(raw)
		if id != "" && !accounts[id] {
			ids = append(ids, id)
			accounts[id] = true
		}
	}
	selector.ProviderIDs = ids
	if len(ids) > 0 {
		selector.ProviderID = ""
	}
	regions := make([]string, 0, len(selector.Regions))
	seen := make(map[string]bool, len(selector.Regions))
	for _, region := range selector.Regions {
		region = strings.TrimSpace(region)
		if region != "" && !seen[region] {
			seen[region] = true
			regions = append(regions, region)
		}
	}
	selector.Regions = regions
	if len(regions) == 0 {
		selector.Regions = nil
	}
	return selector
}

// NextRefresh 按规则的 cron 检测计划计算 after 之后的下一次节点池刷新时间；
// 表达式无效或不再触发时返回零值。
func NextRefresh(rule model.Rule, after time.Time) time.Time {
	return rule.RefreshPlan().Next(after)
}

func (s *Service) Refresh(ctx context.Context, id string) (model.Rule, error) {
	rule, ok := s.store.RuleByID(id)
	if !ok {
		return model.Rule{}, &store.NotFoundError{Message: "规则不存在"}
	}
	if rule.NodeSelector == nil {
		return model.Rule{}, &store.ValidationError{Message: "只有正则规则支持刷新节点"}
	}
	return s.refresh(ctx, rule)
}

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(refreshCheckInterval)
	defer ticker.Stop()
	retryAfter := make(map[string]time.Time)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			s.refreshDue(ctx, now, retryAfter)
		}
	}
}

func (s *Service) refreshDue(ctx context.Context, now time.Time, retryAfter map[string]time.Time) {
	for _, rule := range s.store.AutoRuleConfigs() {
		if ctx.Err() != nil {
			return
		}
		lastRefresh := rule.CreatedAt
		if rule.NodesRefreshedAt != nil {
			lastRefresh = *rule.NodesRefreshedAt
		}
		// 保存新规则或成功手动刷新后，旧失败记录的退避时间失效。
		if retry := retryAfter[rule.ID]; now.Before(retry) && lastRefresh.Before(retry.Add(-refreshRetryDelay)) {
			continue
		}
		nextRefresh := NextRefresh(rule, lastRefresh)
		if nextRefresh.IsZero() || now.Before(nextRefresh) {
			continue
		}
		if _, err := s.refresh(ctx, rule); err != nil {
			if ctx.Err() == nil && s.store.RulePlan(rule.ID) == rule.Plan() {
				s.logger.Printf("正则规则节点刷新失败（%s）: %v", rule.ID, err)
				retryAfter[rule.ID] = time.Now().Add(refreshRetryDelay)
			}
			continue
		}
		delete(retryAfter, rule.ID)
	}
}

func (s *Service) refresh(ctx context.Context, rule model.Rule) (model.Rule, error) {
	// 同一规则的手动和定时刷新串行处理，防止较慢的旧快照覆盖新结果。
	lock, _ := s.refreshLocks.LoadOrStore(rule.ID, make(chan struct{}, 1))
	gate := lock.(chan struct{})
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return model.Rule{}, ctx.Err()
	}
	nodes, err := s.matchNodes(ctx, *rule.NodeSelector)
	if err != nil {
		return model.Rule{}, err
	}
	return s.store.ReplaceRuleNodes(rule, nodes)
}

func (s *Service) matchNodes(ctx context.Context, selector model.RuleNodeSelector) ([]model.RuleNode, error) {
	filter, err := NodeMatcher(selector)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, nodeFetchTimeout)
	defer cancel()
	ids := selector.ProviderIDs
	if len(ids) == 0 {
		ids = []string{selector.ProviderID}
	}
	var nodes []provider.NodeWithProvider
	for _, id := range ids {
		var batch []provider.NodeWithProvider
		batch, err = s.source.RuleNodes(ctx, id)
		if err != nil || ctx.Err() != nil {
			break
		}
		nodes = append(nodes, batch...)
	}
	if ctx.Err() == context.DeadlineExceeded {
		return nil, &provider.UpstreamError{Message: "读取服务商节点超时，请稍后重试"}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}

	matches := make([]model.RuleNode, 0)
	for _, node := range nodes {
		if filter(node) {
			matches = append(matches, model.RuleNode{
				ProviderID: node.ProviderID,
				NodeID:     node.ID,
				NodeName:   node.Name,
				Hostname:   node.Hostname,
				Port:       node.Port,
			})
		}
	}
	return matches, nil
}

// NodeFields 是节点参与正则匹配的文本字段：名称、标题（服务商 comments）和简介。
type NodeFields struct {
	Name        string
	Comments    string
	Description string
}

// NodeFieldMatcher 编译名称/标题/简介三个可选正则并返回字段匹配函数。
// 三个正则为空时匹配全部节点；非空时节点需同时命中。正则使用 Go 语法并默认忽略大小写。
func NodeFieldMatcher(selector model.RuleNodeSelector) (func(NodeFields) bool, error) {
	name, err := optionalPattern(selector.Pattern, "节点名称")
	if err != nil {
		return nil, err
	}
	title, err := optionalPattern(selector.TitlePattern, "节点标题")
	if err != nil {
		return nil, err
	}
	description, err := optionalPattern(selector.DescriptionPattern, "节点简介")
	if err != nil {
		return nil, err
	}
	return func(fields NodeFields) bool {
		return (name == nil || name.MatchString(fields.Name)) &&
			(title == nil || title.MatchString(fields.Comments)) &&
			(description == nil || description.MatchString(fields.Description))
	}, nil
}

// NodeMatcher 按服务商、在线状态、地区和名称/标题/简介正则组合匹配节点。
// 可限定账户、地区或填写正则。
func NodeMatcher(selector model.RuleNodeSelector) (func(provider.NodeWithProvider) bool, error) {
	hasText := strings.TrimSpace(selector.Pattern) != "" ||
		strings.TrimSpace(selector.TitlePattern) != "" ||
		strings.TrimSpace(selector.DescriptionPattern) != ""
	if !hasText && len(selector.Regions) == 0 && len(selector.ProviderIDs) == 0 && selector.ProviderID == "" {
		return nil, &store.ValidationError{Message: "请选择服务商账户、节点地区或填写名称/标题/简介正则表达式"}
	}
	fields, err := NodeFieldMatcher(selector)
	if err != nil {
		return nil, err
	}
	regions := make(map[string]bool, len(selector.Regions))
	for _, region := range selector.Regions {
		regions[strings.TrimSpace(region)] = true
	}
	return func(node provider.NodeWithProvider) bool {
		return selector.IncludesProvider(node.ProviderID) &&
			(!selector.OnlineOnly || node.Status == "online") &&
			(len(regions) == 0 || regions[node.Region]) &&
			fields(NodeFields{Name: node.Name, Comments: node.Comments, Description: node.Description})
	}, nil
}

// optionalPattern 编译可选正则，空值返回 nil 表示不限。
func optionalPattern(pattern, label string) (*regexp.Regexp, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, nil
	}
	matcher, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, &store.ValidationError{Message: label + "正则表达式不合法，请使用 Go 正则语法"}
	}
	return matcher, nil
}

// PreviewNodeNames 使用与实际刷新相同的语法预览客户端已读取的节点名称。
func PreviewNodeNames(pattern string, names []string) ([]string, error) {
	matcher, err := compileNodePattern(pattern)
	if err != nil {
		return nil, err
	}
	matched := make([]string, 0)
	for _, name := range names {
		if matcher.MatchString(name) {
			matched = append(matched, name)
		}
	}
	return matched, nil
}

func compileNodePattern(pattern string) (*regexp.Regexp, error) {
	if strings.TrimSpace(pattern) == "" {
		return nil, &store.ValidationError{Message: "请选择节点地区或输入节点名称正则表达式"}
	}
	matcher, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, &store.ValidationError{Message: "正则表达式不合法，请使用 Go 正则语法"}
	}
	return matcher, nil
}
