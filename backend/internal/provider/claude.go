package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func init() {
	Register("claude", newClaudeProvider)
}

type claudeProvider struct {
	name         string
	baseURL      string
	headers      map[string]string
	model        string
	models       []string
	defaultModel string
	maxTokens    int
	temperature  *float32
	topP         *float32
}

func newClaudeProvider(cfg config.Provider) (Provider, error) {
	models := modelsFor(cfg)
	modelName, err := pickModel(cfg)
	if err != nil {
		return nil, err
	}

	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = "https://api.anthropic.com"
	}
	baseURL = trimV1Suffix(baseURL)

	authHeader := cfg.AuthHeader
	if authHeader == "" {
		authHeader = "x-api-key"
	}
	headers := map[string]string{"anthropic-version": "2023-06-01"}
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	headers[authHeader] = cfg.APIKey

	return &claudeProvider{
		name:         cfg.Name,
		baseURL:      baseURL,
		headers:      headers,
		model:        modelName,
		models:       models,
		defaultModel: cfg.DefaultModel,
		maxTokens:    extraInt(cfg.Extra, "max_tokens", 4096),
		temperature:  extraFloat32(cfg.Extra, "temperature"),
		topP:         extraFloat32(cfg.Extra, "top_p"),
	}, nil
}

func trimV1Suffix(base string) string {
	if strings.HasSuffix(base, "/v1/messages") {
		return strings.TrimSuffix(base, "/v1/messages")
	}
	if strings.HasSuffix(base, "/v1") {
		return strings.TrimSuffix(base, "/v1")
	}
	return base
}

func (p *claudeProvider) Name() string         { return p.name }
func (p *claudeProvider) DefaultModel() string { return p.defaultModel }
func (p *claudeProvider) BaseURL() string      { return p.baseURL }
func (p *claudeProvider) Models() []string     { return p.models }

type anthropicModelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

func (p *claudeProvider) ListModels(ctx context.Context) ([]string, error) {
	resp, err := translatorGet(ctx, p.baseURL+"/v1/models", p.headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var parsed anthropicModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode models response: %v", err)
	}
	ids := make([]string, 0, len(parsed.Data))
	for _, e := range parsed.Data {
		ids = append(ids, e.ID)
	}
	return uniqueSorted(ids), nil
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicTextBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type anthropicImageBlock struct {
	Type   string `json:"type"`
	Source any    `json:"source"`
}

type anthropicBase64Source struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type anthropicURLSource struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type anthropicToolUseBlock struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Input any    `json:"input"`
}

type anthropicToolResultBlock struct {
	Type      string `json:"type"`
	ToolUseID string `json:"tool_use_id"`
	Content   any    `json:"content"`
	IsError   bool   `json:"is_error,omitempty"`
}

type anthropicTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	InputSchema any    `json:"input_schema"`
}

type anthropicRequestBody struct {
	Model         string             `json:"model"`
	MaxTokens     int                `json:"max_tokens"`
	System        string             `json:"system,omitempty"`
	Messages      []anthropicMessage `json:"messages"`
	Stream        bool               `json:"stream"`
	Temperature   *float32           `json:"temperature,omitempty"`
	TopP          *float32           `json:"top_p,omitempty"`
	StopSequences []string           `json:"stop_sequences,omitempty"`
	Tools         []anthropicTool    `json:"tools,omitempty"`
	ToolChoice    any                `json:"tool_choice,omitempty"`
}

func buildAnthropicMessages(msgs []openai.ChatCompletionMessage) (string, []anthropicMessage, error) {
	var system strings.Builder
	var out []anthropicMessage

	for i := 0; i < len(msgs); i++ {
		m := &msgs[i]
		switch m.Role {
		case "system", "developer":
			if system.Len() > 0 {
				system.WriteString("\n\n")
			}
			system.WriteString(m.Content)
			continue
		case "tool", "function":
			blocks := []any{anthropicToolResultBlock{
				Type:      "tool_result",
				ToolUseID: m.ToolCallID,
				Content:   toolResultContent(m.Content),
			}}
			for i+1 < len(msgs) && (msgs[i+1].Role == "tool" || msgs[i+1].Role == "function") {
				i++
				t := &msgs[i]
				blocks = append(blocks, anthropicToolResultBlock{
					Type:      "tool_result",
					ToolUseID: t.ToolCallID,
					Content:   toolResultContent(t.Content),
				})
			}
			out = append(out, anthropicMessage{Role: "user", Content: blocks})
			continue
		case "assistant":
			blocks, err := assistantBlocks(m)
			if err != nil {
				return "", nil, err
			}
			out = append(out, anthropicMessage{Role: "assistant", Content: blocks})
			continue
		case "user":
			blocks, err := userBlocks(m)
			if err != nil {
				return "", nil, err
			}
			for i+1 < len(msgs) && (msgs[i+1].Role == "tool" || msgs[i+1].Role == "function") {
				i++
				t := &msgs[i]
				blocks = append(blocks, anthropicToolResultBlock{
					Type:      "tool_result",
					ToolUseID: t.ToolCallID,
					Content:   toolResultContent(t.Content),
				})
			}
			out = append(out, anthropicMessage{Role: "user", Content: blocks})
		default:
			return "", nil, fmt.Errorf("unsupported role %q", m.Role)
		}
	}
	return system.String(), out, nil
}

func assistantBlocks(m *openai.ChatCompletionMessage) ([]any, error) {
	var blocks []any
	if m.Content != "" {
		blocks = append(blocks, anthropicTextBlock{Type: "text", Text: m.Content})
	}
	for _, tc := range m.ToolCalls {
		var input any = map[string]any{}
		if len(tc.Function.Arguments) > 0 {
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &input); err != nil {
				input = tc.Function.Arguments
			}
		}
		blocks = append(blocks, anthropicToolUseBlock{
			Type:  "tool_use",
			ID:    tc.ID,
			Name:  tc.Function.Name,
			Input: input,
		})
	}
	return blocks, nil
}

func userBlocks(m *openai.ChatCompletionMessage) ([]any, error) {
	var blocks []any
	if len(m.MultiContent) > 0 {
		for _, p := range m.MultiContent {
			switch p.Type {
			case openai.ChatMessagePartTypeText:
				blocks = append(blocks, anthropicTextBlock{Type: "text", Text: p.Text})
			case openai.ChatMessagePartTypeImageURL:
				if p.ImageURL == nil {
					return nil, fmt.Errorf("image_url part missing image_url")
				}
				block, err := anthropicImage(p.ImageURL.URL)
				if err != nil {
					return nil, err
				}
				blocks = append(blocks, block)
			default:
				return nil, fmt.Errorf("unsupported content part type %q", p.Type)
			}
		}
		return blocks, nil
	}
	return []any{anthropicTextBlock{Type: "text", Text: m.Content}}, nil
}

func anthropicImage(url string) (anthropicImageBlock, error) {
	if rest, ok := strings.CutPrefix(url, "data:"); ok {
		mime, data, ok2 := strings.Cut(rest, ";base64,")
		if !ok2 {
			return anthropicImageBlock{}, fmt.Errorf("unsupported data URL")
		}
		return anthropicImageBlock{
			Type:   "image",
			Source: anthropicBase64Source{Type: "base64", MediaType: mime, Data: data},
		}, nil
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return anthropicImageBlock{
			Type:   "image",
			Source: anthropicURLSource{Type: "url", URL: url},
		}, nil
	}
	return anthropicImageBlock{}, fmt.Errorf("unsupported image URL scheme")
}

func toolResultContent(content string) any { return content }

func anthropicToolChoice(tc any) (any, error) {
	switch v := tc.(type) {
	case string:
		switch v {
		case "auto":
			return map[string]any{"type": "auto"}, nil
		case "required":
			return map[string]any{"type": "any"}, nil
		case "none":
			return map[string]any{"type": "none"}, nil
		default:
			return nil, fmt.Errorf("unsupported tool_choice string %q", v)
		}
	case map[string]any:
		if fn, ok := v["function"].(map[string]any); ok {
			if name, ok := fn["name"].(string); ok && name != "" {
				return map[string]any{"type": "tool", "name": name}, nil
			}
		}
		return nil, fmt.Errorf("unsupported tool_choice object")
	default:
		return nil, fmt.Errorf("unsupported tool_choice type %T", tc)
	}
}

func buildAnthropicRequest(p *claudeProvider, req Request, stream bool) ([]byte, error) {
	system, msgs, err := buildAnthropicMessages(req.Messages)
	if err != nil {
		return nil, err
	}

	body := anthropicRequestBody{
		Model:     req.Model,
		MaxTokens: p.maxTokens,
		System:    system,
		Messages:  msgs,
		Stream:    stream,
	}
	if body.Model == "" {
		body.Model = p.model
	}
	if req.Has("max_tokens") {
		body.MaxTokens = req.MaxTokens
	} else if req.Has("max_completion_tokens") {
		body.MaxTokens = req.MaxCompletionTokens
	}
	if req.Has("temperature") {
		body.Temperature = &req.Temperature
	} else {
		body.Temperature = p.temperature
	}
	if req.Has("top_p") {
		body.TopP = &req.TopP
	} else {
		body.TopP = p.topP
	}
	if len(req.Stop) > 0 {
		body.StopSequences = req.Stop
	}

	for _, t := range req.Tools {
		if t.Type != openai.ToolTypeFunction || t.Function == nil {
			continue
		}
		body.Tools = append(body.Tools, anthropicTool{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			InputSchema: t.Function.Parameters,
		})
	}
	if req.ToolChoice != nil {
		tc, err := anthropicToolChoice(req.ToolChoice)
		if err != nil {
			return nil, err
		}
		body.ToolChoice = tc
	}
	return json.Marshal(body)
}

type anthropicContentBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

type anthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

type anthropicCompletion struct {
	ID         string                  `json:"id"`
	Type       string                  `json:"type"`
	Content    []anthropicContentBlock `json:"content"`
	StopReason string                  `json:"stop_reason"`
	Usage      anthropicUsage          `json:"usage"`
}

func anthropicStop(reason string) openai.FinishReason {
	switch reason {
	case "end_turn", "stop_sequence":
		return openai.FinishReasonStop
	case "max_tokens":
		return openai.FinishReasonLength
	case "tool_use":
		return openai.FinishReasonToolCalls
	case "refusal":
		return openai.FinishReasonContentFilter
	default:
		return ""
	}
}

func parseClaudeCompletion(ctx context.Context, modelName string, body []byte) (openai.ChatCompletionResponse, error) {
	var raw anthropicCompletion
	if err := json.Unmarshal(body, &raw); err != nil {
		return openai.ChatCompletionResponse{}, fmt.Errorf("claude response: %w", err)
	}

	msg := openai.ChatCompletionMessage{Role: "assistant"}
	var content []string
	for _, b := range raw.Content {
		switch b.Type {
		case "text":
			content = append(content, b.Text)
		case "thinking":
			if msg.ReasoningContent != "" {
				msg.ReasoningContent += "\n"
			}
			msg.ReasoningContent += b.Thinking
		case "tool_use":
			msg.ToolCalls = append(msg.ToolCalls, openai.ToolCall{
				Type: openai.ToolTypeFunction,
				ID:   b.ID,
				Function: openai.FunctionCall{
					Name:      b.Name,
					Arguments: string(b.Input),
				},
			})
		}
	}
	msg.Content = strings.Join(content, "")

	promptTokens := raw.Usage.InputTokens + raw.Usage.CacheReadInputTokens + raw.Usage.CacheCreationInputTokens
	resp := openai.ChatCompletionResponse{
		ID:      raw.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   modelName,
		Choices: []openai.ChatCompletionChoice{{
			Index:        0,
			Message:      msg,
			FinishReason: anthropicStop(raw.StopReason),
		}},
		Usage: openai.Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: raw.Usage.OutputTokens,
			TotalTokens:      promptTokens + raw.Usage.OutputTokens,
		},
	}
	ReportCacheUsage(ctx, raw.Usage.CacheReadInputTokens, raw.Usage.CacheCreationInputTokens)
	if raw.Usage.CacheReadInputTokens > 0 {
		resp.Usage.PromptTokensDetails = &openai.PromptTokensDetails{
			CachedTokens: raw.Usage.CacheReadInputTokens,
		}
	}
	return resp, nil
}

func (p *claudeProvider) Chat(ctx context.Context, req Request) (openai.ChatCompletionResponse, error) {
	body, err := buildAnthropicRequest(p, req, false)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	resp, err := translatorPost(ctx, p.baseURL+"/v1/messages", p.headers, body)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return openai.ChatCompletionResponse{}, WrapUpstream(err)
	}
	return parseClaudeCompletion(ctx, req.Model, raw)
}

func (p *claudeProvider) ChatStream(ctx context.Context, req Request) (<-chan StreamEvent, error) {
	body, err := buildAnthropicRequest(p, req, true)
	if err != nil {
		return nil, err
	}
	resp, err := translatorPost(ctx, p.baseURL+"/v1/messages", p.headers, body)
	if err != nil {
		return nil, err
	}

	ch := make(chan StreamEvent)
	go func() {
		defer close(ch)
		defer resp.Body.Close()

		id := newCompletionID()
		first := true
		var inputUsage *anthropicUsage
		toolBlocks := map[int]struct{ id, name string }{}
		toolStarted := map[int]bool{}

		send := func(ev *openai.ChatCompletionStreamResponse) {
			if ev == nil {
				return
			}
			if first {
				ev.Choices[0].Delta.Role = "assistant"
				first = false
			}
			ch <- StreamEvent{Chunk: *ev}
		}

		err := readSSEEvents(resp.Body, func(data string) error {
			if data == "[DONE]" {
				return nil
			}
			var ev anthropicStreamEvent
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				return nil
			}
			switch ev.Type {
			case "message_start":
				if ev.Message != nil {
					inputUsage = ev.Message.Usage
					if inputUsage != nil {
						ReportCacheUsage(ctx, inputUsage.CacheReadInputTokens, inputUsage.CacheCreationInputTokens)
					}
				}
			case "content_block_start":
				if ev.Index != nil && ev.ContentBlock != nil && ev.ContentBlock.Type == "tool_use" {
					toolBlocks[*ev.Index] = struct{ id, name string }{ev.ContentBlock.ID, ev.ContentBlock.Name}
				}
			case "content_block_delta":
				if ev.Index == nil || ev.Delta == nil {
					return nil
				}
				idx := *ev.Index
				delta := openai.ChatCompletionStreamChoiceDelta{}
				switch ev.Delta.Type {
				case "text_delta":
					delta.Content = ev.Delta.Text
				case "thinking_delta":
					delta.ReasoningContent = ev.Delta.Thinking
				case "input_json_delta":
					meta, ok := toolBlocks[idx]
					if !ok {
						return nil
					}
					tc := openai.ToolCall{Index: &idx, Function: openai.FunctionCall{Arguments: ev.Delta.PartialJSON}}
					if !toolStarted[idx] {
						tc.ID = meta.id
						tc.Type = openai.ToolTypeFunction
						tc.Function.Name = meta.name
						toolStarted[idx] = true
					}
					delta.ToolCalls = []openai.ToolCall{tc}
				default:
					return nil
				}
				if delta.Content == "" && delta.ReasoningContent == "" && len(delta.ToolCalls) == 0 {
					return nil
				}
				send(&openai.ChatCompletionStreamResponse{
					ID:      id,
					Object:  "chat.completion.chunk",
					Created: time.Now().Unix(),
					Model:   req.Model,
					Choices: []openai.ChatCompletionStreamChoice{{Index: 0, Delta: delta}},
				})
			case "message_delta":
				if ev.Delta != nil && ev.Delta.StopReason != "" {
					usage := openai.Usage{}
					if inputUsage != nil {
						usage.PromptTokens = inputUsage.InputTokens + inputUsage.CacheReadInputTokens + inputUsage.CacheCreationInputTokens
						if inputUsage.CacheReadInputTokens > 0 {
							usage.PromptTokensDetails = &openai.PromptTokensDetails{
								CachedTokens: inputUsage.CacheReadInputTokens,
							}
						}
					}
					if ev.Usage != nil {
						usage.CompletionTokens = ev.Usage.OutputTokens
					}
					usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
					send(&openai.ChatCompletionStreamResponse{
						ID:      id,
						Object:  "chat.completion.chunk",
						Created: time.Now().Unix(),
						Model:   req.Model,
						Choices: []openai.ChatCompletionStreamChoice{{
							Index:        0,
							Delta:        openai.ChatCompletionStreamChoiceDelta{},
							FinishReason: anthropicStop(ev.Delta.StopReason),
						}},
						Usage: &usage,
					})
				}
			case "error":
				msg := "anthropic stream failed"
				if ev.Error != nil && ev.Error.Message != "" {
					msg = ev.Error.Message
				}
				ch <- StreamEvent{Err: WrapUpstream(fmt.Errorf("anthropic stream error: %s", msg))}
				return fmt.Errorf("stop")
			}
			return nil
		})
		if err != nil && err.Error() != "stop" {
			ch <- StreamEvent{Err: WrapUpstream(err)}
		}
	}()
	return ch, nil
}

type anthropicStreamEvent struct {
	Type    string `json:"type"`
	Index   *int   `json:"index"`
	Message *struct {
		ID    string          `json:"id"`
		Usage *anthropicUsage `json:"usage"`
	} `json:"message"`
	ContentBlock *struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
	Delta *struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *anthropicUsage `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}
