package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/cloverzrg/honkscope/internal/collector"
	"github.com/cloverzrg/honkscope/internal/handler"
	"github.com/cloverzrg/honkscope/internal/honk"
	"github.com/cloverzrg/honkscope/internal/ipinfo"
	"github.com/cloverzrg/honkscope/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	_ = godotenv.Load()
	gin.SetMode(gin.ReleaseMode)
	loc, err := time.LoadLocation(env("TZ", "Asia/Singapore"))
	if err != nil {
		log.Fatal("时区无效")
	}
	cfg := handler.Config{Username: os.Getenv("DASHBOARD_USERNAME"), Password: os.Getenv("DASHBOARD_PASSWORD"), Secure: os.Getenv("COOKIE_SECURE") == "true", Location: loc}
	if cfg.Username == "" || cfg.Password == "" {
		log.Fatal("请配置 DASHBOARD_USERNAME 和 DASHBOARD_PASSWORD")
	}
	client, err := honk.New(os.Getenv("HONK_URL"), os.Getenv("HONK_USERNAME"), os.Getenv("HONK_PASSWORD"))
	if err != nil {
		log.Fatal(err)
	}
	dbPath := env("DB_PATH", "data/honkscope.db")
	s, err := store.Open(dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cfg.IPInfo = &ipinfo.Library{}
	server := &http.Server{Addr: env("LISTEN_ADDR", "127.0.0.1:3070"), Handler: handler.New(s, cfg),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	var wg sync.WaitGroup
	wg.Go(func() { cfg.IPInfo.Run(ctx, filepath.Join(filepath.Dir(dbPath), "qqwry.dat")) })
	wg.Go(func() { cfg.IPInfo.RunMMDB(ctx, filepath.Dir(dbPath)) })
	wg.Go(func() { collector.Run(ctx, s, client) })
	wg.Go(func() {
		log.Printf("HonkScope 启动 %s/dashboard/", server.Addr)
		if e := server.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			log.Print(e)
			cancel()
		}
	})
	<-ctx.Done()
	timeout, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if err = server.Shutdown(timeout); err != nil {
		log.Print(err)
	}
	wg.Wait()
}
