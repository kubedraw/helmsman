package main

import (
	"context"
	"database/sql"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	_ "github.com/lib/pq"
	"log/slog"
	"os"
	"time"
)

func main() {
	cfg, e := config.Load()
	if e != nil {
		slog.Error("Invalid configuration")
		os.Exit(1)
	}
	if e = cfg.ValidateDatabase(); e != nil {
		slog.Error("Invalid database configuration")
		os.Exit(1)
	}
	db, e := sql.Open("postgres", cfg.DatabaseDSN())
	if e != nil {
		slog.Error("Open database")
		os.Exit(1)
	}
	defer db.Close()
	httpx.ConfigureDatabase(db)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if e = migrations.Apply(ctx, db); e != nil {
		slog.Error("Migration failed", "error", e)
		os.Exit(1)
	}
	slog.Info("Database migrations complete")
}
