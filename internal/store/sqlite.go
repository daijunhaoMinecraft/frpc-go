package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"frpc-go/internal/model"
	"frpc-go/internal/notify"

	_ "modernc.org/sqlite"
)

// legacyDefaultStartupPattern 是升级前保存的默认启动确认正则；启动时自动替换为包含
// LoliaFRP-CLI「成功启动隧道」的新默认值，避免旧设置导致 Lolia 永远等待启动确认。
const legacyDefaultStartupPattern = `(?i)(?:^|[\s\]】:：])(?:启动成功|隧道启动成功|代理启动成功)|\b(?:start proxy success(?:fully)?|proxy started successfully|successfully start(?:ed)? proxy)\b`

// Open 加载 SQLite 中的持久化资源。写入先提交到数据库，再更新内存视图。
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := New()
	s.db = db
	if _, err := db.Exec("PRAGMA busy_timeout=3000"); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.load(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) load() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS records (
		kind TEXT NOT NULL,
		id TEXT NOT NULL,
		payload BLOB NOT NULL,
		secret BLOB,
		PRIMARY KEY (kind, id)
	)`); err != nil {
		return err
	}
	// 先读取设置，确保规则结构迁移版本在解码规则记录前已经可用。
	if err := s.loadSettingsRecord(); err != nil {
		return err
	}
	rows, err := s.db.Query(`SELECT kind, id, payload, secret FROM records ORDER BY rowid DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id string
		var payload, secret []byte
		if err := rows.Scan(&kind, &id, &payload, &secret); err != nil {
			return err
		}
		switch kind {
		case "user":
			var user User
			err = json.Unmarshal(payload, &user)
			if err == nil && (user.ID != id || len(secret) == 0) {
				return fmt.Errorf("控制台账户记录异常: %s", id)
			}
			s.users = append(s.users, consoleAccount{User: user, hash: secret})
		case "provider":
			err = decodeRecord(&s.providers, payload)
			s.credentials[id] = secret
		case "domain":
			var domain model.Domain
			err = json.Unmarshal(payload, &domain)
			var credentials model.DNSCredentials
			if domain.Provider == "" || domain.Provider == "cloudflare" {
				domain.Provider = "cloudflare"
				credentials.Secret = string(secret)
			} else if err == nil {
				err = json.Unmarshal(secret, &credentials)
			}
			s.domains = append(s.domains, domain)
			s.domainCredentials[id] = credentials
		case "rule":
			// 旧版规则与新结构不兼容，交由 migrateLegacyRulesRefactor 清理，不尝试解码。
			if s.settings.RulesVersion < rulesRefactorVersion {
				continue
			}
			err = decodeRuleRecord(&s.rules, payload)
		case "tunnel":
			err = decodeRecord(&s.tunnels, payload)
		case "selection":
			err = decodeRecord(&s.selections, payload)
		case "service_check":
			var record serviceCheckRecord
			err = json.Unmarshal(payload, &record)
			if err == nil && record.Key != "" {
				s.serviceChecks[record.Key] = record.Checks
			}
		case "channel":
			err = decodeRecord(&s.channels, payload)
			s.channelSecrets[id] = string(secret)
		case "settings":
			err = s.decodeSettingsRecord(payload, secret)
		}
		if err != nil {
			return fmt.Errorf("读取 SQLite 记录 %s/%s 失败: %w", kind, id, err)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// 迁移会写入数据库，先显式释放查询占用的连接（MaxOpenConns 为 1）。
	if err := rows.Close(); err != nil {
		return err
	}
	// 旧版节点快照没有服务商类型。加载完账户后补齐，以便区分跨服务商的同号节点。
	kinds := make(map[string]string, len(s.providers))
	for _, account := range s.providers {
		kinds[account.ID] = account.Kind
	}
	for _, rule := range s.rules {
		for i, node := range rule.Nodes {
			if node.ProviderKind == "" {
				rule.Nodes[i].ProviderKind = kinds[node.ProviderID]
			}
		}
	}
	for _, record := range s.selections {
		for i, probe := range record.Probes {
			if probe.ProviderKind == "" {
				record.Probes[i].ProviderKind = kinds[probe.ProviderID]
			}
		}
	}
	// 旧版服务状态按规则节点保存测活记录；改为隧道测活后清理这些不再展示的数据。
	for key := range s.serviceChecks {
		if !strings.HasPrefix(key, "tunnel|") {
			if err := s.deleteServiceCheckLocked(key); err != nil {
				return err
			}
		}
	}
	if s.repairSettings {
		if err := s.saveSettings(s.settings, s.serverChanKey); err != nil {
			return err
		}
		s.repairSettings = false
	}
	// 优选记录按时间倒序展示，读取后统一排序，避免依赖 SQLite 的写入顺序。
	sort.SliceStable(s.selections, func(i, j int) bool {
		return s.selections[i].CreatedAt.After(s.selections[j].CreatedAt)
	})
	// 规则模型已重构为 random/speed + speedProbe，旧版规则数据不兼容，升级时一次性清理。
	if err := s.migrateLegacyRulesRefactor(); err != nil {
		return err
	}
	if err := s.migrateLegacyStartupPattern(); err != nil {
		return err
	}
	if err := s.migrateLegacyAutoStart(); err != nil {
		return err
	}
	// 旧版本把 Server 酱配置保存在设置中，升级后迁移为一个推送渠道。
	return s.migrateLegacyNotificationChannel()
}

func (s *Store) loadSettingsRecord() error {
	var payload, secret []byte
	err := s.db.QueryRow(`SELECT payload, secret FROM records WHERE kind = 'settings' AND id = 'app'`).Scan(&payload, &secret)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return s.decodeSettingsRecord(payload, secret)
}

func (s *Store) decodeSettingsRecord(payload, secret []byte) error {
	if decodeErr := json.Unmarshal(payload, &s.settings); decodeErr != nil {
		s.settings = recoverSavedSettings(payload)
		s.repairSettings = true
	}
	if cleaned := sanitizeStoredText(s.settings.StartupPattern); cleaned != s.settings.StartupPattern {
		s.settings.StartupPattern = cleaned
		s.repairSettings = true
	}
	if len(secret) != 0 {
		if secretErr := json.Unmarshal(secret, &s.serverChanKey); secretErr != nil {
			s.serverChanKey = sanitizeStoredText(strings.Trim(string(secret), `"`))
			s.repairSettings = true
		}
	}
	return nil
}

func decodeRecord[T any](records *[]T, payload []byte) error {
	var record T
	if err := json.Unmarshal(payload, &record); err != nil {
		return err
	}
	*records = append(*records, record)
	return nil
}

// decodeRuleRecord 兼容升级前未保存 scheduleEnabled 字段的旧规则：
// 缺失该键且存在非空 Cron 时默认视为启用定时触发。
func decodeRuleRecord(records *[]model.Rule, payload []byte) error {
	var rule model.Rule
	if err := json.Unmarshal(payload, &rule); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err == nil {
		if _, hasScheduleEnabled := raw["scheduleEnabled"]; !hasScheduleEnabled && strings.TrimSpace(rule.Cron) != "" {
			rule.ScheduleEnabled = true
		}
	}
	*records = append(*records, rule)
	return nil
}

func (s *Store) save(kind, id string, record any, secret []byte) error {
	if s.db == nil {
		return nil
	}
	payload, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO records (kind, id, payload, secret) VALUES (?, ?, ?, ?)
		ON CONFLICT (kind, id) DO UPDATE SET payload = excluded.payload,
		secret = COALESCE(excluded.secret, records.secret)`, kind, id, payload, secret)
	if err != nil {
		return fmt.Errorf("保存 SQLite 记录 %s/%s 失败: %w", kind, id, err)
	}
	return nil
}

func (s *Store) migrateLegacyStartupPattern() error {
	if s.settings.StartupPattern != legacyDefaultStartupPattern {
		return nil
	}
	settings := s.settings
	settings.StartupPattern = model.DefaultStartupPattern
	return s.saveSettings(settings, s.serverChanKey)
}

type savedSettings struct {
	model.Settings
	ActiveTunnelID    string `json:"activeTunnelId,omitempty"`
	AutoStartMigrated bool   `json:"autoStartMigrated,omitempty"`
	RulesVersion      int    `json:"rulesVersion,omitempty"`
	// DataVersion 记录已经完成的数据迁移版本，供适配器做一次性数据修正。
	DataVersion int `json:"dataVersion,omitempty"`
}

const rulesRefactorVersion = 1

// migrateLegacyRulesRefactor 清理旧版规则记录并解除隧道对旧规则的绑定。
// 版本号只前进一次，不会影响用户之后新建的 random/speed 规则。
func (s *Store) migrateLegacyRulesRefactor() error {
	if s.settings.RulesVersion >= rulesRefactorVersion {
		return nil
	}
	s.rules = []model.Rule{}
	if s.db != nil {
		if _, err := s.db.Exec(`DELETE FROM records WHERE kind = 'rule'`); err != nil {
			return fmt.Errorf("清理旧版规则记录失败: %w", err)
		}
	}
	for i, tunnel := range s.tunnels {
		if tunnel.RuleID == "" && tunnel.RuleName == "" {
			continue
		}
		tunnel.RuleID, tunnel.RuleName = "", ""
		if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
			return fmt.Errorf("解除旧规则绑定失败: %w", err)
		}
		s.tunnels[i] = tunnel
	}
	settings := s.settings
	settings.RulesVersion = rulesRefactorVersion
	return s.saveSettings(settings, s.serverChanKey)
}

// migrateLegacyAutoStart 把旧版本「重开后自动恢复」的活动隧道转换为新版的持久化自启动标记。
// 只执行一次，之后用户主动关闭自启动不会被重新打开。
func (s *Store) migrateLegacyAutoStart() error {
	if s.settings.AutoStartMigrated {
		return nil
	}
	if activeID := s.settings.ActiveTunnelID; activeID != "" {
		for i, tunnel := range s.tunnels {
			if tunnel.ID != activeID || tunnel.AutoStart {
				continue
			}
			tunnel.AutoStart = true
			if err := s.save("tunnel", tunnel.ID, tunnel, nil); err != nil {
				return fmt.Errorf("迁移隧道自启动设置失败: %w", err)
			}
			s.tunnels[i] = tunnel
			break
		}
	}
	settings := s.settings
	settings.AutoStartMigrated = true
	return s.saveSettings(settings, s.serverChanKey)
}

func (s *Store) Settings() model.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return publicSettings(s.settings, s.serverChanKey)
}

const maxDNSCheckIntervalSeconds = 86400

const defaultGitHubSource = "https://gh-proxy.com/"

func normalizeGitHubSource(value string) (string, error) {
	value = strings.TrimSpace(value)
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		strings.ContainsAny(value, "?#\\ \t\r\n") || len(value) > 2048 {
		return "", &ValidationError{Message: "请填写有效的 HTTPS 下载源前缀，不含凭据、查询参数或片段"}
	}
	if port := u.Port(); port != "" || strings.HasSuffix(u.Host, ":") {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return "", &ValidationError{Message: "下载源端口必须在 1–65535 之间"}
		}
	}
	return strings.TrimRight(value, "/") + "/", nil
}

// 空值使用系统 DNS。自定义服务器只接受 IP 或 IP:端口，避免解析服务器自身需要 DNS。
func normalizeDNSCheckServer(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if ip, err := netip.ParseAddr(value); err == nil && !ip.IsUnspecified() {
		return ip.String(), nil
	}
	if addr, err := netip.ParseAddrPort(value); err == nil && addr.Port() != 0 && !addr.Addr().IsUnspecified() {
		if addr.Port() == 53 {
			return addr.Addr().String(), nil
		}
		return addr.String(), nil
	}
	return "", &ValidationError{Message: "DNS 检查服务器请填写 IPv4 或 IPv6 地址，可指定端口（1–65535）"}
}

func publicSettings(settings savedSettings, key string) model.Settings {
	result := settings.Settings
	if result.GitHubDownloadMode != "mirror" {
		result.GitHubDownloadMode = "direct"
	}
	if source, err := normalizeGitHubSource(result.GitHubDownloadSource); err == nil {
		result.GitHubDownloadSource = source
	} else {
		result.GitHubDownloadMode, result.GitHubDownloadSource = "direct", defaultGitHubSource
	}
	result.DNSCheckServer, _ = normalizeDNSCheckServer(result.DNSCheckServer)
	if result.DNSCheckIntervalSeconds < 1 || result.DNSCheckIntervalSeconds > maxDNSCheckIntervalSeconds {
		result.DNSCheckIntervalSeconds = 60
	}
	result.StartupPattern = sanitizeStoredText(result.StartupPattern)
	if strings.TrimSpace(result.StartupPattern) == "" {
		result.StartupPattern = model.DefaultStartupPattern
	}
	result.ServerChanConfigured = key != ""
	return result
}

func (s *Store) ServerChan() (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.serverChanKey, s.settings.ServerChanEnabled
}

func (s *Store) UpdateSettings(req model.UpdateSettingsRequest) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings := s.settings
	key := s.serverChanKey
	if req.AutoUpdate != nil {
		settings.AutoUpdate = *req.AutoUpdate
	}
	if req.GitHubDownloadMode != nil {
		switch *req.GitHubDownloadMode {
		case "direct", "mirror":
			settings.GitHubDownloadMode = *req.GitHubDownloadMode
		default:
			return model.Settings{}, &ValidationError{Message: "请选择直接下载或通过下载源下载"}
		}
	}
	if req.GitHubDownloadSource != nil {
		source, err := normalizeGitHubSource(*req.GitHubDownloadSource)
		if err != nil {
			return model.Settings{}, err
		}
		settings.GitHubDownloadSource = source
	}
	if settings.GitHubDownloadSource == "" {
		settings.GitHubDownloadSource = defaultGitHubSource
	}
	if req.PreferPremiumNodes != nil {
		settings.PreferPremiumNodes = *req.PreferPremiumNodes
	}
	if req.Theme != nil {
		switch *req.Theme {
		case "system", "light", "dark":
			settings.Theme = *req.Theme
		default:
			return model.Settings{}, &ValidationError{Message: "无效的主题设置"}
		}
	}
	if req.StartupPattern != nil {
		pattern := strings.TrimSpace(sanitizeStoredText(*req.StartupPattern))
		if len(pattern) > 2048 {
			return model.Settings{}, &ValidationError{Message: "启动成功正则不得超过 2048 字节"}
		}
		if _, err := regexp.Compile(pattern); err != nil {
			return model.Settings{}, &ValidationError{Message: "启动成功正则无效：" + err.Error()}
		}
		settings.StartupPattern = pattern
	}
	if req.TrafficThresholdMiB != nil {
		if *req.TrafficThresholdMiB < 0 {
			return model.Settings{}, &ValidationError{Message: "剩余流量阈值不能为负数"}
		}
		settings.TrafficThresholdMiB = *req.TrafficThresholdMiB
	}
	if req.DNSCheckServer != nil {
		server, err := normalizeDNSCheckServer(*req.DNSCheckServer)
		if err != nil {
			return model.Settings{}, err
		}
		settings.DNSCheckServer = server
	}
	if req.DNSCheckIntervalSeconds != nil {
		if *req.DNSCheckIntervalSeconds < 1 || *req.DNSCheckIntervalSeconds > maxDNSCheckIntervalSeconds {
			return model.Settings{}, &ValidationError{Message: "DNS 检查间隔必须在 1–86400 秒之间"}
		}
		settings.DNSCheckIntervalSeconds = *req.DNSCheckIntervalSeconds
	}
	if req.ServerChanSendKey != nil {
		key = strings.TrimSpace(*req.ServerChanSendKey)
		if key != "" {
			if err := notify.ValidateSendKey(key); err != nil {
				return model.Settings{}, &ValidationError{Message: err.Error()}
			}
		} else {
			settings.ServerChanEnabled = false
		}
	}
	if req.ServerChanEnabled != nil {
		settings.ServerChanEnabled = *req.ServerChanEnabled
	}
	if settings.ServerChanEnabled && key == "" {
		return model.Settings{}, &ValidationError{Message: "请先填写 Server 酱 SendKey"}
	}
	if err := s.saveSettings(settings, key); err != nil {
		return model.Settings{}, err
	}
	return publicSettings(settings, key), nil
}

// DataVersion 返回本地数据迁移版本。适配器用它保证一次性修正只执行一次。
func (s *Store) DataVersion() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings.DataVersion
}

// SetDataVersion 提升本地数据迁移版本。版本只会前进，不会回退。
func (s *Store) SetDataVersion(version int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if version <= s.settings.DataVersion {
		return nil
	}
	settings := s.settings
	settings.DataVersion = version
	return s.saveSettings(settings, s.serverChanKey)
}

func (s *Store) ActiveTunnelID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings.ActiveTunnelID
}

func (s *Store) SetActiveTunnelID(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings.ActiveTunnelID == id {
		return nil
	}
	settings := s.settings
	settings.ActiveTunnelID = id
	return s.saveSettings(settings, s.serverChanKey)
}

func (s *Store) saveSettings(settings savedSettings, key string) error {
	secret, err := json.Marshal(key)
	if err != nil {
		return err
	}
	if err := s.save("settings", "app", settings, secret); err != nil {
		return err
	}
	s.settings = settings
	s.serverChanKey = key
	return nil
}
