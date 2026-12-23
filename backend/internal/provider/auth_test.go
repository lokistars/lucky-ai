package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func TestOpenAICompatAuth(t *testing.T) {
	cases := []struct {
		name     string
		apiKey   string
		header   string
		wantHead string
		wantVal  string
	}{
		{"default", "sk", "", "Authorization", "Bearer sk"},
		{"custom header bare key", "sk", "X-Api-Key", "X-Api-Key", "sk"},
		{"custom header appkey", "sk", "appkey", "appkey", "sk"},
		{"explicit Authorization verbatim", "sk", "Authorization", "Authorization", "sk"},
		{"explicit Authorization with prefix in key", "Token sk", "Authorization", "Authorization", "Token sk"},
		{"custom header with prefix in key", "Token sk", "X-Token", "X-Token", "Token sk"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := New(config.Provider{
				Name: "p", Type: "openai-compat", BaseURL: "http://upstream.test/v1",
				APIKey: c.apiKey, AuthHeader: c.header,
				Models: []string{"m"},
			})
			if err != nil {
				t.Fatal(err)
			}
			h := p.(Passthrough).Headers()
			if got := h.Get(c.wantHead); got != c.wantVal {
				t.Fatalf("%s = %q, want %q (headers: %v)", c.wantHead, got, c.wantVal, h)
			}
			if c.wantHead != "Authorization" {
				if got := h.Get("Authorization"); got != "" {
					t.Fatalf("Authorization = %q, want empty", got)
				}
			}
		})
	}
}

func TestOpenAICompatCustomHeaders(t *testing.T) {
	p, err := New(config.Provider{
		Name: "p", Type: "openai-compat", BaseURL: "http://upstream.test/v1",
		APIKey: "sk", Models: []string{"m"},
		Headers: map[string]string{
			"X-Tenant":      "team-a",
			"X-Api-Version": "2024-10-21",
			"Authorization": "stale",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := p.(Passthrough).Headers()
	if v := h.Get("X-Tenant"); v != "team-a" {
		t.Fatalf("X-Tenant = %q, want team-a", v)
	}
	if v := h.Get("X-Api-Version"); v != "2024-10-21" {
		t.Fatalf("X-Api-Version = %q, want 2024-10-21", v)
	}
	if v := h.Get("Authorization"); v != "Bearer sk" {
		t.Fatalf("Authorization = %q, want Bearer sk", v)
	}
}

func TestOpenAICompatNoKeySendsNoAuth(t *testing.T) {
	p, err := New(config.Provider{
		Name: "p", Type: "openai-compat", BaseURL: "http://x/v1", Models: []string{"m"},
		Headers: map[string]string{"X-Tenant": "team-a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := p.(Passthrough).Headers()
	if v := h.Get("X-Tenant"); v != "team-a" {
		t.Fatalf("X-Tenant = %q, want team-a", v)
	}
	if v := h.Get("Authorization"); v != "" {
		t.Fatalf("Authorization = %q, want none without api_key", v)
	}
}

func TestWencoreAuthHeader(t *testing.T) {
	cases := []struct {
		name     string
		header   string
		apiKey   string
		headers  map[string]string
		wantHead string
		wantVal  string
		wantXTr  string
	}{
		{"default appkey", "", "the-key", nil, "appkey", "the-key", ""},
		{"override verbatim", "X-Token", "Token the-key", nil, "X-Token", "Token the-key", ""},
		{"custom headers", "", "the-key", map[string]string{"X-Tenant": "team-a"}, "appkey", "the-key", "team-a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"choices":[]}`)
			}))
			defer srv.Close()

			p, err := New(config.Provider{
				Name: "w", Type: "wencore", BaseURL: srv.URL, APIKey: c.apiKey,
				AuthHeader: c.header, Headers: c.headers,
				Models: []string{"m"},
			})
			if err != nil {
				t.Fatal(err)
			}
			wp, ok := p.(*wencoreProvider)
			if !ok {
				t.Fatalf("provider type = %T", p)
			}
			resp, err := wp.post(context.Background(), []byte(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()

			if v := got.Get(c.wantHead); v != c.wantVal {
				t.Fatalf("%s = %q, want %q (headers: %v)", c.wantHead, v, c.wantVal, got)
			}
			if c.wantHead != "appkey" {
				if v := got.Get("appkey"); v != "" {
					t.Fatalf("appkey = %q, want empty", v)
				}
			}
			if c.wantXTr != "" {
				if v := got.Get("X-Tenant"); v != c.wantXTr {
					t.Fatalf("X-Tenant = %q, want %q", v, c.wantXTr)
				}
			}
		})
	}
}

func TestClaudeAuthHeader(t *testing.T) {
	cases := []struct {
		name       string
		header     string
		apiKey     string
		headers    map[string]string
		wantHead   string
		wantVal    string
		notPresent string
		wantXTr    string
	}{
		{"native default", "", "sk", nil, "X-Api-Key", "sk", "", ""},
		{"override strips native", "X-Token", "sk", map[string]string{"X-Tenant": "team-a"}, "X-Token", "sk", "X-Api-Key", "team-a"},
		{"override verbatim", "X-Token", "Token sk", nil, "X-Token", "Token sk", "X-Api-Key", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"id":"msg_1","type":"message","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
			}))
			defer srv.Close()

			p, err := New(config.Provider{
				Name: "c", Type: "claude", BaseURL: srv.URL, APIKey: c.apiKey,
				AuthHeader: c.header, Headers: c.headers,
				Models: []string{"claude-test"},
			})
			if err != nil {
				t.Fatal(err)
			}
			tr := p.(Translator)
			_, err = tr.Chat(context.Background(), Request{ChatCompletionRequest: openai.ChatCompletionRequest{
				Model:    "claude-test",
				Messages: []openai.ChatCompletionMessage{{Role: "user", Content: "hi"}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if v := got.Get(c.wantHead); v != c.wantVal {
				t.Fatalf("%s = %q, want %q (headers: %v)", c.wantHead, v, c.wantVal, got)
			}
			if c.notPresent != "" {
				if v := got.Get(c.notPresent); v != "" {
					t.Fatalf("%s = %q, want it stripped", c.notPresent, v)
				}
			}
			if c.wantXTr != "" {
				if v := got.Get("X-Tenant"); v != c.wantXTr {
					t.Fatalf("X-Tenant = %q, want %q", v, c.wantXTr)
				}
			}
		})
	}
}
