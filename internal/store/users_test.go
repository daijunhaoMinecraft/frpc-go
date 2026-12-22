package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"frpc-go/internal/model"
)

func TestConsoleUserPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := s.SaveUser("", "", UserInput{Username: "Owner", Password: "owner-password", Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveUser(admin.ID, admin.ID, UserInput{Username: "Owner", Scopes: []string{"logs"}}); err == nil {
		t.Fatal("self-demotion")
	}
	input := UserInput{Username: "User", Password: "example-password", Scopes: []string{"status", "status"}}
	member, err := s.SaveUser(admin.ID, "", input)
	if err != nil || len(member.Scopes) != 1 {
		t.Fatal("scopes", err)
	}
	if _, err := s.SaveUser(admin.ID, "", input); err == nil {
		t.Fatal("duplicate account")
	}
	token, _, err := s.Login("USER", input.Password)
	if err != nil {
		t.Fatal(err)
	}
	var payload, secret []byte
	if err := s.db.QueryRow("SELECT payload,secret FROM records WHERE kind='user' AND id=?", member.ID).Scan(&payload, &secret); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), input.Password) || string(secret) == input.Password || !strings.HasPrefix(string(secret), "$2") {
		t.Fatal("password not hashed")
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.NeedsSetup() {
		t.Fatal("lost administrator")
	}
	if _, ok := s.Session(token); ok {
		t.Fatal("session survived restart")
	}
	token, user, err := s.Login("User", input.Password)
	if err != nil || !user.Allows("status") || user.Allows("settings") {
		t.Fatal("restored access")
	}
	s.sessions[token] = session{id: member.ID, expires: time.Now().Add(-time.Second)}
	if _, ok := s.Session(token); ok {
		t.Fatal("expired session accepted")
	}
	input.Password = "new-password"
	if _, err := s.SaveUser(admin.ID, member.ID, input); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login("User", "example-password"); err == nil {
		t.Fatal("old password accepted")
	}
}

func TestLegacyKeyDoesNotBlockStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.saveSettings(s.settings, "SCTlegacy"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	channels := s.NotificationChannels()
	if len(channels) != 1 || channels[0].Enabled || channels[0].Configured || !channels[0].NeedsMigration {
		t.Fatal("legacy channel should require replacement")
	}
	data, _ := json.Marshal(channels)
	if strings.Contains(string(data), "SCTlegacy") {
		t.Fatal("key leaked")
	}
	key := "scx-456-" + strings.Repeat("b", 24)
	c, err := s.UpdateNotificationChannel(channels[0].ID, model.UpdateNotificationChannelRequest{SendKey: &key})
	if err != nil || !c.Configured || c.NeedsMigration || c.Enabled {
		t.Fatal("replacement", err)
	}
}
