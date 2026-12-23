package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func mustGeminiProvider(t *testing.T, cfg config.Provider) *geminiProvider {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gp, ok := p.(*geminiProvider)
	if !ok {
		t.Fatalf("provider type = %T, want *geminiProvider", p)
	}
	return gp
}

func TestBuildGeminiRequest(t *testing.T) {
	gp := mustGeminiProvider(t, config.Provider{
		Name: "g", Type: "gemini", APIKey: "sk", Models: []string{"gemini-test"},
		Extra: map[string]any{"top_k": int64(40)},
	})

	req := Request{ChatCompletionRequest: openai.ChatCompletionRequest{
		Model: "gemini-test",
		Messages: []openai.ChatCompletionMessage{
			{Role: "system", Content: "be nice"},
			{Role: "user", Content: "look", MultiContent: []openai.ChatMessagePart{
				{Type: openai.ChatMessagePartTypeText, Text: "look:"},
				{Type: openai.ChatMessagePartTypeImageURL, ImageURL: &openai.ChatMessageImageURL{
					URL: "data:image/png;base64,aGk=",
				}},
			}},
			{Role: "assistant", ToolCalls: []openai.ToolCall{{
				ID: "call_1", Type: openai.ToolTypeFunction,
				Function: openai.FunctionCall{Name: "add", Arguments: `{"a":1}`},
			}}},
			{Role: "tool", Content: "42", ToolCallID: "call_1", Name: "add"},
		},
		Tools: []openai.Tool{{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "add",
				Description: "adds",
				Parameters:  map[string]any{"type": "object"},
			},
		}},
		ToolChoice: "required",
	}, Present: map[string]bool{"max_tokens": true}}

	req.MaxTokens = 128
	body, err := buildGeminiRequest(gp, req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		SystemInstruction *geminiContent          `json:"systemInstruction"`
		Contents          []geminiContent         `json:"contents"`
		GenerationConfig  *geminiGenerationConfig `json:"generationConfig"`
		Tools             []struct {
			FunctionDeclarations []geminiFunction `json:"functionDeclarations"`
		} `json:"tools"`
		ToolConfig *struct {
			FunctionCallingConfig struct {
				Mode string `json:"mode"`
			} `json:"functionCallingConfig"`
		} `json:"toolConfig"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.SystemInstruction == nil || out.SystemInstruction.Parts[0].Text != "be nice" {
		t.Errorf("system = %+v", out.SystemInstruction)
	}
	if len(out.Contents) != 3 {
		t.Fatalf("contents = %d, want 3 (user, model, tool-in-user)", len(out.Contents))
	}
	if len(out.Contents[0].Parts) != 2 || out.Contents[0].Parts[1].InlineData == nil {
		t.Errorf("user parts = %+v, want text + inlineData image", out.Contents[0].Parts)
	}
	if out.Contents[1].Parts[0].FunctionCall == nil || out.Contents[1].Parts[0].FunctionCall.Name != "add" {
		t.Errorf("model parts = %+v, want functionCall", out.Contents[1].Parts)
	}
	last := out.Contents[2]
	if last.Role != "user" || last.Parts[0].FunctionResponse == nil || last.Parts[0].FunctionResponse.Name != "add" {
		t.Errorf("tool content = %+v", last)
	}
	if out.GenerationConfig == nil || out.GenerationConfig.MaxOutputTokens == nil || *out.GenerationConfig.MaxOutputTokens != 128 {
		t.Errorf("generationConfig = %+v, want maxOutputTokens 128", out.GenerationConfig)
	}
	if out.GenerationConfig.TopK == nil || *out.GenerationConfig.TopK != 40 {
		t.Errorf("topK = %v, want extra fallback 40", out.GenerationConfig.TopK)
	}
	if out.ToolConfig == nil || out.ToolConfig.FunctionCallingConfig.Mode != "ANY" {
		t.Errorf("toolConfig mode = %v, want ANY", out.ToolConfig)
	}
	if len(out.Tools) != 1 || len(out.Tools[0].FunctionDeclarations) != 1 {
		t.Errorf("tools = %+v", out.Tools)
	}
}

func TestParseGeminiCompletion(t *testing.T) {
	raw := `{"candidates":[{"content":{"role":"model","parts":[
		{"text":"The answer is "},
		{"text":"hmm","thought":true},
		{"functionCall":{"name":"add","args":{"a":1}}}
	]},"finishReason":"STOP"}],
	"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3,"thoughtsTokenCount":2,"cachedContentTokenCount":8}}`
	resp, err := parseGeminiCompletion("gemini-test", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := resp.Choices[0]
	if c.Message.Content != "The answer is " {
		t.Errorf("content = %q", c.Message.Content)
	}
	if c.Message.ReasoningContent != "hmm" {
		t.Errorf("reasoning = %q", c.Message.ReasoningContent)
	}
	if len(c.Message.ToolCalls) != 1 || c.Message.ToolCalls[0].Function.Name != "add" {
		t.Errorf("tool calls = %+v", c.Message.ToolCalls)
	}
	if c.FinishReason != openai.FinishReasonStop {
		t.Errorf("finish = %q, want stop", c.FinishReason)
	}
	if resp.Usage.PromptTokens != 10 || resp.Usage.CompletionTokens != 5 {
		t.Errorf("usage = %+v", resp.Usage)
	}
	if resp.Usage.CompletionTokensDetails == nil || resp.Usage.CompletionTokensDetails.ReasoningTokens != 2 {
		t.Errorf("reasoning tokens = %+v", resp.Usage.CompletionTokensDetails)
	}
	if resp.Usage.PromptTokensDetails == nil || resp.Usage.PromptTokensDetails.CachedTokens != 8 {
		t.Errorf("cached tokens = %+v", resp.Usage.PromptTokensDetails)
	}
}

func TestGeminiChatStream(t *testing.T) {
	events := []string{
		`{"candidates":[{"content":{"parts":[{"text":"hi"}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"text":"hmm","thought":true}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"add","args":{"a":1}}}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"text":" done"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3,"thoughtsTokenCount":2}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1beta/models/gemini-test:streamGenerateContent") {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("x-goog-api-key"); got != "sk" {
			t.Errorf("x-goog-api-key = %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			fmt.Fprintf(w, "data: %s\n\n", e)
		}
	}))
	defer srv.Close()

	gp := mustGeminiProvider(t, config.Provider{
		Name: "g", Type: "gemini", BaseURL: srv.URL, APIKey: "sk", Models: []string{"gemini-test"},
	})
	ch, err := gp.ChatStream(t.Context(), Request{ChatCompletionRequest: openai.ChatCompletionRequest{
		Model:    "gemini-test",
		Messages: []openai.ChatCompletionMessage{{Role: "user", Content: "hi"}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	var got []StreamEvent
	for ev := range ch {
		got = append(got, ev)
	}
	if len(got) == 0 {
		t.Fatal("no stream events")
	}
	if got[0].Chunk.Choices[0].Delta.Role != "assistant" {
		t.Errorf("first chunk role = %q", got[0].Chunk.Choices[0].Delta.Role)
	}
	var content, reasoning, toolArgs string
	for _, ev := range got {
		if ev.Err != nil {
			t.Fatalf("stream error: %v", ev.Err)
		}
		d := ev.Chunk.Choices[0].Delta
		content += d.Content
		reasoning += d.ReasoningContent
		for _, tc := range d.ToolCalls {
			toolArgs += tc.Function.Arguments
		}
	}
	if content != "hi done" {
		t.Errorf("content = %q", content)
	}
	if reasoning != "hmm" {
		t.Errorf("reasoning = %q", reasoning)
	}
	if toolArgs != `{"a":1}` {
		t.Errorf("tool args = %q", toolArgs)
	}
	last := got[len(got)-1].Chunk
	if last.Choices[0].FinishReason != openai.FinishReasonStop {
		t.Errorf("finish = %q, want stop", last.Choices[0].FinishReason)
	}
	if last.Usage == nil || last.Usage.PromptTokens != 10 || last.Usage.CompletionTokens != 5 {
		t.Errorf("final usage = %+v", last.Usage)
	}
}
