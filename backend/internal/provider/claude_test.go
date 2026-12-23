package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func mustClaudeProvider(t *testing.T, cfg config.Provider) *claudeProvider {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cp, ok := p.(*claudeProvider)
	if !ok {
		t.Fatalf("provider type = %T, want *claudeProvider", p)
	}
	return cp
}

func TestBuildAnthropicRequest(t *testing.T) {
	cp := mustClaudeProvider(t, config.Provider{
		Name: "c", Type: "claude", APIKey: "sk", Models: []string{"claude-test"},
		Extra: map[string]any{"max_tokens": int64(2048)},
	})

	req := Request{ChatCompletionRequest: openai.ChatCompletionRequest{
		Model: "claude-test",
		Messages: []openai.ChatCompletionMessage{
			{Role: "system", Content: "be nice"},
			{Role: "developer", Content: "be brief"},
			{Role: "user", Content: "hi", MultiContent: []openai.ChatMessagePart{
				{Type: openai.ChatMessagePartTypeText, Text: "look:"},
				{Type: openai.ChatMessagePartTypeImageURL, ImageURL: &openai.ChatMessageImageURL{
					URL: "data:image/png;base64,aGk=",
				}},
			}},
			{Role: "assistant", Content: "ok", ToolCalls: []openai.ToolCall{{
				ID: "toolu_1", Type: openai.ToolTypeFunction,
				Function: openai.FunctionCall{Name: "add", Arguments: `{"a":1}`},
			}}},
			{Role: "tool", Content: "42", ToolCallID: "toolu_1", Name: "add"},
		},
		Temperature: 0.7,
		Tools: []openai.Tool{{
			Type: openai.ToolTypeFunction,
			Function: &openai.FunctionDefinition{
				Name:        "add",
				Description: "adds",
				Parameters:  map[string]any{"type": "object"},
			},
		}},
		ToolChoice: map[string]any{"type": "function", "function": map[string]any{"name": "add"}},
	}, Present: map[string]bool{"temperature": true}}

	body, err := buildAnthropicRequest(cp, req, false)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    string `json:"system"`
		Messages  []struct {
			Role    string `json:"role"`
			Content []any  `json:"content"`
		} `json:"messages"`
		Temperature float32         `json:"temperature"`
		Tools       []anthropicTool `json:"tools"`
		ToolChoice  map[string]any  `json:"tool_choice"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.System != "be nice\n\nbe brief" {
		t.Errorf("system = %q, want joined system+developer", out.System)
	}
	if out.MaxTokens != 2048 {
		t.Errorf("max_tokens = %d, want extra fallback 2048", out.MaxTokens)
	}
	if out.Temperature != 0.7 {
		t.Errorf("temperature = %v, want 0.7", out.Temperature)
	}
	if len(out.Messages) != 3 {
		t.Fatalf("messages = %d, want 3 (user, assistant, tool-in-user)", len(out.Messages))
	}
	if len(out.Messages[0].Content) != 2 {
		t.Errorf("user content = %d blocks, want text+image", len(out.Messages[0].Content))
	}
	last := out.Messages[2]
	if last.Role != "user" {
		t.Errorf("tool message role = %q, want user", last.Role)
	}
	if b, ok := last.Content[0].(map[string]any); !ok || b["type"] != "tool_result" {
		t.Errorf("tool message content = %v, want tool_result block", last.Content[0])
	}
	if out.ToolChoice["type"] != "tool" || out.ToolChoice["name"] != "add" {
		t.Errorf("tool_choice = %v, want named tool", out.ToolChoice)
	}
}

func TestBuildAnthropicRequestZeroTemperature(t *testing.T) {
	cp := mustClaudeProvider(t, config.Provider{
		Name: "c", Type: "claude", APIKey: "sk", Models: []string{"claude-test"},
	})
	req := Request{ChatCompletionRequest: openai.ChatCompletionRequest{
		Model:       "claude-test",
		Messages:    []openai.ChatCompletionMessage{{Role: "user", Content: "hi"}},
		Temperature: 0,
	}, Present: map[string]bool{"temperature": true}}
	body, err := buildAnthropicRequest(cp, req, false)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Temperature *float32 `json:"temperature"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out.Temperature == nil || *out.Temperature != 0 {
		t.Errorf("temperature = %v, want explicit 0", out.Temperature)
	}
}

func TestParseClaudeCompletion(t *testing.T) {
	raw := `{"id":"msg_1","type":"message","content":[
		{"type":"text","text":"The answer is "},
		{"type":"thinking","thinking":"hmm"},
		{"type":"tool_use","id":"toolu_1","name":"add","input":{"a":1}}
	],"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":8,"cache_creation_input_tokens":3}}`
	var reported CacheUsage
	ctx := WithCacheUsageReporter(context.Background(), func(cu CacheUsage) { reported = cu })
	resp, err := parseClaudeCompletion(ctx, "claude-test", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := resp.Choices[0]
	if c.Message.Content != "The answer is " {
		t.Errorf("content = %q", c.Message.Content)
	}
	if c.Message.ReasoningContent != "hmm" {
		t.Errorf("reasoning = %q, want hmm", c.Message.ReasoningContent)
	}
	if len(c.Message.ToolCalls) != 1 || c.Message.ToolCalls[0].ID != "toolu_1" {
		t.Errorf("tool calls = %+v", c.Message.ToolCalls)
	}
	if c.FinishReason != openai.FinishReasonToolCalls {
		t.Errorf("finish = %q, want tool_calls", c.FinishReason)
	}
	if resp.Usage.PromptTokens != 21 || resp.Usage.CompletionTokens != 5 || resp.Usage.TotalTokens != 26 {
		t.Errorf("usage = %+v", resp.Usage)
	}
	if resp.Usage.PromptTokensDetails == nil || resp.Usage.PromptTokensDetails.CachedTokens != 8 {
		t.Errorf("cached tokens = %+v, want 8", resp.Usage.PromptTokensDetails)
	}
	if reported.ReadTokens != 8 || reported.WriteTokens != 3 {
		t.Errorf("reported cache usage = %+v, want read 8 write 3", reported)
	}
}

func TestClaudeChatStream(t *testing.T) {
	events := []string{
		`{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"thinking_delta","thinking":"hmm"}}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_1","name":"add"}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"a\":"}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"1}"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":5}}`,
		`{"type":"message_stop"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "sk" {
			t.Errorf("x-api-key = %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			fmt.Fprintf(w, "event: x\ndata: %s\n\n", e)
		}
	}))
	defer srv.Close()

	cp := mustClaudeProvider(t, config.Provider{
		Name: "c", Type: "claude", BaseURL: srv.URL, APIKey: "sk", Models: []string{"claude-test"},
	})
	ch, err := cp.ChatStream(t.Context(), Request{ChatCompletionRequest: openai.ChatCompletionRequest{
		Model:    "claude-test",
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
	first := got[0].Chunk
	if first.Choices[0].Delta.Role != "assistant" {
		t.Errorf("first chunk role = %q", first.Choices[0].Delta.Role)
	}
	var content, reasoning, args strings.Builder
	for _, ev := range got {
		if ev.Err != nil {
			t.Fatalf("stream error: %v", ev.Err)
		}
		d := ev.Chunk.Choices[0].Delta
		content.WriteString(d.Content)
		reasoning.WriteString(d.ReasoningContent)
		for _, tc := range d.ToolCalls {
			if tc.ID == "toolu_1" && tc.Function.Name == "add" {
			}
			args.WriteString(tc.Function.Arguments)
		}
	}
	if content.String() != "hi" {
		t.Errorf("content = %q", content.String())
	}
	if reasoning.String() != "hmm" {
		t.Errorf("reasoning = %q", reasoning.String())
	}
	if args.String() != `{"a":1}` {
		t.Errorf("tool args = %q", args.String())
	}
	last := got[len(got)-1].Chunk
	if last.Choices[0].FinishReason != openai.FinishReasonToolCalls {
		t.Errorf("finish = %q, want tool_calls", last.Choices[0].FinishReason)
	}
	if last.Usage == nil || last.Usage.PromptTokens != 10 || last.Usage.CompletionTokens != 5 {
		t.Errorf("final usage = %+v", last.Usage)
	}
	_ = io.Discard
}
