package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	maxKey = regexp.MustCompile(`^scx-([1-9][0-9]{0,19})-(.+)$`)
	sc3Key = regexp.MustCompile(`^sctp([0-9]{1,20})t(.+)$`)
	client = &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

func ValidateSendKey(key string) error {
	_, err := resolveURL(key)
	return err
}

func resolveURL(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 2048 || strings.ContainsFunc(key, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return "", errors.New("请输入有效的 Server 酱 SendKey")
	}
	path := url.PathEscape(key) + ".send"
	switch {
	case strings.HasPrefix(key, "scx-"):
		match := maxKey.FindStringSubmatch(key)
		if match == nil {
			return "", errors.New("Server 酱 Max 的 SendKey 格式应为 scx-UID-Token")
		}
		return "https://" + match[1] + ".max.ft07.com/" + path, nil
	case strings.HasPrefix(key, "sctp"):
		match := sc3Key.FindStringSubmatch(key)
		if match == nil {
			return "", errors.New("Server 酱³ 的 SendKey 格式应为 sctpUIDtToken")
		}
		return "https://" + match[1] + ".push.ft07.com/send/" + path, nil
	default:
		return "https://sctapi.ftqq.com/" + path, nil
	}
}

// SendServerChan 通过 Server 酱发送一条消息，按 SendKey 前缀选择 Turbo/³/Max 接口。
func SendServerChan(ctx context.Context, key, title, description string) error {
	endpoint, err := resolveURL(key)
	if err != nil {
		return err
	}
	title = strings.Join(strings.Fields(title), " ")
	data, err := json.Marshal(map[string]string{"title": title, "desp": description})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return errors.New("无法构建 Server 酱请求")
	}
	request.Header.Set("Content-Type", "application/json;charset=utf-8")
	response, err := client.Do(request)
	if err != nil {
		return errors.New("无法连接 Server 酱")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("Server 酱返回 HTTP %d", response.StatusCode)
	}
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit {
		return errors.New("无法读取 Server 酱响应")
	}
	var result struct {
		Code  *int `json:"code"`
		Errno *int `json:"errno"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Code == nil && result.Errno == nil {
		return errors.New("Server 酱返回了无法识别的结果")
	}
	for _, code := range []*int{result.Code, result.Errno} {
		if code != nil && *code != 0 {
			return fmt.Errorf("Server 酱拒绝推送（错误码 %d）", *code)
		}
	}
	return nil
}
