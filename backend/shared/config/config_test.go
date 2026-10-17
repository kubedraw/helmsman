package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearConfig(t *testing.T) {
	t.Helper()
	for _, name := range []string{"JWT_SECRET", "JWT_SECRET_FILE", "DB_PASSWORD", "DB_PASSWORD_FILE", "PORT", "DB_PORT", "REDIS_PORT", "HTTP_RATE_PER_MINUTE", "HTTP_RATE_BURST", "HTTP_MAX_BODY_BYTES", "JWT_EXPIRY", "JWT_ISSUER", "JWT_AUDIENCE", "ENV", "DB_SSL_MODE", "DB_SSL_ROOT_CERT", "EXECUTION_ENABLED", "EXECUTION_INVENTORY_FILE", "ALLOW_LEGACY_APPLY", "OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_CLIENT_SECRET_FILE", "OIDC_CALLBACK_URL", "OIDC_FRONTEND_URL", "OIDC_ALLOW_LOOPBACK_HTTP", "BROWSER_ORIGIN"} {
		before, exists := os.LookupEnv(name)
		t.Cleanup(func() {
			if exists {
				_ = os.Setenv(name, before)
			} else {
				_ = os.Unsetenv(name)
			}
		})
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSecretsRequiredAndFileConfiguration(t *testing.T) {
	clearConfig(t)
	if _, err := Load(); err == nil {
		t.Fatal("missing JWT secret accepted")
	}
	t.Setenv("JWT_SECRET", "secret")
	if _, err := Load(); err == nil {
		t.Fatal("weak JWT secret accepted")
	}
	t.Setenv("JWT_SECRET", "")
	path := filepath.Join(t.TempDir(), "jwt")
	if err := os.WriteFile(path, []byte(strings.Repeat("a", 48)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JWT_SECRET_FILE", path)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.JWTSecret != strings.Repeat("a", 48) || cfg.JWTIssuer != "helmsman-auth" || cfg.HTTPMaxBodyBytes != 1<<20 {
		t.Fatal("file/default config failed")
	}
	if cfg.ValidateDatabase() == nil {
		t.Fatal("empty DB password accepted")
	}
	cfg.DBPassword = "helmsman"
	if cfg.ValidateDatabase() == nil {
		t.Fatal("default DB password accepted")
	}
	cfg.DBPassword = "short"
	if cfg.ValidateDatabase() == nil {
		t.Fatal("weak DB password accepted")
	}
	cfg.DBPassword = "password with ' spaces & !"
	u, err := url.Parse(cfg.DatabaseDSN())
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if pw != cfg.DBPassword {
		t.Fatal("DSN corrupted password")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("b", 48))
	if _, err := Load(); err == nil {
		t.Fatal("conflicting secret sources accepted")
	}
	t.Setenv("JWT_SECRET", "")
	t.Setenv("JWT_SECRET_FILE", filepath.Join(t.TempDir(), "missing"))
	if _, err := Load(); err == nil {
		t.Fatal("missing secret file accepted")
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"BROWSER_ORIGIN", "https://user:password@app.example.test"}, {"BROWSER_ORIGIN", "https://app.example.test/path"}, {"PORT", "70000"}, {"DB_PORT", "0"}, {"HTTP_MAX_BODY_BYTES", "0"}, {"HTTP_MAX_BODY_BYTES", "16777217"},
		{"HTTP_RATE_PER_MINUTE", "-1"}, {"HTTP_RATE_BURST", "bad"}, {"JWT_EXPIRY", "0"}, {"JWT_EXPIRY", "25h"},
	} {
		t.Run(tc.key+tc.value, func(t *testing.T) {
			clearConfig(t)
			t.Setenv("JWT_SECRET", strings.Repeat("a", 48))
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}

func TestProductionDatabaseRequiresVerifiedTLS(t *testing.T) {
	clearConfig(t)
	t.Setenv("JWT_SECRET", strings.Repeat("a", 48))
	t.Setenv("DB_PASSWORD", strings.Repeat("b", 32))
	t.Setenv("ENV", "production")
	t.Setenv("BROWSER_ORIGIN", "https://helmsman.example.test")
	cfg, e := Load()
	if e != nil || cfg.DBSSLMode != "verify-full" || cfg.ValidateDatabase() != nil {
		t.Fatal(cfg, e)
	}
	t.Setenv("DB_SSL_MODE", "disable")
	cfg, e = Load()
	if e != nil || cfg.ValidateDatabase() == nil {
		t.Fatal("production accepted unverified DB")
	}
	t.Setenv("DB_SSL_MODE", "verify-full")
	t.Setenv("DB_SSL_ROOT_CERT", "/run/secrets/db-ca.crt")
	cfg, e = Load()
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(cfg.DatabaseDSN())
	if u.Query().Get("sslrootcert") != "/run/secrets/db-ca.crt" || u.Query().Get("connect_timeout") != "5" {
		t.Fatal("TLS or timeout missing")
	}
}

func TestTypedEnvironmentPortOverrideAndOIDCSecrets(t *testing.T) {
	clearConfig(t)
	t.Setenv("JWT_SECRET", strings.Repeat("a", 48))
	cfg, err := Load()
	if err != nil || cfg.Address(8081) != ":8081" {
		t.Fatal("service fallback changed", err)
	}
	t.Setenv("PORT", "8099")
	t.Setenv("JWT_EXPIRY", "2h")
	t.Setenv("EXECUTION_ENABLED", "true")
	t.Setenv("EXECUTION_INVENTORY_FILE", "/run/secrets/inventory.json")
	t.Setenv("OIDC_ISSUER", "https://sso.example/realms/helmsman")
	t.Setenv("OIDC_CLIENT_ID", "helmsman")
	t.Setenv("OIDC_ALLOW_LOOPBACK_HTTP", "false")
	path := filepath.Join(t.TempDir(), "oidc-client-secret")
	if err := os.WriteFile(path, []byte("oidc-private-client-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OIDC_CLIENT_SECRET_FILE", path)
	cfg, err = Load()
	if err != nil || cfg.Address(8081) != ":8099" || cfg.JWTExpiry != 2*time.Hour || !cfg.ExecutionEnabled || cfg.OIDCIssuer != "https://sso.example/realms/helmsman" || cfg.OIDCClientSecret != "oidc-private-client-secret" || cfg.OIDCAllowLoopbackHTTP {
		t.Fatal("typed configuration or OIDC secret not loaded", err)
	}
	t.Setenv("OIDC_CLIENT_SECRET", "other-private-client-secret")
	if _, err := Load(); err == nil || strings.Contains(err.Error(), "private-client-secret") {
		t.Fatal("secret conflict accepted or leaked")
	}
}

func TestInvalidTypedEnvironmentDoesNotExposeValues(t *testing.T) {
	for _, key := range []string{"PORT", "JWT_EXPIRY", "EXECUTION_ENABLED", "OIDC_ALLOW_LOOPBACK_HTTP", "BROWSER_ORIGIN"} {
		t.Run(key, func(t *testing.T) {
			clearConfig(t)
			t.Setenv("JWT_SECRET", strings.Repeat("a", 48))
			t.Setenv(key, "private-invalid-value")
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "private-invalid-value") {
				t.Fatal("invalid typed setting accepted or leaked")
			}
		})
	}
}
