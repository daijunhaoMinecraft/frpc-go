package loliafrp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

func TestClientReleaseUsesSHA256(t *testing.T) {
	assetName := clientAssetName(runtime.GOOS, runtime.GOARCH)
	if assetName == "" {
		t.Skipf("当前平台 %s/%s 没有测试构建", runtime.GOOS, runtime.GOARCH)
	}
	hash := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/client/version" {
			http.NotFound(w, r)
			return
		}
		writeTestJSON(t, w, http.StatusOK, testEnvelope(map[string]any{
			"version": "LoliaFRP-CLI 0.71.4",
			"tag":     "v0.71.4",
			"assets": []map[string]any{
				{"name": "LoliaFrp_other_arch.tar.gz", "hash": ""},
				{"name": assetName, "hash": "sha256:" + hash},
			},
		}))
	}))
	defer server.Close()

	service, _ := newTestService(t, server.URL, "", "")
	release, err := service.client.getClientRelease(context.Background(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatalf("解析客户端发布信息失败: %v", err)
	}
	if release.Version != "LoliaFRP-CLI 0.71.4" || release.FileName != assetName || release.SHA256 != hash {
		t.Fatalf("Release = %+v", release)
	}
	wantURL := "https://github.com/Lolia-FRP/lolia-frp/releases/download/v0.71.4/" + assetName
	if len(release.URLs) != 1 || release.URLs[0] != wantURL {
		t.Fatalf("下载地址 = %v, want %s", release.URLs, wantURL)
	}
	checked, err := service.CheckClientRelease(context.Background())
	if err != nil {
		t.Fatalf("CheckClientRelease 失败: %v", err)
	}
	if checked.LatestVersion != "LoliaFRP-CLI 0.71.4" || checked.FileName != assetName {
		t.Fatalf("CheckClientRelease = %+v", checked)
	}
	if checked.UpdateAvailable || checked.Installed {
		t.Fatalf("未安装时不应提示更新: %+v", checked)
	}
}

func TestClientAssetNameAndHashParsing(t *testing.T) {
	cases := map[string]string{
		"windows/amd64": "LoliaFrp_windows_amd64.zip",
		"linux/arm64":   "LoliaFrp_linux_arm64.tar.gz",
		"darwin/arm64":  "LoliaFrp_darwin_arm64.tar.gz",
		"plan9/amd64":   "",
	}
	for platform, want := range cases {
		parts := strings.SplitN(platform, "/", 2)
		if got := clientAssetName(parts[0], parts[1]); got != want {
			t.Errorf("clientAssetName(%s) = %q, want %q", platform, got, want)
		}
	}
	hash := strings.Repeat("b", 64)
	if got := parseSHA256Hash("sha256:" + hash); got != hash {
		t.Errorf("parseSHA256Hash sha256: 前缀 = %q", got)
	}
	if got := parseSHA256Hash(strings.ToUpper(hash)); got != hash {
		t.Errorf("parseSHA256Hash 裸哈希 = %q", got)
	}
	if got := parseSHA256Hash("not-a-hash"); got != "" {
		t.Errorf("非法哈希应返回空: %q", got)
	}
}
