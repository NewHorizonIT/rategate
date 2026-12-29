package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	testHMAC       = "hmac-secret-hmac-secret-hmac-secret"
	testPGPassword = "pg-password"
	testRedisPass  = "redis-password"
	testToken      = "alice-token"
)

// setSecrets clears any RATEGATE_* variable of the host, then sets valid secrets.
func setSecrets(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "RATEGATE_") {
			t.Setenv(name, "")
		}
	}
	t.Setenv(envKeyHMACSecret, testHMAC)
	t.Setenv(envPostgresPassword, testPGPassword)
	t.Setenv(envRedisPassword, testRedisPass)
	t.Setenv(envAdminTokens, "alice:"+testToken)
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rategate.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantErrors(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("Load() succeeded, want an error")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error does not mention %q:\n%v", w, err)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	setSecrets(t)
	want := Default()
	want.Postgres.Password = testPGPassword
	want.Redis.Password = testRedisPass
	want.Secrets = SecretsConfig{
		KeyHMACSecret: testHMAC,
		AdminTokens:   []AdminToken{{Name: "alice", Token: testToken}},
	}

	for name, path := range map[string]string{
		"no file":       "",
		"empty file":    writeFile(t, ""),
		"empty section": writeFile(t, "redis:\nserver:\n  trusted_proxies:\n"),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestLoadPrecedence(t *testing.T) {
	setSecrets(t)
	path := writeFile(t, `
log:
  level: warn
server:
  proxy_addr: ":9000"
  trusted_proxies: ["10.1.2.3/8", "2001:db8::/32"]
redis:
  addr: redis-file:6379
  timeout: 50ms
limits:
  max_rules: 10
`)
	t.Setenv("RATEGATE_LOG_LEVEL", "debug")
	t.Setenv("RATEGATE_REDIS_ADDR", "redis-env:6379")
	t.Setenv("RATEGATE_LIMITS_MAX_RULES", "20")
	t.Setenv("RATEGATE_KEYCACHE_TTL", "1m")
	t.Setenv("RATEGATE_REDIS_TIMEOUT", "") // empty counts as unset

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	wantPrefixes := Prefixes{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8::/32")}
	for _, c := range []struct {
		name      string
		got, want any
	}{
		{"file over default", cfg.Server.ProxyAddr, ":9000"},
		{"file prefixes", cfg.Server.TrustedProxies, wantPrefixes},
		{"env log level over file", cfg.Log.Level, "debug"},
		{"env over file", cfg.Redis.Addr, "redis-env:6379"},
		{"env int over file", cfg.Limits.MaxRules, 20},
		{"env over default", cfg.KeyCache.TTL, time.Minute},
		{"empty env keeps file", cfg.Redis.Timeout, 50 * time.Millisecond},
		{"default kept", cfg.Redis.DB, 0},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestLoadTrustedProxiesFromEnv(t *testing.T) {
	setSecrets(t)
	t.Setenv("RATEGATE_SERVER_TRUSTED_PROXIES", "10.0.0.0/8, 192.168.0.0/16")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	want := Prefixes{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.0.0/16")}
	if !reflect.DeepEqual(cfg.Server.TrustedProxies, want) {
		t.Errorf("got %v, want %v", cfg.Server.TrustedProxies, want)
	}
}

func TestLoadMissingSecrets(t *testing.T) {
	setSecrets(t)
	for _, name := range []string{envKeyHMACSecret, envPostgresPassword, envRedisPassword, envAdminTokens} {
		t.Setenv(name, "")
	}
	_, err := Load("")
	wantErrors(t, err,
		envKeyHMACSecret+": is required",
		envPostgresPassword+": is required",
		envAdminTokens+": is required",
	)
	if strings.Contains(err.Error(), envRedisPassword) {
		t.Errorf("the Redis password must be optional: %v", err)
	}
}

func TestLoadReportsEveryError(t *testing.T) {
	setSecrets(t)
	path := writeFile(t, `
log:
  level: verbose
server:
  trusted_proxies: [10.0.0.0/99, 10.0.0.1, "::ffff:10.0.0.0/104"]
redis:
  timeout: 30
  adr: typo:6379
auth:
  header: "X API Key"
`)
	t.Setenv("RATEGATE_LIMITS_MAX_RULES", "many")
	t.Setenv("RATEGATE_SNAPSHOT_MIN_RELOAD_INTERVAL", "-1s")
	t.Setenv("RATEGATE_POSTGRES_ADDR", "db")
	t.Setenv("RATEGATE_POSTGRES_SSLMODE", "on")
	t.Setenv("RATEGATE_SERVER_ADMIN_ADDR", ":8080")
	t.Setenv(envKeyHMACSecret, "short")

	_, err := Load(path)
	wantErrors(t, err,
		`"10.0.0.0/99"`, `"10.0.0.1"`, `"::ffff:10.0.0.0/104"`,
		"into time.Duration",
		"field adr not found",
		"log.level: must be one of debug, info, warn, error",
		"auth.header",
		"RATEGATE_LIMITS_MAX_RULES",
		"snapshot.min_reload_interval",
		"postgres.addr",
		"postgres.sslmode",
		"must differ from server.proxy_addr",
		"at least 32 bytes",
	)
}

func TestLoadFileErrors(t *testing.T) {
	setSecrets(t)
	_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	wantErrors(t, err, "read config file")

	_, err = Load(writeFile(t, "server: [unclosed"))
	wantErrors(t, err, "parse config file")
}

func TestLoadRejectsSecretsInFile(t *testing.T) {
	setSecrets(t)
	_, err := Load(writeFile(t, "postgres:\n  password: leaked-value\n"))
	wantErrors(t, err, "field password not found")
	if strings.Contains(err.Error(), "leaked-value") {
		t.Errorf("error leaks the secret: %v", err)
	}
}

func TestParseAdminTokens(t *testing.T) {
	got, err := parseAdminTokens("alice:t1, bob:t2:with-colon")
	if err != nil {
		t.Fatal(err)
	}
	want := []AdminToken{{"alice", "t1"}, {"bob", "t2:with-colon"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %d tokens, want alice and bob", len(got))
	}

	for name, tc := range map[string]struct{ in, want string }{
		"no separator":    {"s3cret", "entry 1: want name:token"},
		"empty name":      {"a:x,:s3cret", "entry 2: want name:token"},
		"empty token":     {"s3cret:", "entry 1: want name:token"},
		"trailing comma":  {"a:s3cret,", "entry 2: want name:token"},
		"whitespace":      {"a: s3cret", "entry 1: must not contain whitespace"},
		"duplicate name":  {"a:s3cret,a:s3cret2", "entry 2: duplicate name"},
		"duplicate token": {"a:s3cret,b:s3cret", "entry 2: duplicate token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseAdminTokens(tc.in)
			wantErrors(t, err, tc.want)
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("error leaks the token: %v", err)
			}
		})
	}
}

func TestMalformedAdminTokensNotReportedAsMissing(t *testing.T) {
	setSecrets(t)
	t.Setenv(envAdminTokens, "malformed")
	_, err := Load("")
	wantErrors(t, err, "entry 1: want name:token")
	if strings.Contains(err.Error(), "is required") {
		t.Errorf("malformed tokens also reported as missing: %v", err)
	}
}

func TestSecretsNeverPrinted(t *testing.T) {
	setSecrets(t)
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}

	outputs := map[string]string{}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		outputs[verb] = fmt.Sprintf(verb, cfg)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	outputs["json"] = string(raw)

	var buf bytes.Buffer
	for name, h := range map[string]slog.Handler{
		"slog json": slog.NewJSONHandler(&buf, nil),
		"slog text": slog.NewTextHandler(&buf, nil),
	} {
		buf.Reset()
		// Log the parts too: they do not go through Config.LogValue.
		slog.New(h).Info("config", "config", cfg, "postgres", cfg.Postgres, "secrets", cfg.Secrets)
		outputs[name] = buf.String()
		if !strings.Contains(buf.String(), "alice") || !strings.Contains(buf.String(), redacted) {
			t.Errorf("%s: want token names and redacted markers: %s", name, buf.String())
		}
	}

	for name, out := range outputs {
		for _, secret := range []string{testHMAC, testPGPassword, testRedisPass, testToken} {
			if strings.Contains(out, secret) || strings.Contains(out, fmt.Sprintf("%x", secret)) {
				t.Errorf("%s leaks %q: %s", name, secret, out)
			}
		}
	}
}

// The example file documents the defaults, so the two must not drift apart.
func TestExampleFileMatchesDefaults(t *testing.T) {
	cfg := Config{}
	if err := decodeFile("../../configs/rategate.example.yaml", &cfg); err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Server.TrustedProxies = Prefixes{}
	if len(cfg.Server.TrustedProxies) == 0 {
		cfg.Server.TrustedProxies = Prefixes{}
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("example file:\n%+v\ndefaults:\n%+v", cfg, want)
	}
}
