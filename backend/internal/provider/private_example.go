package provider

import (
	"context"
	"fmt"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func init() {
	Register("private-example", newPrivateExample)
}

type privateExample struct {
	name   string
	models []string
}

func newPrivateExample(cfg config.Provider) (Provider, error) {
	return nil, fmt.Errorf("provider %q: type %q is a skeleton — copy internal/provider/private_example.go, "+
		"implement Chat/ChatStream, and register your own type name instead", cfg.Name, "private-example")
}

func (p *privateExample) Name() string         { return p.name }
func (p *privateExample) DefaultModel() string { return "" }
func (p *privateExample) Models() []string     { return p.models }
func (p *privateExample) BaseURL() string      { return "" }

func (p *privateExample) Chat(ctx context.Context, req Request) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{
		ID:      "chatcmpl-stub",
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   req.Model,
		Choices: []openai.ChatCompletionChoice{{
			Index: 0,
			Message: openai.ChatCompletionMessage{
				Role:    "assistant",
				Content: "TODO: wire this adapter to the real upstream",
			},
			FinishReason: "stop",
		}},
	}, nil
}

func (p *privateExample) ChatStream(ctx context.Context, req Request) (<-chan StreamEvent, error) {
	ch := make(chan StreamEvent)
	go func() {
		defer close(ch)
		ch <- StreamEvent{Chunk: openai.ChatCompletionStreamResponse{
			ID:      "chatcmpl-stub-stream",
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   req.Model,
			Choices: []openai.ChatCompletionStreamChoice{{
				Index: 0,
				Delta: openai.ChatCompletionStreamChoiceDelta{
					Role:    "assistant",
					Content: "TODO: stream from real upstream",
				},
				FinishReason: "stop",
			}},
		}}
	}()
	return ch, nil
}
