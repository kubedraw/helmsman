package main

import (
	"context"
	"go.uber.org/zap"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	"github.com/kubedraw/helmsman/backend/topology/handler"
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
	traces, err := telemetry.New(context.Background(), cfg.Telemetry, cfg.Env, "helmsman-topology", cfg.AppVersion)
	if err != nil {
		log.Error("Invalid tracing configuration", zap.Error(err))
		os.Exit(1)
	}
	defer traces.Shutdown()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("Starting topology service",
		zap.String("app", cfg.AppName),
		zap.String("version", cfg.AppVersion),
		zap.String("env", cfg.Env),
	)

	mux := newRouter(cfg)

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := cfg.Address(8082)
	log.Info("Server starting", zap.String("address", addr))

	lifecycle := httpx.NewLifecycle(nil)
	lifecycle.Tracing = traces
	if err := httpx.Serve(ctx, httpx.NewServer(addr, lifecycle.Handler(httpHandler)), lifecycle); err != nil {
		log.Error("Server failed", zap.Error(err))
	}
}

func newRouter(cfg *config.Config) http.Handler {
	topologyHandler := handler.NewTopologyHandler()

	mux := httpx.NewRouter()

	mux.HandleFunc("GET /health", httpx.HealthHandler("topology"))

	mux.Handle("POST /api/v1/validate", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)(http.HandlerFunc(topologyHandler.Validate)))
	mux.Handle("POST /api/v1/analyze", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)(http.HandlerFunc(topologyHandler.Analyze)))

	return mux
}
