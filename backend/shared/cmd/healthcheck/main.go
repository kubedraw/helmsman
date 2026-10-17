package main

import (
	"github.com/kubedraw/helmsman/backend/shared/cleanup"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/logger"
	"go.uber.org/zap"
)

type configuration struct {
	Port int `env:"PORT" env-default:"8080"`
}

func check(arguments []string) int {
	log := logger.NewCLI()
	defer func() { _ = log.Sync() }()
	target := ""
	if len(arguments) > 0 {
		target = arguments[0]
	} else {
		var cfg configuration
		if err := envconfig.Read(&cfg); err != nil {
			log.Error("Invalid healthcheck configuration", zap.Error(err))
			return 1
		}
		if cfg.Port < 1 || cfg.Port > 65535 {
			log.Error("PORT must be between 1 and 65535")
			return 1
		}
		target = "http://127.0.0.1:" + strconv.Itoa(cfg.Port) + "/ready"
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(target)
	if err != nil {
		log.Error("Service readiness request failed")
		return 1
	}
	defer cleanup.Close(response.Body)
	if response.StatusCode != http.StatusOK {
		log.Warn("Service is not ready", zap.Int("status", response.StatusCode))
		return 1
	}
	return 0
}

func main() { os.Exit(check(os.Args[1:])) }
