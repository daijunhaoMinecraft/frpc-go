package provider

import (
	"errors"
	"fmt"
	"strings"
)

// ValidationError 表示请求参数不合法，对应 HTTP 400。
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// ConflictError 表示当前状态不允许执行该操作，对应 HTTP 409。
type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

// UnauthorizedError 表示尚未登录或凭据已失效，对应 HTTP 401。
type UnauthorizedError struct {
	Message string
}

func (e *UnauthorizedError) Error() string { return e.Message }

// NotFoundError 表示账户、登录请求等资源不存在，对应 HTTP 404。
type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

// RateLimitError 表示上游限流，对应 HTTP 429。
type RateLimitError struct {
	Message string
}

func (e *RateLimitError) Error() string { return e.Message }

// UpstreamError 表示服务商 API 或下载源错误，对应 HTTP 502。
type UpstreamError struct {
	Message string
}

func (e *UpstreamError) Error() string { return e.Message }

// ProvisionError 表示在当前账户和节点上创建远端隧道失败。
// 调用方可以据此换一个账户或节点继续尝试，其他部署错误保持原样返回。
type ProvisionError struct {
	AccountID string
	NodeID    string
	Err       error
}

func (e *ProvisionError) Error() string {
	if e.Err == nil {
		return "创建远端隧道失败"
	}
	return e.Err.Error()
}

func (e *ProvisionError) Unwrap() error { return e.Err }

// TunnelLimitError 表示账户已达到服务商允许的远端隧道数量上限。
// 这属于账号级配额错误，创建调用方应跳过该账号的其余节点并尝试下一个账号。
type TunnelLimitError struct {
	Message string
}

func (e *TunnelLimitError) Error() string { return e.Message }

// NewTunnelLimitError 返回本地预检命中账号级隧道数量上限时的统一错误。
func NewTunnelLimitError(current, limit int) *TunnelLimitError {
	return &TunnelLimitError{
		Message: fmt.Sprintf("当前隧道数 %d / %d，已达到上限，已跳过创建请求", current, limit),
	}
}

// CheckTunnelLimit 按统一策略检查在当前隧道数下再创建一条是否会超过账户上限。
// current 为账户当前隧道数量，limit 为服务商允许的最大隧道数；limit <= 0 表示未提供上限。
func CheckTunnelLimit(current, limit int) error {
	if limit <= 0 || current+1 <= limit {
		return nil
	}
	return NewTunnelLimitError(current, limit)
}

// ClassifyTunnelLimitError 将隧道创建接口返回的额度错误转换为 TunnelLimitError，
// 其他错误保持原样。
func ClassifyTunnelLimitError(err error) error {
	if err == nil {
		return nil
	}
	var limit *TunnelLimitError
	if errors.As(err, &limit) {
		return err
	}
	if IsTunnelLimitMessage(err.Error()) {
		return &TunnelLimitError{Message: err.Error()}
	}
	return err
}

// IsTunnelLimitMessage 判断错误消息是否表示账号的隧道数量达到上限。
func IsTunnelLimitMessage(message string) bool {
	text := strings.TrimSpace(message)
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	hasCount := strings.Contains(text, "隧道数量") || strings.Contains(text, "隧道数") ||
		strings.Contains(text, "条隧道") ||
		strings.Contains(lower, "tunnel count") || strings.Contains(lower, "tunnel limit") ||
		strings.Contains(lower, "tunnel quota") || strings.Contains(lower, "max tunnel") ||
		strings.Contains(lower, "max_tunnel") || strings.Contains(lower, "too many tunnels")
	hasLimit := strings.Contains(text, "上限") || strings.Contains(text, "限制") ||
		strings.Contains(text, "限额") || strings.Contains(text, "配额") ||
		strings.Contains(text, "超出") || strings.Contains(text, "超过") ||
		strings.Contains(text, "达到") || strings.Contains(text, "已达") ||
		strings.Contains(text, "最多") || strings.Contains(text, "最大") ||
		strings.Contains(lower, "limit") || strings.Contains(lower, "quota") ||
		strings.Contains(lower, "maximum") || strings.Contains(lower, "exceed") ||
		strings.Contains(lower, "too many")
	return hasCount && hasLimit
}
