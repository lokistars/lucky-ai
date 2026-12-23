package config

import (
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const DefaultUpstreamTimeout = 5 * time.Minute

const (
	DefaultLogMaxSizeMB  = 50
	DefaultLogMaxAgeDays = 7
)

const DefaultUsageRetentionDays = 90

const (
	DefaultShutdownTimeout = 30 * time.Second

	DefaultUpstreamRetries = 1

	DefaultRetryBackoff = 500 * time.Millisecond
)

const (
	DefaultRateLimitWindow = 60 * time.Second
)

const (
	SessionHeader = "X-Session-Id"
	TraceIDHeader = "X-Trace-Id"
)

type Config struct {
	Server    Server    `toml:"server"`
	Log       Log       `toml:"log"`
	Upstream  Upstream  `toml:"upstream"`
	RateLimit RateLimit `toml:"rate_limit"`
	Storage   Storage   `toml:"storage"`
	Usage     Usage     `toml:"usage"`

	Providers []Provider `toml:"providers"`
}

type Storage struct {
	Path string `toml:"path"`
}

type Usage struct {
	RetentionDays int `toml:"retention_days"`
}

func (u Usage) Retention() int {
	if u.RetentionDays <= 0 {
		return DefaultUsageRetentionDays
	}
	return u.RetentionDays
}

type Server struct {
	Listen string `toml:"listen"`

	ShutdownTimeout Duration `toml:"shutdown_timeout"`

	AllowAnonymous bool `toml:"allow_anonymous"`

	WebBaseURL string `toml:"web_base_url"`
}

type Log struct {
	Level string `toml:"level"`

	Format string `toml:"format"`

	Dir string `toml:"dir"`

	MaxSizeMB int `toml:"max_size_mb"`

	MaxAgeDays int `toml:"max_age_days"`
}

type Upstream struct {
	RequestTimeout Duration `toml:"timeout"`

	MaxRetries *int `toml:"retries"`

	Backoff Duration `toml:"retry_backoff"`
}

type RateLimit struct {
	Requests int `toml:"requests"`

	Window Duration `toml:"window"`
}

type Provider struct {
	Name string `toml:"name"`

	Type string `toml:"type"`

	Enabled *bool `toml:"enabled"`

	BaseURL string `toml:"base_url"`
	APIKey  string `toml:"api_key"`

	AuthHeader string `toml:"auth_header"`

	Headers map[string]string `toml:"headers"`

	Models []string `toml:"models"`

	DefaultModel string `toml:"default_model"`

	Delay    Duration `toml:"delay"`
	DelayMin Duration `toml:"delay_min"`
	DelayMax Duration `toml:"delay_max"`

	Extra map[string]any `toml:"extra"`
}

type Duration time.Duration

func (d *Duration) UnmarshalText(text []byte) error {
	v, err := time.ParseDuration(string(text))
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func (d Duration) String() string { return time.Duration(d).String() }

func (s Server) Drain() time.Duration {
	if s.ShutdownTimeout <= 0 {
		return DefaultShutdownTimeout
	}
	return time.Duration(s.ShutdownTimeout)
}

func (u Upstream) Timeout() time.Duration {
	if u.RequestTimeout <= 0 {
		return DefaultUpstreamTimeout
	}
	return time.Duration(u.RequestTimeout)
}

func (u Upstream) Retries() int {
	if u.MaxRetries == nil {
		return DefaultUpstreamRetries
	}
	if *u.MaxRetries < 0 {
		return 0
	}
	return *u.MaxRetries
}

func (u Upstream) RetryBackoff() time.Duration {
	if u.Backoff <= 0 {
		return DefaultRetryBackoff
	}
	return time.Duration(u.Backoff)
}

func (r RateLimit) Enabled() bool { return r.Requests > 0 }

func (r RateLimit) WindowDuration() time.Duration {
	if r.Window <= 0 {
		return DefaultRateLimitWindow
	}
	return time.Duration(r.Window)
}

func (l Log) SlogLevel() slog.Level {
	switch strings.ToLower(strings.TrimSpace(l.Level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func (l Log) MaxSize() int {
	if l.MaxSizeMB <= 0 {
		return DefaultLogMaxSizeMB
	}
	return l.MaxSizeMB
}

func (l Log) MaxAge() int {
	if l.MaxAgeDays <= 0 {
		return DefaultLogMaxAgeDays
	}
	return l.MaxAgeDays
}

func (st Storage) DBPath() string {
	if st.Path == "" {
		return "data/proxy.db"
	}
	return st.Path
}

func Load(path string) (Config, error) {
	var cfg Config
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	expanded, err := expandEnv(string(raw))
	if err != nil {
		return cfg, err
	}
	if err := toml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return cfg, err
	}
	if cfg.Server.Listen == "" {
		cfg.Server.Listen = ":8080"
	}
	cfg.Server.WebBaseURL = NormalizeWebBaseURL(cfg.Server.WebBaseURL)
	if !webBaseRe.MatchString(cfg.Server.WebBaseURL) {
		return cfg, fmt.Errorf("web_base_url %q may only contain letters, digits, dot, underscore, hyphen and slash", cfg.Server.WebBaseURL)
	}
	if first := strings.SplitN(cfg.Server.WebBaseURL, "/", 2)[0]; first == "v1" || first == "admin" {
		return cfg, fmt.Errorf("web_base_url %q collides with an API prefix", cfg.Server.WebBaseURL)
	}
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		for name := range p.Headers {
			if strings.TrimSpace(name) == "" {
				return cfg, fmt.Errorf("provider %q has a custom header with an empty name", p.Name)
			}
		}
	}
	return cfg, nil
}

var envRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

var webBaseRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-/:]*$`)

func NormalizeWebBaseURL(s string) string {
	s = strings.Trim(s, "/")
	if s == "" {
		return "ui"
	}
	return s
}

func expandEnv(s string) (string, error) {
	var missing []string
	var b strings.Builder
	b.Grow(len(s))

	subst := func(seg string) string {
		return envRe.ReplaceAllStringFunc(seg, func(m string) string {
			name := m[2 : len(m)-1]
			v, ok := os.LookupEnv(name)
			if !ok {
				missing = append(missing, name)
			}
			return v
		})
	}

	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '#':
			if j := strings.IndexByte(s[i:], '\n'); j >= 0 {
				b.WriteString(s[i : i+j+1])
				i += j + 1
			} else {
				b.WriteString(s[i:])
				i = len(s)
			}
		case c == '"' || c == '\'':
			end := stringEnd(s, i, c)
			b.WriteString(subst(s[i:end]))
			i = end
		default:
			b.WriteByte(c)
			i++
		}
	}

	if len(missing) > 0 {
		return "", fmt.Errorf("undefined environment variable(s) referenced by config: %s", strings.Join(missing, ", "))
	}
	return b.String(), nil
}

func stringEnd(s string, i int, quote byte) int {
	for j := i + 1; j < len(s); j++ {
		if quote == '"' && s[j] == '\\' && j+1 < len(s) {
			j++
			continue
		}
		if s[j] == quote {
			return j + 1
		}
	}
	return len(s)
}
