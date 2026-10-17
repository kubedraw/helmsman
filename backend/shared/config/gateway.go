package config

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/kubedraw/helmsman/backend/shared/envconfig"
)

type Gateway struct {
	Auth        string `env:"AUTH_URL" env-default:"http://helmsman-auth:8081"`
	Storage     string `env:"STORAGE_URL" env-default:"http://helmsman-storage:8080"`
	Topology    string `env:"TOPOLOGY_URL" env-default:"http://helmsman-topology:8082"`
	Provisioner string `env:"PROVISIONER_URL" env-default:"http://helmsman-provisioner:8083"`
	Executor    string `env:"EXECUTOR_URL" env-default:"http://helmsman-executor:8084"`
	Catalog     string `env:"CATALOG_URL" env-default:"http://helmsman-catalog:8085"`
}

func LoadGateway() (*Gateway, error) {
	var cfg Gateway
	if err := envconfig.Read(&cfg); err != nil {
		return nil, err
	}
	for name, endpoint := range cfg.Endpoints() {
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
			u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid %s upstream URL", name)
		}
	}
	return &cfg, nil
}

func (c *Gateway) Endpoints() map[string]string {
	return map[string]string{
		"auth": strings.TrimRight(c.Auth, "/"), "storage": strings.TrimRight(c.Storage, "/"),
		"topology": strings.TrimRight(c.Topology, "/"), "provisioner": strings.TrimRight(c.Provisioner, "/"),
		"executor": strings.TrimRight(c.Executor, "/"), "catalog": strings.TrimRight(c.Catalog, "/"),
	}
}
