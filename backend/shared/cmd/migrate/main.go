package main

import (
	"context"
	"database/sql"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	_ "github.com/lib/pq"
	"go.uber.org/zap"
	"os"
	"time"
)

func main() {
	logger.New("production")
	defer func() { _ = zap.L().Sync() }()
	cfg, e := config.Load()
	if e != nil {
		zap.L().Error("Invalid configuration")
		os.Exit(1)
	}
	if e = cfg.ValidateDatabase(); e != nil {
		zap.L().Error("Invalid database configuration")
		os.Exit(1)
	}
	db, e := sql.Open("postgres", cfg.DatabaseDSN())
	if e != nil {
		zap.L().Error("Open database")
		os.Exit(1)
	}
	defer cleanup.Close(db)
	httpx.ConfigureDatabase(db)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if e = migrations.Apply(ctx, db); e != nil {
		zap.L().Error("Migration failed", zap.Error(e))
		os.Exit(1)
	}
	zap.L().Info("Database migrations complete")
}
