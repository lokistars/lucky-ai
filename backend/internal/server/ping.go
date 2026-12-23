package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

type pingReply struct {
	Message   string `json:"message"`
	Model     string `json:"model"`
	Prompt    string `json:"prompt"`
	Provider  string `json:"provider"`
	LatencyMs int64  `json:"latency_ms"`
}

type pingAllResult struct {
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	OK        bool   `json:"ok"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
}

func (s *Server) defaultModel() (string, provider.Provider) {
	s.providersMu.RLock()
	providers := s.providers
	s.providersMu.RUnlock()
	if len(providers) == 0 {
		return "", nil
	}
	p := providers[0]
	if m := p.DefaultModel(); m != "" {
		return m, p
	}
	models := p.Models()
	if len(models) == 0 {
		return "", nil
	}
	return models[0], p
}

func (s *Server) handleLLMPing(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	prompt := strings.TrimSpace(q.Get("q"))
	provName := strings.TrimSpace(q.Get("provider"))
	modelName := strings.TrimSpace(q.Get("model"))

	var key apiKeyAuth
	if prompt != "" || provName != "" || modelName != "" {
		if s.authRequired() {
			var ok bool
			key, ok = s.lookupAPIKey(providedAPIKey(r))
			if !ok {
				writeError(w, http.StatusUnauthorized, "invalid_api_key", "invalid api key")
				return
			}
			recordAPIKey(r.Context(), key)
		}
	}
	if prompt == "" {
		prompt = "ping"
	}

	if provName == "all" {
		s.pingAll(w, r, prompt)
		return
	}

	if modelName != "" {
		if !key.allows(modelName) {
			writeError(w, http.StatusForbidden, "model_not_allowed",
				fmt.Sprintf("api key is not allowed to use model %q", modelName))
			return
		}
		p, realModel, ok := s.resolve(modelName)
		if !ok {
			writeError(w, http.StatusNotFound, "model_not_found",
				fmt.Sprintf("the model %q does not exist", modelName))
			return
		}
		if provName != "" && p.Name() != provName {
			writeError(w, http.StatusBadRequest, "provider_mismatch",
				fmt.Sprintf("model %q routes to provider %q, not %q", modelName, p.Name(), provName))
			return
		}
		s.pingOne(w, r, p, realModel, prompt)
		return
	}

	var p provider.Provider
	var model string
	if provName == "" {
		model, p = s.defaultModel()
	} else {
		p = s.findProvider(provName)
		if p == nil {
			writeError(w, http.StatusNotFound, "unknown_provider",
				fmt.Sprintf("no enabled provider named %q", provName))
			return
		}
		model = p.DefaultModel()
		if model == "" {
			models := p.Models()
			if len(models) == 0 {
				writeError(w, http.StatusServiceUnavailable, "no_model",
					fmt.Sprintf("provider %q declares no models", provName))
				return
			}
			model = models[0]
		}
	}
	if p == nil {
		writeError(w, http.StatusServiceUnavailable, "no_model", "no models configured")
		return
	}

	s.pingOne(w, r, p, model, prompt)
}

func (s *Server) findProvider(name string) provider.Provider {
	s.providersMu.RLock()
	defer s.providersMu.RUnlock()
	for _, p := range s.providers {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

func (s *Server) pingOne(w http.ResponseWriter, r *http.Request, p provider.Provider, model, prompt string) {
	req := provider.Request{
		ChatCompletionRequest: openai.ChatCompletionRequest{
			Model: model,
			Messages: []openai.ChatCompletionMessage{
				{Role: openai.ChatMessageRoleUser, Content: prompt},
			},
		},
	}

	recordModel(r.Context(), model, false)

	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.Upstream.Timeout())
	defer cancel()

	start := time.Now()
	reply, err := s.ping(ctx, p, req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		recordError(r.Context(), err)
		writeUpstreamError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, pingReply{
		Message: reply, Model: model, Prompt: prompt,
		Provider: p.Name(), LatencyMs: ms,
	})
}

func (s *Server) pingAll(w http.ResponseWriter, r *http.Request, prompt string) {
	s.providersMu.RLock()
	providers := s.providers
	s.providersMu.RUnlock()

	results := make([]pingAllResult, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		models := p.Models()
		model := ""
		if len(models) > 0 {
			model = models[0]
		}
		wg.Add(1)
		go func(i int, p provider.Provider, model string) {
			defer wg.Done()
			res := pingAllResult{Provider: p.Name(), Model: model}
			if model == "" {
				res.Error = "no models declared"
				results[i] = res
				return
			}
			req := provider.Request{
				ChatCompletionRequest: openai.ChatCompletionRequest{
					Model: model,
					Messages: []openai.ChatCompletionMessage{
						{Role: openai.ChatMessageRoleUser, Content: prompt},
					},
				},
			}
			ctx, cancel := context.WithTimeout(r.Context(), s.cfg.Upstream.Timeout())
			defer cancel()
			start := time.Now()
			reply, err := s.ping(ctx, p, req)
			res.LatencyMs = time.Since(start).Milliseconds()
			if err != nil {
				res.Error = err.Error()
			} else {
				res.OK = true
				res.Message = reply
			}
			results[i] = res
		}(i, p, model)
	}
	wg.Wait()

	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) ping(ctx context.Context, p provider.Provider, req provider.Request) (string, error) {
	var resp openai.ChatCompletionResponse
	var err error

	switch v := p.(type) {
	case provider.Translator:
		recordRoute(ctx, p.Name(), "translate")
		err = s.retryLoop(ctx, func(_ int, canRetry bool) (bool, error) {
			var err error
			resp, err = v.Chat(ctx, req)
			if err != nil && canRetry && retryableErr(err) {
				return true, err
			}
			return false, err
		})
	case provider.Passthrough:
		recordRoute(ctx, p.Name(), "passthrough")
		resp, err = s.passthroughCompletion(ctx, v, req)
	default:
		return "", &provider.UpstreamError{
			Status: http.StatusInternalServerError,
			Err:    fmt.Errorf("provider %q is neither passthrough nor translator", p.Name()),
		}
	}
	if err != nil {
		return "", err
	}

	if len(resp.Choices) > 0 {
		recordUsage(ctx, &resp.Usage)
		recordFinish(ctx, string(resp.Choices[0].FinishReason))
		return resp.Choices[0].Message.Content, nil
	}
	return "", nil
}

func (s *Server) passthroughCompletion(ctx context.Context, p provider.Passthrough, req provider.Request) (openai.ChatCompletionResponse, error) {
	body, err := json.Marshal(req.ChatCompletionRequest)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}

	base, err := url.Parse(p.BaseURL())
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	target := *base
	target.Path = joinURLPath(base.Path, "/v1/chat/completions")

	var resp openai.ChatCompletionResponse
	err = s.retryLoop(ctx, func(_ int, canRetry bool) (bool, error) {
		upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(body))
		if err != nil {
			return false, err
		}
		upReq.Header.Set("Content-Type", "application/json")
		for k, vv := range p.Headers() {
			upReq.Header.Del(k)
			for _, v := range vv {
				upReq.Header.Add(k, v)
			}
		}

		upResp, err := upstreamClient.Do(upReq)
		if err != nil {
			return canRetry, err
		}
		respBody, readErr := io.ReadAll(upResp.Body)
		upResp.Body.Close()
		if readErr != nil {
			return canRetry, readErr
		}

		if canRetry && retryableStatus(upResp.StatusCode) {
			return true, nil
		}
		if upResp.StatusCode >= http.StatusBadRequest {
			return false, &provider.UpstreamError{
				Status: upResp.StatusCode,
				Err:    fmt.Errorf("upstream returned %d: %s", upResp.StatusCode, string(respBody)),
			}
		}
		if err := json.Unmarshal(respBody, &resp); err != nil {
			return false, err
		}
		return false, nil
	})
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	return resp, nil
}
