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

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok","service":"topology"}`))
	})

	mux.Handle("POST /validate", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)(http.HandlerFunc(topologyHandler.Validate)))
	mux.Handle("POST /analyze", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience)(http.HandlerFunc(topologyHandler.Analyze)))

	return mux
}
