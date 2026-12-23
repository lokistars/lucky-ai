package provider

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func newDelayedMock(t *testing.T, p config.Provider) Translator {
	t.Helper()
	if p.Type == "" {
		p.Type = "mock"
	}
	if len(p.Models) == 0 {
		p.Models = []string{"m"}
	}
	prov, err := New(p)
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := prov.(Translator)
	if !ok {
		t.Fatalf("provider %T is not a Translator", prov)
	}
	return tr
}

func TestLatencyConfigValidation(t *testing.T) {
	cases := []config.Provider{
		{Delay: 1, DelayMin: 1, DelayMax: 2},
		{DelayMin: 1},
		{DelayMin: 2, DelayMax: 1},
	}
	for _, c := range cases {
		if _, err := latencyFrom(c); err == nil {
			t.Fatalf("latencyFrom(%+v) should have failed", c)
		}
	}
	if _, err := latencyFrom(config.Provider{Delay: 1}); err != nil {
		t.Fatalf("fixed delay should validate: %v", err)
	}
	if _, err := latencyFrom(config.Provider{DelayMin: 1, DelayMax: 3}); err != nil {
		t.Fatalf("ordered range should validate: %v", err)
	}
}

func TestLatencyFixedDelay(t *testing.T) {
	tr := newDelayedMock(t, config.Provider{Delay: config.Duration(50 * time.Millisecond)})
	start := time.Now()
	if _, err := tr.Chat(context.Background(), Request{}); err != nil {
		t.Fatal(err)
	}
	if got := time.Since(start); got < 50*time.Millisecond {
		t.Fatalf("Chat returned after %v, want >= 50ms", got)
	}
}

func TestLatencyRandomRange(t *testing.T) {
	tr := newDelayedMock(t, config.Provider{
		DelayMin: config.Duration(10 * time.Millisecond),
		DelayMax: config.Duration(10 * time.Millisecond),
	})
	start := time.Now()
	if _, err := tr.Chat(context.Background(), Request{}); err != nil {
		t.Fatal(err)
	}
	if got := time.Since(start); got < 10*time.Millisecond {
		t.Fatalf("Chat returned after %v, want >= 10ms", got)
	}
}

func TestLatencyHonoursCancellation(t *testing.T) {
	tr := newDelayedMock(t, config.Provider{Delay: config.Duration(time.Minute)})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tr.Chat(ctx, Request{}); err == nil {
		t.Fatal("Chat should return the context error once cancelled")
	}
}

func TestLatencyDoesNotDelayStream(t *testing.T) {
	tr := newDelayedMock(t, config.Provider{Delay: config.Duration(time.Minute)})
	ch, err := tr.ChatStream(context.Background(), Request{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-ch:
		if ev.Err != nil {
			t.Fatal(ev.Err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("streaming should not be delayed")
	}
}

func TestLatencyRejectedOnPassthrough(t *testing.T) {
	_, err := New(config.Provider{
		Name:    "p",
		Type:    "openai-compat",
		BaseURL: "http://upstream",
		Models:  []string{"m"},
		Delay:   config.Duration(time.Second),
	})
	if err == nil || !strings.Contains(err.Error(), "passthrough") {
		t.Fatalf("err = %v, want a passthrough-not-delayable error", err)
	}
}
