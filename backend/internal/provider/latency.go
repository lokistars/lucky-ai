package provider

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

type latency struct {
	fixed time.Duration
	min   time.Duration
	max   time.Duration
}

func latencyFrom(cfg config.Provider) (latency, error) {
	l := latency{
		fixed: time.Duration(cfg.Delay),
		min:   time.Duration(cfg.DelayMin),
		max:   time.Duration(cfg.DelayMax),
	}
	if l.fixed > 0 && (l.min > 0 || l.max > 0) {
		return latency{}, fmt.Errorf("provider %q: set either delay or delay_min/delay_max, not both", cfg.Name)
	}
	if (l.min > 0) != (l.max > 0) {
		return latency{}, fmt.Errorf("provider %q: delay_min and delay_max must be set together", cfg.Name)
	}
	if l.min > 0 && l.max < l.min {
		return latency{}, fmt.Errorf("provider %q: delay_max must be >= delay_min", cfg.Name)
	}
	return l, nil
}

func (l latency) zero() bool { return l.fixed <= 0 && l.min <= 0 }

func (l latency) wait(ctx context.Context) error {
	if l.zero() {
		return nil
	}
	d := l.fixed
	if l.min > 0 {
		d = l.min + time.Duration(rand.N(int(l.max-l.min)+1))
	}
	if d <= 0 {
		return nil
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type latent struct {
	Translator
	lat latency
}

func (l *latent) Chat(ctx context.Context, req Request) (openai.ChatCompletionResponse, error) {
	if err := l.lat.wait(ctx); err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	return l.Translator.Chat(ctx, req)
}
