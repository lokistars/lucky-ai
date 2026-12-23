package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadProviderExtraInlineTable(t *testing.T) {
	content := `
api_key = "k"
[[providers]]
name = "claude"
type = "claude"
api_key = "k"
models = ["claude-sonnet-4-5"]
extra = { max_tokens = 4096, temperature = 0.7 }
`
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 1 {
		t.Fatalf("providers = %d, want 1", len(cfg.Providers))
	}

	extra := cfg.Providers[0].Extra
	if extra == nil {
		t.Fatal("extra is nil")
	}
	if v, ok := extra["max_tokens"].(int64); !ok || v != 4096 {
		t.Fatalf("max_tokens = %#v (%T), want int64 4096", extra["max_tokens"], extra["max_tokens"])
	}
	if v, ok := extra["temperature"].(float64); !ok || v != 0.7 {
		t.Fatalf("temperature = %#v (%T), want float64 0.7", extra["temperature"], extra["temperature"])
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadRejectsUndefinedEnvVar(t *testing.T) {
	t.Setenv("PROXY_API_KEY", "set")
	os.Unsetenv("DEFINITELY_UNSET_VAR")
	p := writeConfig(t, `
api_key = "${DEFINITELY_UNSET_VAR}"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	if _, err := Load(p); err == nil {
		t.Fatal("expected an error for an undefined environment variable")
	}
}

func TestLoadIgnoresEnvVarsInComments(t *testing.T) {
	os.Unsetenv("COMMENTED_PROVIDER_KEY")
	p := writeConfig(t, `
api_key = "k"
# [[providers]]
# name    = "claude"
# type    = "claude"
# api_key = "${COMMENTED_PROVIDER_KEY}"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	if _, err := Load(p); err != nil {
		t.Fatalf("a commented-out ${VAR} must not fail the load: %v", err)
	}
}

func TestLoadExpandsValueBeforeTrailingComment(t *testing.T) {
	t.Setenv("ACTIVE_VAR", "active-value")
	p := writeConfig(t, `
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
api_key = "${ACTIVE_VAR}"   # trailing comment
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers[0].APIKey != "active-value" {
		t.Fatalf("provider api_key = %q, want active-value", cfg.Providers[0].APIKey)
	}
}

func TestLoadIgnoresLegacyRootAPIKey(t *testing.T) {
	p := writeConfig(t, `
api_key = ""
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	if _, err := Load(p); err != nil {
		t.Fatalf("Load with legacy api_key: %v", err)
	}
}

func TestLoadAllowsExplicitAnonymous(t *testing.T) {
	p := writeConfig(t, `
[server]
allow_anonymous = true
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	if _, err := Load(p); err != nil {
		t.Fatalf("allow_anonymous should permit an empty api_key: %v", err)
	}
}

func TestLoadNestedSections(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"

[server]
listen = ":9090"
shutdown_timeout = "15s"

[log]
level = "debug"
format = "json"
dir = "/tmp/proxy-logs"
max_size_mb = 10
max_age_days = 3

[upstream]
timeout = "90s"
retries = 2
retry_backoff = "200ms"

[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Listen != ":9090" {
		t.Fatalf("listen = %q, want :9090", cfg.Server.Listen)
	}
	if got := cfg.Server.Drain(); got != 15*time.Second {
		t.Fatalf("drain = %v, want 15s", got)
	}
	if cfg.Log.Level != "debug" || cfg.Log.Format != "json" || cfg.Log.Dir != "/tmp/proxy-logs" ||
		cfg.Log.MaxSize() != 10 || cfg.Log.MaxAge() != 3 {
		t.Fatalf("log = %+v, want nested fields decoded", cfg.Log)
	}
	if got := cfg.Upstream.Timeout(); got != 90*time.Second {
		t.Fatalf("upstream timeout = %v, want 90s", got)
	}
	if got := cfg.Upstream.Retries(); got != 2 {
		t.Fatalf("upstream retries = %d, want 2", got)
	}
	if got := cfg.Upstream.RetryBackoff(); got != 200*time.Millisecond {
		t.Fatalf("upstream retry_backoff = %v, want 200ms", got)
	}
}

func TestLoadDefaults(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Listen != ":8080" {
		t.Fatalf("listen default = %q, want :8080", cfg.Server.Listen)
	}
	if got := cfg.Server.Drain(); got != DefaultShutdownTimeout {
		t.Fatalf("drain default = %v, want %v", got, DefaultShutdownTimeout)
	}
	if got := cfg.Upstream.Timeout(); got != DefaultUpstreamTimeout {
		t.Fatalf("timeout default = %v, want %v", got, DefaultUpstreamTimeout)
	}
	if got := cfg.Upstream.Retries(); got != DefaultUpstreamRetries {
		t.Fatalf("retries default = %d, want %d", got, DefaultUpstreamRetries)
	}
	if got := cfg.Log.MaxSize(); got != DefaultLogMaxSizeMB {
		t.Fatalf("log max size default = %d, want %d", got, DefaultLogMaxSizeMB)
	}
	if got := cfg.Log.MaxAge(); got != DefaultLogMaxAgeDays {
		t.Fatalf("log max age default = %d, want %d", got, DefaultLogMaxAgeDays)
	}
	if got := cfg.Usage.Retention(); got != DefaultUsageRetentionDays {
		t.Fatalf("usage retention default = %d, want %d", got, DefaultUsageRetentionDays)
	}
}

func TestLoadUsageRetention(t *testing.T) {
	p := writeConfig(t, `
[usage]
retention_days = 30
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Usage.Retention(); got != 30 {
		t.Fatalf("usage retention = %d, want 30", got)
	}
}

func TestUpstreamRetriesZeroDisables(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"
[upstream]
retries = 0
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Upstream.Retries(); got != 0 {
		t.Fatalf("retries = %d, want 0", got)
	}
}

func TestLoadRateLimit(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"
[rate_limit]
requests = 50
window = "60s"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.RateLimit.Enabled() {
		t.Fatal("rate_limit with requests=50 should be enabled")
	}
	if cfg.RateLimit.Requests != 50 {
		t.Fatalf("requests = %d, want 50", cfg.RateLimit.Requests)
	}
	if got := cfg.RateLimit.WindowDuration(); got != 60*time.Second {
		t.Fatalf("window = %v, want 60s", got)
	}
}

func TestLoadProviderLatency(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"
[[providers]]
name = "deepseek"
type = "deepseek"
base_url = "https://example.com/v1"
models = ["m"]
delay = "2m"
[[providers]]
name = "slow"
type = "mock"
models = ["s"]
delay_min = "1m"
delay_max = "3m"
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := time.Duration(cfg.Providers[0].Delay); got != 2*time.Minute {
		t.Fatalf("deepseek delay = %v, want 2m", got)
	}
	if got := time.Duration(cfg.Providers[1].DelayMin); got != time.Minute {
		t.Fatalf("delay_min = %v, want 1m", got)
	}
	if got := time.Duration(cfg.Providers[1].DelayMax); got != 3*time.Minute {
		t.Fatalf("delay_max = %v, want 3m", got)
	}
}

func TestRateLimitDefaults(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"
[rate_limit]
requests = 10
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.RateLimit.WindowDuration(); got != DefaultRateLimitWindow {
		t.Fatalf("default window = %v, want %v", got, DefaultRateLimitWindow)
	}

	none := writeConfig(t, `
api_key = "k"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
`)
	cfg2, err := Load(none)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.RateLimit.Enabled() {
		t.Fatal("rate limiting must be disabled when [rate_limit] is absent")
	}
}

func TestLoadProviderHeaders(t *testing.T) {
	t.Setenv("TENANT_HEADER", "team-a")
	p := writeConfig(t, `
api_key = "k"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
headers = { "X-Tenant" = "${TENANT_HEADER}", "X-Api-Version" = "2024-10-21" }
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	h := cfg.Providers[0].Headers
	if h["X-Tenant"] != "team-a" {
		t.Fatalf("X-Tenant = %q, want team-a", h["X-Tenant"])
	}
	if h["X-Api-Version"] != "2024-10-21" {
		t.Fatalf("X-Api-Version = %q, want 2024-10-21", h["X-Api-Version"])
	}
}

func TestLoadRejectsEmptyHeaderName(t *testing.T) {
	p := writeConfig(t, `
api_key = "k"
[[providers]]
name = "p"
type = "openai-compat"
base_url = "http://upstream"
models = ["m"]
headers = { "" = "v" }
`)
	if _, err := Load(p); err == nil {
		t.Fatal("empty header name should be rejected")
	}
}

func TestNormalizeWebBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"":         "ui",
		"/ui":      "ui",
		"ui/":      "ui",
		"/ui/":     "ui",
		"console":  "console",
		"/ops/ui/": "ops/ui",
	} {
		if got := NormalizeWebBaseURL(in); got != want {
			t.Errorf("NormalizeWebBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadWebBaseURLValidation(t *testing.T) {
	write := func(web string) (string, error) {
		p := filepath.Join(t.TempDir(), "config.toml")
		err := os.WriteFile(p, []byte("api_key = \"k\"\n\n[server]\nlisten = \":8080\"\nweb_base_url = "+web+"\n"), 0o644)
		if err != nil {
			t.Fatal(err)
		}
		_, err = Load(p)
		return p, err
	}
	if _, err := write(`"console"`); err != nil {
		t.Fatalf("valid web_base_url rejected: %v", err)
	}
	if _, err := write(`"v1"`); err == nil {
		t.Fatal("web_base_url = v1 should be rejected")
	}
	if _, err := write(`"admin"`); err == nil {
		t.Fatal("web_base_url = admin should be rejected")
	}
	if _, err := write(`"bad{name}"`); err == nil {
		t.Fatal("web_base_url with mux metacharacters should be rejected")
	}
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte("api_key = \"k\"\n\n[server]\nlisten = \":8080\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.WebBaseURL != "ui" {
		t.Fatalf("default WebBaseURL = %q, want ui", cfg.Server.WebBaseURL)
	}
}
