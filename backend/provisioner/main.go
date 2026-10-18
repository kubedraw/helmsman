package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"go.uber.org/zap"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/kubedraw/helmsman/backend/provisioner/handler"
	"github.com/kubedraw/helmsman/backend/shared/bundles"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	_ "github.com/lib/pq"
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
	traces, err := telemetry.New(context.Background(), cfg.Telemetry, cfg.Env, "helmsman-provisioner", cfg.AppVersion)
	if err != nil {
		log.Error("Invalid tracing configuration", zap.Error(err))
		os.Exit(1)
	}
	defer traces.Shutdown()

	log.Info("Starting provisioner service",
		zap.String("app", cfg.AppName),
		zap.String("version", cfg.AppVersion),
		zap.String("env", cfg.Env),
	)

	if err := cfg.ValidateDatabase(); err != nil {
		log.Error("Database configuration", zap.Error(err))
		os.Exit(1)
	}
	db, err := sql.Open("postgres", cfg.DatabaseDSN())
	if err != nil {
		log.Error("Open database", zap.Error(err))
		os.Exit(1)
	}
	defer cleanup.Close(db)
	httpx.ConfigureDatabase(db)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err = migrations.Apply(ctx, db); err != nil {
		log.Error("Migrate database", zap.Error(err))
		os.Exit(1)
	}
	store := &jobs.Store{DB: db}
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); store.Run(ctx, "planning", handler.PlanningProcessor(store)) }()
	mux := newRouter(cfg, store)

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := cfg.Address(8083)
	log.Info("Server starting", zap.String("address", addr))

	lifecycle := httpx.NewLifecycle(db)
	lifecycle.Tracing = traces
	lifecycle.Check = func(context.Context) error {
		select {
		case <-workerDone:
			return errors.New("planning worker stopped")
		default:
			return nil
		}
	}
	server := httpx.NewServer(addr, lifecycle.Handler(httpHandler))
	if err := httpx.Serve(ctx, server, lifecycle); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("Server failed", zap.Error(err))
	}
	stop()
	<-workerDone
}

func newRouter(cfg *config.Config, stores ...*jobs.Store) http.Handler {
	provisionerHandler := handler.NewProvisionerHandler()

	mux := httpx.NewRouter()

	mux.HandleFunc("GET /health", httpx.HealthHandler("provisioner"))

	mux.Handle("POST /api/v1/generate", middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)(middleware.RequireRoles("editor", "admin")(http.HandlerFunc(provisionerHandler.Generate))))

	if len(stores) > 0 {
		h := &handler.JobHandler{Store: stores[0], ExecutionEnabled: cfg.ExecutionEnabled}
		b := &handler.BundleHandler{Store: &bundles.Store{DB: stores[0].DB}}
		protect := middleware.AuthMiddleware(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience, cfg.BrowserOrigin)
		mux.Handle("GET /api/v1/projects/{id}/bundles", protect(http.HandlerFunc(b.List)))
		mux.Handle("POST /api/v1/projects/{id}/bundles", protect(http.HandlerFunc(b.Create)))
		mux.Handle("GET /api/v1/project-bundles/{id}", protect(http.HandlerFunc(b.Get)))
		mux.Handle("GET /api/v1/project-bundles/{id}/download", protect(http.HandlerFunc(b.Download)))
		mux.Handle("DELETE /api/v1/project-bundles/{id}", protect(http.HandlerFunc(b.Delete)))
		mux.Handle("GET /api/v1/execution/capabilities", protect(http.HandlerFunc(h.Capabilities)))
		mux.Handle("POST /api/v1/jobs", protect(http.HandlerFunc(h.Create)))
		mux.Handle("GET /api/v1/jobs", protect(http.HandlerFunc(h.List)))
		mux.Handle("GET /api/v1/jobs/{id}", protect(http.HandlerFunc(h.Get)))
		mux.Handle("GET /api/v1/jobs/{id}/events", protect(http.HandlerFunc(h.Events)))
		mux.Handle("GET /api/v1/jobs/{id}/result", protect(http.HandlerFunc(h.Result)))
		mux.Handle("GET /api/v1/jobs/{id}/artifacts", protect(http.HandlerFunc(h.Artifacts)))
		mux.Handle("GET /api/v1/jobs/{id}/tasks", protect(http.HandlerFunc(h.Tasks)))
		mux.Handle("GET /api/v1/jobs/{id}/logs", protect(http.HandlerFunc(h.Logs)))
		mux.Handle("GET /api/v1/artifacts/{id}/download", protect(http.HandlerFunc(h.Download)))
		mux.Handle("POST /api/v1/jobs/{id}/cancel", protect(http.HandlerFunc(h.Cancel)))
	}
	return mux
}
