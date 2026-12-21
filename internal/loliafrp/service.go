package loliafrp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"frpc-go/internal/frpc"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const (
	defaultAPIBaseURL = "https://api.lolia.link/api/v1"
	defaultUserAgent  = "frpc-go/0.1 (LoliaFrp OAuth2 client)"
	providerKind      = "loliafrp"
)

type AccountStore interface {
	Settings() model.Settings
	SaveProviderSession(model.Provider, []byte) (model.Provider, error)
	ProviderSession(id string) []byte
	ReplaceProviderSession(id string, previous, next []byte) error
	Providers() []model.Provider
	Tunnels() []model.Tunnel
	SaveTunnelRuntime(model.Tunnel) error
}

// Config 配置 LoliaFrp OAuth2 接入与本地 frpc 运行时。
// ClientID 是设备授权使用的 OAuth2 应用标识；public 应用无需 ClientSecret。
type Config struct {
	DataDir      string
	APIBaseURL   string
	ClientID     string
	ClientSecret string
	UserAgent    string
	Providers    AccountStore
	Logger       *log.Logger
}

// Service 负责 LoliaFrp 多账户 OAuth2 登录、远程 API、frpc 二进制和进程生命周期。
type Service struct {
	client   *apiClient
	config   Config
	logger   *log.Logger
	runtime  *frpc.Runtime
	runner   *frpc.ProcessSet
	accounts AccountStore

	refreshMu sync.Mutex

	challengesMu sync.Mutex
	pollMu       sync.Mutex
	challenges   map[string]*deviceChallenge
}

// New 创建 LoliaFrp 服务。DataDir 用于保存下载的 frpc 与版本清单。
func New(config Config) (*Service, error) {
	if config.Providers == nil {
		return nil, fmt.Errorf("缺少 LoliaFrp 账户仓库")
	}
	if config.Logger == nil {
		config.Logger = log.Default()
	}
	if strings.TrimSpace(config.APIBaseURL) == "" {
		config.APIBaseURL = defaultAPIBaseURL
	}
	if strings.TrimSpace(config.UserAgent) == "" {
		config.UserAgent = defaultUserAgent
	}
	if strings.TrimSpace(config.DataDir) == "" {
		config.DataDir = filepath.Join("data", "loliafrp")
	}
	config.ClientID = strings.TrimSpace(config.ClientID)
	config.ClientSecret = strings.TrimSpace(config.ClientSecret)
	dataDir, err := filepath.Abs(config.DataDir)
	if err != nil {
		return nil, fmt.Errorf("解析 LoliaFrp 数据目录失败: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("创建 LoliaFrp 数据目录失败: %w", err)
	}

	client := newAPIClient(config.APIBaseURL, config.UserAgent, config.Logger)
	service := &Service{
		client:     client,
		config:     config,
		logger:     config.Logger,
		runtime:    frpc.NewRuntime(dataDir, config.UserAgent, supportedArch(runtime.GOOS, runtime.GOARCH), frpc.WithDownloadSettings(client.getClientRelease, config.Providers.Settings), config.Logger),
		runner:     frpc.NewProcessSet(),
		accounts:   config.Providers,
		challenges: make(map[string]*deviceChallenge),
	}
	service.logger.Printf("LoliaFrp 数据目录: %s", dataDir)
	return service, nil
}

// Close 停止可能仍在运行的 frpc。
func (s *Service) Close() {
	if err := s.runner.Stop(); err != nil {
		s.logger.Printf("停止 LoliaFrp frpc 失败: %v", err)
	}
}

func (s *Service) accountByProviderID(providerID string) (accountSession, bool) {
	stored := s.accounts.ProviderSession(providerID)
	var session accountSession
	if len(stored) == 0 || json.Unmarshal(stored, &session) != nil {
		return accountSession{}, false
	}
	if strings.TrimSpace(session.AccessToken) == "" && strings.TrimSpace(session.RefreshToken) == "" {
		return accountSession{}, false
	}
	session.stored = stored
	return session, true
}

func (s *Service) providerByID(providerID string) (model.Provider, bool) {
	for _, item := range s.accounts.Providers() {
		if item.ID == providerID {
			return item, true
		}
	}
	return model.Provider{}, false
}

func (s *Service) persistSession(providerID string, session accountSession) error {
	next, err := json.Marshal(session)
	if err != nil {
		return err
	}
	if len(session.stored) == 0 {
		return fmt.Errorf("缺少已保存的账户会话")
	}
	if err := s.accounts.ReplaceProviderSession(providerID, session.stored, next); err != nil {
		return err
	}
	session.stored = next
	return nil
}

func (s *Service) ProcessStatus() provider.ProcessStatus {
	status := s.runner.Status()
	info := s.runtime.Status()
	status.ClientReady, status.ClientVersion = info.Installed, info.Version
	status.Platform = provider.CurrentSystem().Platform
	return status
}

func (s *Service) Processes() []provider.ProcessStatus {
	return s.runner.Processes()
}

func (s *Service) StopProcess(providerID string) error {
	return s.runner.StopProvider(providerID)
}

func (s *Service) StopTunnels(providerID string, tunnelIDs []string) error {
	return s.runner.StopAccountTunnels(providerID, tunnelIDs)
}

func (s *Service) Logs(query provider.LogQuery) provider.LogPage { return s.runner.Logs(query) }
func (s *Service) ClearLogs()                                    { s.runner.ClearLogs() }

func (s *Service) ClientStatus() provider.ClientRuntime {
	info := s.runtime.Status()
	info.Running = s.runner.Running()
	return info
}

func (s *Service) InstallClient(ctx context.Context) (provider.ClientRuntime, error) {
	return s.runtime.Install(ctx)
}

func (s *Service) RemoveClient() error {
	if s.runner.Running() {
		return &ConflictError{Message: "请先停止正在运行的 frpc"}
	}
	return s.runtime.Remove()
}

func (s *Service) cliUserAgent() string {
	version := strings.TrimSpace(s.runtime.Status().Version)
	if version != "" {
		if strings.HasPrefix(strings.ToLower(version), "loliafrp-cli ") {
			return version
		}
		return "LoliaFRP-CLI " + strings.TrimPrefix(version, "v")
	}
	return "LoliaFRP-CLI 0.0.0"
}
