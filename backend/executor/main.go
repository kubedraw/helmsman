package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/kubedraw/helmsman/backend/executor/handler"
	"github.com/kubedraw/helmsman/backend/executor/remote"
	"github.com/kubedraw/helmsman/backend/executor/runner"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/jobs"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"github.com/kubedraw/helmsman/backend/shared/migrations"
	_ "github.com/lib/pq"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	cfg, e := config.Load()
	if e != nil {
		slog.Error("Invalid configuration", "error", e)
		os.Exit(1)
	}
	log := logger.New(cfg.Env)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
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
			log.Error("Invalid execution inventory", "error", e)
			os.Exit(1)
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
		defer db.Close()
		db.SetMaxOpenConns(12)
		if e = migrations.Apply(ctx, db); e != nil {
			log.Error("Migrate database", "error", e)
			os.Exit(1)
		}
		store := &jobs.Store{DB: db}
		worker := runner.New(store, inventory)
		go func() { defer close(done); store.Run(ctx, "execution", worker.Process) }()
	} else {
		close(done)
	}
	server := httpx.NewServer(":8084", middleware.Stack(cfg, log, handler.NewExecutorHandler(callback).Routes(cfg)))
	go func() {
		<-ctx.Done()
		end, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = server.Shutdown(end)
	}()
	log.Info("Executor starting", "execution_enabled", cfg.ExecutionEnabled)
	if e = server.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Error("Server failed", "error", e)
	}
	stop()
	<-done
}
