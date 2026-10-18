package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/kubedraw/helmsman/backend/executor/handler"
	"github.com/kubedraw/helmsman/backend/executor/remote"
	"github.com/kubedraw/helmsman/backend/executor/runner"
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
	_ "github.com/lib/pq"
	"go.uber.org/zap"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"net/http"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	logger.New("production")
	defer func() { _ = zap.L().Sync() }()
	cfg, e := config.Load()
	if e != nil {
		zap.L().Error("Invalid configuration", zap.Error(e))
		os.Exit(1)
	}
	log := logger.New(cfg.Env)
	traces, err := telemetry.New(context.Background(), cfg.Telemetry, cfg.Env, "helmsman-executor", cfg.AppVersion)
	if err != nil {
		log.Error("Invalid tracing configuration", zap.Error(err))
		os.Exit(1)
	}
	defer traces.Shutdown()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	var database *sql.DB
	var callback ssh.HostKeyCallback
	if cfg.AllowLegacyApply {
		callback, e = knownhosts.New(cfg.SSHKnownHostsFile)
		if e != nil {
			log.Error("Invalid trusted host keys")
			os.Exit(1)
		}
	}
	if cfg.ExecutionEnabled {
		inventory, e := remote.LoadInventory(cfg.ExecutionInventoryFile, cfg.Env)
		if e != nil {
			log.Error("Invalid execution inventory", zap.Error(e))
			os.Exit(1)
		}
		for _, host := range inventory.Hosts {
			if _, e = remote.NewClient(host, inventory.KnownHostsFile); e != nil {
				log.Error("Invalid SSH credential or trust configuration")
				os.Exit(1)
			}
		}
		if e = cfg.ValidateDatabase(); e != nil {
			log.Error("Invalid database configuration")
			os.Exit(1)
		}
		db, e := sql.Open("postgres", cfg.DatabaseDSN())
		if e != nil {
			log.Error("Open database")
			os.Exit(1)
		}
		defer cleanup.Close(db)
		httpx.ConfigureDatabase(db)
		database = db
		if e = migrations.Apply(ctx, db); e != nil {
			log.Error("Migrate database", zap.Error(e))
			os.Exit(1)
		}
		store := &jobs.Store{DB: db}
		worker := runner.New(store, inventory)
		go func() { defer close(done); store.Run(ctx, "execution", worker.Process) }()
	} else {
		close(done)
	}
	lifecycle := httpx.NewLifecycle(database)
	lifecycle.Tracing = traces
	if cfg.ExecutionEnabled {
		lifecycle.Check = func(context.Context) error {
			select {
			case <-done:
				return errors.New("execution worker stopped")
			default:
				return nil
			}
		}
	}
	server := httpx.NewServer(cfg.Address(8084), lifecycle.Handler(middleware.Stack(cfg, log, handler.NewExecutorHandler(callback).Routes(cfg))))

	log.Info("Executor starting", zap.Bool("execution_enabled", cfg.ExecutionEnabled))
	if e = httpx.Serve(ctx, server, lifecycle); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Error("Server failed", zap.Error(e))
	}
	stop()
	<-done
}
