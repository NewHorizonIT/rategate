package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is the full process configuration.
//
// Fields tagged `yaml:"-"` are secrets: they only come from environment
// variables, and setting them in the YAML file is an error.
type Config struct {
	Log      LogConfig      `yaml:"log"`
	Server   ServerConfig   `yaml:"server"`
	Postgres PostgresConfig `yaml:"postgres"`
	Redis    RedisConfig    `yaml:"redis"`
	Auth     AuthConfig     `yaml:"auth"`
	Limits   LimitsConfig   `yaml:"limits"`
	Snapshot SnapshotConfig `yaml:"snapshot"`
	KeyCache KeyCacheConfig `yaml:"keycache"`
	Secrets  SecretsConfig  `yaml:"-"`
}

// LogConfig configures logging.
type LogConfig struct {
	// Level is the lowest level that is logged: debug, info, warn or error.
	Level string `yaml:"level"`
}

// ServerConfig configures the proxy and admin HTTP servers.
type ServerConfig struct {
	ProxyAddr string `yaml:"proxy_addr"`
	AdminAddr string `yaml:"admin_addr"`
	// TrustedProxies lists the peers whose X-Forwarded-For header is believed.
	// Empty means no peer is trusted.
	TrustedProxies  Prefixes      `yaml:"trusted_proxies"`
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
}

// PostgresConfig configures the Postgres connection.
type PostgresConfig struct {
	Addr     string `yaml:"addr"`
	User     string `yaml:"user"`
	Database string `yaml:"database"`
	SSLMode  string `yaml:"sslmode"`
	Password Secret `yaml:"-"`
}

// RedisConfig configures the Redis connection.
type RedisConfig struct {
	Addr string `yaml:"addr"`
	DB   int    `yaml:"db"`
	// Timeout bounds each rate limit call on the request path.
	Timeout time.Duration `yaml:"timeout"`
	// Password is optional: empty means Redis runs without authentication.
	Password Secret `yaml:"-"`
}

// AuthConfig configures how consumers send their API key.
type AuthConfig struct {
	Header string `yaml:"header"`
}

// LimitsConfig holds safety limits of the gateway itself.
type LimitsConfig struct {
	MaxRules int `yaml:"max_rules"`
}

// SnapshotConfig configures how the in-memory snapshot is refreshed.
type SnapshotConfig struct {
	PollInterval      time.Duration `yaml:"poll_interval"`
	MinReloadInterval time.Duration `yaml:"min_reload_interval"`
}

// KeyCacheConfig configures the API key cache.
type KeyCacheConfig struct {
	// Capacity is the maximum number of cached keys.
	Capacity int64         `yaml:"capacity"`
	TTL      time.Duration `yaml:"ttl"`
}

// SecretsConfig holds secrets that do not belong to a backing service.
type SecretsConfig struct {
	KeyHMACSecret Secret
	AdminTokens   []AdminToken
}

// AdminToken is a named admin API token. Name is recorded in audit logs.
type AdminToken struct {
	Name  string
	Token Secret
}

// Default returns the configuration used when nothing is overridden.
// It is not valid on its own because required secrets have no default.
func Default() Config {
	return Config{
		Log: LogConfig{Level: "info"},
		Server: ServerConfig{
			ProxyAddr:       ":8080",
			AdminAddr:       "127.0.0.1:8081",
			ShutdownTimeout: 30 * time.Second,
		},
		Postgres: PostgresConfig{
			Addr:     "localhost:5432",
			User:     "rategate",
			Database: "rategate",
			SSLMode:  "prefer",
		},
		Redis: RedisConfig{
			Addr:    "localhost:6379",
			Timeout: 30 * time.Millisecond,
		},
		Auth:   AuthConfig{Header: "Authorization"},
		Limits: LimitsConfig{MaxRules: 50000},
		Snapshot: SnapshotConfig{
			PollInterval:      30 * time.Second,
			MinReloadInterval: time.Second,
		},
		KeyCache: KeyCacheConfig{
			Capacity: 100_000,
			TTL:      5 * time.Minute,
		},
	}
}

// Load builds the configuration from defaults, then the YAML file at path, then
// RATEGATE_* environment variables. An empty path skips the file.
//
// The returned error joins every problem found, not just the first one.
func Load(path string) (Config, error) {
	cfg := Default()
	var errs []error

	if path != "" {
		if err := decodeFile(path, &cfg); err != nil {
			// A TypeError means the YAML was readable and only some fields were
			// bad, so keep going to report the remaining problems as well.
			var typeErr *yaml.TypeError
			if !errors.As(err, &typeErr) {
				return Config{}, err
			}
			for _, msg := range typeErr.Errors {
				errs = append(errs, fmt.Errorf("%s: %s", path, msg))
			}
		}
	}

	errs = append(errs, applyEnv(&cfg)...)
	errs = append(errs, cfg.validate()...)
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func decodeFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path) //nolint:gosec
	if err != nil {
		return fmt.Errorf("read config file: %w", err)
	}

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // reject typos and secrets placed in the file
	// io.EOF means the file is empty, which just keeps the defaults.
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("parse config file %s: %w", path, err)
	}
	return nil
}

// LogValue implements slog.LogValuer. Fields are listed explicitly so that a new
// field is absent from logs until someone decides it is safe to print.
func (c Config) LogValue() slog.Value {
	tokenNames := make([]string, len(c.Secrets.AdminTokens))
	for i, t := range c.Secrets.AdminTokens {
		tokenNames[i] = t.Name
	}

	return slog.GroupValue(
		slog.Group("log", "level", c.Log.Level),
		slog.Group("server",
			"proxy_addr", c.Server.ProxyAddr,
			"admin_addr", c.Server.AdminAddr,
			"trusted_proxies", []netip.Prefix(c.Server.TrustedProxies),
			"shutdown_timeout", c.Server.ShutdownTimeout.String(),
		),
		slog.Group("postgres",
			"addr", c.Postgres.Addr,
			"user", c.Postgres.User,
			"database", c.Postgres.Database,
			"sslmode", c.Postgres.SSLMode,
			"password", c.Postgres.Password,
		),
		slog.Group("redis",
			"addr", c.Redis.Addr,
			"db", c.Redis.DB,
			"timeout", c.Redis.Timeout.String(),
			"password", c.Redis.Password,
		),
		slog.Group("auth", "header", c.Auth.Header),
		slog.Group("limits", "max_rules", c.Limits.MaxRules),
		slog.Group("snapshot",
			"poll_interval", c.Snapshot.PollInterval.String(),
			"min_reload_interval", c.Snapshot.MinReloadInterval.String(),
		),
		slog.Group("keycache",
			"capacity", c.KeyCache.Capacity,
			"ttl", c.KeyCache.TTL.String(),
		),
		slog.Any("key_hmac_secret", c.Secrets.KeyHMACSecret),
		slog.Any("admin_token_names", tokenNames),
	)
}
