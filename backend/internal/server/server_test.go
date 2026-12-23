package server

import (
	"context"
	"errors"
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

type stubTranslator struct {
	lastReq provider.Request
	chatErr error
	reply   string

	calls int
	errs  []error

	defaultModel string
}

func (s *stubTranslator) Name() string         { return "stub" }
func (s *stubTranslator) Models() []string     { return []string{"stub-model"} }
func (s *stubTranslator) DefaultModel() string { return s.defaultModel }
func (s *stubTranslator) BaseURL() string      { return "http://127.0.0.1:9/v1" }

func (s *stubTranslator) Chat(ctx context.Context, req provider.Request) (openai.ChatCompletionResponse, error) {
	idx := s.calls
	s.calls++
	s.lastReq = req

	if idx < len(s.errs) && s.errs[idx] != nil {
		return openai.ChatCompletionResponse{}, s.errs[idx]
	}
	if s.chatErr != nil {
		return openai.ChatCompletionResponse{}, s.chatErr
	}
	return openai.ChatCompletionResponse{
		Object: "chat.completion",
		Model:  req.Model,
		Choices: []openai.ChatCompletionChoice{{
			Message: openai.ChatCompletionMessage{Role: "assistant", Content: s.reply},
		}},
	}, nil
}

func (s *stubTranslator) ChatStream(ctx context.Context, req provider.Request) (<-chan provider.StreamEvent, error) {
	return nil, errors.New("stream not implemented")
}

func newTestServer(stub *stubTranslator) *Server {
	return &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{stub},
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg:       config.Config{Upstream: config.Upstream{Backoff: config.Duration(time.Millisecond)}},
	}
}

func do(t *testing.T, s *Server, body string, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w
}

func TestUnknownModelReturns404(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})
	w := do(t, s, `{"model":"nope","messages":[{"role":"user","content":"hi"}]}`, "k")

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "model_not_found") {
		t.Fatalf("body = %s, want model_not_found", w.Body.String())
	}
}

func TestMissingAPIKeyIsRejected(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})
	w := do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "")

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
}

func TestUpstreamStatusIsPassedThrough(t *testing.T) {
	s := newTestServer(&stubTranslator{
		chatErr: &provider.UpstreamError{Status: http.StatusTooManyRequests, Err: errors.New("rate limited")},
	})
	w := do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")

	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", w.Code)
	}
}

func TestExplicitZeroTemperatureIsPreserved(t *testing.T) {
	stub := &stubTranslator{reply: "hi"}
	s := newTestServer(stub)
	w := do(t, s, `{"model":"stub-model","temperature":0,"messages":[{"role":"user","content":"hi"}]}`, "k")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !stub.lastReq.Has("temperature") {
		t.Fatalf("request did not record temperature as explicitly present")
	}
	if stub.lastReq.Temperature != 0 {
		t.Fatalf("temperature = %v, want 0", stub.lastReq.Temperature)
	}
}

func TestNullFieldCountsAsAbsent(t *testing.T) {
	stub := &stubTranslator{reply: "hi"}
	s := newTestServer(stub)
	do(t, s, `{"model":"stub-model","temperature":null,"messages":[{"role":"user","content":"hi"}]}`, "k")

	if stub.lastReq.Has("temperature") {
		t.Fatal("null temperature should not count as present")
	}
}

func TestPanicIsRecovered(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := recoverMiddleware(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if !strings.Contains(w.Body.String(), "internal_error") {
		t.Fatalf("body = %s, want an OpenAI error envelope", w.Body.String())
	}
}

func TestHealthzNeedsNoAuth(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestModelsStillNeedsAuth(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
}

func TestRetryAbsorbsTransientUpstreamFailure(t *testing.T) {
	stub := &stubTranslator{
		reply: "hi",
		errs:  []error{&provider.UpstreamError{Status: http.StatusServiceUnavailable, Err: errors.New("overloaded")}},
	}
	w := do(t, newTestServer(stub), `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if stub.calls != 2 {
		t.Fatalf("upstream calls = %d, want 2", stub.calls)
	}
}

func TestNoRetryOnDeterministicError(t *testing.T) {
	stub := &stubTranslator{
		errs: []error{&provider.UpstreamError{Status: http.StatusBadRequest, Err: errors.New("bad request")}},
	}
	w := do(t, newTestServer(stub), `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if stub.calls != 1 {
		t.Fatalf("upstream calls = %d, want 1", stub.calls)
	}
}

func TestRetriesCanBeDisabled(t *testing.T) {
	zero := 0
	stub := &stubTranslator{
		errs: []error{&provider.UpstreamError{Status: http.StatusServiceUnavailable, Err: errors.New("overloaded")}},
	}
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{stub},
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg:       config.Config{Upstream: config.Upstream{MaxRetries: &zero, Backoff: config.Duration(time.Millisecond)}},
	}
	w := do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	if stub.calls != 1 {
		t.Fatalf("upstream calls = %d, want 1", stub.calls)
	}
}

func TestBuildRejectsDuplicateModels(t *testing.T) {
	cfg := config.Config{
		Providers: []config.Provider{
			{Name: "a", Type: "openai-compat", BaseURL: "http://a", Models: []string{"m"}},
			{Name: "b", Type: "openai-compat", BaseURL: "http://b", Models: []string{"m"}},
		},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("expected an error for a model claimed by two providers")
	}
}

func TestBuildRejectsProviderWithoutModels(t *testing.T) {
	cfg := config.Config{
		Providers: []config.Provider{{Name: "a", Type: "openai-compat", BaseURL: "http://a"}},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("expected an error for a provider with no models")
	}
}

func TestDisabledProviderIsSkipped(t *testing.T) {
	disabled := false
	cfg := config.Config{
		Providers: []config.Provider{
			{Name: "active", Type: "openai-compat", BaseURL: "http://a", Models: []string{"m"}},
			{Name: "off", Type: "openai-compat", BaseURL: "http://b", Enabled: &disabled},
		},
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New rejected a config with a disabled provider: %v", err)
	}
	if len(s.providers) != 1 || s.providers[0].Name() != "active" {
		t.Fatalf("providers = %v, want only the active one", s.providers)
	}
}

func TestDisabledProviderIgnoredInDuplicateCheck(t *testing.T) {
	disabled := false
	cfg := config.Config{
		Providers: []config.Provider{
			{Name: "a", Type: "openai-compat", BaseURL: "http://a", Models: []string{"m"}},
			{Name: "b", Type: "openai-compat", BaseURL: "http://b", Models: []string{"m"}, Enabled: &disabled},
		},
	}
	if _, err := New(cfg); err != nil {
		t.Fatalf("a disabled provider claiming the same model should not conflict: %v", err)
	}
}

func TestAllProvidersDisabledIsRejected(t *testing.T) {
	disabled := false
	cfg := config.Config{
		Providers: []config.Provider{{Name: "off", Type: "openai-compat", BaseURL: "http://a", Enabled: &disabled, Models: []string{"m"}}},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("expected an error when every provider is disabled")
	}
}

func tracedContext(rl *reqLog) context.Context {
	return context.WithValue(context.Background(), reqLogKey, rl)
}
