package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func TestJoinURLPath(t *testing.T) {
	cases := []struct{ base, path, want string }{
		{"/v1", "/v1/chat/completions", "/v1/chat/completions"},
		{"", "/v1/chat/completions", "/v1/chat/completions"},
		{"/", "/v1/chat/completions", "/v1/chat/completions"},
		{"/openai/v1", "/v1/chat/completions", "/openai/v1/chat/completions"},
		{"/api", "/v1/chat/completions", "/api/chat/completions"},
	}
	for _, c := range cases {
		if got := joinURLPath(c.base, c.path); got != c.want {
			t.Errorf("joinURLPath(%q, %q) = %q, want %q", c.base, c.path, got, c.want)
		}
	}
}

func TestRecordUsageFinish(t *testing.T) {
	t.Run("full response", func(t *testing.T) {
		rl := &reqLog{}
		recordUsageFinish(tracedContext(rl),
			[]byte(`{"usage":{"prompt_tokens":7,"completion_tokens":2,"total_tokens":9},"choices":[{"finish_reason":"stop"}]}`))
		if rl.usage == nil {
			t.Fatal("usage not recorded")
		}
		if rl.usage.PromptTokens != 7 || rl.usage.CompletionTokens != 2 || rl.usage.TotalTokens != 9 {
			t.Fatalf("usage = %+v", rl.usage)
		}
		if rl.finish != "stop" {
			t.Fatalf("finish = %q, want stop", rl.finish)
		}
	})

	t.Run("no usage field", func(t *testing.T) {
		rl := &reqLog{}
		recordUsageFinish(tracedContext(rl), []byte(`{"choices":[{"finish_reason":"stop"}]}`))
		if rl.usage != nil {
			t.Fatalf("usage = %+v, want nil when absent", rl.usage)
		}
		if rl.finish != "stop" {
			t.Fatalf("finish = %q, want stop", rl.finish)
		}
	})

	t.Run("malformed body", func(t *testing.T) {
		rl := &reqLog{}
		recordUsageFinish(tracedContext(rl), []byte(`not json`))
		if rl.usage != nil || rl.finish != "" {
			t.Fatalf("malformed body should record nothing: usage=%v finish=%q", rl.usage, rl.finish)
		}
	})
}

func TestPassthroughEndToEnd(t *testing.T) {
	var gotPaths []string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPaths = append(gotPaths, r.URL.Path)
		if got := r.Header.Get("Authorization"); got != "Bearer up-key" {
			http.Error(w, "unexpected auth: "+got, http.StatusUnauthorized)
			return
		}
		var req openai.ChatCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
			io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(openai.ChatCompletionResponse{
			Object: "chat.completion",
			Model:  req.Model,
			Choices: []openai.ChatCompletionChoice{{
				Message: openai.ChatCompletionMessage{Role: "assistant", Content: "hello"},
			}},
		})
	}))
	defer upstream.Close()

	cfg := config.Config{
		Log: config.Log{Level: "error"},
		Providers: []config.Provider{{
			Name:    "up",
			Type:    "openai-compat",
			BaseURL: upstream.URL + "/v1",
			APIKey:  "up-key",
			Models:  []string{"m"},
		}},
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv.keys = map[string]apiKeyAuth{"k": {ID: 1, Name: "test"}}
	proxy := httptest.NewServer(srv.Handler())
	defer proxy.Close()

	post := func(body string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, proxy.URL+"/v1/chat/completions", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer k")
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp, string(out)
	}

	resp, body := post(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("non-stream status = %d, body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "hello") {
		t.Fatalf("non-stream body = %s", body)
	}

	resp, body = post(`{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status = %d, body = %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("stream body missing [DONE]: %s", body)
	}

	for _, p := range gotPaths {
		if p != "/v1/chat/completions" {
			t.Fatalf("upstream path = %q, want /v1/chat/completions", p)
		}
	}
}

func TestInjectStreamOptions(t *testing.T) {
	plain := []byte(`{"model":"m","messages":[],"stream":true}`)
	out := injectStreamOptions(plain)
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	so, ok := m["stream_options"].(map[string]any)
	if !ok || so["include_usage"] != true {
		t.Fatalf("stream_options = %v, want include_usage true", m["stream_options"])
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["model"]) != `"m"` {
		t.Fatalf("model = %s, want raw fragment preserved", raw["model"])
	}

	already := []byte(`{"stream_options":{"include_usage":false}}`)
	if !bytes.Equal(injectStreamOptions(already), already) {
		t.Fatalf("body with stream_options was modified")
	}
	if !bytes.Equal(injectStreamOptions([]byte(`not json`)), []byte(`not json`)) {
		t.Fatalf("unparseable body was modified")
	}
}

func TestStripUsageLine(t *testing.T) {
	var got *openai.Usage
	on := func(u openai.Usage) { got = &u }

	line := []byte(`data: {"id":"x","choices":[{"delta":{"content":"hi"}}],"usage":{"prompt_tokens":3,"completion_tokens":7,"total_tokens":10}}`)
	out := stripUsageLine(context.Background(), line, on)

	if got == nil || got.TotalTokens != 10 {
		t.Fatalf("recorded usage = %+v, want total 10", got)
	}
	if bytes.Contains(out, []byte("usage")) {
		t.Fatalf("out = %s, still carries usage", out)
	}
	if !bytes.Contains(out, []byte(`"delta":{"content":"hi"}`)) {
		t.Fatalf("out = %s, choices payload altered", out)
	}
	if !bytes.HasPrefix(out, []byte("data:")) {
		t.Fatalf("out = %s, want data: prefix kept", out)
	}

	plain := []byte(`data: {"id":"x","choices":[]}`)
	if !bytes.Equal(stripUsageLine(context.Background(), plain, on), plain) {
		t.Fatalf("usage-free line was altered")
	}
	garbage := []byte(`data: {broken`)
	if !bytes.Equal(stripUsageLine(context.Background(), garbage, on), garbage) {
		t.Fatalf("unparseable line was altered")
	}
	got = nil
	nullUsage := []byte(`data: {"id":"x","choices":[],"usage":null}`)
	if !bytes.Equal(stripUsageLine(context.Background(), nullUsage, on), nullUsage) {
		t.Fatalf("usage:null line was altered")
	}
	if got != nil {
		t.Fatalf("usage:null recorded %+v, want nothing", got)
	}
}

func TestRecordUsageDoesNotZeroOutRealUsage(t *testing.T) {
	rl := &reqLog{}
	ctx := tracedContext(rl)
	real := &openai.Usage{PromptTokens: 3, CompletionTokens: 4, TotalTokens: 7}
	recordUsage(ctx, real)
	recordUsage(ctx, &openai.Usage{})
	if rl.usage == nil || rl.usage.TotalTokens != 7 || rl.usage.PromptTokens != 3 {
		t.Fatalf("usage = %+v, want the real usage preserved", rl.usage)
	}
}

func TestPassthroughGzipResponseRecordsUsage(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const body = `{"id":"1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":7,"completion_tokens":5,"total_tokens":12}}`
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "application/json")
			gz := gzip.NewWriter(w)
			_, _ = io.WriteString(gz, body)
			_ = gz.Close()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	defer upstream.Close()

	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv, err := NewWithStore(config.Config{
		Server: config.Server{AllowAnonymous: true},
		Providers: []config.Provider{{
			Name: "up", Type: "openai-compat", BaseURL: upstream.URL + "/v1",
			APIKey: "up-key", Models: []string{"m"},
		}},
	}, st)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	srv.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "hi") {
		t.Fatalf("body = %q, want decompressed response", w.Body.String())
	}

	now := time.Now()
	from, to := now.Add(-time.Minute).UnixMilli(), now.Add(time.Minute).UnixMilli()
	deadline := time.Now().Add(2 * time.Second)
	for {
		page, err := st.UsageEvents(from, to, store.UsageFilter{}, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Events) > 0 {
			ev := page.Events[0]
			if ev.PromptTokens != 7 || ev.CompletionTokens != 5 || ev.TotalTokens != 12 {
				t.Fatalf("usage tokens = %d/%d/%d, want 7/5/12", ev.PromptTokens, ev.CompletionTokens, ev.TotalTokens)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("usage event was not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestStreamBodyStripped(t *testing.T) {
	var buf bytes.Buffer
	fl := &flushWriter{&buf}
	var got *openai.Usage
	streamBodyStripped(context.Background(), fl, strings.NewReader(
		"data: {\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2,\"total_tokens\":3}}\n\ndata: [DONE]\n\n"),
		func(u openai.Usage) { got = &u })

	out := buf.String()
	if got == nil || got.TotalTokens != 3 {
		t.Fatalf("usage = %+v, want total 3", got)
	}
	if strings.Contains(out, "usage") {
		t.Fatalf("stream = %q, still contains usage", out)
	}
	if !strings.Contains(out, `"content":"a"`) || !strings.Contains(out, "data: [DONE]") {
		t.Fatalf("stream = %q, chunks altered", out)
	}
}

type flushWriter struct{ *bytes.Buffer }

func (f *flushWriter) Header() http.Header { return http.Header{} }
func (f *flushWriter) WriteHeader(int)     {}
func (f *flushWriter) Flush()              {}
