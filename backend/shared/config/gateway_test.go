package config

import (
	"os"
	"strings"
	"testing"
)

func TestGatewayDefaultsAndValidatedUpstreams(t *testing.T) {
	for _, name := range []string{"AUTH_URL", "STORAGE_URL", "TOPOLOGY_URL", "PROVISIONER_URL", "EXECUTOR_URL", "CATALOG_URL"} {
		before, present := os.LookupEnv(name)
		t.Cleanup(func() {
			if present {
				_ = os.Setenv(name, before)
			} else {
				_ = os.Unsetenv(name)
			}
		})
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := LoadGateway()
	if err != nil || cfg.Auth != "http://helmsman-auth:8081" || len(cfg.Endpoints()) != 6 {
		t.Fatal("gateway defaults changed", err)
	}
	t.Setenv("AUTH_URL", "https://auth.example/")
	cfg, err = LoadGateway()
	if err != nil || cfg.Endpoints()["auth"] != "https://auth.example" {
		t.Fatal("upstream environment not applied", err)
	}
	for _, address := range []string{"file:///tmp/private-upstream", "https://user:private-password@auth.example", "http://auth.example?secret=private-query", "bad-private-value"} {
		t.Setenv("AUTH_URL", address)
		_, err := LoadGateway()
		if err == nil || strings.Contains(err.Error(), "private-") {
			t.Fatal("invalid upstream accepted or leaked")
		}
	}
}
