package envconfig

import (
	"strings"
	"testing"
	"time"
)

func TestTypedFieldsAndSanitizedErrors(t *testing.T) {
	var cfg struct {
		Port    int           `env:"TEST_ENVCONFIG_PORT"`
		Enabled bool          `env:"TEST_ENVCONFIG_ENABLED"`
		Timeout time.Duration `env:"TEST_ENVCONFIG_TIMEOUT"`
	}
	t.Setenv("TEST_ENVCONFIG_PORT", "8123")
	t.Setenv("TEST_ENVCONFIG_ENABLED", "true")
	t.Setenv("TEST_ENVCONFIG_TIMEOUT", "5s")
	if err := Read(&cfg); err != nil || cfg.Port != 8123 || !cfg.Enabled || cfg.Timeout != 5*time.Second {
		t.Fatal("typed environment failed", err)
	}
	for _, name := range []string{"TEST_ENVCONFIG_PORT", "TEST_ENVCONFIG_ENABLED", "TEST_ENVCONFIG_TIMEOUT"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "must-not-leak-private-value")
			err := Read(&cfg)
			if err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "private-value") {
				t.Fatal("configuration error missing name or leaking value")
			}
		})
	}
}
