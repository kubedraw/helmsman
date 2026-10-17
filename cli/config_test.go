package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIEnvironmentAndTokenFile(t *testing.T) {
	t.Setenv("HELMSMAN_API_URL", "https://helmsman.example/api/v1")
	t.Setenv("HELMSMAN_API_TOKEN", "")
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("private-cli-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HELMSMAN_API_TOKEN_FILE", path)
	cfg, err := loadCLIConfig()
	if err != nil || cfg.Token != "private-cli-token" || cfg.APIURL != "https://helmsman.example/api/v1" {
		t.Fatal("CLI environment not loaded", err)
	}
	t.Setenv("HELMSMAN_API_TOKEN", "other-private-token")
	if _, err := loadCLIConfig(); err == nil || strings.Contains(err.Error(), "private-token") {
		t.Fatal("conflicting token sources accepted or leaked")
	}
	t.Setenv("HELMSMAN_API_TOKEN", "")
	t.Setenv("HELMSMAN_API_TOKEN_FILE", filepath.Join(t.TempDir(), "missing-private-token"))
	if _, err := loadCLIConfig(); err == nil || strings.Contains(err.Error(), "missing-private-token") {
		t.Fatal("unreadable token file accepted or path leaked")
	}
}

func TestCLIDefaultAddress(t *testing.T) {
	t.Setenv("HELMSMAN_API_TOKEN", "test-credential")
	t.Setenv("HELMSMAN_API_TOKEN_FILE", "")
	before, present := os.LookupEnv("HELMSMAN_API_URL")
	t.Cleanup(func() {
		if present {
			_ = os.Setenv("HELMSMAN_API_URL", before)
		} else {
			_ = os.Unsetenv("HELMSMAN_API_URL")
		}
	})
	if err := os.Unsetenv("HELMSMAN_API_URL"); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadCLIConfig()
	if err != nil || cfg.APIURL != "http://127.0.0.1:8000/api/v1" {
		t.Fatal("CLI default address changed", err)
	}
}
