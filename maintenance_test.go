package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"frpc-go/internal/store"
)

func TestMaintenanceWhileRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const oldPassword = "example-password"
	owner, err := s.SaveUser("", "", store.UserInput{Username: "Owner", Password: oldPassword, Admin: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SaveUser(owner.ID, "", store.UserInput{Username: "Staff", Password: oldPassword, Scopes: []string{"status"}})
	if err != nil {
		t.Fatal(err)
	}
	ownerSession, _, err := s.Login("Owner", oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.Login("Staff", oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	const password = "replacement-password"
	run := func(args, input string, success bool) string {
		t.Helper()
		in, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		w.WriteString(input)
		w.Close()
		var output bytes.Buffer
		err = runMaintenance(strings.Fields(args), path, in, &output)
		if (err == nil) != success {
			t.Fatalf("%s: %v", args, err)
		}
		if strings.Contains(output.String(), password) || strings.Contains(output.String(), oldPassword) {
			t.Fatal("password output")
		}
		return output.String()
	}
	if !strings.Contains(run("user list", "", true), "Staff") {
		t.Fatal("list")
	}
	run("user reset-password Staff --password-stdin", "short\n", false)
	run("user reset-password Staff --password-stdin", password+"\r\n", true)
	if _, ok := s.Session(token); ok {
		t.Fatal("reset did not revoke session")
	}
	if _, ok := s.Session(ownerSession); !ok {
		t.Fatal("unrelated session revoked")
	}
	if _, _, err := s.Login("Staff", oldPassword); err == nil {
		t.Fatal("old password accepted")
	}
	token, u, err := s.Login("Staff", password)
	if err != nil || u.Admin || !u.Allows("status") {
		t.Fatal("lost scope or incorrect password")
	}
	run("user delete Staff", "cancel\n", false)
	run("user delete Staff", "Staff\n", true)
	if _, ok := s.Session(token); ok || len(s.Users()) != 1 {
		t.Fatal("deleted account still active")
	}
	run("user delete Owner --yes", "", false)
	if _, ok := s.Session(ownerSession); !ok {
		t.Fatal("lost last admin")
	}
	for range store.LoginFailureLimit {
		if _, err := s.RecordLoginFailure("127.0.0.1", "test", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(run("security list", "", true), "127.0.0.1") {
		t.Fatal("security list")
	}
	run("security unban 127.0.0.1", "", true)
	if until, err := s.LoginBlockedUntil("127.0.0.1"); err != nil || !until.IsZero() {
		t.Fatal("unban failed")
	}
}

func TestMaintenanceNeverCreatesDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.sqlite")
	if err := runMaintenance([]string{"user", "list"}, path, os.Stdin, os.Stdout); err == nil {
		t.Fatal("accepted missing database")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created unexpected database")
	}
}
