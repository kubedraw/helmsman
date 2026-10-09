package main

import (
	"log/slog"
	"net/http"
	"os"

	"github.com/kubedraw/helmsman/backend/catalog/handler"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Invalid configuration", "error", err)
		os.Exit(1)
	}
	log := logger.New(cfg.Env)

	log.Info("Starting catalog service",
		slog.String("app", cfg.AppName),
		slog.String("version", cfg.AppVersion),
		slog.String("env", cfg.Env),
	)

	mux := newRouter(cfg)

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := ":8085"
	log.Info("Server starting", "address", addr)

	if err := httpx.NewServer(addr, httpHandler).ListenAndServe(); err != nil {
		log.Error("Server failed", "error", err)
	}
}

func newRouter(cfg *config.Config) http.Handler {
	catalogHandler := handler.NewCatalogHandler()

	mux := httpx.NewRouter()

	mux.HandleFunc("GET /health", httpx.HealthHandler("catalog"))

	mux.Handle("GET /api/v1/catalog", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)(http.HandlerFunc(catalogHandler.GetCatalog)))

	return mux
}
