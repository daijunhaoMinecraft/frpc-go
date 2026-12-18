package loliafrp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxAPIResponse = 4 << 20

type apiClient struct {
	baseURL      string
	userAgent    string
	http         *http.Client
	logger       *log.Logger
	loopbackBase bool
}

type oauthError struct {
	StatusCode  int
	Code        string
	Description string
	Interval    int
}

func (e *oauthError) Error() string {
	message := strings.TrimSpace(e.Description)
	if message == "" {
		message = strings.TrimSpace(e.Code)
	}
	if message == "" {
		message = fmt.Sprintf("OAuth2 请求失败（HTTP %d）", e.StatusCode)
	}
	return message
}

func newAPIClient(baseURL, userAgent string, logger *log.Logger) *apiClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	client := &apiClient{
		baseURL:   baseURL,
		userAgent: userAgent,
		http: &http.Client{
			Timeout: 25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger: logger,
	}
	if parsed, err := url.Parse(baseURL); err == nil {
		host := parsed.Hostname()
		client.loopbackBase = parsed.Scheme == "http" &&
			(host == "localhost" || host == "127.0.0.1" || host == "::1")
	}
	return client
}

func (c *apiClient) send(ctx context.Context, method, route string, query url.Values, payload []byte, contentType, bearer, userAgent string) (int, http.Header, []byte, error) {
	endpoint := c.baseURL + route
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, nil, &UpstreamError{Message: "无法创建 LoliaFrp API 请求"}
	}
	request.Header.Set("Accept", "application/json")
	if value := strings.TrimSpace(userAgent); value != "" {
		request.Header.Set("User-Agent", value)
	} else {
		request.Header.Set("User-Agent", c.userAgent)
	}
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	if payload != nil {
		if strings.TrimSpace(contentType) == "" {
			contentType = "application/json"
		}
		request.Header.Set("Content-Type", contentType)
	}

	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, nil, ctx.Err()
		}
		return 0, nil, nil, &UpstreamError{Message: "连接 LoliaFrp API 失败"}
	}
	defer response.Body.Close()
	data, err := readLimited(response.Body, maxAPIResponse)
	if err != nil {
		return 0, nil, nil, &UpstreamError{Message: "读取 LoliaFrp API 响应失败"}
	}
	return response.StatusCode, response.Header.Clone(), data, nil
}

func (c *apiClient) envelopeRequest(ctx context.Context, method, route string, query url.Values, payload any, bearer, userAgent, fallback string) (apiEnvelope, error) {
	var body []byte
	if payload != nil {
		var err error
		switch value := payload.(type) {
		case []byte:
			body = value
		default:
			body, err = json.Marshal(payload)
			if err != nil {
				return apiEnvelope{}, err
			}
		}
	}
	status, _, data, err := c.send(ctx, method, route, query, body, "application/json", bearer, userAgent)
	if err != nil {
		return apiEnvelope{}, err
	}
	return decodeEnvelope(status, data, fallback)
}

func decodeEnvelope(status int, data []byte, fallback string) (apiEnvelope, error) {
	var envelope apiEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		if status >= 200 && status < 300 {
			return apiEnvelope{}, &UpstreamError{Message: "LoliaFrp 返回了无法解析的响应"}
		}
		return apiEnvelope{}, apiStatusError(status, fallback, nil)
	}
	if status >= 200 && status < 300 && (envelope.Code == 0 || envelope.Code < 400) {
		return envelope, nil
	}
	effective := status
	if status >= 200 && status < 300 {
		effective = envelope.Code
	}
	message := strings.TrimSpace(envelope.Msg)
	if message == "" {
		message = fallback
	}
	message = appendScopeDetails(message, envelope.Data)
	return apiEnvelope{}, apiStatusError(effective, message, &envelope)
}

func appendScopeDetails(message string, data json.RawMessage) string {
	if len(bytes.TrimSpace(data)) == 0 {
		return message
	}
	var details struct {
		RequiredScopes []string `json:"required_scopes"`
		GrantedScopes  string   `json:"granted_scopes"`
	}
	if json.Unmarshal(data, &details) != nil {
		return message
	}
	if len(details.RequiredScopes) == 0 && strings.TrimSpace(details.GrantedScopes) == "" {
		return message
	}
	parts := make([]string, 0, 2)
	if len(details.RequiredScopes) > 0 {
		parts = append(parts, "需要权限："+strings.Join(details.RequiredScopes, "、"))
	}
	if granted := strings.TrimSpace(details.GrantedScopes); granted != "" {
		parts = append(parts, "已授权："+granted)
	}
	if len(parts) == 0 {
		return message
	}
	return message + "（" + strings.Join(parts, "；") + "）"
}

func apiStatusError(status int, message string, envelope *apiEnvelope) error {
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("LoliaFrp API 返回 HTTP %d", status)
	}
	switch status {
	case http.StatusUnauthorized:
		return &UnauthorizedError{Message: message}
	case http.StatusForbidden:
		return &ValidationError{Message: message}
	case http.StatusNotFound:
		return &NotFoundError{Message: message}
	case http.StatusConflict:
		return &ConflictError{Message: message}
	case http.StatusTooManyRequests:
		return &RateLimitError{Message: message}
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return &ValidationError{Message: message}
	default:
		if envelope != nil && envelope.Code >= 400 && envelope.Code < 500 {
			return apiStatusError(envelope.Code, message, nil)
		}
		return &UpstreamError{Message: message}
	}
}

func (c *apiClient) deviceCode(ctx context.Context, clientID, clientSecret, scope string) (deviceCodeResponse, error) {
	form := url.Values{"client_id": {clientID}, "scope": {scope}}
	if strings.TrimSpace(clientSecret) != "" {
		form.Set("client_secret", clientSecret)
	}
	status, _, data, err := c.send(ctx, http.MethodPost, "/oauth2/device/code", nil, []byte(form.Encode()), "application/x-www-form-urlencoded", "", "")
	if err != nil {
		return deviceCodeResponse{}, err
	}
	if status == http.StatusOK {
		var response deviceCodeResponse
		if err := json.Unmarshal(data, &response); err != nil {
			return deviceCodeResponse{}, &UpstreamError{Message: "LoliaFrp 设备授权响应格式无法解析"}
		}
		return response, nil
	}
	return deviceCodeResponse{}, parseOAuthError(status, data)
}

func (c *apiClient) pollDeviceToken(ctx context.Context, clientID, clientSecret, deviceCode string) (tokenResponse, error) {
	form := url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"client_id":   {clientID},
		"device_code": {deviceCode},
	}
	if strings.TrimSpace(clientSecret) != "" {
		form.Set("client_secret", clientSecret)
	}
	return c.tokenRequest(ctx, form)
}

func (c *apiClient) refreshToken(ctx context.Context, clientID, clientSecret, refreshToken string) (tokenResponse, error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {clientID},
		"refresh_token": {refreshToken},
	}
	if strings.TrimSpace(clientSecret) != "" {
		form.Set("client_secret", clientSecret)
	}
	return c.tokenRequest(ctx, form)
}

func (c *apiClient) tokenRequest(ctx context.Context, form url.Values) (tokenResponse, error) {
	status, _, data, err := c.send(ctx, http.MethodPost, "/oauth2/token", nil, []byte(form.Encode()), "application/x-www-form-urlencoded", "", "")
	if err != nil {
		return tokenResponse{}, err
	}
	if status == http.StatusOK {
		var response tokenResponse
		if err := json.Unmarshal(data, &response); err != nil {
			return tokenResponse{}, &UpstreamError{Message: "LoliaFrp 授权响应格式无法解析"}
		}
		if strings.TrimSpace(response.AccessToken) == "" {
			return tokenResponse{}, &UpstreamError{Message: "LoliaFrp 授权响应缺少访问令牌"}
		}
		return response, nil
	}
	return tokenResponse{}, parseOAuthError(status, data)
}

func parseOAuthError(status int, data []byte) error {
	var payload oauthErrorPayload
	_ = json.Unmarshal(data, &payload)
	code := strings.TrimSpace(payload.Error)
	if code == "" && status == http.StatusTooManyRequests {
		return &RateLimitError{Message: "LoliaFrp OAuth 请求过于频繁，请稍后重试"}
	}
	if code == "" {
		code = fmt.Sprintf("http_%d", status)
	}
	return &oauthError{
		StatusCode:  status,
		Code:        code,
		Description: strings.TrimSpace(payload.ErrorDescription),
		Interval:    int(payload.Interval),
	}
}

func oauthErrorText(prefix string, err *oauthError) string {
	description := strings.TrimSpace(err.Description)
	code := strings.TrimSpace(err.Code)
	switch {
	case description != "" && code != "" && !strings.EqualFold(description, code):
		return fmt.Sprintf("%s：%s（%s）", prefix, description, code)
	case description != "":
		return prefix + "：" + description
	case code != "":
		return prefix + "：" + code
	default:
		return prefix
	}
}

func providerErrorFromOAuth(err *oauthError, prefix string) error {
	if err.StatusCode == http.StatusTooManyRequests {
		return &RateLimitError{Message: "LoliaFrp OAuth 授权请求过于频繁，请稍后重试"}
	}
	switch err.Code {
	case "invalid_request", "invalid_scope", "invalid_client", "unauthorized_client", "access_denied":
		return &ValidationError{Message: oauthErrorText(prefix, err)}
	case "server_error", "temporarily_unavailable":
		return &UpstreamError{Message: oauthErrorText(prefix, err)}
	default:
		if err.StatusCode >= 500 {
			return &UpstreamError{Message: oauthErrorText(prefix, err)}
		}
		return &ValidationError{Message: oauthErrorText(prefix, err)}
	}
}

func (c *apiClient) getTunnelConfigByToken(ctx context.Context, token string, ids []string, userAgent string) (apiEnvelope, error) {
	query := url.Values{
		"token": {token},
		"id":    {strings.Join(ids, ",")},
	}
	return c.envelopeRequest(ctx, http.MethodGet, "/tunnel/frpc/config", query, nil, "", userAgent, "LoliaFrp 生成 frpc 配置失败")
}

func decodeBase64Config(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", &UpstreamError{Message: "LoliaFrp 未返回 frpc 配置"}
	}
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastError error
	for _, encoding := range encodings {
		decoded, err := encoding.DecodeString(value)
		if err != nil {
			lastError = err
			continue
		}
		text := string(decoded)
		if strings.TrimSpace(text) == "" {
			return "", &UpstreamError{Message: "LoliaFrp 返回的 frpc 配置为空"}
		}
		return text, nil
	}
	if lastError != nil {
		return "", &UpstreamError{Message: "LoliaFrp 返回的 frpc 配置不是有效的 Base64"}
	}
	return "", &UpstreamError{Message: "LoliaFrp 返回的 frpc 配置无法解码"}
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(payload)) > limit {
		return nil, fmt.Errorf("响应超过 %d 字节限制", limit)
	}
	return payload, nil
}

func validNodeHost(host string) bool {
	host = strings.TrimSpace(host)
	if net.ParseIP(host) != nil {
		return true
	}
	if host == "" {
		return false
	}
	return strings.IndexFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.')
	}) < 0
}

func validPort(raw string) string {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return ""
	}
	return strconv.Itoa(port)
}

func isUnauthorized(err error) bool {
	var unauthorized *UnauthorizedError
	return errors.As(err, &unauthorized)
}
