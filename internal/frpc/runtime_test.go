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
)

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
