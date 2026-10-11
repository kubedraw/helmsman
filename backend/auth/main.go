package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"

	"github.com/kubedraw/helmsman/backend/auth/handler"
	"github.com/kubedraw/helmsman/backend/auth/repository"
	"github.com/kubedraw/helmsman/backend/auth/sso"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/kubedraw/helmsman/backend/shared/teams"
	"time"

	_ "github.com/lib/pq"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Invalid configuration", "error", err)
		os.Exit(1)
	}
	log := logger.New(cfg.Env)

	log.Info("Starting auth service",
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
		log.Error("Failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Error("Database ping failed", "error", err)
		os.Exit(1)
	}
	log.Info("Connected to PostgreSQL")
	if err := migrations.Apply(context.Background(), db); err != nil {
		log.Error("Database migration failed", "error", err)
		os.Exit(1)
	}
	log.Info("Database schema is up to date")

	userRepo := repository.NewUserRepository(db)
	authHandler := handler.NewAuthHandler(userRepo, cfg)
	discoveryCtx, discoveryCancel := context.WithTimeout(context.Background(), 15*time.Second)
	authHandler.SSO, err = sso.New(discoveryCtx, db, cfg)
	discoveryCancel()
	if err != nil {
		log.Error("OIDC configuration failed", "error", err)
		os.Exit(1)
	}

	mux := authHandler.Routes(&teams.Store{DB: db})

	httpHandler := middleware.Stack(cfg, log, mux)

	addr := fmt.Sprintf(":%d", cfg.Port+1) // auth на порту 8081
	log.Info("Server starting", "address", addr)

	if err := httpx.NewServer(addr, httpHandler).ListenAndServe(); err != nil {
		log.Error("Server failed", "error", err)
		os.Exit(1)
	}
}
