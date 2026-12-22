package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	maxKey = regexp.MustCompile(`^scx-([1-9][0-9]{0,19})-[A-Za-z0-9]{24}$`)
	client = &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
)

func ValidateSendKey(key string) error {
	if !maxKey.MatchString(strings.TrimSpace(key)) {
		return errors.New("请替换为 Server 酱 Max SendKey，格式为 scx-数字UID-24位字母或数字")
	}
	return nil
}

// https://doc.max.ft07.com/api/send.md
func SendServerChan(ctx context.Context, key, title, description string) error {
	key = strings.TrimSpace(key)
	if err := ValidateSendKey(key); err != nil {
		return err
	}
	endpoint := "https://" + maxKey.FindStringSubmatch(key)[1] + ".max.ft07.com/v1/send"
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		title = "frpc-go 通知"
	}
	if utf8.RuneCountInString(title) > 100 {
		title = string([]rune(title)[:100])
	}
	if len(description) > 32<<10 {
		description = strings.ToValidUTF8(description[:32<<10], "")
	}
	data, err := json.Marshal(map[string]string{"title": title, "desp": description})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return errors.New("无法构建 Server 酱 Max 请求")
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json;charset=utf-8")
	response, err := client.Do(request)
	if err != nil {
		return errors.New("无法连接 Server 酱 Max")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case 401, 403:
		return errors.New("Server 酱 Max 拒绝密钥，请核对 SendKey 和账户状态")
	case 429:
		return errors.New("Server 酱 Max 超出推送频率或额度限制，请稍后重试")
	default:
		return fmt.Errorf("Server 酱 Max 返回 HTTP %d", response.StatusCode)
	}
	var result struct {
		PushID    string `json:"pushid"`
		MessageID string `json:"message_id"`
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 65537))
	if err != nil || len(body) > 65536 || json.Unmarshal(body, &result) != nil || result.PushID == "" || result.PushID != result.MessageID {
		return errors.New("Server 酱 Max 未返回有效的推送确认")
	}
	return nil
}
