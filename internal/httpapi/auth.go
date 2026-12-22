package httpapi

import (
	"crypto/rand"
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/store"
)

const sessionCookie = "frpc_go_session"

func originGuard() gin.HandlerFunc {
	guard := http.NewCrossOriginProtection()
	devOrigins := map[string]string{
		"http://localhost:5173": "localhost",
		"http://127.0.0.1:5173": "127.0.0.1",
		"http://[::1]:5173":     "::1",
	}
	for origin := range devOrigins {
		if err := guard.AddTrustedOrigin(origin); err != nil {
			panic(err)
		}
	}
	return func(c *gin.Context) {
		if !isAPIPath(c.Request.URL.Path) {
			return
		}
		c.Header("Cache-Control", "no-store")
		origin := c.GetHeader("Origin")
		if origin != "" {
			u, err := url.Parse(origin)
			host, dev := devOrigins[origin]
			localVite := dev && host == (&url.URL{Host: c.Request.Host}).Hostname()
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Host == "" || (!strings.EqualFold(u.Host, c.Request.Host) && !localVite) {
				abortError(c, 403, "cross_origin", "请从控制台同源页面操作")
				return
			}
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
		}
		if c.Request.Method == http.MethodOptions {
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, Accept")
			c.AbortWithStatus(204)
			return
		}
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" || guard.Check(c.Request) != nil {
			abortError(c, 403, "cross_origin", "请从控制台同源页面操作")
		}
	}
}

// 仅按 Gin 已匹配的路由模板授权，避免使用客户端传入的路径参数判断作用域。
func allowed(u store.User, method, path string) bool {
	if u.Admin {
		return true
	}
	if path == "/api/auth/logout" {
		return true
	}
	var scopes []string
	switch path {
	case "/api/settings/notifications/test":
		return u.Allows("settings") && u.Allows("notifications")
	case "/api/process/logs":
		scopes = []string{"logs"}
	case "/api/process":
		scopes = []string{"tunnels"}
		if method == "GET" {
			scopes = append(scopes, "logs")
		}
	case "/api/selections/live":
		scopes = []string{"tunnels", "selections"}
	case "/api/options/providers":
		scopes = []string{"dashboard", "rules", "tunnels"}
	case "/api/options/domains":
		scopes = []string{"records", "tunnels"}
	case "/api/options/rules":
		scopes = []string{"tunnels"}
	case "/api/options/tunnels":
		scopes = []string{"domains", "logs"}
	case "/api/options/remote/:id":
		scopes = []string{"logs"}
	case "/api/nodes":
		scopes = []string{"tunnels", "rules"}
	case "/api/provider-catalog":
		scopes = []string{"providers", "rules", "tunnels"}
	case "/api/traffic-overview":
		scopes = []string{"dashboard", "providers"}
	case "/api/system":
		scopes = []string{"frp"}
	case "/api/local-ports":
		scopes = []string{"tunnels"}
	case "/api/providers/:id/tunnels", "/api/providers/:id/tunnels/batch/start", "/api/providers/:id/tunnels/batch/stop", "/api/providers/:id/tunnels/:tunnelId/start", "/api/providers/:id/tunnels/:tunnelId/stop", "/api/providers/:id/tunnels/:tunnelId":
		scopes = []string{"tunnels"}
	case "/api/domains/:id/records", "/api/domains/:id/records/:recordId":
		scopes = []string{"records"}
	default:
		root, _, _ := strings.Cut(strings.TrimPrefix(path, "/api/"), "/")
		switch root {
		case "dashboard", "tunnels", "rules", "selections", "providers", "domains", "settings":
			return u.Allows(root)
		case "clients":
			return u.Allows("frp")
		case "service-status":
			return u.Allows("status")
		case "provider-auth-requests":
			return u.Allows("providers")
		case "notification-kinds", "notification-channels":
			return u.Allows("notifications")
		case "update":
			return u.Allows("settings")
		}
	}
	for _, s := range scopes {
		if u.Allows(s) {
			return true
		}
	}
	return false
}

func authorize(data *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.FullPath()
		if !isAPIPath(path) {
			return
		}
		switch path {
		case "/api/health", "/api/auth/captcha", "/api/auth/session", "/api/auth/setup", "/api/auth/login":
			return
		}
		token, _ := c.Cookie(sessionCookie)
		user, ok := data.Session(token)
		if !ok {
			abortError(c, 401, "login_required", "请登录控制台")
			return
		}
		if !allowed(user, c.Request.Method, path) {
			abortError(c, 403, "forbidden", "当前账户没有此功能的访问权限")
			return
		}
		c.Set("user", user)
	}
}

func setSession(c *gin.Context, token string) {
	age := int(store.SessionTTL.Seconds())
	if token == "" {
		age = -1
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: sessionCookie, Value: token, Path: "/api", MaxAge: age, HttpOnly: true, Secure: c.Request.TLS != nil || strings.HasPrefix(c.GetHeader("Origin"), "https://"), SameSite: http.SameSiteStrictMode})
}

func (a *API) registerAccounts(group *gin.RouterGroup, gate *loginGate) {
	a.registerLoginSecurity(group, gate)
	setupCode := ""
	if a.store.NeedsSetup() {
		setupCode = rand.Text()
		a.logger.Printf("请在控制台创建首个管理员，本次启动的初始化码为 %s", setupCode)
	}
	group.GET("/auth/session", func(c *gin.Context) {
		token, _ := c.Cookie(sessionCookie)
		if user, ok := a.store.Session(token); ok {
			c.JSON(200, gin.H{"user": user})
			return
		}
		c.JSON(200, gin.H{"setup": a.store.NeedsSetup()})
	})
	signIn := func(c *gin.Context) {
		ip := peerIP(c)
		if !gate.enter(ip) {
			abortError(c, 429, "login_limited", "正在验证登录，请稍后再试")
			return
		}
		defer gate.leave(ip)
		if !a.checkLoginIP(c, ip) {
			return
		}
		var body struct {
			Username  string `json:"username"`
			Password  string `json:"password"`
			Code      string `json:"code"`
			CaptchaID string `json:"captchaId"`
			Captcha   string `json:"captcha"`
		}
		if c.ShouldBindJSON(&body) != nil {
			abortError(c, 400, "invalid_json", "请输入账户信息")
			return
		}
		if c.FullPath() == "/api/auth/setup" {
			if !a.store.NeedsSetup() {
				abortError(c, 409, "setup_complete", "管理员已初始化")
				return
			}
			if setupCode == "" || subtle.ConstantTimeCompare([]byte(setupCode), []byte(strings.TrimSpace(body.Code))) != 1 {
				a.failedLogin(c, ip, "初始化码错误", 403, "setup_invalid", "初始化码不正确或已失效")
				return
			}
			if _, err := a.store.SaveUser("", "", store.UserInput{Username: body.Username, Password: body.Password, Admin: true}); err != nil {
				a.respondStoreError(c, err)
				return
			}
		} else if !gate.verify(ip, body.CaptchaID, strings.TrimSpace(body.Captcha), time.Now()) {
			a.failedLogin(c, ip, "图形验证码错误或过期", 400, "captcha_invalid", "验证码错误或已过期，请输入新验证码")
			return
		}
		token, user, err := a.store.Login(body.Username, body.Password)
		if err != nil {
			if err != store.ErrLogin {
				a.respondStoreError(c, err)
				return
			}
			a.failedLogin(c, ip, "账户验证失败", 401, "login_failed", store.ErrLogin.Error())
			return
		}
		if err := a.store.ResetLoginFailures(ip); err != nil {
			a.store.Logout(token)
			a.respondStoreError(c, err)
			return
		}
		if old, _ := c.Cookie(sessionCookie); old != "" {
			a.store.Logout(old)
		}
		setSession(c, token)
		c.JSON(200, gin.H{"user": user})
	}
	group.POST("/auth/setup", signIn)
	group.POST("/auth/login", signIn)
	group.POST("/auth/logout", func(c *gin.Context) {
		token, _ := c.Cookie(sessionCookie)
		a.store.Logout(token)
		setSession(c, "")
		c.Status(204)
	})
	group.GET("/users", func(c *gin.Context) { c.JSON(200, a.store.Users()) })
	save := func(c *gin.Context) {
		var req store.UserInput
		if c.ShouldBindJSON(&req) != nil {
			abortError(c, 400, "invalid_json", "账户信息无效")
			return
		}
		actor := c.MustGet("user").(store.User)
		user, err := a.store.SaveUser(actor.ID, c.Param("id"), req)
		if err != nil {
			a.respondStoreError(c, err)
			return
		}
		status := 200
		if c.Request.Method == "POST" {
			status = 201
		}
		c.JSON(status, user)
	}
	group.POST("/users", save)
	group.PUT("/users/:id", save)
	group.DELETE("/users/:id", func(c *gin.Context) {
		actor := c.MustGet("user").(store.User)
		if err := a.store.DeleteUser(actor.ID, c.Param("id")); err != nil {
			a.respondStoreError(c, err)
			return
		}
		c.Status(204)
	})
}
