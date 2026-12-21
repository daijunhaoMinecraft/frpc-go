package sakurafrp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"frpc-go/internal/frpc"
	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const (
	userAgent    = "frpc-go/0.1 (SakuraFrp API client)"
	providerKind = "sakurafrp"
)

type AccountStore interface {
	Settings() model.Settings
	SaveProviderSession(model.Provider, []byte) (model.Provider, error)
	ProviderSession(string) []byte
	Providers() []model.Provider
	DataVersion() int
	SetDataVersion(int) error
}

type Service struct {
	baseURL string
	http    *http.Client
	store   AccountStore
	runtime *frpc.Runtime
	runner  *frpc.ProcessSet
	logger  *log.Logger
}

func New(dir, baseURL string, accounts AccountStore, logger *log.Logger) (*Service, error) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.natfrp.com/v4"
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Service{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		store: accounts, runner: frpc.NewProcessSet(), logger: logger,
	}
	s.runtime = frpc.NewRuntime(dir, userAgent, platformKey(runtime.GOOS, runtime.GOARCH) != "", frpc.WithDownloadSettings(s.getRelease, accounts.Settings), logger)
	s.migrateStoredTraffic()
	return s, nil
}

func (s *Service) Close() {
	if err := s.runner.Stop(); err != nil {
		s.logger.Printf("停止 SakuraFrp frpc 失败: %v", err)
	}
}

func (*Service) Kind() string { return providerKind }
func (*Service) Name() string { return "SakuraFrp" }

// UseConfigFile 让 SakuraFrp 使用官方 -f 参数启动。
// BuildConfig 仍保留给需要配置文件启动的通用服务商接口和兼容调用。
func (*Service) UseConfigFile() bool { return false }

func (*Service) UseProcessPerTunnel() bool { return true }

func (*Service) Capabilities() provider.Capabilities {
	return provider.Capabilities{Nodes: true, NodeOptimization: true, Tunnels: true, Process: true}
}

func (*Service) AuthMethods() []provider.AuthMethod {
	return []provider.AuthMethod{{
		ID: "token", Label: "访问密钥", Type: "credentials",
		Fields: []provider.AuthField{{Name: "token", Label: "SakuraFrp 访问密钥", Secret: true, Required: true}},
	}}
}

func (*Service) BeginAuth(context.Context, string, map[string]string) (provider.AuthChallenge, error) {
	return provider.AuthChallenge{}, &provider.ValidationError{Message: "SakuraFrp 使用访问密钥登录"}
}

func (*Service) PollAuth(context.Context, string) (provider.AuthResult, error) {
	return provider.AuthResult{}, &provider.NotFoundError{Message: "授权请求不存在"}
}

func (*Service) CancelAuth(string) {}

type account struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	RealName int     `json:"realname"`
	Speed    string  `json:"speed"`
	Tunnels  int     `json:"tunnels"`
	Traffic  []int64 `json:"traffic"`
	Group    struct {
		Name    string `json:"name"`
		Level   int    `json:"level"`
		Expires int64  `json:"expires"`
	} `json:"group"`
}

func (s *Service) getAccount(ctx context.Context, token string) (account, error) {
	var info account
	err := s.request(ctx, http.MethodGet, "/user/info", token, nil, &info)
	if err == nil && (info.ID <= 0 || info.Name == "") {
		err = &provider.UnauthorizedError{Message: "SakuraFrp 账户不可用"}
	}
	return info, err
}

func (s *Service) Login(ctx context.Context, authType string, credentials map[string]string) (model.Provider, error) {
	token := strings.TrimSpace(credentials["token"])
	if authType != "token" || token == "" || len(token) > 512 || strings.ContainsRune(token, ':') || strings.ContainsFunc(token, unicode.IsSpace) {
		return model.Provider{}, &provider.ValidationError{Message: "请输入有效的 SakuraFrp 访问密钥"}
	}
	info, err := s.getAccount(ctx, token)
	if err != nil {
		return model.Provider{}, err
	}
	return s.store.SaveProviderSession(providerFromAccount(info), []byte(token))
}

// providerFromAccount 把 SakuraFrp 用户信息转换成账户摘要。
// 登录和刷新账户资料共用该映射，保证列表展示的字段一致。
func providerFromAccount(info account) model.Provider {
	item := model.Provider{
		ID: fmt.Sprintf("prv_sakurafrp_%d", info.ID), Kind: providerKind, Name: info.Name, AccountName: info.Name,
		Endpoint: "api.natfrp.com", Status: "online", AccountID: info.ID, FriendlyGroup: info.Group.Name,
		RealName: realNameVerified(info.RealName), RealNameStatus: realNameLabel(info.RealName),
		Limits: accountLimits(info),
	}
	if len(info.Traffic) >= 2 {
		item.Traffic = bytesToMiB(info.Traffic[1])
	}
	return item
}

// SakuraFrp 的 /user/info.traffic 为 [本日消耗流量, 总剩余流量]，单位是字节。
// 账户摘要和展示层统一使用 MiB，避免把字节当成 MiB 造成天文数字。
const bytesPerMiB = 1 << 20

func bytesToMiB(value int64) int64 {
	if value <= 0 {
		return 0
	}
	return (value + bytesPerMiB/2) / bytesPerMiB
}

// trafficUnitDataVersion 是流量单位修正完成的标记版本。
// 旧版本把 /user/info 返回的字节数直接写入账户摘要，列表会显示成天文数字。
const trafficUnitDataVersion = 1

func (s *Service) migrateStoredTraffic() {
	if s.store.DataVersion() >= trafficUnitDataVersion {
		return
	}
	for _, item := range s.store.Providers() {
		if item.Kind != providerKind || item.Traffic <= 0 {
			continue
		}
		converted := item
		converted.Traffic = bytesToMiB(item.Traffic)
		if _, err := s.store.SaveProviderSession(converted, nil); err != nil {
			s.logger.Printf("修正 SakuraFrp 账户流量单位失败 (%s): %v", item.ID, err)
		}
	}
	if err := s.store.SetDataVersion(trafficUnitDataVersion); err != nil {
		s.logger.Printf("记录本地数据版本失败: %v", err)
	}
}

func (s *Service) token(id string) (string, error) {
	token := s.store.ProviderSession(id)
	if len(token) == 0 {
		return "", &provider.UnauthorizedError{Message: "请重新登录 SakuraFrp 账户"}
	}
	return string(token), nil
}

func (s *Service) StartProcess(ctx context.Context, accountID string, tunnelIDs []string, options provider.ProcessStartOptions) (provider.ProcessStatus, error) {
	token, err := s.token(accountID)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	if len(tunnelIDs) == 0 {
		return provider.ProcessStatus{}, &provider.ValidationError{Message: "请选择要启动的 SakuraFrp 隧道"}
	}
	tunnels, err := s.listTunnels(ctx, token)
	if err != nil {
		return provider.ProcessStatus{}, err
	}
	available := make(map[string]bool, len(tunnels))
	byID := make(map[string]remoteTunnel, len(tunnels))
	for _, tunnel := range tunnels {
		if tunnel.Status == 0 && tunnel.ID > 0 {
			id := strconv.FormatInt(tunnel.ID, 10)
			available[id] = true
			byID[id] = tunnel
		}
	}
	ids := make([]string, 0, len(tunnelIDs))
	seen := make(map[string]bool, len(tunnelIDs))
	for _, id := range tunnelIDs {
		id = strings.TrimSpace(id)
		if !available[id] {
			return provider.ProcessStatus{}, &provider.ValidationError{Message: "所选 SakuraFrp 隧道不可用"}
		}
		if !seen[id] {
			if strings.TrimSpace(byID[id].Name) == "" {
				return provider.ProcessStatus{}, &provider.ValidationError{Message: "SakuraFrp 隧道缺少名称"}
			}
			seen[id] = true
			ids = append(ids, id)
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
	specs := make([]frpc.ProcessSpec, 0, len(ids))
	for _, id := range ids {
		tunnel := byID[id]
		childOptions := baseOptions
		childOptions.LogTunnels = []provider.LogTunnel{{
			ID:   id,
			Name: strings.TrimSpace(tunnel.Name),
		}}
		args := []string{"--disable_log_color", "-f", token + ":" + id}
		specs = append(specs, frpc.ProcessSpec{
			TunnelIDs: []string{id},
			Args:      args,
			Secret:    token,
			Options:   childOptions,
		})
	}
	// SakuraFrp 的访问密钥和隧道 ID 必须通过 -f 传入，每条隧道单独启动一个进程。
	return s.runner.Start(s.runtime.BinaryPath(), accountID, specs)
}

func (s *Service) BuildConfig(ctx context.Context, accountID string, tunnelIDs []string) (string, string, error) {
	token, err := s.token(accountID)
	if err != nil {
		return "", "", err
	}
	if len(tunnelIDs) == 0 {
		return "", "", &provider.ValidationError{Message: "请选择要启动的 SakuraFrp 隧道"}
	}
	for index := range tunnelIDs {
		tunnelIDs[index] = strings.TrimSpace(tunnelIDs[index])
	}
	text, err := s.requestText(ctx, "/tunnel/config", token, map[string]any{"query": strings.Join(tunnelIDs, ","), "frpc": "0.51.0-sakura"})
	if err != nil {
		return "", "", err
	}
	return text, "ini", nil
}

func (s *Service) StopProcess(accountID string) error {
	return s.runner.StopProvider(accountID)
}

func (s *Service) StopTunnels(accountID string, tunnelIDs []string) error {
	return s.runner.StopAccountTunnels(accountID, tunnelIDs)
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
		return &provider.ConflictError{Message: "请先停止正在运行的 frpc"}
	}
	return s.runtime.Remove()
}

func (s *Service) listTunnels(ctx context.Context, token string) ([]remoteTunnel, error) {
	var tunnels []remoteTunnel
	err := s.request(ctx, http.MethodGet, "/tunnels", token, nil, &tunnels)
	if err != nil {
		return nil, err
	}
	if tunnels == nil {
		return nil, &provider.UpstreamError{Message: "SakuraFrp 返回了无效的隧道列表"}
	}
	return tunnels, nil
}
