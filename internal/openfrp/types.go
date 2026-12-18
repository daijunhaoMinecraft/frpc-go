package openfrp

import (
	"time"

	"frpc-go/internal/model"
)

const (
	LoginStatusPending    = "pending"
	LoginStatusAuthorized = "authorized"
)

// Account 是 OpenFrp 用户信息中允许返回给前端的字段。
// Token 与 Authorization 由后端账户会话单独保存。
// inLimit/outLimit 以 0.01 Mbps 为单位，monthlyTrafficLimit 与 traffic 以 MiB 为单位。
type Account struct {
	ID                  int     `json:"id"`
	Username            string  `json:"username"`
	Email               string  `json:"email"`
	Group               string  `json:"group"`
	FriendlyGroup       string  `json:"friendlyGroup"`
	RealName            bool    `json:"realName"`
	Traffic             int64   `json:"traffic"`
	MonthlyTrafficLimit flexInt `json:"monthlyTrafficLimit"`
	Used                int     `json:"used"`
	Proxies             int     `json:"proxies"`
	InLimit             int     `json:"inLimit"`
	OutLimit            int     `json:"outLimit"`
	RegTime             string  `json:"regTime"`
}

// LoginRequest 是远程安全登录的授权请求。
type LoginRequest struct {
	RequestID        string    `json:"requestId"`
	AuthorizationURL string    `json:"authorizationUrl"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

// LoginStatus 是轮询远程登录请求的响应。授权完成后 Provider 是新增或更新的账户。
type LoginStatus struct {
	Status    string          `json:"status"`
	RequestID string          `json:"requestId"`
	ExpiresAt time.Time       `json:"expiresAt"`
	Provider  *model.Provider `json:"provider,omitempty"`
}

// Tunnel 是 OpenFrp 账户下的一条远程隧道。
type Tunnel struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Type          string     `json:"type"`
	LocalIP       string     `json:"localIp"`
	LocalPort     int        `json:"localPort"`
	RemoteAddress string     `json:"remoteAddress"`
	RemotePort    int        `json:"remotePort"`
	Node          string     `json:"node"`
	NodeID        int        `json:"nodeId"`
	Domain        string     `json:"domain,omitempty"`
	Online        bool       `json:"online"`
	Enabled       bool       `json:"enabled"`
	LastLogin     *time.Time `json:"lastLogin,omitempty"`
	ProxyProtocol bool       `json:"proxyProtocol"`
	AutoTLS       string     `json:"autoTls,omitempty"`
	Custom        string     `json:"custom,omitempty"`
	DataEncrypt   bool       `json:"dataEncrypt"`
	DataGzip      bool       `json:"dataGzip"`
	ForceHTTPS    bool       `json:"forceHttps"`
}

// Node 是 OpenFrp 提供的可用节点。
type Node struct {
	ID           int      `json:"id"`
	Name         string   `json:"name"`
	Hostname     string   `json:"hostname"`
	Port         string   `json:"port"`
	Region       int      `json:"region"`
	Status       int      `json:"status"`
	Bandwidth    string   `json:"bandwidth"`
	FullyLoaded  bool     `json:"fullyLoaded"`
	NeedRealName bool     `json:"needRealName"`
	Group        string   `json:"-"`
	AllowPort    string   `json:"-"`
	Comments     string   `json:"comments,omitempty"`
	Description  string   `json:"description,omitempty"`
	Protocols    []string `json:"protocols"`
}
