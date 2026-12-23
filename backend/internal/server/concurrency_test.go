package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/provider"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func TestConcurrencyTrackerNilSafe(t *testing.T) {
	var c *concurrencyTracker
	c.inc("a")
	c.dec("a")
	if snap := c.Snapshot(); len(snap.Providers) != 0 {
		t.Fatalf("nil snapshot = %+v, want empty", snap)
	}
}

func TestConcurrencyTrackerBroadcast(t *testing.T) {
	c := newConcurrencyTracker()
	ch, unsub := c.subscribe()
	defer unsub()

	c.inc("b")
	c.inc("b")
	c.inc("a")
	c.dec("b")

	select {
	case snap := <-ch:
		if len(snap.Providers) != 2 {
			t.Fatalf("providers = %+v, want a and b", snap.Providers)
		}
		if snap.Providers[0].Name != "a" || snap.Providers[0].InFlight != 1 {
			t.Fatalf("a = %+v, want in_flight 1", snap.Providers[0])
		}
		if snap.Providers[1].Name != "b" || snap.Providers[1].InFlight != 1 {
			t.Fatalf("b = %+v, want in_flight 1", snap.Providers[1])
		}
	case <-time.After(time.Second):
		t.Fatal("no snapshot broadcast")
	}

	c.inc("a")
	c.inc("a")
	got := <-ch
	if got.Providers[0].InFlight != 3 {
		t.Fatalf("in_flight = %d, want 3 (stale snapshots dropped)", got.Providers[0].InFlight)
	}
}

func TestCountedTranslator(t *testing.T) {
	c := newConcurrencyTracker()
	stub := &countStub{events: make(chan provider.StreamEvent)}
	tr := &countedTranslator{inner: stub, conc: c, name: "s"}

	ctx, cancel := context.WithCancel(context.Background())
	events, err := tr.ChatStream(ctx, provider.Request{})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Snapshot().Providers[0].InFlight; got != 1 {
		t.Fatalf("in_flight after open = %d, want 1", got)
	}

	stub.events <- provider.StreamEvent{Chunk: openai.ChatCompletionStreamResponse{ID: "1"}}
	if ev := <-events; ev.Chunk.ID != "1" {
		t.Fatalf("relayed event = %+v, want chunk id 1", ev)
	}
	close(stub.events)
	for range events {
	}

	deadline := time.Now().Add(time.Second)
	for {
		if c.Snapshot().Providers[0].InFlight == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("in_flight never dropped to 0 after stream end")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
}

func TestConcurrencyStreamSSE(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, err := NewWithStore(config.Config{}, st)
	if err != nil {
		t.Fatal(err)
	}
	s.conc = newConcurrencyTracker()

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/admin/usage/concurrency/stream", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleAdminConcurrencyStream(w, req)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(w.Body.String(), "event: snapshot") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(w.Body.String(), `"providers":[]`) {
		t.Fatalf("initial snapshot missing, body = %q", w.Body.String())
	}

	s.conc.inc("p1")
	deadline = time.Now().Add(time.Second)
	for !strings.Contains(w.Body.String(), `"in_flight":1`) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(w.Body.String(), `"in_flight":1`) {
		t.Fatalf("update snapshot missing, body = %q", w.Body.String())
	}
	cancel()
	<-done
}

func TestConcurrencyStreamEndsOnShutdown(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, err := NewWithStore(config.Config{}, st)
	if err != nil {
		t.Fatal(err)
	}
	s.conc = newConcurrencyTracker()

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/concurrency/stream", nil)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.handleAdminConcurrencyStream(w, req)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(w.Body.String(), "event: snapshot") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	s.BeginShutdown()
	s.BeginShutdown()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("concurrency stream did not return after BeginShutdown")
	}
}

func TestPassthroughConcurrencyLifecycle(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Write([]byte(`{"id":"1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstream.Close()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, err := NewWithStore(config.Config{
		Server: config.Server{Listen: "127.0.0.1:8889", AllowAnonymous: true},
		Providers: []config.Provider{{
			Name:    "slow",
			Type:    "openai-compat",
			BaseURL: upstream.URL + "/v1",
			APIKey:  "sk",
			Models:  []string{"m"},
		}},
	}, st)
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
		s.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}()

	deadline := time.Now().Add(2 * time.Second)
	seen := false
	for time.Now().Before(deadline) {
		if len(s.conc.Snapshot().Providers) > 0 && s.conc.Snapshot().Providers[0].InFlight == 1 {
			seen = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !seen {
		t.Fatal("in_flight never reached 1 during the slow upstream call")
	}
	<-done
	if got := s.conc.Snapshot().Providers[0].InFlight; got != 0 {
		t.Fatalf("in_flight after completion = %d, want 0", got)
	}
}

type countStub struct {
	events chan provider.StreamEvent
}

func (s *countStub) Name() string         { return "stub" }
func (s *countStub) Models() []string     { return []string{"m"} }
func (s *countStub) DefaultModel() string { return "" }
func (s *countStub) BaseURL() string      { return "http://stub.local" }
func (s *countStub) ChatStream(context.Context, provider.Request) (<-chan provider.StreamEvent, error) {
	return s.events, nil
}
func (s *countStub) Chat(context.Context, provider.Request) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, nil
}
