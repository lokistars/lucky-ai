package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func adminEnv(t *testing.T, authKey string, loopbackListen bool) (*Server, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	t.Setenv("LUCKY_ADMIN_PASSWORD", "test-admin-password")
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if authKey != "" {
		if _, err := st.CreateAPIKey(store.APIKeyRecord{
			Name: "test", Key: authKey, Enabled: true, Models: []string{},
		}); err != nil {
			t.Fatal(err)
		}
	}

	cfg := config.Config{}
	if loopbackListen {
		cfg.Server.Listen = "127.0.0.1:8889"
	} else {
		cfg.Server.Listen = ":8889"
	}

	s, err := NewWithStore(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	adminToken := loginAdminForTest(t, h, "test-admin-password")

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(path, "/admin/") {
			req.Header.Set("Authorization", "Bearer "+adminToken)
		} else if authKey != "" {
			req.Header.Set("Authorization", "Bearer "+authKey)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	return s, do
}

func loginAdminForTest(t *testing.T, h http.Handler, password string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": adminUsername, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/auth/login", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("admin login: %d %s", w.Code, w.Body.String())
	}
	var resp adminLoginResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Token == "" {
		t.Fatal("admin login returned empty token")
	}
	return resp.Token
}

func issueAdminTokenForTest(t *testing.T, s *Server) string {
	t.Helper()
	if s.adminAuth == nil {
		t.Fatal("server has no admin auth")
	}
	token, _, err := s.adminAuth.issueToken()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestAdminProviderLifecycle(t *testing.T) {
	_, do := adminEnv(t, "k", true)

	w := do(http.MethodGet, "/admin/provider-types", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "openai-compat") || !strings.Contains(w.Body.String(), "mock") {
		t.Fatalf("types: %d %s", w.Code, w.Body.String())
	}

	w = do(http.MethodPost, "/admin/providers", `{"name":"p1","type":"mock","models":["m1"],"base_url":"","api_key":"sk-secret"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if w.Code == http.StatusCreated && !strings.Contains(w.Body.String(), `"id":1`) {
		t.Fatalf("create response missing id: %s", w.Body.String())
	}
	w = do(http.MethodGet, "/v1/models", "")
	if !strings.Contains(w.Body.String(), "m1") {
		t.Fatalf("models after create: %s", w.Body.String())
	}

	w = do(http.MethodGet, "/admin/providers", "")
	var list struct {
		Providers []struct {
			ID        int64  `json:"id"`
			APIKey    string `json:"api_key"`
			HasAPIKey bool   `json:"has_api_key"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Providers) != 1 || list.Providers[0].APIKey != "" || !list.Providers[0].HasAPIKey {
		t.Fatalf("list should mask the key: %s", w.Body.String())
	}

	w = do(http.MethodPut, "/admin/providers/1", `{"name":"p1","type":"mock","models":["m1","m2"],"enabled":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodGet, "/admin/providers", "")
	if !strings.Contains(w.Body.String(), `"has_api_key":true`) {
		t.Fatalf("key lost after update without api_key: %s", w.Body.String())
	}
	w = do(http.MethodGet, "/v1/models", "")
	if !strings.Contains(w.Body.String(), "m2") {
		t.Fatalf("models after update: %s", w.Body.String())
	}

	w = do(http.MethodPut, "/admin/providers/1", `{"name":"p1","type":"mock","models":["m1","m2"],"enabled":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodGet, "/v1/models", "")
	if strings.Contains(w.Body.String(), "m1") {
		t.Fatalf("disabled provider still advertises models: %s", w.Body.String())
	}

	w = do(http.MethodDelete, "/admin/providers/1", "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodGet, "/admin/providers", "")
	if !strings.Contains(w.Body.String(), `"providers":[]`) && !strings.Contains(w.Body.String(), `"providers": null`) {
		t.Fatalf("list after delete: %s", w.Body.String())
	}
}

func TestAdminValidation(t *testing.T) {
	_, do := adminEnv(t, "", true)

	w := do(http.MethodPost, "/admin/providers", `{"name":"x","type":"nope","models":["m"]}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown type: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodPost, "/admin/providers", `{"name":"x","type":"mock"}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("no models: %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/admin/providers", `{"name":"p","type":"mock","models":["m"]}`); w.Code != http.StatusCreated {
		t.Fatalf("first create: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodPost, "/admin/providers", `{"name":"p","type":"mock","models":["m2"]}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate name: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodPost, "/admin/providers", `{"name":"q","type":"mock","models":["m"]}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate model: %d %s", w.Code, w.Body.String())
	}
	w = do(http.MethodPut, "/admin/providers/abc", `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad id: %d %s", w.Code, w.Body.String())
	}
}

func TestAdminAuthOnWildcardBinding(t *testing.T) {
	s, do := adminEnv(t, "k", false)

	req := httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated admin on wildcard: %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodGet, "/admin/providers", ""); w.Code != http.StatusOK {
		t.Fatalf("authenticated admin: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /v1 on wildcard: %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodGet, "/v1/models", ""); w.Code != http.StatusOK {
		t.Fatalf("authed /v1: %d %s", w.Code, w.Body.String())
	}
}

func TestReloadKeepsOldProvidersOnError(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := config.Config{Server: config.Server{Listen: "127.0.0.1:8889"}}
	s, err := NewWithStore(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateProvider(store.ProviderRecord{Name: "p", Type: "mock", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if s.ProviderCount() != 1 {
		t.Fatalf("ProviderCount = %d, want 1", s.ProviderCount())
	}

	if _, err := st.CreateProvider(store.ProviderRecord{Name: "q", Type: "mock", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err == nil {
		t.Fatal("reload with duplicate model succeeded")
	}
	if s.ProviderCount() != 1 {
		t.Fatalf("ProviderCount after failed reload = %d, want 1", s.ProviderCount())
	}
}

func TestAdminFetchModels(t *testing.T) {
	var lastAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		lastAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"probe-b"},{"id":"probe-a"}]}`))
	}))
	defer upstream.Close()

	_, do := adminEnv(t, "", true)

	w := do("POST", "/admin/providers/fetch-models",
		`{"type":"openai-compat","base_url":"`+upstream.URL+`/v1","api_key":"sk"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var got struct {
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Models) != 2 || got.Models[0] != "probe-a" || got.Models[1] != "probe-b" {
		t.Fatalf("models = %v, want [probe-a probe-b]", got.Models)
	}
	if lastAuth != "Bearer sk" {
		t.Fatalf("upstream Authorization = %q, want Bearer sk", lastAuth)
	}

	_, do = adminEnv(t, "", true)
	w = do(http.MethodPost, "/admin/providers",
		`{"name":"p1","type":"openai-compat","models":["m1"],"base_url":"`+upstream.URL+`/v1","api_key":"sk-stored"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	w = do("POST", "/admin/providers/fetch-models",
		`{"type":"openai-compat","base_url":"`+upstream.URL+`/v1","provider_id":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("fetch with stored key: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "probe-a") {
		t.Fatalf("fetch with stored key body = %s", w.Body.String())
	}
	if lastAuth != "Bearer sk-stored" {
		t.Fatalf("upstream Authorization with stored key = %q, want Bearer sk-stored", lastAuth)
	}

	w = do("POST", "/admin/providers/fetch-models", `{"type":"nope","base_url":"http://x"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unknown type: status = %d, want 400", w.Code)
	}

	w = do("POST", "/admin/providers/fetch-models", `{"type":"mock","base_url":"http://x"}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("mock type: status = %d, want 422", w.Code)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
	}))
	defer bad.Close()
	w = do("POST", "/admin/providers/fetch-models",
		`{"type":"openai-compat","base_url":"`+bad.URL+`","api_key":"wrong"}`)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("upstream 401: status = %d, want 502, body = %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "bad key") {
		t.Fatalf("body = %s, want upstream reason included", w.Body.String())
	}
}

func TestGatewayKeyAutoGenerate(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := config.Config{Server: config.Server{Listen: "127.0.0.1:8889"}}

	if _, err := NewWithStore(cfg, st); err != nil {
		t.Fatal(err)
	}
	keys, err := st.ListAPIKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 {
		t.Fatalf("api_keys = %d, want 1 default key", len(keys))
	}
	k1 := keys[0].Key
	if !strings.HasPrefix(k1, "sk-") || len(k1) != len("sk-")+32 {
		t.Fatalf("generated key = %q, want sk- followed by 32 random characters", k1)
	}
	for _, c := range k1[len("sk-"):] {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Fatalf("generated key = %q, want sk- followed by 32 hex characters", k1)
		}
	}
	if !keys[0].Enabled || len(keys[0].Models) != 0 {
		t.Fatalf("default key = %+v, want enabled with all models allowed", keys[0])
	}

	s2, err := NewWithStore(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	keys2, err := st.ListAPIKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys2) != 1 || keys2[0].Key != k1 {
		t.Fatalf("keys changed across restarts: %+v", keys2)
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/gateway", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Authorization", "Bearer "+issueAdminTokenForTest(t, s2))
	w := httptest.NewRecorder()
	s2.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("gateway: %d %s", w.Code, w.Body.String())
	}
	var got struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.BaseURL != "http://127.0.0.1:8889" {
		t.Fatalf("gateway base_url = %q, want http://127.0.0.1:8889", got.BaseURL)
	}
	if strings.Contains(w.Body.String(), `"api_key"`) {
		t.Fatalf("gateway response still exposes a single api_key: %s", w.Body.String())
	}
}

func TestGatewayKeyMigratesLegacySetting(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	const legacy = "sk-legacy0000000000000000000000000000"
	if err := st.SetSetting("gateway_api_key", legacy); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{Server: config.Server{Listen: ":8889"}}
	if _, err := NewWithStore(cfg, st); err != nil {
		t.Fatal(err)
	}
	keys, err := st.ListAPIKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0].Key != legacy {
		t.Fatalf("keys = %+v, want migrated legacy key", keys)
	}
	if _, err := NewWithStore(cfg, st); err != nil {
		t.Fatal(err)
	}
	if keys, _ := st.ListAPIKeys(); len(keys) != 1 {
		t.Fatalf("api_keys duplicated across restarts: %+v", keys)
	}
}

func TestGatewayKeyAnonymousStaysAnonymous(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	cfg := config.Config{Server: config.Server{Listen: "127.0.0.1:8889", AllowAnonymous: true}}
	s, err := NewWithStore(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	if s.authRequired() {
		t.Fatal("allow_anonymous should disable auth")
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("anonymous /v1/models = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
}

func TestAdminUsageSummary(t *testing.T) {
	s, do := adminEnv(t, "k", true)

	now := time.Now().UnixMilli()
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", Model: "m", PromptTokens: 2, CompletionTokens: 3, TotalTokens: 5, Route: "translate", Status: 200, LatencyMs: 80})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "b", TotalTokens: 7, Status: 500, LatencyMs: 20})

	deadline := time.Now().Add(2 * time.Second)
	for {
		w := do(http.MethodGet, "/admin/usage/summary?days=7", "")
		if w.Code == http.StatusOK {
			var sum store.UsageSummary
			if err := json.Unmarshal(w.Body.Bytes(), &sum); err != nil {
				t.Fatal(err)
			}
			if sum.Requests == 2 {
				if sum.TotalTokens != 12 || sum.Failures != 1 || sum.AvgLatencyMs != 50 {
					t.Fatalf("summary = %+v, want totals 12, failures 1, avg 50", sum)
				}
				if len(sum.PerProvider) != 2 {
					t.Fatalf("per_provider = %+v, want 2 entries", sum.PerProvider)
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("summary did not settle in time (last status %d)", w.Code)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAdminUsageSummaryNoStore(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})
	req := httptest.NewRequest(http.MethodGet, "/admin/usage/summary", nil)
	w := httptest.NewRecorder()
	s.handleAdminUsageSummary(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
}

func TestAdminUsageEvents(t *testing.T) {
	s, do := adminEnv(t, "k", true)

	now := time.Now().UnixMilli()
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", Model: "m", TotalTokens: 10, Status: 200})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", Model: "m", TotalTokens: 20, Status: 400})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "b", Model: "m2", TotalTokens: 30, Status: 200})

	deadline := time.Now().Add(2 * time.Second)
	for {
		w := do(http.MethodGet, "/admin/usage/events?limit=2&offset=0", "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", w.Code, w.Body.String())
		}
		var page store.UsageEventsPage
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total == 3 {
			if len(page.Events) != 2 {
				t.Fatalf("page size = %d, want 2", len(page.Events))
			}
			if page.Events[0].Provider != "b" {
				t.Fatalf("first = %q, want newest (b)", page.Events[0].Provider)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("writer did not commit in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAdminUsageRange(t *testing.T) {
	s, do := adminEnv(t, "k", true)

	now := time.Now().UnixMilli()
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", TotalTokens: 10, Status: 200})

	deadline := time.Now().Add(2 * time.Second)
	for {
		w := do(http.MethodGet, fmt.Sprintf("/admin/usage/summary?from=%d&to=%d", now-3600_000, now+3600_000), "")
		if w.Code == http.StatusOK {
			var sum store.UsageSummary
			if err := json.Unmarshal(w.Body.Bytes(), &sum); err != nil {
				t.Fatal(err)
			}
			if sum.Requests == 1 && sum.TotalTokens == 10 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("summary did not settle in time")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if w := do(http.MethodGet, "/admin/usage/summary?from=200&to=100", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("reversed range status = %d, want 400", w.Code)
	}
	if w := do(http.MethodGet, "/admin/usage/summary?from=0&to=99999999999999", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("oversized range status = %d, want 400", w.Code)
	}
	if w := do(http.MethodGet, "/admin/usage/summary?from=abc&to=def", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("garbage range status = %d, want 400", w.Code)
	}
}

func TestAdminUsageSummaryHourBucket(t *testing.T) {
	s, do := adminEnv(t, "k", true)

	day := time.Now().AddDate(0, 0, -1)
	day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	from, to := day.UnixMilli(), day.Add(24*time.Hour).UnixMilli()
	s.store.RecordUsage(store.UsageEvent{TS: day.Add(time.Hour).UnixMilli(), Provider: "a", TotalTokens: 10, Status: 200})
	s.store.RecordUsage(store.UsageEvent{TS: day.Add(5 * time.Hour).UnixMilli(), Provider: "b", TotalTokens: 20, Status: 200})

	url := fmt.Sprintf("/admin/usage/summary?from=%d&to=%d&bucket=hour", from, to)
	deadline := time.Now().Add(2 * time.Second)
	for {
		w := do(http.MethodGet, url, "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", w.Code, w.Body.String())
		}
		var sum store.UsageSummary
		if err := json.Unmarshal(w.Body.Bytes(), &sum); err != nil {
			t.Fatal(err)
		}
		if sum.Requests == 2 {
			if len(sum.PerHour) != 2 ||
				sum.PerHour[0].Hour != 1 || sum.PerHour[0].TotalTokens != 10 ||
				sum.PerHour[1].Hour != 5 || sum.PerHour[1].TotalTokens != 20 {
				t.Fatalf("per_hour = %+v, want buckets at hours 1 and 5", sum.PerHour)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("summary did not settle in time")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if w := do(http.MethodGet, url[:len(url)-len("hour")]+"week", ""); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid bucket status = %d, want 400", w.Code)
	}
}

func TestAdminUsageFilterQuery(t *testing.T) {
	s, do := adminEnv(t, "k", true)

	now := time.Now().UnixMilli()
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", Model: "m1", Host: "10.0.0.1", TotalTokens: 10, Status: 200})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "b", Model: "m1", Host: "10.0.0.2", TotalTokens: 20, Status: 200})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "b", Model: "m2", Host: "10.0.0.2", TotalTokens: 30, Status: 200})

	from, to := fmt.Sprintf("%d", now-1000), fmt.Sprintf("%d", now+1000)

	deadline := time.Now().Add(2 * time.Second)
	for {
		w := do(http.MethodGet, "/admin/usage/summary?from="+from+"&to="+to+"&model=m1", "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", w.Code, w.Body.String())
		}
		var sum store.UsageSummary
		if err := json.Unmarshal(w.Body.Bytes(), &sum); err != nil {
			t.Fatal(err)
		}
		if sum.Requests == 2 {
			if sum.TotalTokens != 30 {
				t.Fatalf("model=m1 totals = %d, want 30", sum.TotalTokens)
			}
			if len(sum.PerProvider) != 2 {
				t.Fatalf("per_provider = %+v, want 2 under model filter", sum.PerProvider)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("writer did not commit in time")
		}
		time.Sleep(10 * time.Millisecond)
	}

	w := do(http.MethodGet, "/admin/usage/events?from="+from+"&to="+to+"&host=10.0.0.2", "")
	if w.Code != http.StatusOK {
		t.Fatalf("events status = %d", w.Code)
	}
	var page store.UsageEventsPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 {
		t.Fatalf("host filter events total = %d, want 2", page.Total)
	}
	for _, e := range page.Events {
		if e.Host != "10.0.0.2" {
			t.Fatalf("event host = %q, want 10.0.0.2", e.Host)
		}
	}
}

func TestAdminSettingsUsageRetention(t *testing.T) {
	s, do := adminEnv(t, "", false)

	w := do("GET", "/admin/settings", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET settings status = %d, body = %s", w.Code, w.Body.String())
	}
	var got adminSettings
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UsageRetentionDays != config.DefaultUsageRetentionDays {
		t.Fatalf("default retention = %d, want %d", got.UsageRetentionDays, config.DefaultUsageRetentionDays)
	}

	for _, body := range []string{
		`{"usage_retention_days":0}`,
		`{"usage_retention_days":-1}`,
		`{"usage_retention_days":3651}`,
	} {
		if w := do("PUT", "/admin/settings", body); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("PUT %s status = %d, want 422 (body %s)", body, w.Code, w.Body.String())
		}
	}

	if w := do("PUT", "/admin/settings", `{"usage_retention_days":30}`); w.Code != http.StatusOK {
		t.Fatalf("PUT settings status = %d, body = %s", w.Code, w.Body.String())
	}
	if v, err := s.store.GetSetting(usageRetentionSettingKey); err != nil || v != "30" {
		t.Fatalf("stored setting = %q, err = %v, want 30", v, err)
	}
	if got := s.usageRetentionDays(); got != 30 {
		t.Fatalf("effective retention = %d, want 30", got)
	}
	w = do("GET", "/admin/settings", "")
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.UsageRetentionDays != 30 {
		t.Fatalf("GET after PUT retention = %d, want 30", got.UsageRetentionDays)
	}
}
