package server

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRateLimiterSlidingWindow(t *testing.T) {
	l := newRateLimiter(2, time.Minute)
	now := time.Now()

	if !l.allow(now) || !l.allow(now) {
		t.Fatal("first two requests should be admitted")
	}
	if l.allow(now) {
		t.Fatal("third request inside the window should be refused")
	}

	if !l.allow(now.Add(time.Minute + time.Second)) {
		t.Fatal("request after the oldest admission expires should be admitted")
	}
}

func TestRateLimiterRetryAfter(t *testing.T) {
	l := newRateLimiter(1, time.Minute)
	now := time.Now()
	l.allow(now)

	got := l.retryAfter(now)
	if got <= 0 || got > time.Minute {
		t.Fatalf("retryAfter = %v, want in (0, 1m]", got)
	}
}

func TestRateLimitReturns429(t *testing.T) {
	stub := &stubTranslator{reply: "hi"}
	s := newTestServer(stub)
	s.limiter = newRateLimiter(2, time.Minute)

	body := `{"model":"stub-model","messages":[{"role":"user","content":"hi"}]}`
	if w := do(t, s, body, "k"); w.Code != http.StatusOK {
		t.Fatalf("1st status = %d, want 200", w.Code)
	}
	if w := do(t, s, body, "k"); w.Code != http.StatusOK {
		t.Fatalf("2nd status = %d, want 200", w.Code)
	}

	w := do(t, s, body, "k")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd status = %d, want 429 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "rate_limit_exceeded") {
		t.Fatalf("body = %s, want rate_limit_exceeded", w.Body.String())
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("429 should carry a Retry-After header")
	}
	if stub.calls != 2 {
		t.Fatalf("upstream calls = %d, want 2 (rejected request must not reach the provider)", stub.calls)
	}
}

func TestNoRateLimitWhenDisabled(t *testing.T) {
	s := newTestServer(&stubTranslator{reply: "hi"})
	if s.limiter != nil {
		t.Fatal("a server built without rate_limit config must not install a limiter")
	}
}
