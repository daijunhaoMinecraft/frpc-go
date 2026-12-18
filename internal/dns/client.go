package dns

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"frpc-go/internal/cloudflare"
	"frpc-go/internal/provider"
)

type zone = cloudflare.Zone

type record struct {
	ID, Name, Type, Content, Comment string
	Proxied                          bool
	Conflict                         bool
}

type adapter interface {
	zones(context.Context) ([]zone, error)
	records(context.Context, zone, string) ([]record, error)
	all(context.Context, zone) ([]record, error)
	write(context.Context, zone, record) error
	delete(context.Context, zone, record) error
}

type client struct {
	kind, id, secret string
	http             *http.Client
}

var transport = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func canonicalName(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

func relativeName(hostname, zoneName string) string {
	if hostname == zoneName {
		return "@"
	}
	return strings.TrimSuffix(hostname, "."+zoneName)
}

func sha256Hex(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func hmacSHA256(key []byte, message string) []byte {
	hash := hmac.New(sha256.New, key)
	hash.Write([]byte(message))
	return hash.Sum(nil)
}

// 只转发状态码，云 API 的错误正文可能包含签名原文和账号信息。
func (c client) do(req *http.Request, output any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return &provider.UpstreamError{Message: "无法连接 DNS 服务商，请稍后重试"}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &provider.UnauthorizedError{Message: "请检查 DNS 服务商凭据、授权范围和系统时间"}
	case http.StatusTooManyRequests:
		return &provider.RateLimitError{Message: "DNS 服务商请求过多，请稍后重试"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &provider.UpstreamError{Message: fmt.Sprintf("DNS 服务商拒绝请求（HTTP %d）", resp.StatusCode)}
	}
	if output == nil {
		return nil
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, output) != nil || strings.TrimSpace(string(data)) == "null" {
		return &provider.UpstreamError{Message: "DNS 服务商返回了无效数据"}
	}
	return nil
}
