package loliafrp

import (
	"encoding/json"
	"time"
)

type accountSession struct {
	ClientID       string    `json:"clientId,omitempty"`
	AccessToken    string    `json:"accessToken,omitempty"`
	RefreshToken   string    `json:"refreshToken,omitempty"`
	TokenExpiresAt time.Time `json:"tokenExpiresAt,omitempty"`
	Scope          string    `json:"scope,omitempty"`
	stored         []byte
}

type apiEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type deviceCodeResponse struct {
	DeviceCode              string  `json:"device_code"`
	UserCode                string  `json:"user_code"`
	VerificationURI         string  `json:"verification_uri"`
	VerificationURIComplete string  `json:"verification_uri_complete"`
	ExpiresIn               flexInt `json:"expires_in"`
	Interval                flexInt `json:"interval"`
}

type tokenResponse struct {
	AccessToken  string  `json:"access_token"`
	TokenType    string  `json:"token_type"`
	ExpiresIn    flexInt `json:"expires_in"`
	RefreshToken string  `json:"refresh_token"`
	Scope        string  `json:"scope"`
}

type oauthErrorPayload struct {
	Error            string  `json:"error"`
	ErrorDescription string  `json:"error_description"`
	Interval         flexInt `json:"interval"`
}

// User 是 /user/info 返回的账户资料。
type User struct {
	ID             flexInt   `json:"id"`
	Username       string    `json:"username"`
	Email          string    `json:"email"`
	Role           string    `json:"role"`
	IsBanned       flexBool  `json:"is_banned"`
	KycCount       flexInt   `json:"kyc_count"`
	MaxTunnelCount flexInt   `json:"max_tunnel_count"`
	BandwidthLimit flexInt64 `json:"bandwidth_limit"`
	Avatar         string    `json:"avatar"`
	TrafficLimit   flexInt64 `json:"traffic_limit"`
	TrafficUsed    flexInt64 `json:"traffic_used"`
	TodayChecked   flexBool  `json:"today_checked"`
	CreatedAt      string    `json:"created_at"`
	HasKYC         flexBool  `json:"has_kyc"`
	KYCStatus      string    `json:"kyc_status"`
	HasQQ          flexBool  `json:"has_qq"`
}

// Node 是 /user/nodes 返回的节点。部分字段文档未列出，仍做兼容解析。
type Node struct {
	ID                 flexInt         `json:"id"`
	Name               string          `json:"name"`
	RegionCode         string          `json:"region_code"`
	Status             string          `json:"status"`
	SupportedProtocols json.RawMessage `json:"supported_protocols"`
	NeedKYC            flexBool        `json:"need_kyc"`
	BeianRequired      flexBool        `json:"beian_required"`
	FrpsVersion        flexString      `json:"frps_version"`
	AgentVersion       flexString      `json:"agent_version"`
	Sponsor            string          `json:"sponsor"`
	Bandwidth          flexInt64       `json:"bandwidth"`
	HighTraffic        flexBool        `json:"high_traffic"`
	TrafficRatio       flexString      `json:"traffic_ratio"`
	Remark             string          `json:"remark"`
	Load               flexString      `json:"load"`
	IPAddress          flexString      `json:"ip_address"`
	NodeAddress        flexString      `json:"node_address"`
	Host               flexString      `json:"host"`
	Address            flexString      `json:"address"`
	FrpsPort           flexString      `json:"frps_port"`
	Port               flexString      `json:"port"`
}

type TunnelConfig struct {
	AutoTLS              flexBool   `json:"auto_tls"`
	ProxyProtocolVersion flexString `json:"proxy_protocol_version"`
	Protocol             flexString `json:"protocol"`
	HTTPRedirect         flexBool   `json:"http_redirect"`
}

// Tunnel 是 /user/tunnel 返回的远程隧道。创建响应中的节点 Token 使用独立结构解析，
// 不进入通用隧道结构，避免被日志或 API DTO 意外带出。
type Tunnel struct {
	ID             flexInt64    `json:"id"`
	Name           string       `json:"name"`
	Type           string       `json:"type"`
	NodeID         flexInt      `json:"node_id"`
	LocalIP        string       `json:"local_ip"`
	LocalPort      flexInt      `json:"local_port"`
	RemotePort     flexInt      `json:"remote_port"`
	CustomDomain   string       `json:"custom_domain"`
	Config         TunnelConfig `json:"config"`
	BandwidthLimit flexInt      `json:"bandwidth_limit"`
	Status         string       `json:"status"`
	Remark         string       `json:"remark"`
	NodeName       string       `json:"node_name"`
	NodeAddress    string       `json:"node_address"`
	ClientVersion  flexString   `json:"client_version"`
	CreatedAt      string       `json:"created_at"`
}

type createdTunnel struct {
	Tunnel
	Token flexString `json:"token"`
}

type tunnelDetail struct {
	Tunnel
	TunnelToken flexString `json:"tunnel_token"`
}
