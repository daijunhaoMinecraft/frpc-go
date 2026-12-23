package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"frpc-go/internal/httpapi"
	"frpc-go/internal/loliafrp"
	"frpc-go/internal/monitor"
	"frpc-go/internal/openfrp"
	"frpc-go/internal/provider"
	"frpc-go/internal/rules"
	"frpc-go/internal/sakurafrp"
	"frpc-go/internal/store"
	"frpc-go/internal/telemetry"
	"frpc-go/internal/tunnels"
	"frpc-go/internal/update"
)

const (
	defaultAddr       = "127.0.0.1:8050"
	defaultDistDir    = "frontend/dist"
	defaultOpenFrpDir = "data/openfrp"
	defaultSakuraDir  = "data/sakurafrp"
	defaultLoliaDir   = "data/loliafrp"
	defaultDBPath     = "data/frpc-go.sqlite"
)

//go:embed VERSION
var versionFile string

func main() {
	version := strings.TrimSpace(versionFile)
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("frpc-go", version)
		return
	}
	if len(os.Args) > 1 {
		if err := runMaintenance(os.Args[1:], envOrDefault("FRPC_DB_PATH", defaultDBPath), os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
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
	updates := update.New(version, distDir, data.Settings, logger)
	defer updates.RestartIfReady()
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
		ClientID:     envOrDefault("FRPC_LOLIAFRP_CLIENT_ID", "ft9t1cgeboc2j0sl"),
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
	monitorService := monitor.New(data, providers, logger)
	monitorService.SetUnhealthyHandler(tunnelService.HandleLivenessFailure)
	telemetryService := telemetry.New(data, providers)
	router := httpapi.New(data, logger, distDir, providers, ruleService, tunnelService, telemetryService)
	httpapi.RegisterUpdates(router, updates)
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
	workers.Go(func() { updates.Run(ctx, stop) })
	workers.Go(func() {
		ruleService.Run(ctx)
	})
	workers.Go(func() {
		tunnelService.Run(ctx)
	})
	workers.Go(func() {
		monitorService.Run(ctx)
	})
	workers.Go(func() {
		telemetryService.Run(ctx)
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

	logger.Printf("frpc 控制台 %s 已启动: http://%s", version, addr)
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
