package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/topology/handler"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Invalid configuration", "error", err)
		os.Exit(1)
	}
	log := logger.New(cfg.Env)

	log.Info("Starting topology service",
		slog.String("app", cfg.AppName),
		slog.String("version", cfg.AppVersion),
		slog.String("env", cfg.Env),
	)

	mux := newRouter(cfg)

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := ":8082"
	log.Info("Server starting", "address", addr)

	if err := httpx.NewServer(addr, httpHandler).ListenAndServe(); err != nil {
		log.Error("Server failed", "error", err)
	}
}

func newRouter(cfg *config.Config) http.Handler {
	topologyHandler := handler.NewTopologyHandler()

	mux := httpx.NewRouter()

	mux.HandleFunc("GET /health", httpx.HealthHandler("topology"))

	mux.Handle("POST /api/v1/validate", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)(http.HandlerFunc(topologyHandler.Validate)))
	mux.Handle("POST /api/v1/analyze", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)(http.HandlerFunc(topologyHandler.Analyze)))

	return mux
}
