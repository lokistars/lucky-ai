package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

type ProviderInFlight struct {
	Name     string `json:"name"`
	InFlight int    `json:"in_flight"`
}

type ConcurrencySnapshot struct {
	Providers []ProviderInFlight `json:"providers"`
}

type concurrencyTracker struct {
	mu     sync.Mutex
	counts map[string]int
	subs   map[chan ConcurrencySnapshot]struct{}
}

func newConcurrencyTracker() *concurrencyTracker {
	return &concurrencyTracker{
		counts: map[string]int{},
		subs:   map[chan ConcurrencySnapshot]struct{}{},
	}
}

func (c *concurrencyTracker) inc(provider string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.counts[provider]++
	snap := c.snapshotLocked()
	c.mu.Unlock()
	c.broadcast(snap)
}

func (c *concurrencyTracker) dec(provider string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.counts[provider] > 0 {
		c.counts[provider]--
	}
	snap := c.snapshotLocked()
	c.mu.Unlock()
	c.broadcast(snap)
}

func (c *concurrencyTracker) snapshotLocked() ConcurrencySnapshot {
	names := make([]string, 0, len(c.counts))
	for name := range c.counts {
		names = append(names, name)
	}
	sort.Strings(names)
	snap := ConcurrencySnapshot{Providers: make([]ProviderInFlight, 0, len(names))}
	for _, name := range names {
		snap.Providers = append(snap.Providers, ProviderInFlight{Name: name, InFlight: c.counts[name]})
	}
	return snap
}

func (c *concurrencyTracker) Snapshot() ConcurrencySnapshot {
	if c == nil {
		return ConcurrencySnapshot{Providers: []ProviderInFlight{}}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *concurrencyTracker) broadcast(snap ConcurrencySnapshot) {
	for ch := range c.subs {
		select {
		case ch <- snap:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- snap:
			default:
			}
		}
	}
}

func (c *concurrencyTracker) subscribe() (<-chan ConcurrencySnapshot, func()) {
	ch := make(chan ConcurrencySnapshot, 1)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	unsub := func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
	return ch, unsub
}

type countedTranslator struct {
	inner provider.Translator
	conc  *concurrencyTracker
	name  string
}

func (t *countedTranslator) Name() string         { return t.inner.Name() }
func (t *countedTranslator) Models() []string     { return t.inner.Models() }
func (t *countedTranslator) DefaultModel() string { return t.inner.DefaultModel() }
func (t *countedTranslator) BaseURL() string      { return t.inner.BaseURL() }

func (t *countedTranslator) Chat(ctx context.Context, req provider.Request) (openai.ChatCompletionResponse, error) {
	t.conc.inc(t.name)
	defer t.conc.dec(t.name)
	return t.inner.Chat(ctx, req)
}

func (t *countedTranslator) ChatStream(ctx context.Context, req provider.Request) (<-chan provider.StreamEvent, error) {
	src, err := t.inner.ChatStream(ctx, req)
	if err != nil {
		return nil, err
	}
	t.conc.inc(t.name)
	out := make(chan provider.StreamEvent)
	go func() {
		defer close(out)
		defer t.conc.dec(t.name)
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-src:
				if !ok {
					return
				}
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

func (s *Server) handleAdminConcurrencyStream(w http.ResponseWriter, r *http.Request) {
	if s.conc == nil {
		writeError(w, http.StatusServiceUnavailable, "concurrency_disabled", "concurrency tracking disabled")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "sse_unsupported", "streaming unsupported")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")

	ch, unsub := s.conc.subscribe()
	defer unsub()

	writeSSESnapshot(w, s.conc.Snapshot())
	fl.Flush()

	keepAlive := time.NewTicker(streamKeepAlive)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCh:
			return
		case snap := <-ch:
			writeSSESnapshot(w, snap)
			fl.Flush()
		case <-keepAlive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
}

func writeSSESnapshot(w http.ResponseWriter, snap ConcurrencySnapshot) {
	data, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", data)
}
