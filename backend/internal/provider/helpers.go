package provider

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func pickModel(cfg config.Provider) (string, error) {
	if cfg.DefaultModel != "" {
		return cfg.DefaultModel, nil
	}
	if len(cfg.Models) > 0 {
		return cfg.Models[0], nil
	}
	return "", fmt.Errorf("provider %q needs a model (set models or default_model)", cfg.Name)
}

func extraInt(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	switch v := m[key].(type) {
	case int64:
		return int(v)
	case int:
		return v
	case float64:
		return int(v)
	}
	return def
}

func extraIntPtr(m map[string]any, key string) *int {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case int64:
		i := int(v)
		return &i
	case int:
		i := v
		return &i
	case float64:
		i := int(v)
		return &i
	}
	return nil
}

func extraInt32(m map[string]any, key string) *int32 {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case int64:
		i := int32(v)
		return &i
	case int:
		i := int32(v)
		return &i
	case float64:
		i := int32(v)
		return &i
	}
	return nil
}

func extraFloat32(m map[string]any, key string) *float32 {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case float64:
		f := float32(v)
		return &f
	case int64:
		f := float32(v)
		return &f
	case int:
		f := float32(v)
		return &f
	}
	return nil
}

func extraString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func extraStrings(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func extraBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	if v, ok := m[key].(bool); ok {
		return v
	}
	return false
}

func newCompletionID() string {
	return fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
}

var translatorHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	},
}

func translatorPost(ctx context.Context, endpoint string, headers map[string]string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := translatorHTTPClient.Do(req)
	if err != nil {
		return nil, WrapUpstream(err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return nil, &UpstreamError{
			Status: resp.StatusCode,
			Err:    fmt.Errorf("upstream %d: %s", resp.StatusCode, strings.TrimSpace(string(b))),
		}
	}
	return resp, nil
}

func translatorGet(ctx context.Context, endpoint string, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := translatorHTTPClient.Do(req)
	if err != nil {
		return nil, WrapUpstream(err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return nil, &UpstreamError{
			Status: resp.StatusCode,
			Err:    fmt.Errorf("upstream %d: %s", resp.StatusCode, strings.TrimSpace(string(b))),
		}
	}
	return resp, nil
}

func readSSEEvents(r io.Reader, fn func(data string) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	var cur []string
	flush := func() error {
		if len(cur) == 0 {
			return nil
		}
		d := strings.Join(cur, "\n")
		cur = nil
		return fn(d)
	}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(line, "data:"):
			cur = append(cur, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return scanner.Err()
}

func extraDuration(m map[string]any, key string) time.Duration {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case string:
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	case int64:
		return time.Duration(v) * time.Second
	case int:
		return time.Duration(v) * time.Second
	case float64:
		return time.Duration(v * float64(time.Second))
	}
	return 0
}
