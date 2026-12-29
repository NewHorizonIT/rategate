package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variables that carry secrets.
const (
	envPostgresPassword = "RATEGATE_POSTGRES_PASSWORD" //nolint:gosec // variable name, not a credential
	envRedisPassword    = "RATEGATE_REDIS_PASSWORD"    //nolint:gosec // variable name, not a credential
	envKeyHMACSecret    = "RATEGATE_KEY_HMAC_SECRET"   //nolint:gosec // variable name, not a credential
	envAdminTokens      = "RATEGATE_ADMIN_TOKENS"      //nolint:gosec // variable name, not a credential
)

// applyEnv overrides cfg with RATEGATE_* variables. A variable set to the empty
// string counts as unset, because docker compose passes missing values that way.
//
// Unknown RATEGATE_* variables are ignored: Kubernetes injects names such as
// RATEGATE_SERVICE_HOST for a service called "rategate".
func applyEnv(cfg *Config) []error {
	vars := []struct {
		name string
		set  func(string) error
	}{
		{"RATEGATE_LOG_LEVEL", setString(&cfg.Log.Level)},
		{"RATEGATE_SERVER_PROXY_ADDR", setString(&cfg.Server.ProxyAddr)},
		{"RATEGATE_SERVER_ADMIN_ADDR", setString(&cfg.Server.AdminAddr)},
		{"RATEGATE_SERVER_TRUSTED_PROXIES", setPrefixes(&cfg.Server.TrustedProxies)},
		{"RATEGATE_SERVER_SHUTDOWN_TIMEOUT", setDuration(&cfg.Server.ShutdownTimeout)},
		{"RATEGATE_POSTGRES_ADDR", setString(&cfg.Postgres.Addr)},
		{"RATEGATE_POSTGRES_USER", setString(&cfg.Postgres.User)},
		{"RATEGATE_POSTGRES_DATABASE", setString(&cfg.Postgres.Database)},
		{"RATEGATE_POSTGRES_SSLMODE", setString(&cfg.Postgres.SSLMode)},
		{envPostgresPassword, setString(&cfg.Postgres.Password)},
		{"RATEGATE_REDIS_ADDR", setString(&cfg.Redis.Addr)},
		{"RATEGATE_REDIS_DB", setInt(&cfg.Redis.DB)},
		{"RATEGATE_REDIS_TIMEOUT", setDuration(&cfg.Redis.Timeout)},
		{envRedisPassword, setString(&cfg.Redis.Password)},
		{"RATEGATE_AUTH_HEADER", setString(&cfg.Auth.Header)},
		{"RATEGATE_LIMITS_MAX_RULES", setInt(&cfg.Limits.MaxRules)},
		{"RATEGATE_SNAPSHOT_POLL_INTERVAL", setDuration(&cfg.Snapshot.PollInterval)},
		{"RATEGATE_SNAPSHOT_MIN_RELOAD_INTERVAL", setDuration(&cfg.Snapshot.MinReloadInterval)},
		{"RATEGATE_KEYCACHE_CAPACITY", setInt(&cfg.KeyCache.Capacity)},
		{"RATEGATE_KEYCACHE_TTL", setDuration(&cfg.KeyCache.TTL)},
		{envKeyHMACSecret, setString(&cfg.Secrets.KeyHMACSecret)},
		{envAdminTokens, setAdminTokens(&cfg.Secrets.AdminTokens)},
	}

	var errs []error
	for _, v := range vars {
		value := os.Getenv(v.name)
		if value == "" {
			continue
		}
		if err := v.set(value); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", v.name, err))
		}
	}
	return errs
}

func setString[T ~string](dst *T) func(string) error {
	return func(v string) error {
		*dst = T(v)
		return nil
	}
}

func setInt[T int | int64](dst *T) func(string) error {
	return func(v string) error {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || int64(T(n)) != n {
			return fmt.Errorf("invalid integer %q", v)
		}
		*dst = T(n)
		return nil
	}
}

func setDuration(dst *time.Duration) func(string) error {
	return func(v string) error {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("invalid duration %q (examples: 30ms, 5m)", v)
		}
		*dst = d
		return nil
	}
}

func setPrefixes(dst *Prefixes) func(string) error {
	return func(v string) error {
		prefixes, errs := parsePrefixes(strings.Split(v, ","))
		if len(errs) > 0 {
			return errors.Join(errs...)
		}
		*dst = prefixes
		return nil
	}
}

func setAdminTokens(dst *[]AdminToken) func(string) error {
	return func(v string) error {
		tokens, err := parseAdminTokens(v)
		if err != nil {
			return err
		}
		*dst = tokens
		return nil
	}
}

// parseAdminTokens parses "name1:token1,name2:token2".
//
// Errors only give the position of the bad entry. Even the name is unsafe to
// print: in a malformed entry it may be the token itself.
func parseAdminTokens(s string) ([]AdminToken, error) {
	var (
		tokens     []AdminToken
		errs       []error
		seenNames  = map[string]bool{}
		seenTokens = map[string]bool{}
	)
	for i, entry := range strings.Split(s, ",") {
		name, token, ok := strings.Cut(strings.TrimSpace(entry), ":")
		switch {
		case !ok || name == "" || token == "":
			errs = append(errs, fmt.Errorf("entry %d: want name:token", i+1))
		case strings.ContainsAny(name+token, " \t\r\n"):
			errs = append(errs, fmt.Errorf("entry %d: must not contain whitespace", i+1))
		case seenNames[name]:
			errs = append(errs, fmt.Errorf("entry %d: duplicate name", i+1))
		case seenTokens[token]:
			// A shared token would make the audit log actor ambiguous.
			errs = append(errs, fmt.Errorf("entry %d: duplicate token", i+1))
		default:
			seenNames[name], seenTokens[token] = true, true
			tokens = append(tokens, AdminToken{Name: name, Token: Secret(token)})
		}
	}
	return tokens, errors.Join(errs...)
}
