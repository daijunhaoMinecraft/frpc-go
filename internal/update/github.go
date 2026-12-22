package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"frpc-go/internal/model"
)

const (
	repository  = "daijunhaoMinecraft/frpc-go"
	latestURL   = "https://api.github.com/repos/" + repository + "/releases/latest"
	downloads   = "https://github.com/" + repository + "/releases/download/"
	maxDownload = 128 << 20
)

var stable = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// 发布脚本仅将 X.Y.Z 标记为正式版。同一版本的正式版高于 alpha、beta 和 rc。
func newer(current, next string) bool {
	base, _, pre := strings.Cut(current, "-")
	if !stable.MatchString(base) || !stable.MatchString(next) {
		return false
	}
	a, b := strings.Split(base, "."), strings.Split(next, ".")
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return len(b[i]) > len(a[i])
		}
		if a[i] != b[i] {
			return b[i] > a[i]
		}
	}
	return pre
}

func packageName(version, platform, arch string) string {
	if arch == "arm" {
		arch = "armv7"
	}
	ext := ".tar.gz"
	if platform == "windows" {
		ext = ".zip"
	}
	return "frpc-go-v" + version + "-" + platform + "-" + arch + ext
}

type release struct {
	version, notes, name, digest string
}

func (r release) url(file string) string { return downloads + "v" + r.version + "/" + file }

func httpClient() *http.Client {
	return &http.Client{
		Timeout: 4 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || req.URL.Scheme != "https" || req.URL.User != nil {
				return errors.New("下载重定向无效")
			}
			return nil
		},
	}
}

func fetch(ctx context.Context, client *http.Client, url string, out io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return errors.New("下载地址无效")
	}
	req.Header.Set("User-Agent", "frpc-go-updater")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("无法连接下载服务，请检查网络或下载源")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("请求失败（HTTP %d）", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return errors.New("响应超过大小限制")
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("读取响应失败: %w", err)
	}
	if n > limit {
		return errors.New("响应超过大小限制")
	}
	return nil
}

func latest(ctx context.Context, client *http.Client, current string) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var body bytes.Buffer
	if err := fetch(ctx, client, latestURL, &body, 2<<20); err != nil {
		return release{}, fmt.Errorf("检查 GitHub 版本失败: %w", err)
	}
	var data struct {
		Tag               string `json:"tag_name"`
		Body              string `json:"body"`
		Draft, Prerelease bool
		Assets            []struct{ Name, Digest string }
	}
	if json.Unmarshal(body.Bytes(), &data) != nil || data.Draft || data.Prerelease || !strings.HasPrefix(data.Tag, "v") || !stable.MatchString(data.Tag[1:]) {
		return release{}, errors.New("GitHub 未返回有效的正式版本")
	}
	r := release{version: data.Tag[1:]}
	if !newer(current, r.version) {
		return r, nil
	}
	r.notes = data.Body
	name := packageName(r.version, runtime.GOOS, runtime.GOARCH)
	for _, asset := range data.Assets {
		if asset.Name == name {
			r.name = name
			r.digest = strings.TrimPrefix(asset.Digest, "sha256:")
			return r, nil
		}
	}
	return release{}, fmt.Errorf("此版本缺少 %s，请稍后重试", name)
}

// 发布包可以走镜像，摘要始终来自 GitHub API 或官方 Release 的 SHA256SUMS。
func (r release) download(ctx context.Context, client *http.Client, s model.Settings, file string) error {
	digest := r.digest
	if digest == "" {
		var sums bytes.Buffer
		if err := fetch(ctx, client, r.url("SHA256SUMS"), &sums, 64<<10); err != nil {
			return fmt.Errorf("获取 GitHub 校验清单失败: %w", err)
		}
		for line := range strings.Lines(sums.String()) {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[1] == r.name {
				digest = fields[0]
				break
			}
		}
	}
	expected, err := hex.DecodeString(digest)
	if err != nil || len(expected) != sha256.Size {
		return errors.New("GitHub 缺少有效的 SHA-256 校验值")
	}
	url := r.url(r.name)
	if s.GitHubDownloadMode == "mirror" {
		url = strings.TrimRight(s.GitHubDownloadSource, "/") + "/" + url
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	err = fetch(ctx, client, url, io.MultiWriter(f, hash), maxDownload)
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("下载更新包失败: %w", err)
	}
	if closeErr != nil {
		return closeErr
	}
	if !bytes.Equal(hash.Sum(nil), expected) {
		return errors.New("更新包 SHA-256 校验失败，请更换下载源后重试")
	}
	return nil
}
