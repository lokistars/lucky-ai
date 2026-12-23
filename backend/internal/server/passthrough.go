package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

var upstreamClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	},
}

func (s *Server) passthrough(w http.ResponseWriter, r *http.Request, body []byte, p provider.Passthrough, stream bool) {
	base, err := url.Parse(p.BaseURL())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invalid_base_url", err.Error())
		return
	}

	target := *r.URL
	target.Scheme = base.Scheme
	target.Host = base.Host
	target.Path = joinURLPath(base.Path, r.URL.Path)

	if stream {
		body = injectStreamOptions(body)
	}

	var resp *http.Response
	err = s.retryLoop(r.Context(), func(_ int, canRetry bool) (bool, error) {
		if resp != nil {
			resp.Body.Close()
			resp = nil
		}

		upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), bytes.NewReader(body))
		if err != nil {
			return false, err
		}
		copyRequestHeaders(upReq.Header, r.Header)
		for k, vv := range p.Headers() {
			upReq.Header.Del(k)
			for _, v := range vv {
				upReq.Header.Add(k, v)
			}
		}

		s.conc.inc(p.Name())
		resp, err = upstreamClient.Do(upReq)
		if err != nil {
			s.conc.dec(p.Name())
			return canRetry, err
		}
		if canRetry && retryableStatus(resp.StatusCode) {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			resp = nil
			s.conc.dec(p.Name())
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		recordError(r.Context(), err)
		writeError(w, http.StatusBadGateway, "upstream_unreachable", err.Error())
		return
	}
	if resp == nil {
		writeError(w, http.StatusBadGateway, "upstream_unreachable", "no response from upstream")
		return
	}
	defer func() {
		resp.Body.Close()
		s.conc.dec(p.Name())
	}()

	if resp.StatusCode >= http.StatusBadRequest {
		recordError(r.Context(), fmt.Errorf("upstream returned %d", resp.StatusCode))
	}

	copyResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if stream {
		streamBodyStripped(r.Context(), w, resp.Body, func(u openai.Usage) {
			recordUsage(r.Context(), &u)
		})
		return
	}
	recordTTFB(r.Context())
	var buf bytes.Buffer
	streamBody(w, io.TeeReader(resp.Body, &buf))
	recordUsageFinish(r.Context(), buf.Bytes())
}

func recordUsageFinish(ctx context.Context, body []byte) {
	var out struct {
		Usage   json.RawMessage `json:"usage"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return
	}
	if len(out.Usage) > 0 && !bytes.Equal(bytes.TrimSpace(out.Usage), []byte("null")) {
		var u openai.Usage
		if err := json.Unmarshal(out.Usage, &u); err == nil {
			recordUsage(ctx, &u)
			read, write := usageCacheTokens(out.Usage)
			recordCacheUsage(ctx, read, write)
		}
	}
	if len(out.Choices) > 0 {
		recordFinish(ctx, out.Choices[0].FinishReason)
	}
}

func joinURLPath(base, p string) string {
	rest := strings.TrimPrefix(p, "/v1")
	if rest == "" {
		rest = "/"
	}
	if base == "" || base == "/" {
		return "/v1" + rest
	}
	return strings.TrimRight(base, "/") + rest
}

func streamBody(w http.ResponseWriter, r io.Reader) {
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

func injectStreamOptions(body []byte) []byte {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	if _, ok := m["stream_options"]; ok {
		return body
	}
	m["stream_options"] = json.RawMessage(`{"include_usage":true}`)
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

func streamBodyStripped(ctx context.Context, w http.ResponseWriter, r io.Reader, onUsage func(openai.Usage)) {
	fl, _ := w.(http.Flusher)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	first := true
	for sc.Scan() {
		line := sc.Bytes()
		out := line
		if bytes.HasPrefix(line, []byte("data:")) && bytes.Contains(line, []byte(`"usage"`)) {
			out = stripUsageLine(ctx, line, onUsage)
		}
		if first && len(out) > 0 {
			recordTTFB(ctx)
			first = false
		}
		if _, err := w.Write(append(out, '\n')); err != nil {
			return
		}
		if fl != nil {
			fl.Flush()
		}
	}
}

func stripUsageLine(ctx context.Context, line []byte, onUsage func(openai.Usage)) []byte {
	payload := bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(line), []byte("data:")))
	var m map[string]json.RawMessage
	if err := json.Unmarshal(payload, &m); err != nil {
		return line
	}
	raw, ok := m["usage"]
	if !ok {
		return line
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return line
	}
	var u openai.Usage
	if err := json.Unmarshal(raw, &u); err == nil {
		read, write := usageCacheTokens(raw)
		recordCacheUsage(ctx, read, write)
		onUsage(u)
	}
	delete(m, "usage")
	out, err := json.Marshal(m)
	if err != nil {
		return line
	}
	return append([]byte("data: "), out...)
}

var hopByHopHeaders = map[string]bool{
	"Connection":          true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Te":                  true,
	"Trailer":             true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

var authHeaders = map[string]bool{
	"Authorization": true,
	"Api-Key":       true,
	"X-Api-Key":     true,
}

func copyRequestHeaders(dst, src http.Header) {
	for k, vv := range src {
		ck := http.CanonicalHeaderKey(k)
		if hopByHopHeaders[ck] || authHeaders[ck] || ck == "Host" || ck == "Content-Length" {
			continue
		}
		if ck == "Accept-Encoding" {
			continue
		}
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

func copyResponseHeaders(dst, src http.Header) {
	for k, vv := range src {
		if hopByHopHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}
