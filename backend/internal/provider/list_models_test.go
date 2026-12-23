package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func mustLister(t *testing.T, cfg config.Provider) ModelLister {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := p.(ModelLister)
	if !ok {
		t.Fatalf("provider %s type = %T, want ModelLister", cfg.Type, p)
	}
	return l
}

func TestOpenAICompatListModels(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-1" {
			t.Errorf("Authorization = %q, want Bearer sk-1", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[
			{"id":"b-model"},{"id":"a-model"},{"id":"b-model"},{"id":""}]}`))
	}))
	defer upstream.Close()

	l := mustLister(t, config.Provider{
		Name: "o", Type: "openai-compat", BaseURL: upstream.URL + "/v1", APIKey: "sk-1",
	})
	got, err := l.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a-model", "b-model"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}

func TestOpenAICompatListModelsError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
	}))
	defer upstream.Close()

	l := mustLister(t, config.Provider{
		Name: "o", Type: "openai-compat", BaseURL: upstream.URL, APIKey: "wrong",
	})
	_, err := l.ListModels(context.Background())
	if err == nil {
		t.Fatal("want error for upstream 401")
	}
	if ue, ok := err.(*UpstreamError); !ok || ue.Status != http.StatusUnauthorized {
		t.Fatalf("error = %v, want UpstreamError with status 401", err)
	}
}

func TestClaudeListModels(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "sk-ant" {
			t.Errorf("x-api-key = %q, want sk-ant", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-z"},{"id":"claude-a"}],"has_more":false}`))
	}))
	defer upstream.Close()

	l := mustLister(t, config.Provider{
		Name: "c", Type: "claude", BaseURL: upstream.URL, APIKey: "sk-ant", Models: []string{"claude-a"},
	})
	got, err := l.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude-a", "claude-z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}

func TestGeminiListModels(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" {
			t.Errorf("path = %q, want /v1beta/models", r.URL.Path)
		}
		if got := r.Header.Get("x-goog-api-key"); got != "gkey" {
			t.Errorf("x-goog-api-key = %q, want gkey", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-b"},{"name":"models/gemini-a"}]}`))
	}))
	defer upstream.Close()

	l := mustLister(t, config.Provider{
		Name: "g", Type: "gemini", BaseURL: upstream.URL, APIKey: "gkey", Models: []string{"gemini-a"},
	})
	got, err := l.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"gemini-a", "gemini-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("models = %v, want %v", got, want)
	}
}
