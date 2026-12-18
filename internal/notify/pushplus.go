package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	pushPlusEndpoint = "https://www.pushplus.plus/send"
	// PushPlus 标题最长 100 个字符，超出会被接口拒绝。
	pushPlusMaxTitleRunes = 100
)

// validatePushPlusToken 校验 PushPlus 的 token。token 由 PushPlus 控制台生成，
// 这里只做长度与可见字符检查，具体有效性由推送接口返回。
func validatePushPlusToken(token string) error {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 512 || strings.ContainsFunc(token, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return errors.New("请输入有效的 PushPlus Token")
	}
	return nil
}

// SendPushPlus 通过 PushPlus（推送加）发送一条纯文本消息。
func SendPushPlus(ctx context.Context, token, title, description string) error {
	token = strings.TrimSpace(token)
	if err := validatePushPlusToken(token); err != nil {
		return err
	}

	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		title = "frpc-go 通知"
	}
	if utf8.RuneCountInString(title) > pushPlusMaxTitleRunes {
		title = string([]rune(title)[:pushPlusMaxTitleRunes])
	}

	data, err := json.Marshal(map[string]string{
		"token":    token,
		"title":    title,
		"content":  description,
		"template": "txt",
	})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, pushPlusEndpoint, bytes.NewReader(data))
	if err != nil {
		return errors.New("无法构建 PushPlus 请求")
	}
	request.Header.Set("Content-Type", "application/json;charset=utf-8")
	request.Header.Set("User-Agent", "frpc-go/0.1 (PushPlus client)")
	response, err := client.Do(request)
	if err != nil {
		return errors.New("无法连接 PushPlus")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("PushPlus 返回 HTTP %d", response.StatusCode)
	}

	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit {
		return errors.New("无法读取 PushPlus 响应")
	}
	var result struct {
		Code *int   `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.Code == nil {
		return errors.New("PushPlus 返回了无法识别的结果")
	}
	if *result.Code != 200 {
		message := strings.TrimSpace(result.Msg)
		if message == "" {
			return fmt.Errorf("PushPlus 拒绝推送（错误码 %d）", *result.Code)
		}
		return fmt.Errorf("PushPlus 拒绝推送：%s（错误码 %d）", message, *result.Code)
	}
	return nil
}
