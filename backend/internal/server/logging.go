package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/provider"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func newLogger(cfg config.Config) (*slog.Logger, error) {
	w, err := logWriter(cfg.Log)
	if err != nil {
		return nil, err
	}
	opts := &slog.HandlerOptions{
		Level:       cfg.Log.SlogLevel(),
		ReplaceAttr: renameMessageKey,
	}
	if cfg.Log.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts)), nil
	}
	return slog.New(slog.NewTextHandler(w, opts)), nil
}

func renameMessageKey(groups []string, a slog.Attr) slog.Attr {
	if a.Key == slog.MessageKey {
		a.Key = "event"
	}
	return a
}

func logWriter(cfg config.Log) (io.Writer, error) {
	if cfg.Dir == "" {
		return os.Stdout, nil
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create log dir %q: %w", cfg.Dir, err)
	}
	name := filepath.Join(cfg.Dir, "proxy.log")
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	_ = f.Close()

	return &lumberjack.Logger{
		Filename:  name,
		MaxSize:   cfg.MaxSize(),
		MaxAge:    cfg.MaxAge(),
		LocalTime: true,
	}, nil
}

type ctxKey int

const reqLogKey ctxKey = 0

type reqLog struct {
	sessionID string
	traceID   string
	start     time.Time

	ttfb time.Duration

	provider      string
	route         string
	model         string
	upstreamModel string
	stream        bool
	hostCh        chan string
	keyID         int64
	keyName       string

	params  *reqParams
	usage   *openai.Usage
	finish  string
	retries int
	err     error

	cacheMu          sync.Mutex
	cacheReadTokens  int
	cacheWriteTokens int
}

func (rl *reqLog) setCacheUsage(read, write int) {
	rl.cacheMu.Lock()
	rl.cacheReadTokens, rl.cacheWriteTokens = read, write
	rl.cacheMu.Unlock()
}

func (rl *reqLog) cacheUsage() (read, write int) {
	rl.cacheMu.Lock()
	defer rl.cacheMu.Unlock()
	return rl.cacheReadTokens, rl.cacheWriteTokens
}

type reqParams struct {
	messages int
	tools    int
	stop     int
	temp     *float32
	topP     *float32
	maxTok   *int
	respFmt  bool
}

type UsageSink interface {
	RecordUsage(store.UsageEvent)
}

func loggingMiddleware(logger *slog.Logger, sink UsageSink, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rl := &reqLog{
			sessionID: headerValue(r.Header, config.SessionHeader),
			traceID:   resolveTraceID(r.Header),
			start:     time.Now(),
		}
		r = r.WithContext(context.WithValue(r.Context(), reqLogKey, rl))
		r = r.WithContext(provider.WithCacheUsageReporter(r.Context(), func(cu provider.CacheUsage) {
			rl.setCacheUsage(cu.ReadTokens, cu.WriteTokens)
		}))

		quiet := r.URL.Path == "/healthz"
		if !quiet {
			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"remote", r.RemoteAddr,
				"ua", r.UserAgent(),
				"content_length", r.ContentLength,
			}
			attrs = appendCorrelation(attrs, rl)
			logger.InfoContext(r.Context(), "request", attrs...)
		}

		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)

		if quiet && sw.status < http.StatusBadRequest {
			return
		}

		if sink != nil && rl.provider != "" {
			ev := store.UsageEvent{
				TS:            time.Now().UnixMilli(),
				Provider:      rl.provider,
				Model:         rl.model,
				UpstreamModel: rl.upstreamModel,
				Stream:        rl.stream,
				Route:         rl.route,
				Status:        sw.status,
				LatencyMs:     time.Since(rl.start).Milliseconds(),
				TTFBMs:        rl.ttfb.Milliseconds(),
				TraceID:       rl.traceID,
				KeyID:         rl.keyID,
				KeyName:       rl.keyName,
			}
			if rl.hostCh != nil {
				select {
				case ev.Host = <-rl.hostCh:
				default:
				}
			}
			if rl.usage != nil {
				ev.PromptTokens = rl.usage.PromptTokens
				ev.CompletionTokens = rl.usage.CompletionTokens
				ev.TotalTokens = rl.usage.TotalTokens
			}
			cacheRead, cacheWrite := rl.cacheUsage()
			if cacheRead == 0 && rl.usage != nil && rl.usage.PromptTokensDetails != nil {
				cacheRead = rl.usage.PromptTokensDetails.CachedTokens
			}
			ev.CacheReadTokens = cacheRead
			ev.CacheWriteTokens = cacheWrite
			sink.RecordUsage(ev)
		}

		attrs := []any{
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status,
			"dur_ms", time.Since(rl.start).Milliseconds(),
			"resp_bytes", sw.bytes,
		}
		attrs = appendCorrelation(attrs, rl)
		if rl.model != "" {
			attrs = append(attrs, "model", rl.model)
		}
		if rl.stream {
			attrs = append(attrs, "stream", true)
		}
		if rl.provider != "" {
			attrs = append(attrs, "provider", rl.provider)
		}
		if rl.route != "" {
			attrs = append(attrs, "route", rl.route)
		}
		if rl.keyName != "" {
			attrs = append(attrs, "key", rl.keyName)
		}
		if rl.ttfb > 0 {
			attrs = append(attrs, "ttfb_ms", rl.ttfb.Milliseconds())
		}
		if p := rl.params; p != nil {
			attrs = append(attrs, "messages", p.messages)
			if p.tools > 0 {
				attrs = append(attrs, "tools", p.tools)
			}
			if p.stop > 0 {
				attrs = append(attrs, "stop", p.stop)
			}
			if p.temp != nil {
				attrs = append(attrs, "temperature", *p.temp)
			}
			if p.topP != nil {
				attrs = append(attrs, "top_p", *p.topP)
			}
			if p.maxTok != nil {
				attrs = append(attrs, "max_tokens", *p.maxTok)
			}
			if p.respFmt {
				attrs = append(attrs, "response_format", true)
			}
		}
		if rl.finish != "" {
			attrs = append(attrs, "finish", rl.finish)
		}
		if rl.retries > 0 {
			attrs = append(attrs, "retries", rl.retries)
		}
		if rl.err != nil {
			attrs = append(attrs, "error", rl.err.Error())
		}
		logger.Log(r.Context(), responseLevel(sw.status), "response", attrs...)
	})
}

func responseLevel(status int) slog.Level {
	switch {
	case status >= http.StatusInternalServerError:
		return slog.LevelError
	case status >= http.StatusBadRequest:
		return slog.LevelWarn
	default:
		return slog.LevelInfo
	}
}

func resolveTraceID(h http.Header) string {
	if v := headerValue(h, config.TraceIDHeader); v != "" {
		return v
	}
	return newRequestID()
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

const maxCorrelationLen = 128

func appendCorrelation(attrs []any, rl *reqLog) []any {
	if rl.sessionID != "" {
		attrs = append(attrs, "session_id", rl.sessionID)
	}
	if rl.traceID != "" {
		attrs = append(attrs, "trace_id", rl.traceID)
	}
	return attrs
}

func headerValue(h http.Header, name string) string {
	if name == "" {
		return ""
	}
	return clip(h.Get(name))
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > maxCorrelationLen {
		return s[:maxCorrelationLen]
	}
	return s
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status = code
		w.wrote = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.wrote = true
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func reqLogFrom(ctx context.Context) *reqLog {
	rl, _ := ctx.Value(reqLogKey).(*reqLog)
	return rl
}

func recordHostAsync(ctx context.Context, baseURL string) {
	rl := reqLogFrom(ctx)
	if rl == nil || baseURL == "" {
		return
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return
	}
	hostname := u.Hostname()
	if hostname == "" {
		return
	}
	if ip := net.ParseIP(hostname); ip != nil {
		rl.hostCh = make(chan string, 1)
		rl.hostCh <- ip.String()
		return
	}
	ch := make(chan string, 1)
	rl.hostCh = ch
	go func() {
		ctx2, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx2, hostname)
		if err != nil {
			return
		}
		for _, a := range addrs {
			if v4 := a.IP.To4(); v4 != nil {
				ch <- v4.String()
				return
			}
		}
		if len(addrs) > 0 {
			ch <- addrs[0].IP.String()
		}
	}()
}

func recordRoute(ctx context.Context, providerName, route string) {
	if rl := reqLogFrom(ctx); rl != nil {
		rl.provider, rl.route = providerName, route
	}
}

func recordAPIKey(ctx context.Context, k apiKeyAuth) {
	if rl := reqLogFrom(ctx); rl != nil && (k.ID != 0 || k.Name != "") {
		rl.keyID, rl.keyName = k.ID, k.Name
	}
}

func recordModel(ctx context.Context, model string, stream bool) {
	if rl := reqLogFrom(ctx); rl != nil {
		rl.model, rl.stream = model, stream
	}
}

func recordUpstreamModel(ctx context.Context, requested, real string) {
	if requested != real {
		if rl := reqLogFrom(ctx); rl != nil {
			rl.upstreamModel = real
		}
	}
}

func recordTTFB(ctx context.Context) {
	if rl := reqLogFrom(ctx); rl != nil && rl.ttfb == 0 {
		rl.ttfb = time.Since(rl.start)
	}
}

func recordParams(ctx context.Context, req provider.Request) {
	rl := reqLogFrom(ctx)
	if rl == nil {
		return
	}
	p := &reqParams{
		messages: len(req.Messages),
		tools:    len(req.Tools),
		stop:     len(req.Stop),
		respFmt:  req.ResponseFormat != nil,
	}
	if req.Has("temperature") {
		v := req.Temperature
		p.temp = &v
	}
	if req.Has("top_p") {
		v := req.TopP
		p.topP = &v
	}
	switch {
	case req.Has("max_tokens"):
		v := req.MaxTokens
		p.maxTok = &v
	case req.Has("max_completion_tokens"):
		v := req.MaxCompletionTokens
		p.maxTok = &v
	}
	rl.params = p
}

func recordRetry(ctx context.Context) {
	if rl := reqLogFrom(ctx); rl != nil {
		rl.retries++
	}
}

func recordUsage(ctx context.Context, u *openai.Usage) {
	rl := reqLogFrom(ctx)
	if rl == nil || u == nil {
		return
	}
	if rl.usage != nil && rl.usage.TotalTokens > 0 &&
		u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 {
		return
	}
	rl.usage = u
}

func recordCacheUsage(ctx context.Context, read, write int) {
	rl := reqLogFrom(ctx)
	if rl == nil || (read == 0 && write == 0) {
		return
	}
	rl.setCacheUsage(read, write)
}

type usageCacheFields struct {
	PromptTokensDetails *struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`
}

func usageCacheTokens(raw []byte) (read, write int) {
	var f usageCacheFields
	if err := json.Unmarshal(raw, &f); err != nil {
		return 0, 0
	}
	if f.PromptTokensDetails != nil {
		read = f.PromptTokensDetails.CachedTokens
		write = f.PromptTokensDetails.CacheWriteTokens
	}
	if read == 0 {
		read = f.PromptCacheHitTokens
	}
	return read, write
}

func recordFinish(ctx context.Context, reason string) {
	if rl := reqLogFrom(ctx); rl != nil && reason != "" {
		rl.finish = reason
	}
}

func recordError(ctx context.Context, err error) {
	if rl := reqLogFrom(ctx); rl != nil && err != nil {
		rl.err = err
	}
}
