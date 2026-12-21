package openfrp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"frpc-go/internal/frpc"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const (
	defaultAPIBaseURL    = "https://api.openfrp.net"
	defaultAccessBaseURL = "https://access.openfrp.net"
	defaultUserAgent     = "frpc-go/0.1 (OpenFRP OpenAPI client; community project)"
)

type AccountStore interface {
	Settings() model.Settings
	SaveProviderSession(model.Provider, []byte) (model.Provider, error)
	ProviderSession(id string) []byte
	ReplaceProviderSession(id string, previous, next []byte) error
	Providers() []model.Provider
}

// Config 配置 OpenFrp 接入与本地 frpc 运行时。
type Config struct {
	DataDir       string
	APIBaseURL    string
	AccessBaseURL string
	UserAgent     string
	Providers     AccountStore
	Logger        *log.Logger
}

type accountSession struct {
	Authorization string  `json:"authorization"`
	Token         string  `json:"token"`
	Account       Account `json:"account"`
	stored        []byte
}

// Service 负责 OpenFrp 多账户登录、远程 API、frpc 二进制和进程生命周期。
// 当前版本只允许同一时间运行一个受管部署组，组内每条隧道使用独立 frpc 进程。
type Service struct {
	client   *apiClient
	logger   *log.Logger
	runtime  *frpc.Runtime
	runner   *frpc.ProcessSet
	accounts AccountStore

	challengesMu sync.Mutex
	challenges   map[string]*loginChallenge
}

// New 创建 OpenFrp 服务。DataDir 用于保存下载的 frpc 与版本清单。
func New(config Config) (*Service, error) {
	if config.Providers == nil {
		return nil, fmt.Errorf("缺少 OpenFrp 账户仓库")
	}
	if config.Logger == nil {
		config.Logger = log.Default()
	}
	if strings.TrimSpace(config.APIBaseURL) == "" {
		config.APIBaseURL = defaultAPIBaseURL
	}
	if strings.TrimSpace(config.AccessBaseURL) == "" {
		config.AccessBaseURL = defaultAccessBaseURL
	}
	if strings.TrimSpace(config.UserAgent) == "" {
		config.UserAgent = defaultUserAgent
	}
	if strings.TrimSpace(config.DataDir) == "" {
		config.DataDir = filepath.Join("data", "openfrp")
	}
	dataDir, err := filepath.Abs(config.DataDir)
	if err != nil {
		return nil, fmt.Errorf("解析 OpenFrp 数据目录失败: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建 OpenFrp 数据目录失败: %w", err)
	}

	client := newAPIClient(config.APIBaseURL, config.AccessBaseURL, config.UserAgent, config.Logger)
	service := &Service{
		client:     client,
		logger:     config.Logger,
		runtime:    frpc.NewRuntime(dataDir, config.UserAgent, supportedArch(runtime.GOOS, runtime.GOARCH), frpc.WithDownloadSettings(client.getSoftwareRelease, config.Providers.Settings), config.Logger),
		runner:     frpc.NewProcessSet(),
		accounts:   config.Providers,
		challenges: make(map[string]*loginChallenge),
	}
	service.logger.Printf("OpenFrp 数据目录: %s", dataDir)
	return service, nil
}

// Close 停止可能仍在运行的 frpc。
func (s *Service) Close() {
	if err := s.runner.Stop(); err != nil {
		s.logger.Printf("停止 OpenFrp frpc 失败: %v", err)
	}
}

// LoginWithAuthorization 使用面板“第三方客户端安全登录”中复制的 Authorization 登录，
// 登录成功后会新增或更新一个提供商账户。
func (s *Service) LoginWithAuthorization(ctx context.Context, authorization string) (model.Provider, error) {
	authorization = normalizeAuthorization(authorization)
	if authorization == "" {
		return model.Provider{}, &ValidationError{Message: "Authorization 为必填项"}
	}
	if len(authorization) > 8192 {
		return model.Provider{}, &ValidationError{Message: "Authorization 长度不合法"}
	}
	provider, err := s.loginWithAuthorization(ctx, authorization)
	if err != nil {
		return model.Provider{}, err
	}
	s.logger.Printf("已添加 OpenFrp 账户: %s (%s)", provider.Name, provider.ID)
	return provider, nil
}

func (s *Service) loginWithAuthorization(ctx context.Context, authorization string) (model.Provider, error) {
	account, token, updatedAuthorization, err := s.client.getUserInfo(ctx, authorization)
	if err != nil {
		return model.Provider{}, err
	}
	if updatedAuthorization == "" {
		updatedAuthorization = authorization
	}
	return s.registerAccount(updatedAuthorization, token, account)
}

func (s *Service) registerAccount(authorization, token string, account Account) (model.Provider, error) {
	provider := providerFromAccount(account)
	credentials, err := json.Marshal(accountSession{Authorization: authorization, Token: token, Account: account})
	if err != nil {
		return model.Provider{}, err
	}
	return s.accounts.SaveProviderSession(provider, credentials)
}

// providerFromAccount 把 OpenFrp 用户信息转换成账户摘要。
// 登录和刷新账户资料共用该映射，保证列表展示的字段一致。
func providerFromAccount(account Account) model.Provider {
	name := strings.TrimSpace(account.Username)
	if name == "" {
		name = strings.TrimSpace(account.Email)
	}
	if name == "" {
		name = fmt.Sprintf("OpenFrp 账户 %d", account.ID)
	}
	return model.Provider{
		ID:             fmt.Sprintf("prv_openfrp_%d", account.ID),
		Name:           name,
		Kind:           providerKind,
		Endpoint:       "api.openfrp.net",
		Region:         "OpenFrp 托管",
		Clients:        account.Used,
		LatencyMs:      nil,
		Status:         "online",
		AccountID:      account.ID,
		AccountName:    account.Username,
		Email:          account.Email,
		Traffic:        account.Traffic,
		TrafficLimit:   int64(account.MonthlyTrafficLimit),
		Used:           account.Used,
		Proxies:        account.Proxies,
		FriendlyGroup:  account.FriendlyGroup,
		RealName:       account.RealName,
		RealNameStatus: realNameLabel(account.RealName),
		Limits:         accountLimits(account),
	}
}

func (s *Service) accountByProviderID(providerID string) (accountSession, bool) {
	stored := s.accounts.ProviderSession(providerID)
	var session accountSession
	if len(stored) == 0 || json.Unmarshal(stored, &session) != nil || session.Authorization == "" {
		return accountSession{}, false
	}
	session.stored = stored
	return session, true
}

func (s *Service) updateAuthorization(providerID string, session accountSession, authorization string) {
	s.updateSession(providerID, session, authorization, "", nil)
}

// updateSession 保存刷新后的授权、Token 或用户信息，供后续请求和 frpc 启动复用。
func (s *Service) updateSession(providerID string, session accountSession, authorization, token string, account *Account) {
	changed := false
	if value := strings.TrimSpace(authorization); value != "" && value != session.Authorization {
		session.Authorization, changed = value, true
	}
	if token != "" && token != session.Token {
		session.Token, changed = token, true
	}
	if account != nil && *account != session.Account {
		session.Account, changed = *account, true
	}
	if !changed || len(session.stored) == 0 {
		return
	}
	next, err := json.Marshal(session)
	if err == nil {
		err = s.accounts.ReplaceProviderSession(providerID, session.stored, next)
	}
	if err != nil {
		s.logger.Printf("保存 OpenFrp 授权更新失败 (%s): %v", providerID, err)
	}
}

// Tunnels 读取指定 OpenFrp 账户下的远程隧道。
func (s *Service) accountTunnels(ctx context.Context, providerID string) ([]Tunnel, error) {
	account, ok := s.accountByProviderID(providerID)
	if !ok {
		return nil, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	tunnels, updatedAuthorization, err := s.client.getUserProxies(ctx, account.Authorization)
	if err != nil {
		return nil, err
	}
	s.updateAuthorization(providerID, account, updatedAuthorization)
	if tunnels == nil {
		tunnels = []Tunnel{}
	}
	return tunnels, nil
}

// Nodes 读取指定 OpenFrp 账户可见的节点列表。
func (s *Service) accountNodes(ctx context.Context, providerID string) ([]Node, error) {
	account, ok := s.accountByProviderID(providerID)
	if !ok {
		return nil, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	nodes, updatedAuthorization, err := s.client.getNodeList(ctx, account.Authorization)
	if err != nil {
		return nil, err
	}
	s.updateAuthorization(providerID, account, updatedAuthorization)
	if nodes == nil {
		nodes = []Node{}
	}
	return nodes, nil
}

// StartFrpc 为指定账户的每条隧道启动独立受管 frpc 进程。
func (s *Service) StartFrpc(ctx context.Context, providerID string, proxyIDs []int64, options provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	account, ok := s.accountByProviderID(providerID)
	if !ok {
		return provider.ProcessStatus{}, &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	if strings.TrimSpace(account.Token) == "" {
		return provider.ProcessStatus{}, &UnauthorizedError{Message: "OpenFrp 用户 Token 缺失，请重新登录该账户"}
	}

	proxyIDs, err := normalizeProxyIDs(proxyIDs)
	if err != nil {
		return provider.ProcessStatus{}, err
	}

	tunnels, updatedAuthorization, err := s.client.getUserProxies(ctx, account.Authorization)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	s.updateAuthorization(providerID, account, updatedAuthorization)
	byID := make(map[int64]Tunnel, len(tunnels))
	for _, tunnel := range tunnels {
		byID[tunnel.ID] = tunnel
	}
	for _, proxyID := range proxyIDs {
		tunnel, exists := byID[proxyID]
		if !exists {
			return provider.ProcessStatus{}, &ValidationError{Message: fmt.Sprintf("OpenFrp 隧道 %d 不存在或不属于账户「%s」", proxyID, account.Account.Username)}
		}
		if !tunnel.Enabled {
			return provider.ProcessStatus{}, &ValidationError{Message: fmt.Sprintf("OpenFrp 隧道「%s」已停用，不能启动", tunnel.Name)}
		}
		if strings.TrimSpace(tunnel.Name) == "" {
			return provider.ProcessStatus{}, &ValidationError{Message: fmt.Sprintf("OpenFrp 隧道 %d 缺少名称", proxyID)}
		}
	}

	if _, err := s.InstallClient(ctx); err != nil {
		return provider.ProcessStatus{}, err
	}
	if err := ctx.Err(); err != nil {
		return provider.ProcessStatus{}, err
	}
	baseOptions := options
	baseOptions.ConfigText = ""
	baseOptions.ConfigFormat = ""
	baseOptions.ConfigFlag = ""
	specs := make([]frpc.ProcessSpec, 0, len(proxyIDs))
	for _, id := range proxyIDs {
		canonical := strconv.FormatInt(id, 10)
		tunnel := byID[id]
		childOptions := baseOptions
		childOptions.LogTunnels = []provider.LogTunnel{{
			ID:   canonical,
			Name: strings.TrimSpace(tunnel.Name),
		}}
		args := []string{"-u", account.Token, "-p", canonical, "-n", "--disable-log-color"}
		specs = append(specs, frpc.ProcessSpec{
			TunnelIDs: []string{canonical},
			Args:      args,
			Secret:    account.Token,
			Options:   childOptions,
		})
	}
	// OpenFrp 官方客户端要求使用 -u/-p 传递账户和隧道，避免被
	// 配置文件中的 auth.user 解析规则拒绝。参数启动是该适配器的唯一实际启动方式。
	return s.runner.Start(s.runtime.BinaryPath(), providerID, specs)
}

func (s *Service) BuildConfig(ctx context.Context, providerID string, tunnelIDs []string) (string, string, error) {
	account, ok := s.accountByProviderID(providerID)
	if !ok {
		return "", "", &NotFoundError{Message: "OpenFrp 提供商账户不存在，请先重新添加"}
	}
	if account.Token == "" {
		return "", "", &UnauthorizedError{Message: "OpenFrp 用户 Token 缺失，请重新登录该账户"}
	}
	ids, err := normalizeProxyIDsString(tunnelIDs)
	if err != nil {
		return "", "", err
	}
	tunnels, updated, err := s.client.getUserProxies(ctx, account.Authorization)
	if err != nil {
		return "", "", err
	}
	s.updateAuthorization(providerID, account, updated)
	nodes, updated, err := s.client.getNodeList(ctx, account.Authorization)
	if err != nil {
		return "", "", err
	}
	s.updateAuthorization(providerID, account, updated)
	byID := make(map[int64]Tunnel, len(tunnels))
	for _, tunnel := range tunnels {
		byID[tunnel.ID] = tunnel
	}
	byNode := make(map[int]Node, len(nodes))
	for _, node := range nodes {
		byNode[node.ID] = node
	}
	var builder strings.Builder
	var proxies []Tunnel
	serverHost := ""
	serverPort := 0
	for _, raw := range ids {
		id, _ := strconv.ParseInt(raw, 10, 64)
		tunnel, exists := byID[id]
		if !exists {
			return "", "", &ValidationError{Message: "OpenFrp 隧道不存在或不属于当前账户"}
		}
		node := byNode[tunnel.NodeID]
		if node.Hostname == "" {
			return "", "", &ValidationError{Message: "OpenFrp 节点没有公开连接地址"}
		}
		port, _ := strconv.Atoi(node.Port)
		if port < 1 {
			port = 7000
		}
		if serverHost == "" {
			serverHost, serverPort = node.Hostname, port
		} else if serverHost != node.Hostname || serverPort != port {
			return "", "", &ValidationError{Message: "同一 frpc 进程中的 OpenFrp 隧道必须使用同一节点"}
		}
		proxies = append(proxies, tunnel)
	}
	builder.WriteString("serverAddr = ")
	builder.WriteString(tomlString(serverHost))
	builder.WriteString("\nserverPort = ")
	builder.WriteString(strconv.Itoa(serverPort))
	builder.WriteString("\nauth.method = \"token\"\nauth.token = ")
	builder.WriteString(tomlString(account.Token))
	for _, tunnel := range proxies {
		builder.WriteString("\n\n[[proxies]]\nname = ")
		builder.WriteString(tomlString(tunnel.Name))
		builder.WriteString("\ntype = ")
		builder.WriteString(tomlString(tunnel.Type))
		builder.WriteString("\nlocalIP = ")
		builder.WriteString(tomlString(tunnel.LocalIP))
		builder.WriteString("\nlocalPort = ")
		builder.WriteString(strconv.Itoa(tunnel.LocalPort))
		if tunnel.RemotePort > 0 {
			builder.WriteString("\nremotePort = ")
			builder.WriteString(strconv.Itoa(tunnel.RemotePort))
		}
		if tunnel.Domain != "" {
			builder.WriteString("\ncustomDomains = [")
			builder.WriteString(tomlString(strings.TrimSpace(tunnel.Domain)))
			builder.WriteString("]")
		}
		if tunnel.ProxyProtocol {
			builder.WriteString("\ntransport.proxyProtocolVersion = \"v2\"")
		}
		if tunnel.DataEncrypt {
			builder.WriteString("\ntransport.useEncryption = true")
		}
		if tunnel.DataGzip {
			builder.WriteString("\ntransport.useCompression = true")
		}
		if custom := strings.TrimSpace(tunnel.Custom); custom != "" {
			builder.WriteString("\n")
			builder.WriteString(custom)
		}
	}
	return builder.String() + "\n", "toml", nil
}

func normalizeProxyIDsString(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			return nil, &ValidationError{Message: "OpenFrp 隧道 ID 不合法"}
		}
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	if len(result) == 0 {
		return nil, &ValidationError{Message: "请至少选择一条 OpenFrp 隧道"}
	}
	return result, nil
}

func tomlString(value string) string { return strconv.Quote(value) }

func normalizeProxyIDs(values []int64) ([]int64, error) {
	if len(values) == 0 {
		return nil, &ValidationError{Message: "请至少选择一条 OpenFrp 隧道"}
	}
	seen := make(map[int64]struct{}, len(values))
	result := make([]int64, 0, len(values))
	for _, value := range values {
		if value <= 0 {
			return nil, &ValidationError{Message: "OpenFrp 隧道 ID 必须是正整数"}
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	if len(result) == 0 {
		return nil, &ValidationError{Message: "请至少选择一条 OpenFrp 隧道"}
	}
	return result, nil
}

func supportedArch(goos, goarch string) bool {
	switch goos {
	case "windows":
		return goarch == "amd64" || goarch == "386" || goarch == "arm64"
	case "linux", "darwin":
		return goarch == "amd64" || goarch == "arm64"
	case "freebsd":
		return goarch == "amd64"
	default:
		return false
	}
}

func normalizeAuthorization(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(strings.ToLower(value), "authorization:") {
		value = strings.TrimSpace(value[len("authorization:"):])
	}
	if value == "" {
		return ""
	}
	if !strings.HasPrefix(strings.ToUpper(value), "OPENFRP") && strings.Count(value, ".") == 2 {
		return "OPENFRP" + value
	}
	return value
}
