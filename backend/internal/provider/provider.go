package provider

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

type Provider interface {
	Name() string
	Models() []string
	DefaultModel() string
	BaseURL() string
}

type Request struct {
	openai.ChatCompletionRequest

	Present map[string]bool
}

func (r Request) Has(field string) bool { return r.Present[field] }

type Translator interface {
	Provider
	Chat(ctx context.Context, req Request) (openai.ChatCompletionResponse, error)
	ChatStream(ctx context.Context, req Request) (<-chan StreamEvent, error)
}

type Passthrough interface {
	Provider
	BaseURL() string
	Headers() http.Header
}

type ModelLister interface {
	Provider
	ListModels(ctx context.Context) ([]string, error)
}

type StreamEvent struct {
	Chunk openai.ChatCompletionStreamResponse
	Err   error
}

type CacheUsage struct {
	ReadTokens  int
	WriteTokens int
}

type cacheUsageReporterKey struct{}

func WithCacheUsageReporter(ctx context.Context, fn func(CacheUsage)) context.Context {
	return context.WithValue(ctx, cacheUsageReporterKey{}, fn)
}

func ReportCacheUsage(ctx context.Context, read, write int) {
	if fn, _ := ctx.Value(cacheUsageReporterKey{}).(func(CacheUsage)); fn != nil {
		fn(CacheUsage{ReadTokens: read, WriteTokens: write})
	}
}

var registry = map[string]func(config.Provider) (Provider, error){}

func Register(typeName string, ctor func(config.Provider) (Provider, error)) {
	registry[typeName] = ctor
}

func RegisteredTypes() []string {
	out := make([]string, 0, len(registry))
	for t := range registry {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func New(cfg config.Provider) (Provider, error) {
	ctor, ok := registry[cfg.Type]
	if !ok {
		return nil, fmt.Errorf("provider type %q not registered", cfg.Type)
	}
	p, err := ctor(cfg)
	if err != nil {
		return nil, err
	}

	lat, err := latencyFrom(cfg)
	if err != nil {
		return nil, err
	}
	if lat.zero() {
		return p, nil
	}
	if tr, ok := p.(Translator); ok {
		return &latent{Translator: tr, lat: lat}, nil
	}
	return nil, fmt.Errorf("provider %q: delay/delay_min/delay_max simulate a slow upstream but type %q is a passthrough adapter, which cannot be delayed", cfg.Name, cfg.Type)
}

func modelsFor(cfg config.Provider) []string {
	if len(cfg.Models) > 0 {
		return cfg.Models
	}
	if cfg.DefaultModel != "" {
		return []string{cfg.DefaultModel}
	}
	return nil
}
