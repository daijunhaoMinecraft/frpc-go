package store

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// 控制台账户与上游 frp 账户相互独立。哈希只存入 records.secret。
type User struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Admin    bool     `json:"admin"`
	Scopes   []string `json:"scopes"`
	Disabled bool     `json:"disabled"`
}

type UserInput struct {
	Username string   `json:"username"`
	Password string   `json:"password"`
	Admin    bool     `json:"admin"`
	Scopes   []string `json:"scopes"`
	Disabled bool     `json:"disabled"`
}

type consoleAccount struct {
	User
	hash []byte
}
type session struct {
	id      string
	expires time.Time
}

const SessionTTL = 12 * time.Hour

var ErrLogin = errors.New("用户名或密码错误，或账户已禁用")
var consoleScopes = strings.Fields("dashboard tunnels rules status selections providers frp domains records notifications logs settings")

func (u User) Allows(scope string) bool {
	return !u.Disabled && (u.Admin || slices.Contains(u.Scopes, scope))
}

func (s *Store) NeedsSetup() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.users) == 0
}

func (s *Store) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refreshUsersLocked() != nil {
		return nil
	}
	list := make([]User, 0, len(s.users))
	for _, a := range s.users {
		u := a.User
		u.Scopes = slices.Clone(u.Scopes)
		list = append(list, u)
	}
	return list
}

func passwordHash(password string) ([]byte, error) {
	if utf8.RuneCountInString(strings.TrimSpace(password)) < 10 || len(password) > 72 {
		return nil, &ValidationError{Message: "密码至少 10 个字符，最多 72 字节"}
	}
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

// SaveUser 使用完整账户表单。首次创建与普通管理操作在同一临界区内区分。
func (s *Store) SaveUser(actor, id string, in UserInput) (User, error) {
	name := strings.TrimSpace(in.Username)
	if name == "" || utf8.RuneCountInString(name) > 48 || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return User{}, &ValidationError{Message: "用户名需为 1–48 个字符，不能包含空格或控制字符"}
	}
	u := User{ID: id, Username: name, Admin: in.Admin, Disabled: in.Disabled, Scopes: []string{}}
	for _, scope := range in.Scopes {
		if !slices.Contains(consoleScopes, scope) {
			return User{}, &ValidationError{Message: "无效的账户作用域"}
		}
		if !u.Admin && !slices.Contains(u.Scopes, scope) {
			u.Scopes = append(u.Scopes, scope)
		}
	}
	if !u.Admin && len(u.Scopes) == 0 {
		return User{}, &ValidationError{Message: "普通账户至少选择一个作用域"}
	}
	var hash []byte
	if id == "" || in.Password != "" {
		var err error
		if hash, err = passwordHash(in.Password); err != nil {
			return User{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, txErr := s.userTransactionLocked()
	if txErr != nil {
		return User{}, txErr
	}
	if tx != nil {
		defer tx.Rollback()
	}
	if actor == "" {
		if len(s.users) != 0 || id != "" || !in.Admin || in.Disabled {
			return User{}, &ConflictError{Message: "管理员已初始化"}
		}
	} else if !s.isAdminLocked(actor) {
		return User{}, &ConflictError{Message: "管理员权限已失效"}
	}
	index := -1
	for i, a := range s.users {
		if a.ID == id {
			index = i
		} else if strings.EqualFold(name, a.Username) {
			return User{}, &ConflictError{Message: "用户名已存在"}
		}
	}
	if id != "" && index < 0 {
		return User{}, &NotFoundError{Message: "账户不存在"}
	}
	if id != "" && id == actor && (!in.Admin || in.Disabled) {
		return User{}, &ConflictError{Message: "不能禁用自己或移除自己的管理员权限"}
	}
	if id == "" {
		u.ID = newID("usr")
	} else if hash == nil {
		hash = s.users[index].hash
	}
	if tx != nil {
		payload, err := json.Marshal(u)
		if err != nil {
			return User{}, err
		}
		if _, err = tx.Exec("INSERT INTO records (kind,id,payload,secret) VALUES ('user',?,?,?) ON CONFLICT(kind,id) DO UPDATE SET payload=excluded.payload,secret=excluded.secret", u.ID, payload, hash); err != nil {
			return User{}, err
		}
		if err := tx.Commit(); err != nil {
			return User{}, err
		}
	}
	entry := consoleAccount{User: u, hash: hash}
	if index < 0 {
		s.users = append(s.users, entry)
	} else {
		s.users[index] = entry
		s.pruneSessionsLocked(id)
	}
	u.Scopes = slices.Clone(u.Scopes)
	return u, nil
}

func (s *Store) isAdminLocked(id string) bool {
	return slices.ContainsFunc(s.users, func(a consoleAccount) bool { return a.ID == id && a.Admin && !a.Disabled })
}

func (s *Store) DeleteUser(actor, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, txErr := s.userTransactionLocked()
	if txErr != nil {
		return txErr
	}
	if tx != nil {
		defer tx.Rollback()
	}
	if actor == id || !s.isAdminLocked(actor) {
		return &ConflictError{Message: "不能删除当前账户或管理员权限已失效"}
	}
	index := slices.IndexFunc(s.users, func(a consoleAccount) bool { return a.ID == id })
	if index < 0 {
		return &NotFoundError{Message: "账户不存在"}
	}
	return s.removeUserLocked(tx, index)
}

// 清理过期会话，指定账户时一并注销其所有会话。
func (s *Store) pruneSessionsLocked(id string) {
	now := time.Now()
	for k, v := range s.sessions {
		if id == v.id || !now.Before(v.expires) {
			delete(s.sessions, k)
		}
	}
}

// bcrypt 运算不持有业务锁；签发前重新检查账户与凭据，避免与管理员修改交错。
func (s *Store) Login(username, password string) (string, User, error) {
	s.mu.Lock()
	if err := s.refreshUsersLocked(); err != nil {
		s.mu.Unlock()
		return "", User{}, err
	}
	var target consoleAccount
	for _, a := range s.users {
		if strings.EqualFold(a.Username, strings.TrimSpace(username)) {
			target = a
			break
		}
	}
	s.mu.Unlock()
	if len(password) > 72 {
		return "", User{}, ErrLogin
	}
	if target.ID == "" {
		bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		return "", User{}, ErrLogin
	}
	if bcrypt.CompareHashAndPassword(target.hash, []byte(password)) != nil {
		return "", User{}, ErrLogin
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.refreshUsersLocked(); err != nil {
		return "", User{}, err
	}
	for _, a := range s.users {
		if a.ID == target.ID && !a.Disabled && a.Username == target.Username && slices.Equal(a.hash, target.hash) {
			token := rand.Text()
			s.pruneSessionsLocked("")
			s.sessions[token] = session{id: a.ID, expires: time.Now().Add(SessionTTL)}
			user := a.User
			user.Scopes = slices.Clone(a.Scopes)
			return token, user, nil
		}
	}
	return "", User{}, ErrLogin
}

func (s *Store) Session(token string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[token]; !ok || s.refreshUsersLocked() != nil {
		return User{}, false
	}
	v, ok := s.sessions[token]
	if ok && time.Now().Before(v.expires) {
		for _, a := range s.users {
			if a.ID == v.id && !a.Disabled {
				user := a.User
				user.Scopes = slices.Clone(a.Scopes)
				return user, true
			}
		}
	}
	return User{}, false
}

func (s *Store) Logout(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
}
