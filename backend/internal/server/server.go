package server

import (
	crypto_rand "crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/provider"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

type Server struct {
	cfg          config.Config
	providers    []provider.Provider
	providersMu  sync.RWMutex
	aliases      map[string]aliasTarget
	keysMu       sync.RWMutex
	keys         map[string]apiKeyAuth
	created      int64
	log          *slog.Logger
	limiter      *rateLimiter
	store        *store.DB
	usageSink    UsageSink
	conc         *concurrencyTracker
	adminAuth    *adminAuth
	shutdownOnce sync.Once
	shutdownCh   chan struct{}
	dist         string
	webBase      string
}

func (s *Server) BeginShutdown() {
	s.shutdownOnce.Do(func() {
		close(s.shutdownCh)
	})
}

func New(cfg config.Config) (*Server, error) {
	if len(cfg.Providers) == 0 {
		return nil, fmt.Errorf("no providers configured")
	}
	s, err := newServer(cfg)
	if err != nil {
		return nil, err
	}
	if s.ProviderCount() == 0 {
		return nil, fmt.Errorf("no enabled providers configured")
	}
	return s, nil
}

func NewWithStore(cfg config.Config, st *store.DB) (*Server, error) {
	if err := ensureInitialAPIKey(st); err != nil {
		return nil, err
	}

	n, err := st.CountProviders()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		for _, pc := range cfg.Providers {
			if pc.Name == "" {
				continue
			}
			if _, err := st.CreateProvider(store.FromConfig(pc)); err != nil {
				return nil, fmt.Errorf("seed provider %q: %w", pc.Name, err)
			}
		}
	} else {
		recs, err := st.ListProviders()
		if err != nil {
			return nil, err
		}
		cfgs := make([]config.Provider, 0, len(recs))
		for _, rec := range recs {
			cfgs = append(cfgs, rec.ToConfig())
		}
		cfg.Providers = cfgs
	}

	s, err := newServer(cfg)
	if err != nil {
		return nil, err
	}
	s.store = st
	s.usageSink = st
	if err := s.Reload(); err != nil {
		return nil, err
	}

	s.pruneUsage()
	go func() {
		for range time.NewTicker(24 * time.Hour).C {
			s.pruneUsage()
		}
	}()

	return s, nil
}

const usageRetentionSettingKey = "usage_retention_days"

func (s *Server) usageRetentionDays() int {
	if s.store != nil {
		if v, err := s.store.GetSetting(usageRetentionSettingKey); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				return n
			}
		}
	}
	return s.cfg.Usage.Retention()
}

func (s *Server) pruneUsage() int64 {
	if s.store == nil {
		return 0
	}
	days := s.usageRetentionDays()
	n, err := s.store.PruneUsage(int64(days) * 24 * 3600 * 1000)
	if err != nil {
		slog.Error("usage prune failed", "error", err)
		return 0
	}
	if n > 0 {
		slog.Info("pruned usage events older than the retention window", "days", days, "rows", n)
	}
	return n
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := crypto_rand.Read(b); err != nil {
		seed := fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
		b = []byte(seed)
		for len(b) < n {
			b = append(b, b...)
		}
		b = b[:n]
	}
	const hexdigits = "0123456789abcdef"
	out := make([]byte, 0, n*2)
	for _, c := range b {
		out = append(out, hexdigits[c>>4], hexdigits[c&0xf])
	}
	return string(out)
}

func newServer(cfg config.Config) (*Server, error) {
	logger, err := newLogger(cfg)
	if err != nil {
		return nil, fmt.Errorf("init logger: %w", err)
	}

	web := config.NormalizeWebBaseURL(cfg.Server.WebBaseURL)
	s := &Server{
		cfg:        cfg,
		created:    time.Now().Unix(),
		log:        logger,
		dist:       findWebDist(),
		webBase:    web,
		conc:       newConcurrencyTracker(),
		shutdownCh: make(chan struct{}),
	}
	auth, err := newAdminAuth(logger)
	if err != nil {
		return nil, fmt.Errorf("init admin auth: %w", err)
	}
	s.adminAuth = auth
	if s.dist != "" {
		logger.Info("serving frontend", "dist", s.dist, "path", "/"+web+"/")
	} else {
		logger.Debug("frontend dist not found; serving API only",
			"looked_for", "./dist, ../frontend/dist, ./frontend/dist")
	}
	if cfg.RateLimit.Enabled() {
		s.limiter = newRateLimiter(cfg.RateLimit.Requests, cfg.RateLimit.WindowDuration())
	}

	providers, err := buildProviders(cfg.Providers)
	if err != nil {
		return nil, err
	}
	s.providers = providers

	return s, nil
}

func buildProviders(cfgs []config.Provider) ([]provider.Provider, error) {
	modelOwner := make(map[string]string)
	providerName := make(map[string]bool)

	var providers []provider.Provider
	for _, pc := range cfgs {
		if pc.Enabled != nil && !*pc.Enabled {
			continue
		}
		if pc.Name == "" {
			return nil, fmt.Errorf("provider of type %q has no name", pc.Type)
		}
		if providerName[pc.Name] {
			return nil, fmt.Errorf("duplicate provider name %q", pc.Name)
		}
		providerName[pc.Name] = true

		p, err := provider.New(pc)
		if err != nil {
			return nil, err
		}

		models := p.Models()
		if len(models) == 0 {
			return nil, fmt.Errorf("provider %q declares no models (set models or default_model)", pc.Name)
		}
		for _, m := range models {
			if prev, ok := modelOwner[m]; ok {
				return nil, fmt.Errorf("model %q is claimed by both provider %q and %q", m, prev, pc.Name)
			}
			modelOwner[m] = pc.Name
		}
		providers = append(providers, p)
	}
	return providers, nil
}

type aliasTarget struct {
	Provider string
	Model    string
}

func (s *Server) Reload() error {
	if s.store == nil {
		return errors.New("no settings store attached")
	}
	recs, err := s.store.ListProviders()
	if err != nil {
		return err
	}
	cfgs := make([]config.Provider, 0, len(recs))
	for _, rec := range recs {
		cfgs = append(cfgs, rec.ToConfig())
	}
	providers, err := buildProviders(cfgs)
	if err != nil {
		return err
	}
	aliases, err := s.store.ListAliases()
	if err != nil {
		return err
	}
	index := make(map[string]aliasTarget, len(aliases))
	for _, a := range aliases {
		if a.Enabled {
			index[a.Alias] = aliasTarget{Provider: a.Provider, Model: a.Model}
		}
	}
	s.providersMu.Lock()
	s.providers = providers
	s.aliases = index
	s.providersMu.Unlock()
	if err := s.reloadKeys(); err != nil {
		return err
	}
	s.log.Info("providers reloaded", "enabled", len(providers), "stored", len(recs), "aliases", len(index))
	return nil
}

func (s *Server) ProviderCount() int {
	s.providersMu.RLock()
	defer s.providersMu.RUnlock()
	return len(s.providers)
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	var chat http.Handler = http.HandlerFunc(s.handleChatCompletions)
	if s.limiter != nil {
		chat = s.rateLimitMiddleware(chat)
	}
	api.Handle("POST /v1/chat/completions", chat)
	api.HandleFunc("GET /v1/models", s.handleModels)
	api.HandleFunc("/", handleNotFound)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealth)
	mux.HandleFunc("GET /llm_ping", s.handleLLMPing)
	admin := http.NewServeMux()
	admin.HandleFunc("GET /admin/auth/me", s.handleAdminMe)
	admin.HandleFunc("POST /admin/auth/logout", s.handleAdminLogout)
	admin.HandleFunc("GET /admin/providers", s.handleAdminListProviders)
	admin.HandleFunc("POST /admin/providers", s.handleAdminCreateProvider)
	admin.HandleFunc("PUT /admin/providers/{id}", s.handleAdminUpdateProvider)
	admin.HandleFunc("DELETE /admin/providers/{id}", s.handleAdminDeleteProvider)
	admin.HandleFunc("GET /admin/provider-types", s.handleAdminProviderTypes)
	admin.HandleFunc("GET /admin/gateway", s.handleAdminGateway)
	admin.HandleFunc("GET /admin/settings", s.handleAdminGetSettings)
	admin.HandleFunc("PUT /admin/settings", s.handleAdminUpdateSettings)
	admin.HandleFunc("POST /admin/providers/fetch-models", s.handleAdminFetchModels)
	admin.HandleFunc("GET /admin/usage/summary", s.handleAdminUsageSummary)
	admin.HandleFunc("GET /admin/usage/events", s.handleAdminUsageEvents)
	admin.HandleFunc("GET /admin/model-prices", s.handleAdminListModelPrices)
	admin.HandleFunc("PUT /admin/model-prices", s.handleAdminSetModelPrice)
	admin.HandleFunc("GET /admin/aliases", s.handleAdminListAliases)
	admin.HandleFunc("POST /admin/aliases", s.handleAdminCreateAlias)
	admin.HandleFunc("PUT /admin/aliases/{id}", s.handleAdminUpdateAlias)
	admin.HandleFunc("DELETE /admin/aliases/{id}", s.handleAdminDeleteAlias)
	admin.HandleFunc("GET /admin/keys", s.handleAdminListKeys)
	admin.HandleFunc("POST /admin/keys", s.handleAdminCreateKey)
	admin.HandleFunc("PUT /admin/keys/{id}", s.handleAdminUpdateKey)
	admin.HandleFunc("DELETE /admin/keys/{id}", s.handleAdminDeleteKey)
	mux.Handle("GET /admin/usage/concurrency/stream",
		s.adminEventAuthMiddleware(http.HandlerFunc(s.handleAdminConcurrencyStream)))
	admin.HandleFunc("/", handleNotFound)
	adminRoot := http.NewServeMux()
	adminRoot.HandleFunc("POST /admin/auth/login", s.handleAdminLogin)
	adminRoot.Handle("/", s.adminAuthMiddleware(admin))
	mux.Handle("/admin/", adminRoot)
	mux.Handle("/v1/", s.authMiddleware(api))
	if s.dist != "" {
		mux.HandleFunc("GET /"+s.webBase, s.handleUIRedirect)
		mux.Handle("GET /"+s.webBase+"/", s.uiHandler())
	} else {
		mux.Handle("/", s.authMiddleware(api))
	}

	return loggingMiddleware(s.Logger(), s.usageSink,
		recoverMiddleware(s.Logger(), mux))
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func handleNotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "no such endpoint: "+r.URL.Path)
}

func (s *Server) Logger() *slog.Logger {
	if s.log != nil {
		return s.log
	}
	return slog.Default()
}

func (s *Server) authRequired() bool {
	return !s.cfg.Server.AllowAnonymous
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	if !s.authRequired() {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(withAPIKey(r.Context(), apiKeyAuth{})))
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k, ok := s.lookupAPIKey(providedAPIKey(r))
		if !ok {
			writeError(w, http.StatusUnauthorized, "invalid_api_key", "invalid api key")
			return
		}
		ctx := withAPIKey(r.Context(), k)
		recordAPIKey(ctx, k)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isLoopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

func providedAPIKey(r *http.Request) string {
	if a := r.Header.Get("Authorization"); a != "" {
		const prefix = "Bearer "
		if strings.HasPrefix(a, prefix) {
			return strings.TrimPrefix(a, prefix)
		}
	}
	return r.Header.Get("x-api-key")
}

func (s *Server) resolve(model string) (provider.Provider, string, bool) {
	s.providersMu.RLock()
	defer s.providersMu.RUnlock()
	for _, p := range s.providers {
		for _, m := range p.Models() {
			if m == model {
				return p, model, true
			}
		}
	}
	if tgt, ok := s.aliases[model]; ok {
		for _, p := range s.providers {
			if p.Name() == tgt.Provider {
				return p, tgt.Model, true
			}
		}
	}
	return nil, model, false
}
