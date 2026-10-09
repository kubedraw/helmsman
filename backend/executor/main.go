package main

import (
	"log/slog"
	"os"

	"github.com/kubedraw/helmsman/backend/executor/handler"
	"github.com/kubedraw/helmsman/backend/shared/config"
	"github.com/kubedraw/helmsman/backend/shared/httpx"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"github.com/kubedraw/helmsman/backend/shared/middleware"
	"golang.org/x/crypto/ssh/knownhosts"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("Invalid configuration", "error", err)
		os.Exit(1)
	}
	log := logger.New(cfg.Env)
	if cfg.SSHKnownHostsFile == "" {
		log.Error("SSH_KNOWN_HOSTS_FILE is required")
		os.Exit(1)
	}
	callback, err := knownhosts.New(cfg.SSHKnownHostsFile)
	if err != nil {
		log.Error("Cannot load trusted SSH host keys", "error", err)
		os.Exit(1)
	}
	executorHandler := handler.NewExecutorHandler(callback)
	log.Info("Server starting", "address", ":8084")
	if err := httpx.NewServer(":8084", middleware.Stack(cfg, log, executorHandler.Routes(cfg))).ListenAndServe(); err != nil {
		log.Error("Server failed", "error", err)
		os.Exit(1)
	}
}
