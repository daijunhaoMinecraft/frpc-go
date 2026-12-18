package loliafrp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"frpc-go/internal/model"
	"frpc-go/internal/provider"
)

const (
	defaultScope        = "user:read tunnel:read tunnel:write traffic:read node:read"
	tokenRefreshSkew    = 5 * time.Minute
	defaultPollInterval = 5 * time.Second
	defaultDeviceTTL    = 15 * time.Minute
)

type deviceChallenge struct {
	requestID  string
	deviceCode string
	clientID   string
	expiresAt  time.Time
	interval   time.Duration
	nextPoll   time.Time
}

func (*Service) AuthMethods() []provider.AuthMethod {
	return []provider.AuthMethod{{
		ID:          "device",
		Label:       "OAuth2 设备授权（推荐）",
		Type:        "remote",
		Description: "LoliaFrp 仅允许第三方应用通过 OAuth2 接入。请在 LoliaFrp 面板创建 OAuth2 应用（public 类型即可）并填写 Client ID，或由后端设置 FRPC_LOLIAFRP_CLIENT_ID；confidential 应用可通过 FRPC_LOLIAFRP_CLIENT_SECRET 提供密钥。",
		Fields: []provider.AuthField{{
			Name:        "client_id",
			Label:       "OAuth Client ID",
			Placeholder: "留空时使用 FRPC_LOLIAFRP_CLIENT_ID",
		}},
	}}
}

func (*Service) Capabilities() provider.Capabilities {
	return provider.Capabilities{Nodes: true, NodeOptimization: false, Tunnels: true, Process: true}
}

func (*Service) Login(context.Context, string, map[string]string) (model.Provider, error) {
	return model.Provider{}, &ValidationError{Message: "LoliaFrp 仅支持 OAuth2 设备授权，请使用浏览器完成授权"}
}

func (s *Service) BeginAuth(ctx context.Context, method string, credentials map[string]string) (provider.AuthChallenge, error) {
	if method != "device" {
		return provider.AuthChallenge{}, &ValidationError{Message: "LoliaFrp 当前只支持 OAuth2 设备授权"}
	}
	clientID := strings.TrimSpace(credentials["client_id"])
	if clientID == "" {
		clientID = strings.TrimSpace(s.config.ClientID)
	}
	if clientID == "" {
		return provider.AuthChallenge{}, &ValidationError{Message: "请填写 LoliaFrp OAuth Client ID，或设置环境变量 FRPC_LOLIAFRP_CLIENT_ID"}
	}
	if len(clientID) > 512 {
		return provider.AuthChallenge{}, &ValidationError{Message: "LoliaFrp OAuth Client ID 长度不合法"}
	}

	response, err := s.client.deviceCode(ctx, clientID, s.config.ClientSecret, defaultScope)
	if err != nil {
		if oauthErr := asOAuthError(err); oauthErr != nil {
			return provider.AuthChallenge{}, providerErrorFromOAuth(oauthErr, "创建 LoliaFrp 设备授权失败")
		}
		return provider.AuthChallenge{}, err
	}
	deviceCode := strings.TrimSpace(response.DeviceCode)
	userCode := strings.TrimSpace(response.UserCode)
	verificationURI := strings.TrimSpace(response.VerificationURI)
	verificationComplete := strings.TrimSpace(response.VerificationURIComplete)
	if deviceCode == "" || userCode == "" || verificationURI == "" {
		return provider.AuthChallenge{}, &UpstreamError{Message: "LoliaFrp 设备授权响应缺少必要字段"}
	}
	actionURL := verificationComplete
	if actionURL == "" {
		actionURL = verificationURI
	}
	if err := s.validateAuthURL(actionURL); err != nil {
		return provider.AuthChallenge{}, err
	}
	if verificationComplete != "" {
		if err := s.validateAuthURL(verificationURI); err != nil {
			return provider.AuthChallenge{}, err
		}
	}
	if len(userCode) > 64 {
		return provider.AuthChallenge{}, &UpstreamError{Message: "LoliaFrp 设备授权响应中的用户码不合法"}
	}

	expiresIn := int(response.ExpiresIn)
	if expiresIn <= 0 {
		expiresIn = int(defaultDeviceTTL / time.Second)
	}
	interval := int(response.Interval)
	if interval <= 0 {
		interval = int(defaultPollInterval / time.Second)
	}
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(expiresIn) * time.Second)
	pollInterval := time.Duration(interval) * time.Second

	requestID := rand.Text()
	s.challengesMu.Lock()
	s.cleanupChallengesLocked(now)
	for {
		if _, exists := s.challenges[requestID]; !exists {
			break
		}
		requestID = rand.Text()
	}
	if len(s.challenges) >= 16 {
		s.challengesMu.Unlock()
		return provider.AuthChallenge{}, &ConflictError{Message: "待完成的 LoliaFrp 登录请求过多，请稍后再试"}
	}
	s.challenges[requestID] = &deviceChallenge{
		requestID:  requestID,
		deviceCode: deviceCode,
		clientID:   clientID,
		expiresAt:  expiresAt,
		interval:   pollInterval,
		nextPoll:   now.Add(pollInterval),
	}
	s.challengesMu.Unlock()

	s.logger.Printf("已创建 LoliaFrp 设备授权请求: %s", requestID)
	return provider.AuthChallenge{
		RequestID: requestID,
		ExpiresAt: expiresAt,
		Action: provider.AuthAction{
			Type:    "openUrl",
			URL:     actionURL,
			Message: fmt.Sprintf("请在浏览器中打开授权页面，确认用户码 %s。授权完成后会自动添加账户。", userCode),
		},
	}, nil
}

func (s *Service) PollAuth(ctx context.Context, requestID string) (provider.AuthResult, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return provider.AuthResult{}, &ValidationError{Message: "登录请求 ID 不能为空"}
	}

	s.pollMu.Lock()
	defer s.pollMu.Unlock()

	now := time.Now().UTC()
	s.challengesMu.Lock()
	challenge, ok := s.challenges[requestID]
	if !ok {
		s.challengesMu.Unlock()
		return provider.AuthResult{}, &NotFoundError{Message: "登录请求不存在，请重新发起"}
	}
	if now.After(challenge.expiresAt) {
		delete(s.challenges, requestID)
		s.challengesMu.Unlock()
		return provider.AuthResult{}, &NotFoundError{Message: "登录请求已过期，请重新发起"}
	}
	if now.Before(challenge.nextPoll) {
		expiresAt := challenge.expiresAt
		s.challengesMu.Unlock()
		return provider.AuthResult{
			Status:    provider.AuthStatusPending,
			RequestID: requestID,
			ExpiresAt: expiresAt,
		}, nil
	}
	clientID := challenge.clientID
	deviceCode := challenge.deviceCode
	interval := challenge.interval
	expiresAt := challenge.expiresAt
	s.challengesMu.Unlock()

	tokens, err := s.client.pollDeviceToken(ctx, clientID, s.config.ClientSecret, deviceCode)
	if err != nil {
		if oauthErr := asOAuthError(err); oauthErr != nil {
			switch oauthErr.Code {
			case "authorization_pending":
				s.rescheduleChallenge(requestID, time.Now().UTC().Add(interval), interval)
				return pendingAuthResult(requestID, expiresAt), nil
			case "slow_down":
				nextInterval := interval + 5*time.Second
				if oauthErr.Interval > 0 {
					candidate := time.Duration(oauthErr.Interval) * time.Second
					if candidate > nextInterval {
						nextInterval = candidate
					}
				}
				s.rescheduleChallenge(requestID, time.Now().UTC().Add(nextInterval), nextInterval)
				return pendingAuthResult(requestID, expiresAt), nil
			case "access_denied":
				s.deleteChallenge(requestID)
				return provider.AuthResult{}, &ValidationError{Message: "用户拒绝了 LoliaFrp 授权"}
			case "expired_token":
				s.deleteChallenge(requestID)
				return provider.AuthResult{}, &ValidationError{Message: "LoliaFrp 设备授权已过期，请重新发起"}
			case "invalid_grant":
				s.deleteChallenge(requestID)
				return provider.AuthResult{}, &ValidationError{Message: oauthErrorText("LoliaFrp 设备授权失效，请重新发起", oauthErr)}
			default:
				s.rescheduleChallenge(requestID, time.Now().UTC().Add(interval), interval)
				return provider.AuthResult{}, providerErrorFromOAuth(oauthErr, "LoliaFrp 设备授权轮询失败")
			}
		}
		return provider.AuthResult{}, err
	}

	if !s.challengeExists(requestID) {
		return provider.AuthResult{}, &NotFoundError{Message: "登录请求已取消，请重新发起"}
	}
	account, err := s.completeDeviceLogin(ctx, tokens, clientID)
	s.deleteChallenge(requestID)
	if err != nil {
		return provider.AuthResult{}, err
	}
	s.logger.Printf("LoliaFrp OAuth2 授权成功，已添加账户: %s", account.Name)
	return provider.AuthResult{
		Status:    provider.AuthStatusAuthorized,
		RequestID: requestID,
		ExpiresAt: expiresAt,
		Provider:  &account,
	}, nil
}

func (s *Service) CancelAuth(requestID string) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.deleteChallenge(requestID)
}

func pendingAuthResult(requestID string, expiresAt time.Time) provider.AuthResult {
	return provider.AuthResult{
		Status:    provider.AuthStatusPending,
		RequestID: requestID,
		ExpiresAt: expiresAt,
	}
}

func (s *Service) rescheduleChallenge(requestID string, next time.Time, interval time.Duration) {
	s.challengesMu.Lock()
	defer s.challengesMu.Unlock()
	if challenge, ok := s.challenges[requestID]; ok {
		challenge.nextPoll = next
		challenge.interval = interval
	}
}

func (s *Service) deleteChallenge(requestID string) {
	s.challengesMu.Lock()
	delete(s.challenges, requestID)
	s.challengesMu.Unlock()
}

func (s *Service) challengeExists(requestID string) bool {
	s.challengesMu.Lock()
	defer s.challengesMu.Unlock()
	_, ok := s.challenges[requestID]
	return ok
}

func (s *Service) cleanupChallengesLocked(now time.Time) {
	for requestID, challenge := range s.challenges {
		if now.After(challenge.expiresAt) {
			delete(s.challenges, requestID)
		}
	}
}

func (s *Service) validateAuthURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return &UpstreamError{Message: "LoliaFrp 返回了非预期的授权地址"}
	}
	switch parsed.Scheme {
	case "https":
		return nil
	case "http":
		if s.client.loopbackBase {
			return nil
		}
	}
	return &UpstreamError{Message: "LoliaFrp 返回了非预期的授权地址"}
}

func (s *Service) completeDeviceLogin(ctx context.Context, tokens tokenResponse, clientID string) (model.Provider, error) {
	user, err := s.fetchUserInfoWithToken(ctx, tokens.AccessToken)
	if err != nil {
		return model.Provider{}, err
	}
	if bool(user.IsBanned) {
		return model.Provider{}, &UnauthorizedError{Message: "该 LoliaFrp 账户已被封禁"}
	}
	providerAccount := providerFromUser(user)
	session := accountSession{
		ClientID:     clientID,
		AccessToken:  strings.TrimSpace(tokens.AccessToken),
		RefreshToken: strings.TrimSpace(tokens.RefreshToken),
		Scope:        strings.TrimSpace(tokens.Scope),
	}
	if expiresIn := int(tokens.ExpiresIn); expiresIn > 0 {
		session.TokenExpiresAt = time.Now().UTC().Add(time.Duration(expiresIn) * time.Second)
	}
	credentials, err := json.Marshal(session)
	if err != nil {
		return model.Provider{}, err
	}
	return s.accounts.SaveProviderSession(providerAccount, credentials)
}

func (s *Service) fetchUserInfoWithToken(ctx context.Context, token string) (User, error) {
	envelope, err := s.client.envelopeRequest(ctx, http.MethodGet, "/user/info", nil, nil, token, "", "读取 LoliaFrp 用户信息失败")
	if err != nil {
		return User{}, err
	}
	var user User
	if err := json.Unmarshal(envelope.Data, &user); err != nil {
		return User{}, &UpstreamError{Message: "LoliaFrp 用户信息格式无法解析"}
	}
	if int(user.ID) <= 0 {
		return User{}, &UpstreamError{Message: "LoliaFrp 用户信息缺少账户 ID"}
	}
	return user, nil
}

func (s *Service) getUserInfo(ctx context.Context, providerID string) (User, error) {
	var user User
	if err := s.authorizedJSON(ctx, providerID, http.MethodGet, "/user/info", nil, nil, &user); err != nil {
		return User{}, err
	}
	if int(user.ID) <= 0 {
		return User{}, &UpstreamError{Message: "LoliaFrp 用户信息缺少账户 ID"}
	}
	return user, nil
}

func (s *Service) authorizedJSON(ctx context.Context, providerID, method, route string, query url.Values, payload, output any) error {
	_, token, err := s.ensureAccessToken(ctx, providerID, "")
	if err != nil {
		return err
	}
	failure := "LoliaFrp API 请求失败"
	envelope, err := s.client.envelopeRequest(ctx, method, route, query, payload, token, "", failure)
	if err != nil {
		if !isUnauthorized(err) {
			return err
		}
		_, refreshedToken, refreshErr := s.ensureAccessToken(ctx, providerID, token)
		if refreshErr != nil {
			return refreshErr
		}
		envelope, err = s.client.envelopeRequest(ctx, method, route, query, payload, refreshedToken, "", failure)
		if err != nil {
			return err
		}
	}
	if output == nil || len(envelope.Data) == 0 || strings.TrimSpace(string(envelope.Data)) == "null" {
		return nil
	}
	if err := json.Unmarshal(envelope.Data, output); err != nil {
		return &UpstreamError{Message: "LoliaFrp API 响应格式无法解析"}
	}
	return nil
}

func (s *Service) ensureAccessToken(ctx context.Context, providerID, usedToken string) (accountSession, string, error) {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	session, ok := s.accountByProviderID(providerID)
	if !ok {
		return accountSession{}, "", &NotFoundError{Message: "LoliaFrp 提供商账户不存在，请先重新添加"}
	}
	if usedToken != "" && session.AccessToken != "" && session.AccessToken != usedToken {
		return session, session.AccessToken, nil
	}
	needsRefresh := strings.TrimSpace(session.AccessToken) == "" ||
		(usedToken != "" && session.AccessToken == usedToken) ||
		(!session.TokenExpiresAt.IsZero() && time.Now().UTC().Add(tokenRefreshSkew).After(session.TokenExpiresAt))
	if !needsRefresh {
		return session, session.AccessToken, nil
	}
	if strings.TrimSpace(session.RefreshToken) == "" {
		return session, "", &UnauthorizedError{Message: "LoliaFrp 授权已失效，请重新添加账户"}
	}
	return s.refreshSessionLocked(ctx, providerID, session)
}

func (s *Service) refreshSessionLocked(ctx context.Context, providerID string, session accountSession) (accountSession, string, error) {
	clientID := strings.TrimSpace(session.ClientID)
	if clientID == "" {
		clientID = strings.TrimSpace(s.config.ClientID)
	}
	if clientID == "" {
		return session, "", &UnauthorizedError{Message: "LoliaFrp 授权缺少 OAuth Client ID，请重新添加账户"}
	}
	tokens, err := s.client.refreshToken(ctx, clientID, s.config.ClientSecret, strings.TrimSpace(session.RefreshToken))
	if err != nil {
		if oauthErr := asOAuthError(err); oauthErr != nil {
			switch oauthErr.Code {
			case "invalid_grant", "invalid_client", "unauthorized_client":
				return session, "", &UnauthorizedError{Message: oauthErrorText("LoliaFrp 授权已失效，请重新添加账户", oauthErr)}
			}
			return session, "", providerErrorFromOAuth(oauthErr, "刷新 LoliaFrp 授权失败")
		}
		return session, "", err
	}
	session.ClientID = clientID
	session.AccessToken = strings.TrimSpace(tokens.AccessToken)
	if refreshed := strings.TrimSpace(tokens.RefreshToken); refreshed != "" {
		session.RefreshToken = refreshed
	}
	if scope := strings.TrimSpace(tokens.Scope); scope != "" {
		session.Scope = scope
	}
	if expiresIn := int(tokens.ExpiresIn); expiresIn > 0 {
		session.TokenExpiresAt = time.Now().UTC().Add(time.Duration(expiresIn) * time.Second)
	} else {
		session.TokenExpiresAt = time.Time{}
	}
	if err := s.persistSession(providerID, session); err != nil {
		s.logger.Printf("保存 LoliaFrp 授权更新失败 (%s): %v", providerID, err)
	}
	return session, session.AccessToken, nil
}

func asOAuthError(err error) *oauthError {
	var oauthErr *oauthError
	if errors.As(err, &oauthErr) {
		return oauthErr
	}
	return nil
}
