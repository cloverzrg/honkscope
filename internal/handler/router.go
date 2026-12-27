package handler

import (
	"net/http"
	"net/url"
	"slices"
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
	api.GET("/incidents", func(c *gin.Context) {
		events, err := s.Incidents(c.Request.Context(), time.Now().Unix())
		respond(c, events, err)
	})
	api.GET("/history", func(c *gin.Context) {
		h, err := s.History(c.Request.Context(), time.Now().Unix(), cfg.Location)
		respond(c, h, err)
	})
	api.GET("/options", func(c *gin.Context) {
		field, search := c.Query("field"), c.Query("search")
		if !slices.Contains([]string{"out", "device", "target", "domain"}, field) || (search != "" && !validTerm(search)) {
			fail(c, 400, "无效的筛选选项")
			return
		}
		d, err := s.Options(c.Request.Context(), field, search)
		respond(c, d, err)
	})
	for _, kind := range []string{"traffic", "paths", "calendar", "rules", "dns"} {
		api.GET("/"+kind, func(c *gin.Context) {
			now := time.Now().Unix()
			params, parseErr := url.ParseQuery(c.Request.URL.RawQuery)
			filters, ok := parseFilters(params)
			if parseErr != nil || !ok || !slices.Contains([]string{"", "down", "up"}, params.Get("sort")) {
				fail(c, 400, "筛选条件无效，最多支持 64 项")
				return
			}
			if kind == "calendar" {
				d, err := s.Calendar(c.Request.Context(), now, cfg.Location, filters)
				respond(c, d, err)
				return
			}
			to, err := strconv.ParseInt(c.DefaultQuery("to", strconv.FormatInt(now, 10)), 10, 64)
			from, err2 := strconv.ParseInt(c.DefaultQuery("from", strconv.FormatInt(now-3600, 10)), 10, 64)
			if err != nil || err2 != nil || from >= to || from < now-store.SummaryTTL-120 || to > now+60 || from >= now/5*5 {
				fail(c, 400, "请选择最近 90 天内的有效时段")
				return
			}
			q := store.Query{From: from, To: to, Filters: filters, Sort: c.Query("sort")}
			if kind == "paths" {
				metric := c.DefaultQuery("metric", "total")
				if !slices.Contains([]string{"total", "down", "up"}, metric) {
					fail(c, 400, "无效的流量指标")
					return
				}
				d, err := s.Paths(c.Request.Context(), now, q, metric)
				respond(c, d, err)
				return
			}
			if kind == "traffic" {
				q.DeviceForDomain = params.Get("deviceForDomain")
				q.DeviceForTarget = params.Get("deviceForTarget")
				if len(params["deviceForDomain"])+len(params["deviceForTarget"]) > 1 ||
					(params.Has("deviceForDomain") && !validTerm(q.DeviceForDomain)) ||
					(params.Has("deviceForTarget") && !validTerm(q.DeviceForTarget)) {
					fail(c, 400, "请选择一个有效的主域名或原始目标")
					return
				}
				q.Expand = c.Query("expand")
				if q.Expand != "" && (!filters.Group || !validTerm(q.Expand)) {
					fail(c, 400, "无效的主域名")
					return
				}
				var devOK, targetOK bool
				q.DevicePage, devOK = pageNumber(c.Query("devicePage"))
				q.TargetPage, targetOK = pageNumber(c.Query("targetPage"))
				if !devOK || !targetOK {
					fail(c, 400, "无效的页码")
					return
				}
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
