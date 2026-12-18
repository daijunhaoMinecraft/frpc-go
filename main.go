package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/httpapi"
	"frpc-go/internal/loliafrp"
	"frpc-go/internal/openfrp"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/sakurafrp"
	"frpc-go/internal/store"
	"frpc-go/internal/tunnels"
)

const (
	defaultAddr       = "127.0.0.1:8050"
	defaultDistDir    = "frontend/dist"
	defaultOpenFrpDir = "data/openfrp"
	defaultSakuraDir  = "data/sakurafrp"
	defaultLoliaDir   = "data/loliafrp"
	defaultDBPath     = "data/frpc-go.sqlite"
)

func main() {
	logger := log.New(os.Stdout, "", log.LstdFlags)

	if os.Getenv(gin.EnvGinMode) == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	addr := envOrDefault("FRPC_ADDR", defaultAddr)
	distDir := envOrDefault("FRPC_DIST_DIR", defaultDistDir)
	if absolute, err := filepath.Abs(distDir); err == nil {
		distDir = absolute
	}

	openFrpDir := envOrDefault("FRPC_OPENFRP_DIR", defaultOpenFrpDir)
	if absolute, err := filepath.Abs(openFrpDir); err == nil {
		openFrpDir = absolute
	}
	dbPath := envOrDefault("FRPC_DB_PATH", defaultDBPath)
	data, err := store.Open(dbPath)
	if err != nil {
		logger.Fatalf("打开 SQLite 数据库失败: %v", err)
	}
	defer data.Close()
	openFrpService, err := openfrp.New(openfrp.Config{
		DataDir:       openFrpDir,
		APIBaseURL:    os.Getenv("FRPC_OPENFRP_API_BASE"),
		AccessBaseURL: os.Getenv("FRPC_OPENFRP_ACCESS_BASE"),
		UserAgent:     os.Getenv("FRPC_OPENFRP_UA"),
		Providers:     data,
		Logger:        logger,
	})
	if err != nil {
		logger.Fatalf("初始化 OpenFrp 服务失败: %v", err)
	}
	defer openFrpService.Close()
	sakuraService, err := sakurafrp.New(envOrDefault("FRPC_SAKURAFRP_DIR", defaultSakuraDir), os.Getenv("FRPC_SAKURAFRP_API_BASE"), data, logger)
	if err != nil {
		logger.Fatalf("初始化 SakuraFrp 服务失败: %v", err)
	}
	defer sakuraService.Close()
	loliaDir := envOrDefault("FRPC_LOLIAFRP_DIR", defaultLoliaDir)
	if absolute, err := filepath.Abs(loliaDir); err == nil {
		loliaDir = absolute
	}
	loliaService, err := loliafrp.New(loliafrp.Config{
		DataDir:      loliaDir,
		APIBaseURL:   os.Getenv("FRPC_LOLIAFRP_API_BASE"),
		ClientID:     os.Getenv("FRPC_LOLIAFRP_CLIENT_ID"),
		ClientSecret: os.Getenv("FRPC_LOLIAFRP_CLIENT_SECRET"),
		Providers:    data,
		Logger:       logger,
	})
	if err != nil {
		logger.Fatalf("初始化 LoliaFrp 服务失败: %v", err)
	}
	defer loliaService.Close()

	providers := provider.NewManager(data)
	providers.Register(openFrpService)
	providers.Register(sakuraService)
	providers.Register(loliaService)
	ruleService := rules.New(data, providers, logger)
	tunnelService := tunnels.New(data, providers, logger)
	router := httpapi.New(data, logger, distDir, providers, ruleService, tunnelService)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		logger.Fatalf("HTTP 服务启动失败: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	server := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	var workers sync.WaitGroup
	workers.Go(func() {
		ruleService.Run(ctx)
	})
	workers.Go(func() {
		tunnelService.Run(ctx)
	})
	// 启动后刷新各家账户摘要，修正旧版本保存的实名状态、流量单位与配额。
	workers.Go(func() {
		openFrpService.RefreshAccounts(ctx)
	})
	workers.Go(func() {
		sakuraService.RefreshAccounts(ctx)
	})
	workers.Go(func() {
		loliaService.RefreshAccounts(ctx)
	})
	defer func() {
		stop()
		workers.Wait()
	}()

	errCh := make(chan error, 1)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	logger.Printf("frpc 控制台已启动: http://%s", addr)
	logger.Printf("前端静态目录: %s", distDir)
	logger.Printf("REST API 前缀: /api")

	select {
	case err := <-errCh:
		logger.Printf("HTTP 服务运行失败: %v", err)
	case <-ctx.Done():
		logger.Printf("收到退出信号，正在关闭 HTTP 服务...")
	}
	stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Printf("HTTP 服务关闭失败: %v", err)
	}
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
