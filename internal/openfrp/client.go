package openfrp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"frpc-go/internal/frpc"
)

const maxAPIResponse = 4 << 20

type apiClient struct {
	apiBase    string
	accessBase string
	userAgent  string
	http       *http.Client
	logger     *log.Logger
}

type apiEnvelope struct {
	Code   int             `json:"code"`
	Flag   bool            `json:"flag"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
	Detail json.RawMessage `json:"detail"`
}

type userInfoPayload struct {
	Token string `json:"token"`
	Account
}

type proxyPayload struct {
	ID                   int64      `json:"id"`
	ProxyName            string     `json:"proxyName"`
	ProxyType            string     `json:"proxyType"`
	LocalIP              string     `json:"localIp"`
	LocalPort            int        `json:"localPort"`
	ConnectAddr          string     `json:"connectAddress"`
	FriendlyNode         string     `json:"friendlyNode"`
	NID                  int        `json:"nid"`
	Domain               domainList `json:"domain"`
	DomainBind           domainList `json:"domain_bind"`
	Online               bool       `json:"online"`
	Status               bool       `json:"status"`
	LastLogin            *int64     `json:"lastLogin"`
	RemotePort           int        `json:"remotePort"`
	ForceHTTPS           bool       `json:"forceHttps"`
	UseEncryption        bool       `json:"useEncryption"`
	UseGzip              bool       `json:"useCompression"`
	ProxyProtocolVersion bool       `json:"proxyProtocolVersion"`
	AutoTLS              flexString `json:"autoTls"`
	Custom               flexString `json:"custom"`
}

type release = frpc.Release

type softwareResponse struct {
	LatestFull string `json:"latest_full"`
	LatestVer  string `json:"latest_ver"`
	Source     []struct {
		Label string `json:"label"`
		Value string `json:"value"`
	} `json:"source"`
	Soft []struct {
		OS   string `json:"os"`
		Arch []struct {
			Key  string `json:"key"`
			File string `json:"file"`
		} `json:"arch"`
	} `json:"soft"`
}

func newAPIClient(apiBase, accessBase, userAgent string, logger *log.Logger) *apiClient {
	return &apiClient{
		apiBase:    strings.TrimRight(strings.TrimSpace(apiBase), "/"),
		accessBase: strings.TrimRight(strings.TrimSpace(accessBase), "/"),
		userAgent:  userAgent,
		http: &http.Client{
			Timeout: 25 * time.Second,
		},
		logger: logger,
	}
}

func (c *apiClient) getUserInfo(ctx context.Context, authorization string) (Account, string, string, error) {
	envelope, updatedAuthorization, err := c.postAuthorized(ctx, "/frp/api/getUserInfo", authorization)
	if err != nil {
		return Account{}, "", "", err
	}

	var payload userInfoPayload
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		return Account{}, "", "", &UpstreamError{Message: "OpenFrp 用户信息格式无法解析"}
	}
	if strings.TrimSpace(payload.Token) == "" {
		return Account{}, "", "", &UpstreamError{Message: "OpenFrp 登录成功，但响应中没有用户 Token"}
	}
	return payload.Account, payload.Token, updatedAuthorization, nil
}

func (c *apiClient) getUserProxies(ctx context.Context, authorization string) ([]Tunnel, string, error) {
	envelope, updatedAuthorization, err := c.postAuthorized(ctx, "/frp/api/getUserProxies", authorization)
	if err != nil {
		return nil, "", err
	}

	var data struct {
		Total int            `json:"total"`
		List  []proxyPayload `json:"list"`
	}
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		if err := json.Unmarshal(envelope.Data, &data); err != nil {
			return nil, "", &UpstreamError{Message: "OpenFrp 隧道列表格式无法解析"}
		}
	}

	tunnels := make([]Tunnel, 0, len(data.List))
	for _, proxy := range data.List {
		tunnel := Tunnel{
			ID:            proxy.ID,
			Name:          proxy.ProxyName,
			Type:          strings.ToLower(proxy.ProxyType),
			LocalIP:       proxy.LocalIP,
			LocalPort:     proxy.LocalPort,
			RemoteAddress: proxy.ConnectAddr,
			RemotePort:    proxy.RemotePort,
			Node:          proxy.FriendlyNode,
			NodeID:        proxy.NID,
			Domain:        proxy.domain(),
			Online:        proxy.Online,
			ProxyProtocol: proxy.ProxyProtocolVersion,
			AutoTLS:       string(proxy.AutoTLS),
			Custom:        string(proxy.Custom),
			DataEncrypt:   proxy.UseEncryption,
			DataGzip:      proxy.UseGzip,
			ForceHTTPS:    proxy.ForceHTTPS,
			Enabled:       proxy.Status,
			LastLogin:     unixMilli(proxy.LastLogin),
		}
		if tunnel.RemoteAddress == "" && proxy.RemotePort > 0 {
			tunnel.RemoteAddress = ":" + strconv.Itoa(proxy.RemotePort)
		}
		tunnels = append(tunnels, tunnel)
	}
	return tunnels, updatedAuthorization, nil
}

// getTrafficHistory 读取最近 days 天的每日流量。OpenFrp 返回日期到字节数的映射，
// history_size 最大 32。
func (c *apiClient) getTrafficHistory(ctx context.Context, authorization string, days int) (map[string]int64, string, error) {
	if days < 1 {
		days = 7
	}
	if days > 32 {
		days = 32
	}
	payload, err := json.Marshal(map[string]int{"history_size": days})
	if err != nil {
		return nil, "", err
	}
	envelope, updatedAuthorization, err := c.postAuthorizedJSON(ctx, "/frp/api/getTrafficHistory", authorization, payload)
	if err != nil {
		return nil, "", err
	}
	if !envelope.Flag {
		if envelope.Code == 401 || envelope.Code == 403 {
			return nil, "", &UnauthorizedError{Message: "OpenFrp 登录凭据无效或已过期"}
		}
		return nil, "", &UpstreamError{Message: apiMessage(envelope, "OpenFrp 流量历史读取失败")}
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return map[string]int64{}, updatedAuthorization, nil
	}
	var raw map[string]flexInt
	if err := json.Unmarshal(envelope.Data, &raw); err != nil {
		return nil, "", &UpstreamError{Message: "OpenFrp 流量历史格式无法解析"}
	}
	history := make(map[string]int64, len(raw))
	for date, value := range raw {
		history[date] = int64(value)
	}
	return history, updatedAuthorization, nil
}

func (c *apiClient) getNodeList(ctx context.Context, authorization string) ([]Node, string, error) {
	envelope, updatedAuthorization, err := c.postAuthorized(ctx, "/frp/api/getNodeList", authorization)
	if err != nil {
		return nil, "", err
	}

	var data struct {
		Total int               `json:"total"`
		List  []json.RawMessage `json:"list"`
	}
	if len(envelope.Data) > 0 && string(envelope.Data) != "null" {
		if err := json.Unmarshal(envelope.Data, &data); err != nil {
			return nil, "", &UpstreamError{Message: "OpenFrp 节点列表格式无法解析"}
		}
	}

	nodes := make([]Node, 0, len(data.List))
	var firstError error
	for index, raw := range data.List {
		// 每个节点单独解析，避免某个字段类型异常导致整个节点列表不可用。
		var item struct {
			ID              flexInt         `json:"id"`
			Name            flexString      `json:"name"`
			Hostname        flexString      `json:"hostname"`
			Port            flexString      `json:"port"`
			Classify        flexInt         `json:"classify"`
			Status          flexInt         `json:"status"`
			Bandwidth       flexString      `json:"bandwidth"`
			FullyLoaded     flexBool        `json:"fullyLoaded"`
			NeedRealName    flexBool        `json:"needRealname"`
			Group           flexString      `json:"group"`
			AllowPort       flexString      `json:"allowPort"`
			Comments        flexString      `json:"comments"`
			Description     flexString      `json:"description"`
			ProtocolSupport json.RawMessage `json:"protocolSupport"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			if firstError == nil {
				firstError = err
			}
			c.logger.Printf("跳过无法解析的 OpenFrp 节点 #%d: %v", index, err)
			continue
		}
		protocols := parseProtocols(item.ProtocolSupport)
		if protocols == nil {
			protocols = []string{}
		}
		nodes = append(nodes, Node{
			ID:           int(item.ID),
			Name:         string(item.Name),
			Hostname:     string(item.Hostname),
			Port:         string(item.Port),
			Region:       int(item.Classify),
			Status:       int(item.Status),
			Bandwidth:    string(item.Bandwidth),
			FullyLoaded:  bool(item.FullyLoaded),
			NeedRealName: bool(item.NeedRealName),
			Group:        string(item.Group),
			AllowPort:    string(item.AllowPort),
			Comments:     string(item.Comments),
			Description:  string(item.Description),
			Protocols:    protocols,
		})
	}
	if len(data.List) > 0 && len(nodes) == 0 {
		c.logger.Printf("OpenFrp 节点列表全部解析失败: %v", firstError)
		return nil, "", &UpstreamError{Message: "OpenFrp 节点列表格式无法解析"}
	}
	return nodes, updatedAuthorization, nil
}

func (c *apiClient) postAuthorized(ctx context.Context, path, authorization string) (apiEnvelope, string, error) {
	envelope, updatedAuthorization, err := c.postAuthorizedJSON(ctx, path, authorization, []byte("{}"))
	if err == nil && !envelope.Flag {
		err = &UnauthorizedError{Message: apiMessage(envelope, "OpenFrp API 请求失败")}
	}
	return envelope, updatedAuthorization, err
}

func (c *apiClient) postAuthorizedJSON(ctx context.Context, path, authorization string, payload []byte) (apiEnvelope, string, error) {
	body, headers, err := c.do(ctx, http.MethodPost, c.apiBase+path, bytes.NewReader(payload), authorization)
	if err != nil {
		return apiEnvelope{}, "", err
	}

	var envelope apiEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return apiEnvelope{}, "", &UpstreamError{Message: "OpenFrp 返回了无法解析的响应"}
	}
	return envelope, strings.TrimSpace(headers.Get("Authorization")), nil
}

func apiMessage(envelope apiEnvelope, fallback string) string {
	if message := strings.TrimSpace(envelope.Msg); message != "" {
		return message
	}
	return fallback
}

func (c *apiClient) requestLogin(ctx context.Context, publicKey string) (string, string, error) {
	payload, _ := json.Marshal(map[string]string{"public_key": publicKey})
	body, _, err := c.do(ctx, http.MethodPost, c.accessBase+"/argoAccess/requestLogin", bytes.NewReader(payload), "")
	if err != nil {
		return "", "", err
	}

	var response struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			AuthorizationURL string `json:"authorization_url"`
			RequestUUID      string `json:"request_uuid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", "", &UpstreamError{Message: "OpenFrp 授权响应格式无法解析"}
	}
	if response.Code != http.StatusOK || response.Data == nil {
		message := strings.TrimSpace(response.Msg)
		if message == "" {
			message = "OpenFrp 授权请求失败"
		}
		return "", "", &UpstreamError{Message: message}
	}
	if response.Data.RequestUUID == "" || response.Data.AuthorizationURL == "" {
		return "", "", &UpstreamError{Message: "OpenFrp 授权响应缺少必要字段"}
	}
	return response.Data.RequestUUID, response.Data.AuthorizationURL, nil
}

type pollLoginResult struct {
	Status          int
	ServerPublicKey string
	Authorization   string
	RequestUUID     string
	Message         string
}

func (c *apiClient) pollLogin(ctx context.Context, requestID string) (pollLoginResult, error) {
	endpoint := c.accessBase + "/argoAccess/pollLogin?" + url.Values{"request_uuid": []string{requestID}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return pollLoginResult{}, &UpstreamError{Message: "无法创建 OpenFrp 授权轮询请求"}
	}
	c.setHeaders(request, "")

	response, err := c.http.Do(request)
	if err != nil {
		return pollLoginResult{}, &UpstreamError{Message: "连接 OpenFrp 授权服务失败: " + err.Error()}
	}
	defer response.Body.Close()

	result := pollLoginResult{Status: response.StatusCode}
	switch response.StatusCode {
	case http.StatusNoContent:
		return result, nil
	case http.StatusTooManyRequests:
		return result, &RateLimitError{Message: "OpenFrp 授权轮询过于频繁，请稍后重试"}
	case http.StatusOK:
	default:
		return result, &UpstreamError{Message: fmt.Sprintf("OpenFrp 授权轮询失败（HTTP %d）", response.StatusCode)}
	}

	body, err := readLimited(response.Body, maxAPIResponse)
	if err != nil {
		return result, &UpstreamError{Message: "读取 OpenFrp 授权响应失败"}
	}
	var payload struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data *struct {
			AuthorizationData string `json:"authorization_data"`
			RequestUUID       string `json:"request_uuid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return result, &UpstreamError{Message: "OpenFrp 授权响应格式无法解析"}
	}
	result.Message = strings.TrimSpace(payload.Msg)
	result.ServerPublicKey = response.Header.Get("x-request-public-key")
	if payload.Code == http.StatusNoContent {
		return result, nil
	}
	if payload.Code != http.StatusOK || payload.Data == nil || payload.Data.AuthorizationData == "" {
		message := result.Message
		if message == "" {
			message = "OpenFrp 尚未返回授权结果"
		}
		return result, &UpstreamError{Message: message}
	}
	result.Authorization = payload.Data.AuthorizationData
	result.RequestUUID = payload.Data.RequestUUID
	return result, nil
}

func (c *apiClient) getSoftwareRelease(ctx context.Context, goos, goarch string) (release, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiBase+"/commonQuery/get?key=software", nil)
	if err != nil {
		return release{}, &UpstreamError{Message: "无法创建 OpenFrp 版本查询请求"}
	}
	c.setHeaders(request, "")

	response, err := c.http.Do(request)
	if err != nil {
		return release{}, &UpstreamError{Message: "查询 OpenFrp frpc 版本失败: " + err.Error()}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		return release{}, &RateLimitError{Message: "OpenFrp 版本查询过于频繁，请稍后重试"}
	}
	if response.StatusCode != http.StatusOK {
		return release{}, &UpstreamError{Message: fmt.Sprintf("OpenFrp 版本查询失败（HTTP %d）", response.StatusCode)}
	}

	body, err := readLimited(response.Body, maxAPIResponse)
	if err != nil {
		return release{}, &UpstreamError{Message: "读取 OpenFrp 版本信息失败"}
	}
	var envelope apiEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return release{}, &UpstreamError{Message: "OpenFrp 版本信息格式无法解析"}
	}
	if !envelope.Flag {
		return release{}, &UpstreamError{Message: "OpenFrp 版本查询失败: " + envelope.Msg}
	}

	var software softwareResponse
	if err := json.Unmarshal(envelope.Data, &software); err != nil {
		return release{}, &UpstreamError{Message: "OpenFrp 软件列表格式无法解析"}
	}
	if software.LatestFull == "" {
		return release{}, &UpstreamError{Message: "OpenFrp 软件列表缺少版本号"}
	}

	var fileName string
	for _, item := range software.Soft {
		if !strings.EqualFold(item.OS, goos) {
			continue
		}
		for _, arch := range item.Arch {
			if strings.EqualFold(arch.Key, goarch) && strings.HasPrefix(arch.File, "frpc_") &&
				!strings.ContainsAny(arch.File, `/\`) &&
				(strings.HasSuffix(arch.File, ".zip") || strings.HasSuffix(arch.File, ".tar.gz")) {
				fileName = arch.File
				break
			}
		}
	}
	if fileName == "" {
		return release{}, &UpstreamError{Message: fmt.Sprintf("OpenFrp 当前没有适用于 %s/%s 的 frpc 构建", goos, goarch)}
	}

	sources := make([]string, 0, len(software.Source))
	for _, source := range software.Source {
		if value := strings.TrimRight(strings.TrimSpace(source.Value), "/"); value != "" {
			sources = append(sources, value+"/"+url.PathEscape(software.LatestFull)+"/"+url.PathEscape(fileName))
		}
	}
	if len(sources) == 0 {
		return release{}, &UpstreamError{Message: "OpenFrp 软件列表中没有可用的下载源"}
	}

	version := software.LatestVer
	if version == "" {
		version = software.LatestFull
	}
	return release{Version: version, FileName: fileName, URLs: sources}, nil
}

func (c *apiClient) do(ctx context.Context, method, endpoint string, body io.Reader, authorization string) ([]byte, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, nil, &UpstreamError{Message: "无法创建 OpenFrp API 请求"}
	}
	c.setHeaders(request, authorization)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, nil, &UpstreamError{Message: "连接 OpenFrp API 失败: " + err.Error()}
	}
	defer response.Body.Close()

	switch response.StatusCode {
	case http.StatusTooManyRequests:
		return nil, nil, &RateLimitError{Message: "OpenFrp API 请求过于频繁，请稍后重试"}
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, nil, &UnauthorizedError{Message: "OpenFrp 登录凭据无效或已过期"}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, nil, &UpstreamError{Message: fmt.Sprintf("OpenFrp API 返回 HTTP %d", response.StatusCode)}
	}

	payload, err := readLimited(response.Body, maxAPIResponse)
	if err != nil {
		return nil, nil, &UpstreamError{Message: "读取 OpenFrp API 响应失败"}
	}
	return payload, response.Header.Clone(), nil
}

func (c *apiClient) setHeaders(request *http.Request, authorization string) {
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", c.userAgent)
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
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

type domainList []string

func (d *domainList) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err == nil {
		*d = append((*d)[:0], list...)
		return nil
	}
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("domain list must be a string or string array")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.HasPrefix(raw, "[") && json.Unmarshal([]byte(raw), &list) == nil {
		*d = append((*d)[:0], list...)
		return nil
	}
	*d = []string{raw}
	return nil
}

func (d domainList) String() string {
	parts := make([]string, 0, len(d))
	for _, item := range d {
		if item = strings.TrimSpace(item); item != "" {
			parts = append(parts, item)
		}
	}
	return strings.Join(parts, ", ")
}

func (p proxyPayload) domain() string {
	if domain := p.Domain.String(); domain != "" {
		return domain
	}
	return p.DomainBind.String()
}

func unixMilli(value *int64) *time.Time {
	if value == nil || *value <= 0 {
		return nil
	}
	parsed := time.UnixMilli(*value).UTC()
	return &parsed
}
