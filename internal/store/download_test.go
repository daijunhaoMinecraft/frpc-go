package store

import (
	"testing"

	"frpc-go/internal/model"
)

func TestGitHubSourceSettings(t *testing.T) {
	data, path := openTestStore(t)
	if s := data.Settings(); s.AutoUpdate || s.GitHubDownloadMode != "direct" || s.GitHubDownloadSource != "https://gh-proxy.com/" {
		t.Fatalf("默认值错误 %+v", s)
	}
	mode := "mirror"
	for _, source := range []string{"", "http://example.com", "https://a:b@host", "https://host?url=", "https://host/#x", "https://host:65536", "https://host:0", "https:///path"} {
		if _, err := data.UpdateSettings(model.UpdateSettingsRequest{GitHubDownloadMode: &mode, GitHubDownloadSource: &source}); err == nil {
			t.Errorf("不应接受 %q", source)
		}
	}
	auto := true
	source := " https://example.org/download/// "
	if _, err := data.UpdateSettings(model.UpdateSettingsRequest{GitHubDownloadMode: &mode, GitHubDownloadSource: &source, AutoUpdate: &auto}); err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if s := next.Settings(); !s.AutoUpdate || s.GitHubDownloadMode != "mirror" || s.GitHubDownloadSource != "https://example.org/download/" {
		t.Fatalf("保存设置后重载失败 %+v", s)
	}
	auto = false
	if s, err := next.UpdateSettings(model.UpdateSettingsRequest{AutoUpdate: &auto}); err != nil || s.AutoUpdate || s.GitHubDownloadMode != "mirror" {
		t.Fatalf("关闭自动更新失败: %+v %v", s, err)
	}
}
