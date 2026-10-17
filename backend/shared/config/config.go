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
)

type Config struct {
	AppName                string
	AppVersion             string
	Env                    string
	Port                   int
	DBHost                 string
	DBPort                 int
	DBUser                 string
	DBPassword             string
	DBName                 string
	DBSSLMode              string
	DBSSLRootCert          string
	RedisHost              string
	RedisPort              int
	JWTSecret              string
	JWTExpiry              time.Duration
	JWTIssuer              string
	JWTAudience            string
	HTTPMaxBodyBytes       int64
	HTTPRatePerMinute      int
	HTTPRateBurst          int
	SSHKnownHostsFile      string
	ExecutionEnabled       bool
	ExecutionInventoryFile string
	AllowLegacyApply       bool
}

func Load() (*Config, error) {
	secret, err := readSecret("JWT_SECRET")
	if err != nil {
		return nil, err
	}
	if err := auth.ValidateSecret(secret); err != nil {
		return nil, err
	}
	password, err := readSecret("DB_PASSWORD")
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		AppName: getEnv("APP_NAME", "helmsman"), AppVersion: getEnv("APP_VERSION", "1.0.0"),
		Env:    getEnv("ENV", "development"),
		DBHost: getEnv("DB_HOST", "localhost"), DBUser: getEnv("DB_USER", "helmsman"),
		DBPassword: password, DBName: getEnv("DB_NAME", "helmsman"),
		RedisHost: getEnv("REDIS_HOST", "localhost"), JWTSecret: secret,
		JWTIssuer: getEnv("JWT_ISSUER", "helmsman-auth"), JWTAudience: getEnv("JWT_AUDIENCE", "helmsman"),
		SSHKnownHostsFile: os.Getenv("SSH_KNOWN_HOSTS_FILE"),
	}
	for _, field := range []struct {
		key      string
		fallback int
		dst      *int
	}{
		{"PORT", 8080, &cfg.Port}, {"DB_PORT", 5432, &cfg.DBPort}, {"REDIS_PORT", 6379, &cfg.RedisPort},
		{"HTTP_RATE_PER_MINUTE", 120, &cfg.HTTPRatePerMinute}, {"HTTP_RATE_BURST", 30, &cfg.HTTPRateBurst},
	} {
		value := field.fallback
		if raw := os.Getenv(field.key); raw != "" {
			value, err = strconv.Atoi(raw)
			if err != nil {
				return nil, fmt.Errorf("%s must be a positive integer", field.key)
			}
		}
		if value <= 0 {
			return nil, fmt.Errorf("%s must be a positive integer", field.key)
		}
		*field.dst = value
	}
	if cfg.Port > 65535 || cfg.DBPort > 65535 || cfg.RedisPort > 65535 {
		return nil, fmt.Errorf("ports must be between 1 and 65535")
	}
	cfg.HTTPMaxBodyBytes = 1 << 20
	if raw := os.Getenv("HTTP_MAX_BODY_BYTES"); raw != "" {
		cfg.HTTPMaxBodyBytes, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || cfg.HTTPMaxBodyBytes <= 0 || cfg.HTTPMaxBodyBytes > 16<<20 {
			return nil, fmt.Errorf("HTTP_MAX_BODY_BYTES must be between 1 and 16777216")
		}
	}
	for key, dst := range map[string]*bool{"EXECUTION_ENABLED": &cfg.ExecutionEnabled, "ALLOW_LEGACY_APPLY": &cfg.AllowLegacyApply} {
		if raw := os.Getenv(key); raw != "" {
			value, e := strconv.ParseBool(raw)
			if e != nil {
				return nil, fmt.Errorf("%s must be true or false", key)
			}
			*dst = value
		}
	}
	cfg.ExecutionInventoryFile = os.Getenv("EXECUTION_INVENTORY_FILE")
	if cfg.ExecutionEnabled && cfg.ExecutionInventoryFile == "" {
		return nil, fmt.Errorf("EXECUTION_INVENTORY_FILE is required when execution is enabled")
	}
	if cfg.AllowLegacyApply && cfg.Env != "development" {
		return nil, fmt.Errorf("legacy apply is allowed only in development")
	}
	cfg.DBSSLMode = getEnv("DB_SSL_MODE", "disable")
	if cfg.Env == "production" {
		cfg.DBSSLMode = getEnv("DB_SSL_MODE", "verify-full")
	}
	cfg.DBSSLRootCert = os.Getenv("DB_SSL_ROOT_CERT")
	switch cfg.DBSSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return nil, fmt.Errorf("invalid DB_SSL_MODE")
	}
	cfg.JWTExpiry = time.Hour
	if raw := os.Getenv("JWT_EXPIRY"); raw != "" {
		cfg.JWTExpiry, err = time.ParseDuration(raw)
		if err != nil || cfg.JWTExpiry < time.Minute || cfg.JWTExpiry > 24*time.Hour {
			return nil, fmt.Errorf("JWT_EXPIRY must be between 1m and 24h")
		}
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

func ReadSecret(key string) (string, error) { return readSecret(key) }

func readSecret(key string) (string, error) {
	value, path := os.Getenv(key), os.Getenv(key+"_FILE")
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

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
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
	if os.Getenv("PORT") != "" {
		port = c.Port
	}
	return fmt.Sprintf(":%d", port)
}
