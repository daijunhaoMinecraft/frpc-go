package sakurafrp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"frpc-go/internal/frpc"
	"frpc-go/internal/provider"
)

func (s *Service) request(ctx context.Context, method, route, token string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+route, body)
	if err != nil {
		return &provider.UpstreamError{Message: "无法创建 SakuraFrp API 请求"}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := s.http.Do(req)
	if err != nil {
		return &provider.UpstreamError{Message: "连接 SakuraFrp API 失败"}
	}
	defer response.Body.Close()
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(data) > limit {
		return &provider.UpstreamError{Message: "读取 SakuraFrp API 响应失败"}
	}
	var failure struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	_ = json.Unmarshal(data, &failure)
	if response.StatusCode < 200 || response.StatusCode >= 300 || failure.Code >= 400 {
		return apiError(response.StatusCode, failure.Code, failure.Msg, token)
	}
	if err := json.Unmarshal(data, output); err != nil {
		return &provider.UpstreamError{Message: "无法解析 SakuraFrp API 响应"}
	}
	return nil
}

func (s *Service) requestText(ctx context.Context, route, token string, input any) (string, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+route, bytes.NewReader(data))
	if err != nil {
		return "", &provider.UpstreamError{Message: "无法创建 SakuraFrp 配置请求"}
	}
	req.Header.Set("Accept", "text/plain, text/toml, application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := s.http.Do(req)
	if err != nil {
		return "", &provider.UpstreamError{Message: "连接 SakuraFrp 配置接口失败"}
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil || len(body) == 0 {
		return "", &provider.UpstreamError{Message: "读取 SakuraFrp 配置失败"}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", apiError(response.StatusCode, 0, strings.TrimSpace(string(body)), token)
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var envelope struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				Config string `json:"config"`
			} `json:"data"`
			Config string `json:"config"`
		}
		if json.Unmarshal(trimmed, &envelope) == nil {
			if envelope.Code >= 400 {
				return "", apiError(response.StatusCode, envelope.Code, envelope.Msg, token)
			}
			if envelope.Data.Config != "" {
				return envelope.Data.Config, nil
			}
			if envelope.Config != "" {
				return envelope.Config, nil
			}
		}
	}
	return string(body), nil
}

func apiError(status, code int, message, token string) error {
	if message == "" {
		message = fmt.Sprintf("SakuraFrp API 请求失败（HTTP %d）", status)
	} else if token != "" {
		message = strings.ReplaceAll(message, token, "[已隐藏]")
	}
	switch {
	case status == 401 || code == 401:
		return &provider.UnauthorizedError{Message: "SakuraFrp 访问密钥无效或已过期"}
	case status == 429 || code == 429:
		return &provider.RateLimitError{Message: message}
	case status == 400 || code == 400 || status == 403 || code == 403:
		return &provider.ValidationError{Message: message}
	case status == 409 || code == 409:
		return &provider.ConflictError{Message: message}
	default:
		return &provider.UpstreamError{Message: message}
	}
}

func (s *Service) getRelease(ctx context.Context, goos, arch string) (frpc.Release, error) {
	var manifest struct {
		Frpc struct {
			Version string `json:"ver"`
			Archs   map[string]struct {
				URL  string `json:"url"`
				Hash string `json:"hash"`
				Size int64  `json:"size"`
			} `json:"archs"`
		} `json:"frpc"`
	}
	if err := s.request(ctx, http.MethodGet, "/system/clients?download=true", "", nil, &manifest); err != nil {
		return frpc.Release{}, err
	}
	key := platformKey(goos, arch)
	asset, ok := manifest.Frpc.Archs[key]
	if !ok || asset.URL == "" || asset.Size <= 0 || len(asset.Hash) != 32 || manifest.Frpc.Version == "" {
		return frpc.Release{}, &provider.UpstreamError{Message: "SakuraFrp 下载清单缺少当前平台的 frpc 文件信息"}
	}
	file := path.Base(asset.URL)
	if !strings.HasPrefix(file, "frpc_"+key) {
		return frpc.Release{}, &provider.UpstreamError{Message: "SakuraFrp 下载清单未返回 frpc 核心文件"}
	}
	return frpc.Release{Version: manifest.Frpc.Version, FileName: file, URLs: []string{asset.URL}, MD5: asset.Hash, Size: asset.Size}, nil
}

func platformKey(goos, arch string) string {
	switch goos + "/" + arch {
	case "windows/amd64", "windows/386", "windows/arm64", "darwin/amd64", "darwin/arm64",
		"linux/amd64", "linux/386", "linux/arm64", "linux/mips", "linux/mipsle", "linux/mips64",
		"linux/mips64le", "linux/riscv64", "linux/loong64", "freebsd/amd64", "freebsd/386":
		return goos + "_" + arch
	case "linux/arm":
		return "linux_armv7"
	}
	return ""
}
