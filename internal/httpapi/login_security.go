package httpapi

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"math"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/dchest/captcha"
	"github.com/gin-gonic/gin"

	"frpc-go/internal/store"
)

const captchaTTL = 2 * time.Minute

type loginChallenge struct {
	ip, answer string
	expires    time.Time
}

type loginGate struct {
	mu         sync.Mutex
	challenges map[string]loginChallenge
	busy       map[string]bool
}

func newLoginGate() *loginGate {
	return &loginGate{challenges: make(map[string]loginChallenge), busy: make(map[string]bool)}
}

func (g *loginGate) issue(ip string, now time.Time) (string, string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	count := 0
	for id, ch := range g.challenges {
		if !ch.expires.After(now) {
			delete(g.challenges, id)
		} else if ch.ip == ip {
			count++
		}
	}
	if count >= 16 || len(g.challenges) >= 2048 {
		return "", "", false
	}
	id := rand.Text()
	digits := captcha.RandomDigits(5)
	answer := make([]byte, len(digits))
	for i, d := range digits {
		answer[i] = '0' + d
	}
	var buf bytes.Buffer
	if _, err := captcha.NewImage(rand.Text(), digits, 200, 68).WriteTo(&buf); err != nil {
		return "", "", false
	}
	g.challenges[id] = loginChallenge{ip, string(answer), now.Add(captchaTTL)}
	return id, "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), true
}

func (g *loginGate) verify(ip, id, answer string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	ch, ok := g.challenges[id]
	if !ok || ch.ip != ip {
		return false
	}
	delete(g.challenges, id)
	return ch.expires.After(now) && subtle.ConstantTimeCompare([]byte(ch.answer), []byte(answer)) == 1
}

// 同一来源只允许一个正在校验的请求，避免并行登录越过封禁阈值。
func (g *loginGate) enter(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy[ip] || len(g.busy) >= 4 {
		return false
	}
	g.busy[ip] = true
	return true
}

func (g *loginGate) leave(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.busy, ip)
}

func peerIP(c *gin.Context) string {
	addr, err := netip.ParseAddrPort(c.Request.RemoteAddr)
	if err != nil {
		return ""
	}
	return addr.Addr().Unmap().String()
}

func rejectBlocked(c *gin.Context, until time.Time) bool {
	seconds := int(math.Ceil(time.Until(until).Seconds()))
	if seconds <= 0 {
		return false
	}
	c.Header("Retry-After", strconv.Itoa(seconds))
	abortError(c, 429, "ip_blocked", fmt.Sprintf("登录失败次数过多，该 IP 暂时禁止登录，请在 %d 秒后重试", seconds))
	return true
}

func (a *API) checkLoginIP(c *gin.Context, ip string) bool {
	if ip == "" {
		abortError(c, 400, "invalid_peer", "无法识别客户端地址")
		return false
	}
	until, err := a.store.LoginBlockedUntil(ip)
	if err != nil {
		a.respondStoreError(c, err)
		return false
	}
	return !rejectBlocked(c, until)
}

func (a *API) failedLogin(c *gin.Context, ip, reason string, status int, code, message string) {
	until, err := a.store.RecordLoginFailure(ip, reason, time.Now().UTC())
	if err != nil {
		a.respondStoreError(c, err)
		return
	}
	if !rejectBlocked(c, until) {
		abortError(c, status, code, message)
	}
}

func (a *API) registerLoginSecurity(group *gin.RouterGroup, g *loginGate) {
	group.GET("/auth/captcha", func(c *gin.Context) {
		ip := peerIP(c)
		if !a.checkLoginIP(c, ip) {
			return
		}
		id, image, ok := g.issue(ip, time.Now())
		if !ok {
			abortError(c, 429, "captcha_busy", "验证码请求过多，请稍后刷新")
			return
		}
		c.JSON(200, gin.H{"id": id, "image": image, "expiresIn": int(captchaTTL.Seconds())})
	})
	group.GET("/security/login-risks", func(c *gin.Context) {
		now := time.Now().UTC()
		records, err := a.store.LoginRisks(now)
		if err != nil {
			a.respondStoreError(c, err)
			return
		}
		c.JSON(200, gin.H{"now": now, "limit": store.LoginFailureLimit, "windowMinutes": int(store.LoginFailureWindow.Minutes()), "blockMinutes": int(store.LoginBlockDuration.Minutes()), "records": records})
	})
	group.POST("/security/unban", func(c *gin.Context) {
		var body struct {
			IP string `json:"ip"`
		}
		if c.ShouldBindJSON(&body) != nil {
			abortError(c, 400, "invalid_json", "请输入需要解封的 IP")
			return
		}
		if err := a.store.UnbanLogin(body.IP, time.Now().UTC()); err != nil {
			a.respondStoreError(c, err)
			return
		}
		c.Status(204)
	})
}
