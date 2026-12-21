package frpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"frpc-go/internal/model"
)

func TestGitHubSourceUsedForLookupAndInstall(t *testing.T) {
	const asset = "https://github.com/Lolia-FRP/lolia-frp/releases/download/v0.71.4/LoliaFrp_windows_amd64.zip"
	payload := []byte("test runtime")
	hash := sha256.Sum256(payload)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/cache/"+asset {
			t.Errorf("下载地址 = %s", r.RequestURI)
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	original := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = original }()
	release := Release{Version: "v1", FileName: "test-binary", SHA256: hex.EncodeToString(hash[:]),
		URLs: []string{asset, "https://notgithub.com/file", "https://github.com.example.org/file", "https://cdn.example.com/https://github.com/file"}}
	settings := model.Settings{GitHubDownloadMode: "direct", GitHubDownloadSource: server.URL + "/cache/"}
	resolve := WithDownloadSettings(func(context.Context, string, string) (Release, error) { return release, nil }, func() model.Settings { return settings })
	runtime := NewRuntime(t.TempDir(), "test", true, resolve, log.New(io.Discard, "", 0))
	direct, err := runtime.CheckRelease(t.Context())
	if err != nil || direct.URLs[0] != asset {
		t.Fatalf("默认直连失败 %+v %v", direct, err)
	}
	settings.GitHubDownloadMode = "mirror"
	mirrored, err := runtime.CheckRelease(t.Context())
	if err != nil || mirrored.URLs[0] != server.URL+"/cache/"+asset || release.URLs[0] != asset {
		t.Fatalf("下载源未正确拼接或修改了原始列表 %+v %v", mirrored, err)
	}
	for i := 1; i < len(release.URLs); i++ {
		if mirrored.URLs[i] != release.URLs[i] {
			t.Fatalf("不应重写 %q", release.URLs[i])
		}
	}
	installed, err := runtime.Install(t.Context())
	if err != nil || !installed.Installed || installed.DownloadURL != mirrored.URLs[0] {
		t.Fatalf("安装清单来源错误 %+v %v", installed, err)
	}
}

func TestDownloadOneVerifiesSHA256(t *testing.T) {
	payload := []byte("lolia-frp-client-payload")
	sum := sha256.Sum256(payload)
	expected := hex.EncodeToString(sum[:])
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	previousTransport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = previousTransport }()

	runtime := NewRuntime(t.TempDir(), "test", true, nil, log.New(io.Discard, "", 0))
	for _, hash := range []string{expected, "sha256:" + expected} {
		path, err := runtime.downloadOne(context.Background(), server.URL, Release{SHA256: hash})
		if err != nil {
			t.Fatalf("校验通过的 SHA256 下载失败: %v", err)
		}
		_ = os.Remove(path)
	}
	if _, err := runtime.downloadOne(context.Background(), server.URL, Release{SHA256: strings.Repeat("0", 64)}); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("SHA256 不匹配应返回校验失败，实际 %v", err)
	}
}
