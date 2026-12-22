package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// OpenMaintenance 仅访问已存在的数据库，不初始化业务资源或运行迁移。
func OpenMaintenance(path string) (*Store, error) {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("找不到已有数据库 %s，请检查工作目录或 FRPC_DB_PATH", path)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := New()
	s.db = db
	if _, err = db.Exec("PRAGMA busy_timeout=3000"); err == nil {
		err = s.refreshUsersLocked()
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

type userQuery interface {
	Query(string, ...any) (*sql.Rows, error)
}

// 控制台是唯一业务写入者，命令行另开连接，仅修改账户和封禁记录。
// 同一连接上的 data_version 在外部提交后变化。
func (s *Store) refreshUsersLocked() error {
	if s.db == nil {
		return nil
	}
	var version int64
	if err := s.db.QueryRow("PRAGMA data_version").Scan(&version); err != nil {
		return err
	}
	if version == s.userDataVersion {
		return nil
	}
	if err := s.readUsersLocked(s.db); err != nil {
		return err
	}
	s.userDataVersion = version
	return nil
}

func (s *Store) readUsersLocked(q userQuery) error {
	rows, err := q.Query("SELECT id,payload,secret FROM records WHERE kind='user' ORDER BY rowid DESC")
	if err != nil {
		return err
	}
	defer rows.Close()
	var users []consoleAccount
	for rows.Next() {
		var id string
		var payload, hash []byte
		if err = rows.Scan(&id, &payload, &hash); err != nil {
			return err
		}
		var u User
		if json.Unmarshal(payload, &u) != nil || id != u.ID || len(hash) == 0 {
			return errors.New("控制台账户记录异常")
		}
		users = append(users, consoleAccount{User: u, hash: hash})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, old := range s.users {
		if !slices.ContainsFunc(users, func(a consoleAccount) bool {
			return old.ID == a.ID && old.Username == a.Username && old.Admin == a.Admin && old.Disabled == a.Disabled && slices.Equal(old.Scopes, a.Scopes) && slices.Equal(old.hash, a.hash)
		}) {
			s.pruneSessionsLocked(old.ID)
		}
	}
	s.users = users
	return nil
}

// 读写使用同一事务，避免后台编辑把命令行刚重置的密码写回，或并发删除最后一个管理员。
func (s *Store) userTransactionLocked() (*sql.Tx, error) {
	if s.db == nil {
		return nil, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	if err = s.readUsersLocked(tx); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s *Store) userByNameLocked(name string) (int, error) {
	for i, a := range s.users {
		if strings.EqualFold(a.Username, strings.TrimSpace(name)) {
			return i, nil
		}
	}
	return -1, &NotFoundError{Message: "控制台账户不存在"}
}

// ResetPassword 和 RemoveAccount 只供本机维护命令调用，不注册 HTTP 路由。
func (s *Store) ResetPassword(name, password string) error {
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.userTransactionLocked()
	if err != nil {
		return err
	}
	if tx != nil {
		defer tx.Rollback()
	}
	i, err := s.userByNameLocked(name)
	if err != nil {
		return err
	}
	id := s.users[i].ID
	if tx != nil {
		if _, err := tx.Exec("UPDATE records SET secret=? WHERE kind='user' AND id=?", hash, id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	s.users[i].hash = hash
	s.pruneSessionsLocked(id)
	return nil
}

func (s *Store) RemoveAccount(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.userTransactionLocked()
	if err != nil {
		return err
	}
	if tx != nil {
		defer tx.Rollback()
	}
	i, err := s.userByNameLocked(name)
	if err != nil {
		return err
	}
	return s.removeUserLocked(tx, i)
}

func (s *Store) removeUserLocked(tx *sql.Tx, i int) error {
	id := s.users[i].ID
	if !slices.ContainsFunc(s.users, func(a consoleAccount) bool { return a.ID != id && a.Admin && !a.Disabled }) {
		return &ConflictError{Message: "不能删除最后一个已启用的管理员"}
	}
	if tx != nil {
		if _, err := tx.Exec("DELETE FROM records WHERE kind='user' AND id=?", id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	s.users = slices.Delete(s.users, i, i+1)
	s.pruneSessionsLocked(id)
	return nil
}
