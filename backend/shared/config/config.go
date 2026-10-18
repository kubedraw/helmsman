package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kubedraw/helmsman/backend/shared/auth"
	"github.com/kubedraw/helmsman/backend/shared/envconfig"
	"github.com/kubedraw/helmsman/backend/shared/telemetry"
)

type Config struct {
	Telemetry              telemetry.Settings
	BrowserOrigin          string        `env:"BROWSER_ORIGIN"`
	AppName                string        `env:"APP_NAME" env-default:"helmsman"`
	AppVersion             string        `env:"APP_VERSION" env-default:"1.0.0"`
	Env                    string        `env:"ENV" env-default:"development"`
	Port                   int           `env:"PORT" env-default:"8080"`
	DBHost                 string        `env:"DB_HOST" env-default:"localhost"`
	DBPort                 int           `env:"DB_PORT" env-default:"5432"`
	DBUser                 string        `env:"DB_USER" env-default:"helmsman"`
	DBPassword             string        `env:"DB_PASSWORD"`
	DBName                 string        `env:"DB_NAME" env-default:"helmsman"`
	DBSSLMode              string        `env:"DB_SSL_MODE" env-default:"disable"`
	DBSSLRootCert          string        `env:"DB_SSL_ROOT_CERT"`
	RedisHost              string        `env:"REDIS_HOST" env-default:"localhost"`
	RedisPort              int           `env:"REDIS_PORT" env-default:"6379"`
	JWTSecret              string        `env:"JWT_SECRET"`
	JWTExpiry              time.Duration `env:"JWT_EXPIRY" env-default:"1h"`
	JWTIssuer              string        `env:"JWT_ISSUER" env-default:"helmsman-auth"`
	JWTAudience            string        `env:"JWT_AUDIENCE" env-default:"helmsman"`
	HTTPMaxBodyBytes       int64         `env:"HTTP_MAX_BODY_BYTES" env-default:"1048576"`
	HTTPRatePerMinute      int           `env:"HTTP_RATE_PER_MINUTE" env-default:"120"`
	HTTPRateBurst          int           `env:"HTTP_RATE_BURST" env-default:"30"`
	SSHKnownHostsFile      string        `env:"SSH_KNOWN_HOSTS_FILE"`
	ExecutionEnabled       bool          `env:"EXECUTION_ENABLED" env-default:"false"`
	ExecutionInventoryFile string        `env:"EXECUTION_INVENTORY_FILE"`
	AllowLegacyApply       bool          `env:"ALLOW_LEGACY_APPLY" env-default:"false"`
	OIDCIssuer             string        `env:"OIDC_ISSUER"`
	OIDCClientID           string        `env:"OIDC_CLIENT_ID"`
	OIDCClientSecret       string        `env:"OIDC_CLIENT_SECRET"`
	OIDCCallbackURL        string        `env:"OIDC_CALLBACK_URL"`
	OIDCFrontendURL        string        `env:"OIDC_FRONTEND_URL"`
	OIDCAllowLoopbackHTTP  bool          `env:"OIDC_ALLOW_LOOPBACK_HTTP" env-default:"false"`
	portConfigured         bool
}

type environment struct {
	Config
	JWTSecretFile        string `env:"JWT_SECRET_FILE"`
	DBPasswordFile       string `env:"DB_PASSWORD_FILE"`
	OIDCClientSecretFile string `env:"OIDC_CLIENT_SECRET_FILE"`
	PortSource           string `env:"PORT"`
	SSLModeSource        string `env:"DB_SSL_MODE"`
}

func Load() (*Config, error) {
	var input environment
	if err := envconfig.Read(&input); err != nil {
		return nil, err
	}
	cfg := &input.Config
	cfg.portConfigured = input.PortSource != ""
	if cfg.Env == "production" && input.SSLModeSource == "" {
		cfg.DBSSLMode = "verify-full"
	}
	var err error
	cfg.JWTSecret, err = resolveSecret("JWT_SECRET", cfg.JWTSecret, input.JWTSecretFile)
	if err != nil {
		return nil, err
	}
	if err = auth.ValidateSecret(cfg.JWTSecret); err != nil {
		return nil, err
	}
	cfg.DBPassword, err = resolveSecret("DB_PASSWORD", cfg.DBPassword, input.DBPasswordFile)
	if err != nil {
		return nil, err
	}
	cfg.OIDCClientSecret, err = resolveSecret("OIDC_CLIENT_SECRET", cfg.OIDCClientSecret, input.OIDCClientSecretFile)
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]int{
		"PORT": cfg.Port, "DB_PORT": cfg.DBPort, "REDIS_PORT": cfg.RedisPort,
		"HTTP_RATE_PER_MINUTE": cfg.HTTPRatePerMinute, "HTTP_RATE_BURST": cfg.HTTPRateBurst,
	} {
		if value <= 0 {
			return nil, fmt.Errorf("%s must be a positive integer", key)
		}
	}
	if cfg.Port > 65535 || cfg.DBPort > 65535 || cfg.RedisPort > 65535 {
		return nil, fmt.Errorf("ports must be between 1 and 65535")
	}
	if cfg.HTTPMaxBodyBytes <= 0 || cfg.HTTPMaxBodyBytes > 16<<20 {
		return nil, fmt.Errorf("HTTP_MAX_BODY_BYTES must be between 1 and 16777216")
	}
	if cfg.ExecutionEnabled && cfg.ExecutionInventoryFile == "" {
		return nil, fmt.Errorf("EXECUTION_INVENTORY_FILE is required when execution is enabled")
	}
	if cfg.AllowLegacyApply && cfg.Env != "development" {
		return nil, fmt.Errorf("legacy apply is allowed only in development")
	}
	switch cfg.DBSSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return nil, fmt.Errorf("invalid DB_SSL_MODE")
	}
	cfg.BrowserOrigin, err = auth.NormalizeBrowserOrigin(cfg.BrowserOrigin, cfg.Env)
	if err != nil {
		return nil, err
	}
	if cfg.JWTExpiry < time.Minute || cfg.JWTExpiry > 24*time.Hour {
		return nil, fmt.Errorf("JWT_EXPIRY must be between 1m and 24h")
	}
	if err = cfg.Telemetry.Validate(cfg.Env); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) ValidateDatabase() error {
	if c.Env == "production" && c.DBSSLMode != "verify-full" {
		return fmt.Errorf("production database connections require DB_SSL_MODE=verify-full")
	}
	if len(strings.TrimSpace(c.DBPassword)) < 16 || c.DBPassword == "helmsman" {
		return fmt.Errorf("DB_PASSWORD or DB_PASSWORD_FILE must provide a non-default database password of at least 16 bytes")
	}
	return nil
}

func resolveSecret(key, value, path string) (string, error) {
	if value != "" && path != "" {
		return "", fmt.Errorf("set only one of %s and %s_FILE", key, key)
	}
	if path == "" {
		return value, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read %s_FILE", key)
	}
	value = strings.TrimSpace(string(data))
	if value == "" {
		return "", fmt.Errorf("%s_FILE is empty", key)
	}
	return value, nil
}

// DatabaseDSN escapes credentials rather than interpolating them into SQL connection options.
func (c *Config) DatabaseDSN() string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(c.DBUser, c.DBPassword), Host: net.JoinHostPort(c.DBHost, strconv.Itoa(c.DBPort)), Path: "/" + c.DBName}
	mode := c.DBSSLMode
	if mode == "" {
		mode = "disable"
	}
	query := url.Values{"sslmode": {mode}, "connect_timeout": {"5"}, "statement_timeout": {"10000"}, "idle_in_transaction_session_timeout": {"30000"}, "application_name": {c.AppName}}
	if c.DBSSLRootCert != "" {
		query.Set("sslrootcert", c.DBSSLRootCert)
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func (c *Config) Address(fallback int) string {
	port := fallback
	if c.portConfigured {
		port = c.Port
	}
	return fmt.Sprintf(":%d", port)
}
