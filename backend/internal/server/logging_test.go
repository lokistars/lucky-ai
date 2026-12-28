package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/provider"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func captureLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	opts := &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: renameMessageKey}
	return slog.New(slog.NewTextHandler(&buf, opts)), &buf
}

func TestLoggingRecordsRequestAndResponse(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{&stubTranslator{reply: "hi"}},
		log:       logger,
	}

	w := do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}

	out := buf.String()
	for _, want := range []string{
		"event=request",
		"event=response",
		"status=200",
		"model=stub-model",
		"provider=stub",
		"route=translate",
		"dur_ms=",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
}

func TestRequestLogRemotePrefersHostHeader(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{&stubTranslator{reply: "hi"}},
		log:       logger,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer k")
	req.Host = "caller.internal:8889"
	req.RemoteAddr = "172.17.0.9:43210"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}

	out := buf.String()
	if !strings.Contains(out, "remote=caller.internal:8889") {
		t.Errorf("log should prefer Host header:\n%s", out)
	}
	if strings.Contains(out, "172.17.0.9:43210") {
		t.Errorf("log should not fall back to RemoteAddr when Host is set:\n%s", out)
	}
}

func TestRequestLogRemoteFallsBackToRemoteAddr(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{&stubTranslator{reply: "hi"}},
		log:       logger,
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer k")
	req.Host = ""
	req.RemoteAddr = "172.17.0.9:43210"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}

	out := buf.String()
	if !strings.Contains(out, "remote=172.17.0.9:43210") {
		t.Errorf("log should fall back to RemoteAddr when Host is empty:\n%s", out)
	}
}

func doWithHeaders(t *testing.T, s *Server, body string, headers map[string]string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	s.Handler().ServeHTTP(httptest.NewRecorder(), req)
}

func TestLoggingRecordsSessionAndTraceIDs(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{keys: map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}}, providers: []provider.Provider{&stubTranslator{reply: "hi"}}, log: logger}

	doWithHeaders(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Session-Id": "sess-42", "X-Trace-Id": "trace-42"})

	var requestLine, responseLine string
	for _, line := range strings.Split(buf.String(), "\n") {
		switch {
		case strings.Contains(line, "event=request"):
			requestLine = line
		case strings.Contains(line, "event=response"):
			responseLine = line
		}
	}
	for name, line := range map[string]string{"request": requestLine, "response": responseLine} {
		if line == "" {
			t.Fatalf("%s line missing:\n%s", name, buf.String())
		}
		if !strings.Contains(line, "session_id=sess-42") {
			t.Errorf("%s line missing session_id:\n%s", name, line)
		}
		if !strings.Contains(line, "trace_id=trace-42") {
			t.Errorf("%s line missing trace_id:\n%s", name, line)
		}
	}
}

func TestLoggingTraceIDUsesHeader(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{keys: map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}}, providers: []provider.Provider{&stubTranslator{reply: "hi"}}, log: logger}
	doWithHeaders(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Trace-Id": "trace-42"})

	if out := buf.String(); !strings.Contains(out, "trace_id=trace-42") {
		t.Fatalf("trace_id should come from X-Trace-Id:\n%s", out)
	}
}

func TestTraceIDDoesNotFallBackToRequestID(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{keys: map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}}, providers: []provider.Provider{&stubTranslator{reply: "hi"}}, log: logger}
	doWithHeaders(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Request-Id": "req-7"})

	if out := buf.String(); strings.Contains(out, "trace_id=req-7") {
		t.Fatalf("trace_id must not come from X-Request-Id:\n%s", out)
	}
}

func TestCorrelationHeadersAreFixed(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{&stubTranslator{reply: "hi"}},
		log:       logger,
	}
	doWithHeaders(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"X-Session-Id": "s-1", "X-Trace-Id": "trace-42", "X-Conversation": "ignored"})

	out := buf.String()
	if !strings.Contains(out, "session_id=s-1") || !strings.Contains(out, "trace_id=trace-42") {
		t.Fatalf("fixed headers were not used:\n%s", out)
	}
	if strings.Contains(out, "ignored") {
		t.Fatalf("an arbitrary header should not be read:\n%s", out)
	}
}

func TestLoggingRecordsRequestParams(t *testing.T) {
	logger, buf := captureLogger()
	stub := &stubTranslator{reply: "hi"}
	s := &Server{keys: map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}}, providers: []provider.Provider{stub}, log: logger}

	body := `{"model":"stub-model","temperature":0,"max_tokens":256,
	          "tools":[{"type":"function","function":{"name":"f"}}],
	          "messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]}`
	if w := do(t, s, body, "k"); w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}

	out := buf.String()
	for _, want := range []string{"messages=2", "tools=1", "temperature=0", "max_tokens=256"} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
}

func TestLoggingOmitsAbsentParams(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{keys: map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}}, providers: []provider.Provider{&stubTranslator{reply: "hi"}}, log: logger}

	do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")

	if out := buf.String(); strings.Contains(out, "temperature=") {
		t.Fatalf("absent temperature should not be logged:\n%s", out)
	}
}

func TestLoggingRecordsUpstreamError(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{&stubTranslator{chatErr: &provider.UpstreamError{Status: http.StatusTooManyRequests, Err: errRateLimited}}},
		log:       logger,
	}

	do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "k")

	out := buf.String()
	for _, want := range []string{"level=WARN", "status=429", "error=\"rate limited\""} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q:\n%s", want, out)
		}
	}
}

func TestLoggingCoversAuthFailures(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{&stubTranslator{reply: "hi"}},
		log:       logger,
	}

	do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`, "wrong")

	if out := buf.String(); !strings.Contains(out, "status=401") {
		t.Fatalf("log missing the 401:\n%s", out)
	}
}

func TestLoggingSkipsHealthyProbe(t *testing.T) {
	logger, buf := captureLogger()
	s := &Server{providers: []provider.Provider{&stubTranslator{}}, log: logger}

	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if out := buf.String(); out != "" {
		t.Fatalf("healthy probe should not be logged, got:\n%s", out)
	}
}

func TestStatusWriterPreservesFlushing(t *testing.T) {
	var _ http.Flusher = (*statusWriter)(nil)

	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec, status: http.StatusOK}
	sw.WriteHeader(http.StatusTeapot)
	if _, err := sw.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	sw.Flush()

	if sw.status != http.StatusTeapot {
		t.Errorf("status = %d, want 418", sw.status)
	}
	if sw.bytes != 5 {
		t.Errorf("bytes = %d, want 5", sw.bytes)
	}
	if rec.Body.String() != "hello" {
		t.Errorf("body = %q, want %q", rec.Body.String(), "hello")
	}
}

func TestLoggingOmitsContentAndUsage(t *testing.T) {
	logger, buf := captureLogger()
	stub := &stubTranslator{reply: "CONFIDENTIAL_ANSWER"}
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{stub},
		log:       logger,
	}

	do(t, s, `{"model":"stub-model","messages":[{"role":"user","content":"CONFIDENTIAL_PROMPT"}]}`, "k")

	out := buf.String()
	for _, forbidden := range []string{
		"CONFIDENTIAL_PROMPT",
		"CONFIDENTIAL_ANSWER",
		"req_body",
		"resp_body",
		"prompt_tokens",
		"completion_tokens",
		"total_tokens",
	} {
		if strings.Contains(out, forbidden) {
			t.Errorf("log must not contain %q:\n%s", forbidden, out)
		}
	}
}

func TestRecordingIsNilSafe(t *testing.T) {
	recordRoute(context.Background(), "p", "translate")
	recordModel(context.Background(), "m", true)
	recordTTFB(context.Background())
	recordUsage(context.Background(), nil)
	recordFinish(context.Background(), "stop")
	recordError(context.Background(), nil)
}

func TestLogDirMustBeWritable(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := newLogger(config.Config{Log: config.Log{Dir: filepath.Join(blocker, "logs")}}); err == nil {
		t.Fatal("expected an error for an unusable log_dir")
	}
}

func TestLogFileIsCreated(t *testing.T) {
	dir := t.TempDir()
	w, err := logWriter(config.Log{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	slog.New(slog.NewTextHandler(w, nil)).Info("hello")
	if c, ok := w.(io.Closer); ok {
		defer c.Close()
	}

	data, err := os.ReadFile(filepath.Join(dir, "proxy.log"))
	if err != nil {
		t.Fatalf("log file was not written: %v", err)
	}
	if !strings.Contains(string(data), "hello") {
		t.Fatalf("log file = %q, want it to contain the message", data)
	}
}

func TestLogRotationDefaults(t *testing.T) {
	var cfg config.Log
	if got := cfg.MaxSize(); got != 50 {
		t.Errorf("MaxSize = %d, want 50", got)
	}
	if got := cfg.MaxAge(); got != 7 {
		t.Errorf("MaxAge = %d, want 7", got)
	}
}

var errRateLimited = errString("rate limited")

type errString string

func (e errString) Error() string { return string(e) }

type fakeSink struct{ evs []store.UsageEvent }

func (f *fakeSink) RecordUsage(e store.UsageEvent) { f.evs = append(f.evs, e) }

func TestUsageSinkReceivesCompletions(t *testing.T) {
	sink := &fakeSink{}
	stub := &stubTranslator{reply: "hi"}
	s := &Server{
		keys:      map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}},
		providers: []provider.Provider{stub},
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg:       config.Config{Upstream: config.Upstream{Backoff: config.Duration(time.Millisecond)}},
		usageSink: sink,
	}
	h := s.Handler()

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer k")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", w.Code, w.Body.String())
	}
	if len(sink.evs) != 1 {
		t.Fatalf("sink events = %d, want 1", len(sink.evs))
	}
	ev := sink.evs[0]
	if ev.Provider != "stub" || ev.Route != "translate" || ev.Model != "stub-model" || ev.Status != 200 {
		t.Fatalf("event = %+v, want provider/route/model/status populated", ev)
	}
	if ev.Host != "127.0.0.1" {
		t.Fatalf("event host = %q, want 127.0.0.1", ev.Host)
	}

	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if len(sink.evs) != 1 {
		t.Fatalf("sink events = %d after healthz, want still 1", len(sink.evs))
	}
}
