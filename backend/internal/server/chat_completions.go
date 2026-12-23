package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

const maxRequestBody = 32 << 20

const streamKeepAlive = 15 * time.Second

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large",
				fmt.Sprintf("request body exceeds %d bytes", maxRequestBody))
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	var req provider.Request
	if err := json.Unmarshal(body, &req.ChatCompletionRequest); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "invalid JSON body: "+err.Error())
		return
	}
	req.Present = presentFields(body)

	if key := apiKeyOf(r); !key.allows(req.Model) {
		writeError(w, http.StatusForbidden, "model_not_allowed",
			fmt.Sprintf("api key is not allowed to use model %q", req.Model))
		return
	}

	p, upstreamModel, ok := s.resolve(req.Model)
	if !ok {
		writeError(w, http.StatusNotFound, "model_not_found", "no provider serves model "+req.Model)
		return
	}
	recordModel(r.Context(), req.Model, req.Stream)
	recordUpstreamModel(r.Context(), req.Model, upstreamModel)
	recordParams(r.Context(), req)
	recordHostAsync(r.Context(), p.BaseURL())

	if pt, isPT := p.(provider.Passthrough); isPT {
		recordRoute(r.Context(), p.Name(), "passthrough")
		out := body
		if upstreamModel != req.Model {
			out = replaceModelField(body, upstreamModel)
		}
		s.passthrough(w, r, out, pt, req.Stream)
		return
	}

	tr, isTR := p.(provider.Translator)
	if !isTR {
		writeError(w, http.StatusInternalServerError, "invalid_provider", "provider is neither passthrough nor translator")
		return
	}
	if s.conc != nil {
		tr = &countedTranslator{inner: tr, conc: s.conc, name: p.Name()}
	}
	recordRoute(r.Context(), p.Name(), "translate")

	if upstreamModel != req.Model {
		req.Model = upstreamModel
	}

	if req.Stream {
		s.stream(w, r, tr, req)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.cfg.Upstream.Timeout())
	defer cancel()

	var resp openai.ChatCompletionResponse
	err = s.retryLoop(r.Context(), func(_ int, canRetry bool) (bool, error) {
		var err error
		resp, err = tr.Chat(ctx, req)
		if err != nil && canRetry && retryableErr(err) {
			return true, err
		}
		return false, err
	})
	if err != nil {
		recordError(r.Context(), err)
		writeUpstreamError(w, err)
		return
	}
	recordUsage(r.Context(), &resp.Usage)
	if len(resp.Choices) > 0 {
		recordFinish(r.Context(), string(resp.Choices[0].FinishReason))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) stream(w http.ResponseWriter, r *http.Request, tr provider.Translator, req provider.Request) {
	events, err := tr.ChatStream(r.Context(), req)
	if err != nil {
		recordError(r.Context(), err)
		writeUpstreamError(w, err)
		return
	}

	defer func() {
		go func() {
			for range events {
			}
		}()
	}()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)

	send := func(payload string) bool {
		if _, err := io.WriteString(w, payload); err != nil {
			return false
		}
		if fl != nil {
			fl.Flush()
		}
		return true
	}

	ticker := time.NewTicker(streamKeepAlive)
	defer ticker.Stop()

	for {
		select {
		case ev, ok := <-events:
			if !ok {
				send("data: [DONE]\n\n")
				return
			}
			if ev.Err != nil {
				recordError(r.Context(), ev.Err)
				data, _ := json.Marshal(apiError{Error: errorBody{
					Message: ev.Err.Error(),
					Type:    "upstream_error",
					Code:    "upstream_error",
				}})
				send("data: " + string(data) + "\n\n")
				send("data: [DONE]\n\n")
				return
			}
			recordTTFB(r.Context())
			recordUsage(r.Context(), ev.Chunk.Usage)
			if len(ev.Chunk.Choices) > 0 {
				recordFinish(r.Context(), string(ev.Chunk.Choices[0].FinishReason))
			}

			data, err := json.Marshal(ev.Chunk)
			if err != nil {
				continue
			}
			if !send("data: " + string(data) + "\n\n") {
				return
			}
		case <-ticker.C:
			if !send(": ping\n\n") {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

func presentFields(body []byte) map[string]bool {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil
	}
	present := make(map[string]bool, len(raw))
	for k, v := range raw {
		if string(v) == "null" {
			continue
		}
		present[k] = true
	}
	return present
}

func writeUpstreamError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	var ue *provider.UpstreamError
	if errors.As(err, &ue) && ue.Status >= 400 {
		status = ue.Status
	}
	writeError(w, status, "upstream_error", err.Error())
}
