package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

func getPing(t *testing.T, s *Server, target, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestLLMPingDefaultsToPing(t *testing.T) {
	stub := &stubTranslator{reply: "pong"}
	w := getPing(t, newTestServer(stub), "/llm_ping", "k")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"message":"pong"`) {
		t.Fatalf("body = %s, want the model reply", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"prompt":"ping"`) {
		t.Fatalf("body = %s, want default prompt ping", w.Body.String())
	}
	if len(stub.lastReq.Messages) != 1 || stub.lastReq.Messages[0].Content != "ping" {
		t.Fatalf("upstream prompt = %+v, want a single user message \"ping\"", stub.lastReq.Messages)
	}
	if stub.lastReq.Messages[0].Role != openai.ChatMessageRoleUser {
		t.Fatalf("upstream role = %q, want user", stub.lastReq.Messages[0].Role)
	}
}

func TestLLMPingQueryOverride(t *testing.T) {
	stub := &stubTranslator{reply: "ok"}
	w := getPing(t, newTestServer(stub), "/llm_ping?q=are+you+there", "k")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if stub.lastReq.Messages[0].Content != "are you there" {
		t.Fatalf("upstream prompt = %q, want the ?q= value", stub.lastReq.Messages[0].Content)
	}
	if !strings.Contains(w.Body.String(), `"prompt":"are you there"`) {
		t.Fatalf("body = %s, want the overridden prompt echoed back", w.Body.String())
	}
}

func TestLLMPingBlankQueryFallsBack(t *testing.T) {
	stub := &stubTranslator{reply: "ok"}
	getPing(t, newTestServer(stub), "/llm_ping?q=", "k")

	if stub.lastReq.Messages[0].Content != "ping" {
		t.Fatalf("upstream prompt = %q, want default ping", stub.lastReq.Messages[0].Content)
	}
}

func TestLLMPingNeedsNoAuthOnWildcard(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})

	w := getPing(t, s, "/llm_ping", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /llm_ping without key = %d, want 200", w.Code)
	}

	w = getPing(t, s, "/v1/models", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/models without key = %d, want 401", w.Code)
	}
}

func TestLLMPingCustomPromptNeedsAuthOnWildcard(t *testing.T) {
	stub := &stubTranslator{reply: "ok"}
	s := newTestServer(stub)

	w := getPing(t, s, "/llm_ping?q=hello", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /llm_ping?q= without key = %d, want 401", w.Code)
	}
	if stub.calls != 0 {
		t.Fatalf("upstream calls = %d, want 0 (rejected before calling upstream)", stub.calls)
	}

	w = getPing(t, s, "/llm_ping?q=hello", "k")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /llm_ping?q= with key = %d, want 200 (body %s)", w.Code, w.Body.String())
	}

	w = getPing(t, s, "/llm_ping?q=", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /llm_ping?q= blank without key = %d, want 200", w.Code)
	}
}

func TestLLMPingCustomPromptOnLoopbackNeedsAuth(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "ok"})
	s.cfg.Server.Listen = "127.0.0.1:8889"

	w := getPing(t, s, "/llm_ping?q=hello", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /llm_ping?q= without key on loopback = %d, want 401", w.Code)
	}
}

func TestLoopbackDoesNotSkipAuth(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})
	s.cfg.Server.Listen = "127.0.0.1:8889"

	if w := getPing(t, s, "/v1/models", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v1/models without key on loopback = %d, want 401", w.Code)
	}
	if w := getPing(t, s, "/v1/models", "k"); w.Code != http.StatusOK {
		t.Fatalf("GET /v1/models with key on loopback = %d, want 200", w.Code)
	}
	if w := getPing(t, s, "/llm_ping", ""); w.Code != http.StatusOK {
		t.Fatalf("bare GET /llm_ping without key = %d, want 200", w.Code)
	}
}

func TestIsLoopbackListen(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"127.0.0.1:8889", true},
		{"localhost:8889", true},
		{"[::1]:8889", true},
		{"127.0.0.1", true},
		{":8889", false},
		{"0.0.0.0:8889", false},
		{"10.0.0.5:8889", false},
		{"", false},
	}
	for _, c := range cases {
		if got := isLoopbackListen(c.addr); got != c.want {
			t.Errorf("isLoopbackListen(%q) = %v, want %v", c.addr, got, c.want)
		}
	}
}

func TestLLMPingByProvider(t *testing.T) {
	a := &stubTranslator{reply: "pong-a"}
	b := &stubTranslator{reply: "pong-b"}
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{a, b},
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg:       config.Config{Upstream: config.Upstream{Backoff: config.Duration(time.Millisecond)}},
	}

	w := getPing(t, s, "/llm_ping?provider=stub", "k")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"provider":"stub"`) {
		t.Fatalf("body = %s, want provider name", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"latency_ms"`) {
		t.Fatalf("body = %s, want latency_ms", w.Body.String())
	}
	if a.lastReq.Messages[0].Content != "ping" {
		t.Fatalf("upstream prompt = %q, want ping", a.lastReq.Messages[0].Content)
	}
}

func TestLLMPingUnknownProvider(t *testing.T) {
	w := getPing(t, newTestServer(&stubTranslator{reply: "hi"}), "/llm_ping?provider=nope", "k")
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body %s)", w.Code, w.Body.String())
	}
}

func TestLLMPingAll(t *testing.T) {
	a := &stubTranslator{reply: "pong-a"}
	b := &stubTranslator{reply: "pong-b"}
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{a, b},
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg:       config.Config{Upstream: config.Upstream{Backoff: config.Duration(time.Millisecond)}},
	}

	w := getPing(t, s, "/llm_ping?provider=all", "k")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"ok":true`) || !strings.Contains(w.Body.String(), `"pong-a"`) {
		t.Fatalf("body = %s, want ok results", w.Body.String())
	}
	var parsed struct {
		Results []struct {
			Provider string `json:"provider"`
			OK       bool   `json:"ok"`
		} `json:"results"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(parsed.Results))
	}
}

func TestLLMPingByProviderNeedsAuthOnWildcard(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})
	w := getPing(t, s, "/llm_ping?provider=stub", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for directed probe without key", w.Code)
	}
}

func TestLLMPingProviderUsesDefaultModel(t *testing.T) {
	stub := &stubTranslator{reply: "hi", defaultModel: "dm"}
	s := newTestServer(stub)

	w := getPing(t, s, "/llm_ping?provider=stub", "k")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if stub.lastReq.Model != "dm" {
		t.Fatalf("upstream model = %q, want the configured default_model \"dm\"", stub.lastReq.Model)
	}
}

func TestLLMPingProviderFallsBackToFirstModel(t *testing.T) {
	stub := &stubTranslator{reply: "hi"}
	s := newTestServer(stub)

	w := getPing(t, s, "/llm_ping?provider=stub", "k")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if stub.lastReq.Model != "stub-model" {
		t.Fatalf("upstream model = %q, want first declared model", stub.lastReq.Model)
	}
}

func TestLLMPingModelParamResolvesAlias(t *testing.T) {
	stub := &stubTranslator{reply: "hi"}
	s := newTestServer(stub)
	s.aliases = map[string]aliasTarget{"alias-x": {Provider: "stub", Model: "real-m"}}

	w := getPing(t, s, "/llm_ping?model=alias-x", "k")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if stub.lastReq.Model != "real-m" {
		t.Fatalf("upstream model = %q, want the alias target \"real-m\"", stub.lastReq.Model)
	}
}

func TestLLMPingUnknownModelReturns404(t *testing.T) {
	stub := &stubTranslator{reply: "hi"}
	s := newTestServer(stub)

	w := getPing(t, s, "/llm_ping?model=nope", "k")
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body %s)", w.Code, w.Body.String())
	}
	if stub.calls != 0 {
		t.Fatalf("upstream calls = %d, want 0", stub.calls)
	}
}
