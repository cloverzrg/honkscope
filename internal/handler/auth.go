package handler

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	cookie   = "hs_session"
	lifetime = 24 * time.Hour
)

type sessions struct {
	mu                 sync.Mutex
	tokens             map[string]time.Time
	failed             int
	reset              time.Time
	username, password string
	secure             bool
}

func match(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func (a *sessions) setCookie(c *gin.Context, id string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: cookie, Value: id, Path: "/api/dashboard/", HttpOnly: true, Secure: a.secure || c.Request.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: age})
}

func (a *sessions) login(c *gin.Context) {
	var form struct{ Username, Password string }
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&form) != nil {
		fail(c, 400, "登录请求无效")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if now.After(a.reset) {
		a.failed = 0
		a.reset = now.Add(time.Minute)
	}
	if a.failed >= 10 {
		fail(c, 429, "尝试过多，请稍后重试")
		return
	}
	if strings.TrimSpace(a.username) == "" || a.password == "" {
		fail(c, 503, "管理员账号尚未配置")
		return
	}
	if !match(form.Username, a.username) || !match(form.Password, a.password) {
		a.failed++
		fail(c, 401, "账号或密码错误")
		return
	}
	a.failed = 0
	var oldest string
	for k, v := range a.tokens {
		if !now.Before(v) {
			delete(a.tokens, k)
			continue
		}
		if oldest == "" || v.Before(a.tokens[oldest]) {
			oldest = k
		}
	}
	if len(a.tokens) >= 32 {
		delete(a.tokens, oldest)
	}
	id := base64.RawURLEncoding.EncodeToString(secureRandom())
	a.tokens[id] = now.Add(lifetime)
	a.setCookie(c, id, int(lifetime.Seconds()))
	c.JSON(200, gin.H{"username": a.username})
}

func secureRandom() []byte {
	buf := make([]byte, 32)
	rand.Read(buf)
	return buf
}

func (a *sessions) logout(c *gin.Context) {
	id, _ := c.Cookie(cookie)
	a.mu.Lock()
	delete(a.tokens, id)
	a.mu.Unlock()
	a.setCookie(c, "", -1)
	c.Status(204)
}
func (a *sessions) require(c *gin.Context) {
	id, _ := c.Cookie(cookie)
	a.mu.Lock()
	exp := a.tokens[id]
	a.mu.Unlock()
	if !time.Now().Before(exp) {
		fail(c, 401, "请登录")
		return
	}
	c.Next()
}
