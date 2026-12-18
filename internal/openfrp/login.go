package openfrp

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/nacl/box"
)

const loginRequestLifetime = 5 * time.Minute

type loginChallenge struct {
	privateKey [32]byte
	createdAt  time.Time
	expiresAt  time.Time
}

// CreateLoginRequest 发起远程安全登录，返回需要在浏览器打开的授权地址。
func (s *Service) CreateLoginRequest(ctx context.Context) (LoginRequest, error) {
	publicKey, privateKey, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return LoginRequest{}, fmt.Errorf("生成 OpenFrp 登录密钥失败: %w", err)
	}
	encodedKey := base64.URLEncoding.EncodeToString(publicKey[:])
	requestID, authorizationURL, err := s.client.requestLogin(ctx, encodedKey)
	if err != nil {
		return LoginRequest{}, err
	}
	parsed, err := url.Parse(authorizationURL)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "console.openfrp.net" {
		return LoginRequest{}, &UpstreamError{Message: "OpenFrp 返回了非预期的授权地址"}
	}

	now := time.Now().UTC()
	expiresAt := now.Add(loginRequestLifetime)
	s.challengesMu.Lock()
	s.cleanupChallengesLocked(now)
	if len(s.challenges) >= 16 {
		s.challengesMu.Unlock()
		return LoginRequest{}, &ConflictError{Message: "待完成的 OpenFrp 登录请求过多，请稍后再试"}
	}
	s.challenges[requestID] = &loginChallenge{
		privateKey: *privateKey,
		createdAt:  now,
		expiresAt:  expiresAt,
	}
	s.challengesMu.Unlock()

	s.logger.Printf("已创建 OpenFrp 远程登录请求: %s", requestID)
	return LoginRequest{
		RequestID:        requestID,
		AuthorizationURL: authorizationURL,
		ExpiresAt:        expiresAt,
	}, nil
}

// PollLoginRequest 轮询远程授权结果。授权完成时会在后端建立登录会话。
func (s *Service) PollLoginRequest(ctx context.Context, requestID string) (LoginStatus, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return LoginStatus{}, &ValidationError{Message: "登录请求 ID 不能为空"}
	}

	s.challengesMu.Lock()
	challenge, ok := s.challenges[requestID]
	if !ok {
		s.challengesMu.Unlock()
		return LoginStatus{}, &NotFoundError{Message: "登录请求不存在，请重新发起"}
	}
	if time.Now().After(challenge.expiresAt) {
		delete(s.challenges, requestID)
		s.challengesMu.Unlock()
		return LoginStatus{}, &NotFoundError{Message: "登录请求已过期，请重新发起"}
	}
	copied := *challenge
	s.challengesMu.Unlock()

	result, err := s.client.pollLogin(ctx, requestID)
	if err != nil {
		return LoginStatus{}, err
	}
	if result.Authorization == "" {
		return LoginStatus{
			Status:    LoginStatusPending,
			RequestID: requestID,
			ExpiresAt: copied.expiresAt,
		}, nil
	}

	authorization, err := decryptLoginAuthorization(result, copied.privateKey)
	if err != nil {
		return LoginStatus{}, err
	}
	provider, err := s.loginWithAuthorization(ctx, authorization)
	if err != nil {
		return LoginStatus{}, err
	}

	s.challengesMu.Lock()
	delete(s.challenges, requestID)
	s.challengesMu.Unlock()
	s.logger.Printf("OpenFrp 远程登录成功，已添加账户: %s", provider.Name)
	return LoginStatus{
		Status:    LoginStatusAuthorized,
		RequestID: requestID,
		ExpiresAt: copied.expiresAt,
		Provider:  &provider,
	}, nil
}

// CancelLoginRequest 取消尚未完成的登录请求。请求不存在时也视为成功。
func (s *Service) CancelLoginRequest(requestID string) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return
	}
	s.challengesMu.Lock()
	delete(s.challenges, requestID)
	s.challengesMu.Unlock()
}

func (s *Service) cleanupChallengesLocked(now time.Time) {
	for requestID, challenge := range s.challenges {
		if now.After(challenge.expiresAt) {
			delete(s.challenges, requestID)
		}
	}
}

func decryptLoginAuthorization(result pollLoginResult, privateKey [32]byte) (string, error) {
	if strings.TrimSpace(result.ServerPublicKey) == "" {
		return "", &UpstreamError{Message: "OpenFrp 授权响应缺少服务端公钥"}
	}
	serverKey, err := decodeBase64(result.ServerPublicKey)
	if err != nil || len(serverKey) != 32 {
		return "", &UpstreamError{Message: "OpenFrp 服务端公钥格式不正确"}
	}
	ciphertext, err := decodeBase64(result.Authorization)
	if err != nil || len(ciphertext) < 24+box.Overhead {
		return "", &UpstreamError{Message: "OpenFrp 授权密文格式不正确"}
	}

	var peerKey [32]byte
	copy(peerKey[:], serverKey)
	var nonce [24]byte
	copy(nonce[:], ciphertext[:24])
	plaintext, opened := box.Open(nil, ciphertext[24:], &nonce, &peerKey, &privateKey)
	if !opened {
		return "", &UpstreamError{Message: "OpenFrp 授权密文解密失败"}
	}
	authorization := strings.TrimSpace(string(plaintext))
	if authorization == "" {
		return "", &UpstreamError{Message: "OpenFrp 授权结果为空"}
	}
	return authorization, nil
}

func decodeBase64(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	encodings := []*base64.Encoding{
		base64.URLEncoding,
		base64.StdEncoding,
		base64.RawURLEncoding,
		base64.RawStdEncoding,
	}
	var lastError error
	for _, encoding := range encodings {
		decoded, err := encoding.DecodeString(value)
		if err == nil {
			return decoded, nil
		}
		lastError = err
	}
	return nil, lastError
}
