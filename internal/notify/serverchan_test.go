package notify

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMaxSend(t *testing.T) {
	for _, key := range []string{"SCTlegacy", "sctp123told", "scx-11-bad", "scx-123.example-" + strings.Repeat("a", 24)} {
		if ValidateSendKey(key) == nil {
			t.Error("invalid key accepted")
		}
	}
	key := "scx-123-" + strings.Repeat("Ab9", 8)
	prev := client.Transport
	t.Cleanup(func() { client.Transport = prev })
	for _, tc := range []struct {
		status int
		reply  string
		valid  bool
	}{
		{200, `{"pushid":"401","message_id":"401"}`, true},
		{200, `{"code":0}`, false},
		{200, `{"pushid":"1","message_id":"2"}`, false},
		{401, key, false}, {429, "", false}, {500, "", false},
	} {
		client.Transport = mockTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "POST" || r.URL.String() != "https://123.max.ft07.com/v1/send" || r.Header.Get("Authorization") != "Bearer "+key {
				t.Fatal("wrong Max request")
			}
			body, _ := io.ReadAll(r.Body)
			var payload struct{ Title, Desp string }
			if json.Unmarshal(body, &payload) != nil || strings.Contains(string(body), key) || utf8.RuneCountInString(payload.Title) != 100 || len(payload.Desp) > 32768 || !utf8.ValidString(payload.Desp) {
				t.Fatal("invalid payload")
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
		})
		err := SendServerChan(t.Context(), key, strings.Repeat("标", 120), strings.Repeat("文", 20000))
		if (err == nil) != tc.valid || err != nil && strings.Contains(err.Error(), key) {
			t.Fatalf("unexpected result for status %d", tc.status)
		}
	}
}
