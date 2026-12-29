package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// minHMACSecretLen matches the output size of SHA-256.
const minHMACSecretLen = 32

var (
	logLevels = []string{"debug", "info", "warn", "error"}
	sslModes  = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}
)

// validate returns every problem in the configuration.
func (c Config) validate() []error {
	var errs []error
	check := func(name string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}

	if !slices.Contains(logLevels, c.Log.Level) {
		check("log.level", fmt.Errorf("must be one of %s", strings.Join(logLevels, ", ")))
	}

	check("server.proxy_addr", validateAddr(c.Server.ProxyAddr, false))
	check("server.admin_addr", validateAddr(c.Server.AdminAddr, false))
	if c.Server.ProxyAddr != "" && c.Server.ProxyAddr == c.Server.AdminAddr {
		check("server.admin_addr", errors.New("must differ from server.proxy_addr"))
	}
	check("server.shutdown_timeout", positive(c.Server.ShutdownTimeout))

	check("postgres.addr", validateAddr(c.Postgres.Addr, true))
	check("postgres.user", required(c.Postgres.User))
	check("postgres.database", required(c.Postgres.Database))
	if !slices.Contains(sslModes, c.Postgres.SSLMode) {
		check("postgres.sslmode", fmt.Errorf("must be one of %s", strings.Join(sslModes, ", ")))
	}
	check(envPostgresPassword, required(c.Postgres.Password))

	check("redis.addr", validateAddr(c.Redis.Addr, true))
	if c.Redis.DB < 0 {
		check("redis.db", errors.New("must not be negative"))
	}
	check("redis.timeout", positive(c.Redis.Timeout))

	check("auth.header", validateHeaderName(c.Auth.Header))
	check("limits.max_rules", positive(c.Limits.MaxRules))
	check("snapshot.poll_interval", positive(c.Snapshot.PollInterval))
	check("snapshot.min_reload_interval", positive(c.Snapshot.MinReloadInterval))
	check("keycache.capacity", positive(c.KeyCache.Capacity))
	check("keycache.ttl", positive(c.KeyCache.TTL))

	check(envKeyHMACSecret, required(c.Secrets.KeyHMACSecret))
	if n := len(c.Secrets.KeyHMACSecret); n > 0 && n < minHMACSecretLen {
		check(envKeyHMACSecret, fmt.Errorf("must be at least %d bytes", minHMACSecretLen))
	}
	// When the variable is set but malformed, applyEnv has already reported it.
	if len(c.Secrets.AdminTokens) == 0 && os.Getenv(envAdminTokens) == "" {
		check(envAdminTokens, errRequired)
	}
	return errs
}

var errRequired = errors.New("is required")

func required[T ~string](v T) error {
	if v == "" {
		return errRequired
	}
	return nil
}

func positive[T int | int64 | time.Duration](v T) error {
	if v <= 0 {
		return errors.New("must be greater than 0")
	}
	return nil
}

func validateAddr(addr string, needHost bool) error {
	if addr == "" {
		return errRequired
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid address %q, want host:port", addr)
	}
	if needHost && host == "" {
		return fmt.Errorf("address %q has no host", addr)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return fmt.Errorf("address %q: port must be between 1 and 65535", addr)
	}
	return nil
}

// validateHeaderName checks the token syntax of RFC 9110, section 5.6.2.
func validateHeaderName(name string) error {
	if name == "" {
		return errRequired
	}
	for _, r := range name {
		isAlnum := r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !isAlnum && !strings.ContainsRune("!#$%&'*+-.^_`|~", r) {
			return fmt.Errorf("invalid HTTP header name %q", name)
		}
	}
	return nil
}
