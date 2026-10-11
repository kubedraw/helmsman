package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/kubedraw/helmsman/backend/shared/templates"
	"github.com/kubedraw/helmsman/backend/storage/handler"
	"github.com/kubedraw/helmsman/backend/storage/repository"

	_ "github.com/lib/pq"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Invalid configuration", "error", err)
		os.Exit(1)
	}
	log := logger.New(cfg.Env)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("Starting storage service",
		slog.String("app", cfg.AppName),
		slog.String("version", cfg.AppVersion),
		slog.String("env", cfg.Env),
	)

	if err := cfg.ValidateDatabase(); err != nil {
		log.Error("Invalid database configuration", "error", err)
		os.Exit(1)
	}
	connStr := cfg.DatabaseDSN()

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Error("Failed to connect to database", slog.Any("error", err))
		os.Exit(1)
	}
	defer db.Close()
	httpx.ConfigureDatabase(db)

	if err := db.PingContext(ctx); err != nil {
		log.Error("Database ping failed", slog.Any("error", err))
		os.Exit(1)
	}
	log.Info("Connected to PostgreSQL")
	if err := migrations.Apply(ctx, db); err != nil {
		log.Error("Database migration failed", "error", err)
		os.Exit(1)
	}
	log.Info("Database schema is up to date")

	projectRepo := repository.NewProjectRepository(db)
	projectHandler := handler.NewProjectHandler(projectRepo)

	mux := projectHandler.Routes(cfg, &templates.Store{DB: db})

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := cfg.Address(8080)
	log.Info("Server starting", slog.String("address", addr))

	lifecycle := httpx.NewLifecycle(db)
	if err := httpx.Serve(ctx, httpx.NewServer(addr, lifecycle.Handler(httpHandler)), lifecycle); err != nil {
		log.Error("Server failed", slog.Any("error", err))
		os.Exit(1)
	}
}
