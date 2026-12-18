package loliafrp

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"frpc-go/internal/frpc"
	"frpc-go/internal/provider"
)

func (s *Service) CheckClientRelease(ctx context.Context) (provider.ClientRelease, error) {
	return s.runtime.CheckRelease(ctx)
}

func (s *Service) UpdateClient(ctx context.Context) (provider.ClientRuntime, error) {
	if s.runner.Running() {
		return provider.ClientRuntime{}, &ConflictError{Message: "请先停止正在运行的 frpc 再更新"}
	}
	if _, err := s.runtime.Update(ctx); err != nil {
		return provider.ClientRuntime{}, err
	}
	return s.ClientStatus(), nil
}

func (c *apiClient) getClientRelease(ctx context.Context, goos, goarch string) (frpc.Release, error) {
	assetName := clientAssetName(goos, goarch)
	if assetName == "" {
		return frpc.Release{}, &UpstreamError{Message: fmt.Sprintf("LoliaFrp 当前没有适用于 %s/%s 的客户端", goos, goarch)}
	}
	envelope, err := c.envelopeRequest(ctx, http.MethodGet, "/client/version", nil, nil, "", "", "LoliaFrp 客户端版本查询失败")
	if err != nil {
		return frpc.Release{}, err
	}
	var payload struct {
		Version string `json:"version"`
		Tag     string `json:"tag"`
		Assets  []struct {
			Name string `json:"name"`
			Hash string `json:"hash"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return frpc.Release{}, &UpstreamError{Message: "LoliaFrp 客户端版本信息格式无法解析"}
	}
	tag := strings.TrimSpace(payload.Tag)
	if tag == "" || tag == "." || tag == ".." || strings.ContainsAny(tag, `/\`) {
		return frpc.Release{}, &UpstreamError{Message: "LoliaFrp 客户端版本缺少有效的 Release 标签"}
	}

	var selectedName, selectedHash string
	for _, asset := range payload.Assets {
		if strings.EqualFold(strings.TrimSpace(asset.Name), assetName) {
			selectedName = strings.TrimSpace(asset.Name)
			selectedHash = strings.TrimSpace(asset.Hash)
			break
		}
	}
	if selectedName == "" || strings.ContainsAny(selectedName, `/\`) {
		return frpc.Release{}, &UpstreamError{Message: fmt.Sprintf("LoliaFrp 当前版本没有适用于 %s/%s 的客户端", goos, goarch)}
	}
	version := strings.TrimSpace(payload.Version)
	if version == "" {
		version = strings.TrimPrefix(tag, "v")
	}
	downloadURL := "https://github.com/Lolia-FRP/lolia-frp/releases/download/" +
		url.PathEscape(tag) + "/" + url.PathEscape(selectedName)
	return frpc.Release{
		Version:  version,
		FileName: selectedName,
		URLs:     []string{downloadURL},
		SHA256:   parseSHA256Hash(selectedHash),
	}, nil
}

func parseSHA256Hash(raw string) string {
	value := strings.TrimSpace(raw)
	if prefix, rest, ok := strings.Cut(value, ":"); ok && strings.EqualFold(strings.TrimSpace(prefix), "sha256") {
		value = strings.TrimSpace(rest)
	}
	if len(value) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(value); err != nil {
		return ""
	}
	return strings.ToLower(value)
}

func clientAssetName(goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	switch goos + "/" + goarch {
	case "windows/amd64", "windows/386", "windows/arm64",
		"linux/amd64", "linux/386", "linux/arm", "linux/arm64", "linux/loong64",
		"darwin/amd64", "darwin/arm64",
		"freebsd/amd64", "freebsd/386", "freebsd/arm64",
		"openbsd/amd64", "openbsd/386", "openbsd/arm64",
		"android/arm", "android/arm64":
		return "LoliaFrp_" + goos + "_" + goarch + ext
	default:
		return ""
	}
}

func supportedArch(goos, goarch string) bool {
	return clientAssetName(goos, goarch) != ""
}
