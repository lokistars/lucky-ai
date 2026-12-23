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
	Register("gemini", newGeminiProvider)
}

type geminiProvider struct {
	name         string
	baseURL      string
	headers      map[string]string
	model        string
	models       []string
	defaultModel string
	temperature  *float32
	topP         *float32
	topK         *int32
	maxTokens    *int
}

func newGeminiProvider(cfg config.Provider) (Provider, error) {
	models := modelsFor(cfg)
	modelName, err := pickModel(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("gemini provider %q needs api_key", cfg.Name)
	}

	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}
	baseURL = strings.TrimSuffix(baseURL, "/v1beta")

	authHeader := cfg.AuthHeader
	if authHeader == "" {
		authHeader = "x-goog-api-key"
	}
	headers := make(map[string]string, len(cfg.Headers)+1)
	for k, v := range cfg.Headers {
		headers[k] = v
	}
	headers[authHeader] = cfg.APIKey

	return &geminiProvider{
		name:         cfg.Name,
		baseURL:      baseURL,
		headers:      headers,
		model:        modelName,
		models:       models,
		defaultModel: cfg.DefaultModel,
		temperature:  extraFloat32(cfg.Extra, "temperature"),
		topP:         extraFloat32(cfg.Extra, "top_p"),
		topK:         extraInt32(cfg.Extra, "top_k"),
		maxTokens:    extraIntPtr(cfg.Extra, "max_tokens"),
	}, nil
}

func (p *geminiProvider) Name() string         { return p.name }
func (p *geminiProvider) DefaultModel() string { return p.defaultModel }
func (p *geminiProvider) BaseURL() string      { return p.baseURL }
func (p *geminiProvider) Models() []string     { return p.models }

type geminiModelsResponse struct {
	Models []struct {
		Name string `json:"name"`
	} `json:"models"`
}

func (p *geminiProvider) ListModels(ctx context.Context) ([]string, error) {
	resp, err := translatorGet(ctx, p.baseURL+"/v1beta/models?pageSize=100", p.headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var parsed geminiModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode models response: %v", err)
	}
	ids := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		ids = append(ids, strings.TrimPrefix(m.Name, "models/"))
	}
	return uniqueSorted(ids), nil
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text       string `json:"text,omitempty"`
	Thought    *bool  `json:"thought,omitempty"`
	InlineData *struct {
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData,omitempty"`
	FileData *struct {
		MimeType string `json:"mimeType,omitempty"`
		FileURI  string `json:"fileUri"`
	} `json:"fileData,omitempty"`
	FunctionCall *struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"functionCall,omitempty"`
	FunctionResponse *struct {
		Name     string         `json:"name"`
		Response map[string]any `json:"response"`
	} `json:"functionResponse,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature     *float32 `json:"temperature,omitempty"`
	TopP            *float32 `json:"topP,omitempty"`
	TopK            *int32   `json:"topK,omitempty"`
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
	StopSequences   []string `json:"stopSequences,omitempty"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	Contents          []geminiContent         `json:"contents"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
	Tools             []struct {
		FunctionDeclarations []geminiFunction `json:"functionDeclarations"`
	} `json:"tools,omitempty"`
	ToolConfig *struct {
		FunctionCallingConfig struct {
			Mode                 string   `json:"mode"`
			AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
		} `json:"functionCallingConfig"`
	} `json:"toolConfig,omitempty"`
}

type geminiFunction struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

func (p *geminiProvider) geminiEndpoint(model, method string) string {
	m := model
	if m == "" {
		m = p.model
	}
	return p.baseURL + "/v1beta/models/" + m + ":" + method
}

func geminiPartForImage(url string) (geminiPart, error) {
	if rest, ok := strings.CutPrefix(url, "data:"); ok {
		mime, data, ok2 := strings.Cut(rest, ";base64,")
		if !ok2 {
			return geminiPart{}, fmt.Errorf("unsupported data URL")
		}
		return geminiPart{InlineData: &struct {
			MimeType string `json:"mimeType"`
			Data     string `json:"data"`
		}{MimeType: mime, Data: data}}, nil
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return geminiPart{FileData: &struct {
			MimeType string `json:"mimeType,omitempty"`
			FileURI  string `json:"fileUri"`
		}{FileURI: url}}, nil
	}
	return geminiPart{}, fmt.Errorf("unsupported image URL scheme")
}

func geminiUserParts(m *openai.ChatCompletionMessage) ([]geminiPart, error) {
	var parts []geminiPart
	if len(m.MultiContent) > 0 {
		for _, p := range m.MultiContent {
			switch p.Type {
			case openai.ChatMessagePartTypeText:
				parts = append(parts, geminiPart{Text: p.Text})
			case openai.ChatMessagePartTypeImageURL:
				if p.ImageURL == nil {
					return nil, fmt.Errorf("image_url part missing image_url")
				}
				part, err := geminiPartForImage(p.ImageURL.URL)
				if err != nil {
					return nil, err
				}
				parts = append(parts, part)
			default:
				return nil, fmt.Errorf("unsupported content part type %q", p.Type)
			}
		}
		return parts, nil
	}
	return []geminiPart{{Text: m.Content}}, nil
}

func toolResultResponse(content string) map[string]any {
	var v any
	if err := json.Unmarshal([]byte(content), &v); err == nil {
		if m, ok := v.(map[string]any); ok {
			return m
		}
		return map[string]any{"result": v}
	}
	return map[string]any{"result": content}
}

func buildGeminiContents(msgs []openai.ChatCompletionMessage) (*geminiContent, []geminiContent, error) {
	var system *geminiContent
	var out []geminiContent

	for i := 0; i < len(msgs); i++ {
		m := &msgs[i]
		switch m.Role {
		case "system", "developer":
			if system == nil {
				system = &geminiContent{Parts: []geminiPart{{Text: m.Content}}}
			} else {
				system.Parts = append(system.Parts, geminiPart{Text: m.Content})
			}
			continue
		case "tool", "function":
			parts := []geminiPart{{
				FunctionResponse: &struct {
					Name     string         `json:"name"`
					Response map[string]any `json:"response"`
				}{Name: m.Name, Response: toolResultResponse(m.Content)},
			}}
			for i+1 < len(msgs) && (msgs[i+1].Role == "tool" || msgs[i+1].Role == "function") {
				i++
				t := &msgs[i]
				parts = append(parts, geminiPart{FunctionResponse: &struct {
					Name     string         `json:"name"`
					Response map[string]any `json:"response"`
				}{Name: t.Name, Response: toolResultResponse(t.Content)}})
			}
			out = append(out, geminiContent{Role: "user", Parts: parts})
			continue
		case "assistant":
			parts, err := geminiModelParts(m)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, geminiContent{Role: "model", Parts: parts})
			continue
		case "user":
			parts, err := geminiUserParts(m)
			if err != nil {
				return nil, nil, err
			}
			for i+1 < len(msgs) && (msgs[i+1].Role == "tool" || msgs[i+1].Role == "function") {
				i++
				t := &msgs[i]
				parts = append(parts, geminiPart{FunctionResponse: &struct {
					Name     string         `json:"name"`
					Response map[string]any `json:"response"`
				}{Name: t.Name, Response: toolResultResponse(t.Content)}})
			}
			out = append(out, geminiContent{Role: "user", Parts: parts})
		default:
			return nil, nil, fmt.Errorf("unsupported role %q", m.Role)
		}
	}
	return system, out, nil
}

func geminiModelParts(m *openai.ChatCompletionMessage) ([]geminiPart, error) {
	var parts []geminiPart
	if m.Content != "" {
		parts = append(parts, geminiPart{Text: m.Content})
	}
	for _, tc := range m.ToolCalls {
		var args map[string]any
		if len(tc.Function.Arguments) > 0 {
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				args = map[string]any{"result": tc.Function.Arguments}
			}
		}
		parts = append(parts, geminiPart{FunctionCall: &struct {
			Name string         `json:"name"`
			Args map[string]any `json:"args"`
		}{Name: tc.Function.Name, Args: args}})
	}
	return parts, nil
}

func buildGeminiRequest(p *geminiProvider, req Request) ([]byte, error) {
	system, contents, err := buildGeminiContents(req.Messages)
	if err != nil {
		return nil, err
	}

	body := geminiRequest{
		SystemInstruction: system,
		Contents:          contents,
	}
	if req.Has("temperature") {
		body.GenerationConfig = &geminiGenerationConfig{Temperature: &req.Temperature}
	} else if p.temperature != nil {
		body.GenerationConfig = &geminiGenerationConfig{Temperature: p.temperature}
	}
	if req.Has("top_p") {
		if body.GenerationConfig == nil {
			body.GenerationConfig = &geminiGenerationConfig{}
		}
		body.GenerationConfig.TopP = &req.TopP
	} else if p.topP != nil {
		if body.GenerationConfig == nil {
			body.GenerationConfig = &geminiGenerationConfig{}
		}
		body.GenerationConfig.TopP = p.topP
	}
	if p.topK != nil {
		if body.GenerationConfig == nil {
			body.GenerationConfig = &geminiGenerationConfig{}
		}
		body.GenerationConfig.TopK = p.topK
	}
	switch {
	case req.Has("max_tokens"):
		if body.GenerationConfig == nil {
			body.GenerationConfig = &geminiGenerationConfig{}
		}
		body.GenerationConfig.MaxOutputTokens = &req.MaxTokens
	case req.Has("max_completion_tokens"):
		if body.GenerationConfig == nil {
			body.GenerationConfig = &geminiGenerationConfig{}
		}
		body.GenerationConfig.MaxOutputTokens = &req.MaxCompletionTokens
	case p.maxTokens != nil:
		if body.GenerationConfig == nil {
			body.GenerationConfig = &geminiGenerationConfig{}
		}
		body.GenerationConfig.MaxOutputTokens = p.maxTokens
	}
	if len(req.Stop) > 0 && body.GenerationConfig != nil {
		body.GenerationConfig.StopSequences = req.Stop
	}

	for _, t := range req.Tools {
		if t.Type != openai.ToolTypeFunction || t.Function == nil {
			continue
		}
		body.Tools = append(body.Tools, struct {
			FunctionDeclarations []geminiFunction `json:"functionDeclarations"`
		}{FunctionDeclarations: []geminiFunction{{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			Parameters:  t.Function.Parameters,
		}}})
	}
	if req.ToolChoice != nil {
		mode, allowed, err := geminiToolChoice(req.ToolChoice)
		if err != nil {
			return nil, err
		}
		body.ToolConfig = &struct {
			FunctionCallingConfig struct {
				Mode                 string   `json:"mode"`
				AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
			} `json:"functionCallingConfig"`
		}{}
		body.ToolConfig.FunctionCallingConfig.Mode = mode
		body.ToolConfig.FunctionCallingConfig.AllowedFunctionNames = allowed
	}
	return json.Marshal(body)
}

func geminiToolChoice(tc any) (mode string, allowed []string, err error) {
	switch v := tc.(type) {
	case string:
		switch v {
		case "auto":
			return "AUTO", nil, nil
		case "required":
			return "ANY", nil, nil
		case "none":
			return "NONE", nil, nil
		default:
			return "", nil, fmt.Errorf("unsupported tool_choice string %q", v)
		}
	case map[string]any:
		if fn, ok := v["function"].(map[string]any); ok {
			if name, ok := fn["name"].(string); ok && name != "" {
				return "ANY", []string{name}, nil
			}
		}
		return "", nil, fmt.Errorf("unsupported tool_choice object")
	default:
		return "", nil, fmt.Errorf("unsupported tool_choice type %T", tc)
	}
}

type geminiUsageMetadata struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
	CachedContentTokenCount int `json:"cachedContentTokenCount"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      *geminiContent `json:"content"`
		FinishReason string         `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata *geminiUsageMetadata `json:"usageMetadata"`
}

func geminiStop(reason string) openai.FinishReason {
	switch reason {
	case "STOP":
		return openai.FinishReasonStop
	case "MAX_TOKENS":
		return openai.FinishReasonLength
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII":
		return openai.FinishReasonContentFilter
	default:
		return ""
	}
}

func geminiUsage(u *geminiUsageMetadata) openai.Usage {
	if u == nil {
		return openai.Usage{}
	}
	usage := openai.Usage{
		PromptTokens:     u.PromptTokenCount,
		CompletionTokens: u.CandidatesTokenCount + u.ThoughtsTokenCount,
		TotalTokens:      u.PromptTokenCount + u.CandidatesTokenCount + u.ThoughtsTokenCount,
	}
	if u.ThoughtsTokenCount > 0 {
		usage.CompletionTokensDetails = &openai.CompletionTokensDetails{
			ReasoningTokens: u.ThoughtsTokenCount,
		}
	}
	if u.CachedContentTokenCount > 0 {
		usage.PromptTokensDetails = &openai.PromptTokensDetails{
			CachedTokens: u.CachedContentTokenCount,
		}
	}
	return usage
}

func geminiPartsToMessage(parts []geminiPart) openai.ChatCompletionMessage {
	msg := openai.ChatCompletionMessage{Role: "assistant"}
	var text []string
	for _, p := range parts {
		switch {
		case p.FunctionCall != nil:
			args, _ := json.Marshal(p.FunctionCall.Args)
			msg.ToolCalls = append(msg.ToolCalls, openai.ToolCall{
				Type: openai.ToolTypeFunction,
				Function: openai.FunctionCall{
					Name:      p.FunctionCall.Name,
					Arguments: string(args),
				},
			})
		case p.Thought != nil && *p.Thought:
			if msg.ReasoningContent != "" {
				msg.ReasoningContent += "\n"
			}
			msg.ReasoningContent += p.Text
		case p.Text != "":
			text = append(text, p.Text)
		}
	}
	msg.Content = strings.Join(text, "")
	return msg
}

func parseGeminiCompletion(modelName string, body []byte) (openai.ChatCompletionResponse, error) {
	var raw geminiResponse
	if err := json.Unmarshal(body, &raw); err != nil {
		return openai.ChatCompletionResponse{}, fmt.Errorf("gemini response: %w", err)
	}

	resp := openai.ChatCompletionResponse{
		ID:      newCompletionID(),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   modelName,
		Usage:   geminiUsage(raw.UsageMetadata),
	}
	for i, c := range raw.Candidates {
		var msg openai.ChatCompletionMessage
		finish := openai.FinishReason("")
		if c.Content != nil {
			msg = geminiPartsToMessage(c.Content.Parts)
		}
		finish = geminiStop(c.FinishReason)
		resp.Choices = append(resp.Choices, openai.ChatCompletionChoice{
			Index:        i,
			Message:      msg,
			FinishReason: finish,
		})
	}
	if len(resp.Choices) == 0 {
		return openai.ChatCompletionResponse{}, fmt.Errorf("gemini response carries no candidates")
	}
	return resp, nil
}

func (p *geminiProvider) Chat(ctx context.Context, req Request) (openai.ChatCompletionResponse, error) {
	body, err := buildGeminiRequest(p, req)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	resp, err := translatorPost(ctx, p.geminiEndpoint(req.Model, "generateContent"), p.headers, body)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return openai.ChatCompletionResponse{}, WrapUpstream(err)
	}
	return parseGeminiCompletion(req.Model, raw)
}

func (p *geminiProvider) ChatStream(ctx context.Context, req Request) (<-chan StreamEvent, error) {
	body, err := buildGeminiRequest(p, req)
	if err != nil {
		return nil, err
	}
	resp, err := translatorPost(ctx, p.geminiEndpoint(req.Model, "streamGenerateContent")+"?alt=sse", p.headers, body)
	if err != nil {
		return nil, err
	}

	ch := make(chan StreamEvent)
	go func() {
		defer close(ch)
		defer resp.Body.Close()

		id := newCompletionID()
		first := true
		toolIdx := 0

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
			var ev geminiResponse
			if err := json.Unmarshal([]byte(data), &ev); err != nil {
				return nil
			}
			var errWrap struct {
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal([]byte(data), &errWrap)
			if errWrap.Error != nil {
				ch <- StreamEvent{Err: WrapUpstream(fmt.Errorf("gemini stream error: %s", errWrap.Error.Message))}
				return fmt.Errorf("stop")
			}
			if len(ev.Candidates) == 0 {
				return nil
			}
			c := ev.Candidates[0]

			delta := openai.ChatCompletionStreamChoiceDelta{}
			if c.Content != nil {
				for _, p := range c.Content.Parts {
					switch {
					case p.FunctionCall != nil:
						args, _ := json.Marshal(p.FunctionCall.Args)
						idx := toolIdx
						toolIdx++
						delta.ToolCalls = append(delta.ToolCalls, openai.ToolCall{
							Index:    &idx,
							ID:       "call_" + newCompletionID(),
							Type:     openai.ToolTypeFunction,
							Function: openai.FunctionCall{Name: p.FunctionCall.Name, Arguments: string(args)},
						})
					case p.Thought != nil && *p.Thought:
						if delta.ReasoningContent != "" {
							delta.ReasoningContent += "\n"
						}
						delta.ReasoningContent += p.Text
					case p.Text != "":
						delta.Content += p.Text
					}
				}
			}
			finish := geminiStop(c.FinishReason)
			var usage *openai.Usage
			if finish != "" && ev.UsageMetadata != nil {
				u := geminiUsage(ev.UsageMetadata)
				usage = &u
			}
			if delta.Content == "" && delta.ReasoningContent == "" && len(delta.ToolCalls) == 0 && finish == "" && usage == nil {
				return nil
			}
			send(&openai.ChatCompletionStreamResponse{
				ID:      id,
				Object:  "chat.completion.chunk",
				Created: time.Now().Unix(),
				Model:   req.Model,
				Choices: []openai.ChatCompletionStreamChoice{{
					Index:        0,
					Delta:        delta,
					FinishReason: finish,
				}},
				Usage: usage,
			})
			return nil
		})
		if err != nil && err.Error() != "stop" {
			ch <- StreamEvent{Err: WrapUpstream(err)}
		}
	}()
	return ch, nil
}
