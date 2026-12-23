package server

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"

	"github.com/lokistars/lucky-ai/backend/internal/provider"
)

func TestUsageCacheTokens(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantRead  int
		wantWrite int
	}{
		{
			name:     "openai cached tokens",
			raw:      `{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":60}}`,
			wantRead: 60,
		},
		{
			name:      "cache write details",
			raw:       `{"prompt_tokens_details":{"cached_tokens":10,"cache_write_tokens":4}}`,
			wantRead:  10,
			wantWrite: 4,
		},
		{
			name:     "deepseek cache hit",
			raw:      `{"prompt_tokens":100,"prompt_cache_hit_tokens":30,"prompt_cache_miss_tokens":70}`,
			wantRead: 30,
		},
		{
			name: "plain",
			raw:  `{"prompt_tokens":100,"completion_tokens":5}`,
		},
	}
	for _, c := range cases {
		read, write := usageCacheTokens([]byte(c.raw))
		if read != c.wantRead || write != c.wantWrite {
			t.Errorf("%s: read/write = %d/%d, want %d/%d", c.name, read, write, c.wantRead, c.wantWrite)
		}
	}
}

func TestStripUsageLineRecordsCache(t *testing.T) {
	rl := &reqLog{}
	ctx := tracedContext(rl)
	line := []byte(`data: {"id":"x","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105,"prompt_tokens_details":{"cached_tokens":40,"cache_write_tokens":6}}}`)
	stripUsageLine(ctx, line, func(_ openai.Usage) {})
	gotRead, gotWrite := rl.cacheUsage()
	if gotRead != 40 || gotWrite != 6 {
		t.Fatalf("cache usage = %d/%d, want 40/6", gotRead, gotWrite)
	}
}

func TestProviderCacheUsageReporter(t *testing.T) {
	var got provider.CacheUsage
	ctx := provider.WithCacheUsageReporter(context.Background(), func(cu provider.CacheUsage) { got = cu })
	provider.ReportCacheUsage(ctx, 7, 3)
	if got.ReadTokens != 7 || got.WriteTokens != 3 {
		t.Fatalf("reported = %+v, want read 7 write 3", got)
	}
	provider.ReportCacheUsage(context.Background(), 1, 1)
}
