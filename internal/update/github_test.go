package update

import (
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"frpc-go/internal/model"
)

type transport func(string) string

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(req.URL.String())))}, nil
}

func TestStableRelease(t *testing.T) {
	for _, c := range []struct {
		current, next string
		want          bool
	}{
		{"0.9.9", "0.10.0", true}, {"1.2.3-rc.1", "1.2.3", true}, {"1.2.3", "1.2.3", false},
		{"2.0.0", "1.9.9", false}, {"1.0.0", "2.0.0-beta.1", false}, {"1.0.0", "2.0.0/../x", false},
	} {
		if newer(c.current, c.next) != c.want {
			t.Errorf("%s -> %s", c.current, c.next)
		}
	}
	if packageName("1.0.0", "linux", "arm") != "frpc-go-v1.0.0-linux-armv7.tar.gz" {
		t.Fatal("ARM target mismatch")
	}
	for _, body := range []string{`{"tag_name":"v2.0.0","prerelease":true}`, `{"tag_name":"v2.0.0","draft":true}`, `{"tag_name":"v2.0.0","assets":[]}`, `{}`} {
		client := &http.Client{Transport: transport(func(string) string { return body })}
		if _, err := latest(t.Context(), client, "1.0.0"); err == nil {
			t.Fatal(body)
		}
	}
}

func TestDownloadIntegrity(t *testing.T) {
	r := release{name: "example.zip", version: "1.0.0"}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("valid")))
	settings := model.Settings{GitHubDownloadMode: "mirror", GitHubDownloadSource: "https://gh-proxy.com/"}
	content := "valid"
	client := &http.Client{Transport: transport(func(url string) string {
		switch url {
		case r.url("SHA256SUMS"):
			return sum + "  " + r.name + "\n"
		case settings.GitHubDownloadSource + r.url(r.name):
			return content
		default:
			t.Fatal(url)
			return ""
		}
	})}
	download := func() error { return r.download(t.Context(), client, settings, filepath.Join(t.TempDir(), "update")) }
	if err := download(); err != nil {
		t.Fatal(err)
	}
	content = "tampered"
	if err := download(); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("tampered: %v", err)
	}
	r.digest = sum
	settings = model.Settings{}
	content = "valid"
	if err := download(); err != nil {
		t.Fatal(err)
	}
}

func TestCheckAndConsent(t *testing.T) {
	config := model.Settings{}
	s := New("0.1.0", "", func() model.Settings { return config }, log.New(io.Discard, "", 0))
	s.client.Transport = transport(func(url string) string {
		if url != latestURL {
			t.Fatal(url)
		}
		return fmt.Sprintf(`{"tag_name":"v0.2.0","body":"notes","assets":[{"name":"%s"}]}`, packageName("0.2.0", runtime.GOOS, runtime.GOARCH))
	})
	ctx := t.Context()
	if err := s.execute(ctx, "", true); err != nil {
		t.Fatal(err)
	}
	if state := s.Status(); !state.Available || state.AutoUpdate || state.Notes != "notes" || state.Phase != "idle" {
		t.Fatal(state)
	}
	if err := s.Request("0.3.0"); err == nil {
		t.Fatal("unexpected version accepted")
	}
	config.AutoUpdate = true
	if err := s.execute(ctx, "", false); err != nil {
		t.Fatal("manual check installed without consent")
	}
	if err := s.execute(ctx, "", true); err == nil || s.Status().Phase != "installing" {
		t.Fatal("expected automatic install to reject test executable")
	}
}

func TestSingleJob(t *testing.T) {
	s := New("0.1.0", "", func() model.Settings { return model.Settings{} }, log.Default())
	if s.Request("") != nil || s.Request("") == nil {
		t.Fatal("concurrent check accepted")
	}
}
