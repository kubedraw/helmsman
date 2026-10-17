package main

import (
	"context"
	"go.uber.org/zap"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/kubedraw/helmsman/backend/catalog/handler"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
)

func main() {
	logger.New("production")
	defer func() { _ = zap.L().Sync() }()
	cfg, err := config.Load()
	if err != nil {
		zap.L().Error("Invalid configuration", zap.Error(err))
		os.Exit(1)
	}
	log := logger.New(cfg.Env)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("Starting catalog service",
		zap.String("app", cfg.AppName),
		zap.String("version", cfg.AppVersion),
		zap.String("env", cfg.Env),
	)

	mux := newRouter(cfg)

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := cfg.Address(8085)
	log.Info("Server starting", zap.String("address", addr))

	lifecycle := httpx.NewLifecycle(nil)
	if err := httpx.Serve(ctx, httpx.NewServer(addr, lifecycle.Handler(httpHandler)), lifecycle); err != nil {
		log.Error("Server failed", zap.Error(err))
	}
}

func newRouter(cfg *config.Config) http.Handler {
	catalogHandler := handler.NewCatalogHandler()

	mux := httpx.NewRouter()

	mux.HandleFunc("GET /health", httpx.HealthHandler("catalog"))

	mux.Handle("GET /api/v1/catalog", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)(http.HandlerFunc(catalogHandler.GetCatalog)))

	return mux
}
