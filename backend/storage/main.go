package main

import (
	"context"
	"database/sql"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"go.uber.org/zap"
	"os"
	"os/signal"
	"syscall"

	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	"github.com/kubedraw/helmsman/backend/shared/templates"
	"github.com/kubedraw/helmsman/backend/storage/handler"
	"github.com/kubedraw/helmsman/backend/storage/repository"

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
	traces, err := telemetry.New(context.Background(), cfg.Telemetry, cfg.Env, "helmsman-storage", cfg.AppVersion)
	if err != nil {
		log.Error("Invalid tracing configuration", zap.Error(err))
		os.Exit(1)
	}
	defer traces.Shutdown()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("Starting storage service",
		zap.String("app", cfg.AppName),
		zap.String("version", cfg.AppVersion),
		zap.String("env", cfg.Env),
	)

	if err := cfg.ValidateDatabase(); err != nil {
		log.Error("Invalid database configuration", zap.Error(err))
		os.Exit(1)
	}
	connStr := cfg.DatabaseDSN()

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Error("Failed to connect to database", zap.Error(err))
		os.Exit(1)
	}
	defer cleanup.Close(db)
	httpx.ConfigureDatabase(db)

	if err := db.PingContext(ctx); err != nil {
		log.Error("Database ping failed", zap.Error(err))
		os.Exit(1)
	}
	log.Info("Connected to PostgreSQL")
	if err := migrations.Apply(ctx, db); err != nil {
		log.Error("Database migration failed", zap.Error(err))
		os.Exit(1)
	}
	log.Info("Database schema is up to date")

	projectRepo := repository.NewProjectRepository(db)
	projectHandler := handler.NewProjectHandler(projectRepo)

	mux := projectHandler.Routes(cfg, &templates.Store{DB: db})

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := cfg.Address(8080)
	log.Info("Server starting", zap.String("address", addr))

	lifecycle := httpx.NewLifecycle(db)
	lifecycle.Tracing = traces
	if err := httpx.Serve(ctx, httpx.NewServer(addr, lifecycle.Handler(httpHandler)), lifecycle); err != nil {
		log.Error("Server failed", zap.Error(err))
		os.Exit(1)
	}
}
