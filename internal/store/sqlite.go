package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"frpc-go/internal/model"
	"frpc-go/internal/notify"

	_ "modernc.org/sqlite"
)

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
			err = decodeRecord(&s.rules, payload)
		case "tunnel":
			err = decodeRecord(&s.tunnels, payload)
		case "selection":
			err = decodeRecord(&s.selections, payload)
		case "channel":
			err = decodeRecord(&s.channels, payload)
			s.channelSecrets[id] = string(secret)
		case "settings":
			err = json.Unmarshal(payload, &s.settings)
			if err == nil && len(secret) != 0 {
				err = json.Unmarshal(secret, &s.serverChanKey)
			}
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
	// 优选记录按时间倒序展示，读取后统一排序，避免依赖 SQLite 的写入顺序。
	sort.SliceStable(s.selections, func(i, j int) bool {
		return s.selections[i].CreatedAt.After(s.selections[j].CreatedAt)
	})
	// 旧版本规则使用 intervalHours，升级后转换为 cron 检测计划。
	if err := s.migrateLegacyRuleSchedules(); err != nil {
		return err
	}
	// 旧版本把 Server 酱配置保存在设置中，升级后迁移为一个推送渠道。
	return s.migrateLegacyNotificationChannel()
}

func decodeRecord[T any](records *[]T, payload []byte) error {
	var record T
	if err := json.Unmarshal(payload, &record); err != nil {
		return err
	}
	*records = append(*records, record)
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

type savedSettings struct {
	model.Settings
	ActiveTunnelID string `json:"activeTunnelId,omitempty"`
	// DataVersion 记录已经完成的数据迁移版本，供适配器做一次性数据修正。
	DataVersion int `json:"dataVersion,omitempty"`
}

func (s *Store) Settings() model.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return publicSettings(s.settings, s.serverChanKey)
}

func publicSettings(settings savedSettings, key string) model.Settings {
	result := settings.Settings
	if result.StartupPattern == "" {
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
	if req.Theme != nil {
		switch *req.Theme {
		case "system", "light", "dark":
			settings.Theme = *req.Theme
		default:
			return model.Settings{}, &ValidationError{Message: "无效的主题设置"}
		}
	}
	if req.StartupPattern != nil {
		pattern := strings.TrimSpace(*req.StartupPattern)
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
