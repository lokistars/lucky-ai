package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func init() {
	Register("wencore", newWencoreProvider)
}

type wencoreProvider struct {
	name           string
	baseURL        string
	headers        map[string]string
	model          string
	defaultModel   string
	enableThinking bool
	models         []string
}

func newWencoreProvider(cfg config.Provider) (Provider, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("wencore provider %q needs base_url", cfg.Name)
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("wencore provider %q needs api_key (the appkey)", cfg.Name)
	}
	authHeader := cfg.AuthHeader
	if authHeader == "" {
		authHeader = "appkey"
	}
	headers := make(map[string]string, len(cfg.Headers)+1)
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	headers[authHeader] = cfg.APIKey
	model := cfg.DefaultModel
	if model == "" && len(cfg.Models) > 0 {
		model = cfg.Models[0]
	}
	if model == "" {
		model = "Ywen-core"
	}
	return &wencoreProvider{
		name:           cfg.Name,
		baseURL:        cfg.BaseURL,
		headers:        headers,
		model:          model,
		defaultModel:   cfg.DefaultModel,
		enableThinking: extraBool(cfg.Extra, "enable_thinking"),
		models:         modelsFor(cfg),
	}, nil
}

func (p *wencoreProvider) Name() string         { return p.name }
func (p *wencoreProvider) DefaultModel() string { return p.defaultModel }
func (p *wencoreProvider) BaseURL() string      { return p.baseURL }
func (p *wencoreProvider) Models() []string     { return p.models }

func (p *wencoreProvider) endpoint() string {
	base := strings.TrimRight(p.baseURL, "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

func (p *wencoreProvider) buildPayload(req Request, stream bool) ([]byte, error) {
	req.ChatCompletionRequest.Stream = stream
	raw, err := json.Marshal(req.ChatCompletionRequest)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	if req.Has("temperature") {
		payload["temperature"] = req.Temperature
	}
	if req.Has("top_p") {
		payload["top_p"] = req.TopP
	}
	if req.Has("max_tokens") {
		payload["max_tokens"] = req.MaxTokens
	}
	payload["model"] = p.model
	payload["chat_template_kwargs"] = map[string]any{"enable_thinking": p.enableThinking}
	return json.Marshal(payload)
}

func (p *wencoreProvider) post(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range p.headers {
		req.Header.Set(k, v)
	}

	resp, err := translatorHTTPClient.Do(req)
	if err != nil {
		return nil, WrapUpstream(err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return nil, &UpstreamError{
			Status: resp.StatusCode,
			Err:    fmt.Errorf("wencore upstream %d: %s", resp.StatusCode, strings.TrimSpace(string(b))),
		}
	}
	return resp, nil
}

func (p *wencoreProvider) Chat(ctx context.Context, req Request) (openai.ChatCompletionResponse, error) {
	body, err := p.buildPayload(req, false)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	resp, err := p.post(ctx, body)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return openai.ChatCompletionResponse{}, WrapUpstream(err)
	}
	return parseWencoreCompletion(req.Model, raw)
}

func (p *wencoreProvider) ChatStream(ctx context.Context, req Request) (<-chan StreamEvent, error) {
	body, err := p.buildPayload(req, true)
	if err != nil {
		return nil, err
	}
	resp, err := p.post(ctx, body)
	if err != nil {
		return nil, err
	}

	ch := make(chan StreamEvent)
	go func() {
		defer close(ch)
		defer resp.Body.Close()

		id := newCompletionID()
		first := true
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				return
			}
			var chunk wencoreStreamChunk
			if err := json.Unmarshal([]byte(data), &chunk); err != nil {
				continue
			}
			ev := chunkToStreamEvent(req.Model, id, chunk)
			if ev == nil {
				continue
			}
			if first {
				ev.Choices[0].Delta.Role = "assistant"
				first = false
			}
			ch <- StreamEvent{Chunk: *ev}
		}
		if err := scanner.Err(); err != nil {
			ch <- StreamEvent{Err: WrapUpstream(err)}
		}
	}()
	return ch, nil
}

type wencoreChoice struct {
	Index        int             `json:"index"`
	Message      json.RawMessage `json:"message"`
	Messages     json.RawMessage `json:"messages"`
	FinishReason string          `json:"finish_reason"`
}

func (c wencoreChoice) assistant() json.RawMessage {
	if len(c.Message) > 0 {
		return c.Message
	}
	return c.Messages
}

func parseWencoreCompletion(modelName string, body []byte) (openai.ChatCompletionResponse, error) {
	var raw struct {
		ID      string          `json:"id"`
		Object  string          `json:"object"`
		Created int64           `json:"created"`
		Model   string          `json:"model"`
		Choices []wencoreChoice `json:"choices"`
		Usage   openai.Usage    `json:"usage"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return openai.ChatCompletionResponse{}, fmt.Errorf("wencore response: %w", err)
	}

	resp := openai.ChatCompletionResponse{
		ID:      raw.ID,
		Object:  raw.Object,
		Created: raw.Created,
		Model:   raw.Model,
		Usage:   raw.Usage,
	}
	if resp.ID == "" {
		resp.ID = newCompletionID()
	}
	if resp.Object == "" {
		resp.Object = "chat.completion"
	}
	if resp.Created == 0 {
		resp.Created = time.Now().Unix()
	}
	if resp.Model == "" {
		resp.Model = modelName
	}

	for _, c := range raw.Choices {
		msg := openai.ChatCompletionMessage{}
		if m := c.assistant(); len(m) > 0 {
			if err := json.Unmarshal(m, &msg); err != nil {
				return openai.ChatCompletionResponse{}, fmt.Errorf("wencore choice %d: %w", c.Index, err)
			}
		}
		resp.Choices = append(resp.Choices, openai.ChatCompletionChoice{
			Index:        c.Index,
			Message:      msg,
			FinishReason: openai.FinishReason(c.FinishReason),
		})
	}
	return resp, nil
}

type wencoreStreamChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int             `json:"index"`
		Delta        json.RawMessage `json:"delta"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
	Usage *openai.Usage `json:"usage"`
}

func chunkToStreamEvent(modelName, id string, chunk wencoreStreamChunk) *openai.ChatCompletionStreamResponse {
	if len(chunk.Choices) == 0 {
		return nil
	}
	c := chunk.Choices[0]

	delta := openai.ChatCompletionStreamChoiceDelta{}
	if len(c.Delta) > 0 {
		_ = json.Unmarshal(c.Delta, &delta)
	}

	finishReason := openai.FinishReason(c.FinishReason)
	if delta.Content == "" && delta.ReasoningContent == "" && len(delta.ToolCalls) == 0 &&
		finishReason == "" && chunk.Usage == nil {
		return nil
	}

	created := chunk.Created
	if created == 0 {
		created = time.Now().Unix()
	}

	return &openai.ChatCompletionStreamResponse{
		ID:      id,
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   modelName,
		Choices: []openai.ChatCompletionStreamChoice{{
			Index:        c.Index,
			Delta:        delta,
			FinishReason: finishReason,
		}},
		Usage: chunk.Usage,
	}
}
