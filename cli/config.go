package main

import (
	"errors"
	"os"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/envconfig"
)

type cliConfig struct {
	APIURL    string `env:"HELMSMAN_API_URL" env-default:"http://127.0.0.1:8000/api/v1"`
	Token     string `env:"HELMSMAN_API_TOKEN"`
	TokenFile string `env:"HELMSMAN_API_TOKEN_FILE"`
}

func loadCLIConfig() (*cliConfig, error) {
	var cfg cliConfig
	if err := envconfig.Read(&cfg); err != nil {
		return nil, err
	}
	if cfg.Token != "" && cfg.TokenFile != "" {
		return nil, errors.New("set only one token source")
	}
	if cfg.TokenFile != "" {
		data, err := os.ReadFile(cfg.TokenFile)
		if err != nil {
			return nil, errors.New("cannot read token file")
		}
		cfg.Token = strings.TrimSpace(string(data))
	}
	return &cfg, nil
}
