package provider

import (
	"context"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func init() {
	Register("mock", newMock)
}

type mock struct {
	name         string
	models       []string
	defaultModel string
}

func newMock(cfg config.Provider) (Provider, error) {
	return &mock{
		name:         cfg.Name,
		models:       modelsFor(cfg),
		defaultModel: cfg.DefaultModel,
	}, nil
}

func (m *mock) Name() string         { return m.name }
func (m *mock) Models() []string     { return m.models }
func (m *mock) DefaultModel() string { return m.defaultModel }
func (m *mock) BaseURL() string      { return "http://mock.local" }

func (m *mock) Chat(_ context.Context, req Request) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{
		ID:      "chatcmpl-mock",
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   req.Model,
		Choices: []openai.ChatCompletionChoice{{
			Index: 0,
			Message: openai.ChatCompletionMessage{
				Role:    "assistant",
				Content: "mock response",
			},
			FinishReason: "stop",
		}},
	}, nil
}

func (m *mock) ChatStream(_ context.Context, req Request) (<-chan StreamEvent, error) {
	ch := make(chan StreamEvent)
	go func() {
		defer close(ch)
		ch <- StreamEvent{Chunk: openai.ChatCompletionStreamResponse{
			ID:      "chatcmpl-mock-stream",
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   req.Model,
			Choices: []openai.ChatCompletionStreamChoice{{
				Index: 0,
				Delta: openai.ChatCompletionStreamChoiceDelta{
					Role:    "assistant",
					Content: "mock response",
				},
				FinishReason: "stop",
			}},
		}}
	}()
	return ch, nil
}
