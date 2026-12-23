package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func init() {
	Register("openai-compat", newOpenAICompat)
}

type openAICompat struct {
	name         string
	baseURL      string
	headers      http.Header
	models       []string
	defaultModel string
}

func newOpenAICompat(cfg config.Provider) (Provider, error) {
	h := http.Header{}
	for k, v := range cfg.Headers {
		h.Set(k, v)
	}
	if cfg.APIKey != "" {
		header, value := openAICompatAuth(cfg)
		h.Set(header, value)
	}
	return &openAICompat{
		name:         cfg.Name,
		baseURL:      cfg.BaseURL,
		headers:      h,
		models:       modelsFor(cfg),
		defaultModel: cfg.DefaultModel,
	}, nil
}

func (o *openAICompat) Name() string         { return o.name }
func (o *openAICompat) DefaultModel() string { return o.defaultModel }
func (o *openAICompat) Models() []string     { return o.models }
func (o *openAICompat) BaseURL() string      { return o.baseURL }
func (o *openAICompat) Headers() http.Header { return o.headers }

type openAIModelsResponse struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

func (o *openAICompat) ListModels(ctx context.Context) ([]string, error) {
	u := strings.TrimRight(o.baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range o.headers {
		for _, v := range vs {
			req.Header.Set(k, v)
		}
	}

	resp, err := translatorHTTPClient.Do(req)
	if err != nil {
		return nil, WrapUpstream(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, &UpstreamError{
			Status: resp.StatusCode,
			Err:    fmt.Errorf("upstream %d: %s", resp.StatusCode, strings.TrimSpace(string(b))),
		}
	}

	var parsed openAIModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode models response: %v", err)
	}
	ids := make([]string, 0, len(parsed.Data))
	for _, e := range parsed.Data {
		ids = append(ids, e.ID)
	}
	return uniqueSorted(ids), nil
}

func uniqueSorted(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}
