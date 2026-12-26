package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/cloverzrg/honkscope/internal/dashboard"
	"github.com/cloverzrg/honkscope/internal/store"
	"github.com/gin-gonic/gin"
)

type Config struct {
	Username, Password string
	Secure             bool
	Location           *time.Location
}

func fail(c *gin.Context, status int, msg string) { c.AbortWithStatusJSON(status, gin.H{"error": msg}) }
func respond(c *gin.Context, v any, err error) {
	if err != nil {
		fail(c, 500, "无法读取本地统计")
		return
	}
	c.JSON(200, v)
}

func New(s *store.Store, cfg Config) http.Handler {
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.Use(gin.Recovery(), func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		c.Next()
	})
	r.GET("/healthz", func(c *gin.Context) { c.String(200, "ok") })
	r.GET("/", func(c *gin.Context) { c.Redirect(302, "/dashboard/") })
	assets := gin.WrapH(dashboard.Handler())
	r.GET("/dashboard/*path", assets)
	r.HEAD("/dashboard/*path", assets)
	a := &sessions{tokens: map[string]time.Time{}, username: cfg.Username, password: cfg.Password, secure: cfg.Secure}
	api := r.Group("/api/dashboard", func(c *gin.Context) { c.Header("Cache-Control", "no-store"); c.Next() })
	api.POST("/login", a.login)
	api.POST("/logout", a.logout)
	api.Use(a.require)
	api.GET("/session", func(c *gin.Context) { c.JSON(200, gin.H{"username": a.username, "timezone": cfg.Location.String()}) })
	api.GET("/status", func(c *gin.Context) {
		now := time.Now().Unix()
		jobs, err := s.Status(now)
		respond(c, gin.H{"now": now, "jobs": jobs}, err)
	})
	api.GET("/history", func(c *gin.Context) {
		h, err := s.History(c.Request.Context(), time.Now().Unix(), cfg.Location)
		respond(c, h, err)
	})
	for _, kind := range []string{"traffic", "rules", "dns"} {
		api.GET("/"+kind, func(c *gin.Context) {
			now := time.Now().Unix()
			to, err := strconv.ParseInt(c.DefaultQuery("to", strconv.FormatInt(now, 10)), 10, 64)
			from, err2 := strconv.ParseInt(c.DefaultQuery("from", strconv.FormatInt(now-3600, 10)), 10, 64)
			if err != nil || err2 != nil || from >= to || from < now-store.SummaryTTL-120 || to > now+60 || from >= now/5*5 {
				fail(c, 400, "请选择最近 90 天内的有效时段")
				return
			}
			q := store.Query{From: from, To: to, Out: c.Query("out"), Device: c.Query("device"), Target: c.Query("target"), Sort: c.Query("sort")}
			if kind == "traffic" {
				q.DevicePage, _ = strconv.Atoi(c.Query("devicePage"))
				q.TargetPage, _ = strconv.Atoi(c.Query("targetPage"))
				d, e := s.Traffic(c.Request.Context(), now, q)
				respond(c, d, e)
				return
			}
			d, e := s.Breakdown(c.Request.Context(), now, q, kind)
			respond(c, d, e)
		})
	}
	return http.NewCrossOriginProtection().Handler(r)
}
