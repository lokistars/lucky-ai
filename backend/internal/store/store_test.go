package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func TestProviderCRUD(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	in := ProviderRecord{
		Name:    "deepseek",
		Type:    "openai-compat",
		Enabled: boolOn(),
		BaseURL: "https://api.deepseek.com",
		APIKey:  "sk-secret",
		Headers: map[string]string{"X-Tenant": "t1"},
		Models:  []string{"deepseek-chat", "deepseek-reasoner"},
		Extra:   map[string]any{"region": "cn"},
	}
	created, err := db.CreateProvider(in)
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 {
		t.Fatal("CreateProvider did not assign an id")
	}

	got, err := db.GetProvider(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "deepseek" || got.APIKey != "sk-secret" {
		t.Fatalf("GetProvider = %+v, want the created record", got)
	}
	if got.Models[1] != "deepseek-reasoner" || got.Headers["X-Tenant"] != "t1" {
		t.Fatalf("JSON columns round-trip broken: %+v", got)
	}

	got.Enabled = boolOff()
	got.Name = "deepseek-off"
	updated, err := db.UpdateProvider(got.ID, got)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled == nil || *updated.Enabled || updated.Name != "deepseek-off" {
		t.Fatalf("UpdateProvider = %+v", updated)
	}

	if n, err := db.CountProviders(); err != nil || n != 1 {
		t.Fatalf("CountProviders = %d, %v; want 1", n, err)
	}

	if _, err := db.CreateProvider(ProviderRecord{Name: "deepseek-off", Type: "mock"}); err == nil {
		t.Fatal("duplicate name accepted")
	} else if !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("duplicate error = %v, want UNIQUE constraint", err)
	}

	if err := db.DeleteProvider(got.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetProvider(got.ID); err == nil {
		t.Fatal("GetProvider after delete succeeded")
	}
	if err := db.DeleteProvider(got.ID); err == nil {
		t.Fatal("second delete succeeded")
	}
}

func boolOn() *bool  { b := true; return &b }
func boolOff() *bool { b := false; return &b }

func TestConfigRoundTrip(t *testing.T) {
	pc := config.Provider{
		Name:         "p",
		Type:         "wencore",
		BaseURL:      "https://wencore.example",
		APIKey:       "k",
		AuthHeader:   "appkey",
		Models:       []string{"m1"},
		DefaultModel: "m0",
		Extra:        map[string]any{"enable_thinking": true},
	}
	off := false
	pc.Enabled = &off
	pc.Delay = 0

	rec := FromConfig(pc)
	back := rec.ToConfig()

	if back.Name != pc.Name || back.Type != pc.Type || back.BaseURL != pc.BaseURL ||
		back.APIKey != pc.APIKey || back.AuthHeader != pc.AuthHeader ||
		back.DefaultModel != pc.DefaultModel || len(back.Models) != 1 || back.Models[0] != "m1" {
		t.Fatalf("round trip mismatch: %+v → %+v", pc, back)
	}
	if back.Enabled == nil || *back.Enabled != false {
		t.Fatalf("enabled not preserved: %+v", back.Enabled)
	}
	if back.Extra["enable_thinking"] != true {
		t.Fatalf("extra not preserved: %+v", back.Extra)
	}
}

func TestUsageSummary(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	yesterday := now - 24*3600*1000
	events := []UsageEvent{
		{TS: now, Provider: "a", Model: "m1", PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30, Route: "translate", Status: 200, LatencyMs: 100, TraceID: "t1"},
		{TS: now, Provider: "a", Model: "m1", PromptTokens: 5, CompletionTokens: 15, TotalTokens: 20, Route: "passthrough", Status: 401, LatencyMs: 300, TraceID: "t2"},
		{TS: now, Provider: "b", Model: "m2", PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2, Route: "translate", Status: 200, LatencyMs: 50, TraceID: "t3"},
		{TS: yesterday, Provider: "a", Model: "m1", PromptTokens: 100, CompletionTokens: 100, TotalTokens: 200, Status: 200, LatencyMs: 1000},
	}
	for _, e := range events {
		db.RecordUsage(e)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		s, err := db.UsageSummary(now, now+3600_000, UsageFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if s.Requests == 3 {
			if s.TotalTokens != 52 {
				t.Fatalf("total_tokens = %d, want 52", s.TotalTokens)
			}
			if s.Failures != 1 {
				t.Fatalf("failures = %d, want 1", s.Failures)
			}
			if s.AvgLatencyMs != 150 {
				t.Fatalf("avg_latency = %d, want 150", s.AvgLatencyMs)
			}
			if len(s.PerProvider) != 2 || s.PerProvider[0].Provider != "a" {
				t.Fatalf("per_provider = %+v, want a first", s.PerProvider)
			}
			if s.PerProvider[0].TotalTokens != 50 || s.PerProvider[1].TotalTokens != 2 {
				t.Fatalf("per_provider totals = %+v, want 50/2", s.PerProvider)
			}
			wantPerModel := []UsageByModelTotal{
				{Provider: "a", Model: "m1", Requests: 2, Failures: 1, PromptTokens: 15, CompletionTokens: 35, TotalTokens: 50, UnpricedRequests: 2},
				{Provider: "b", Model: "m2", Requests: 1, Failures: 0, PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2, UnpricedRequests: 1},
			}
			if !reflect.DeepEqual(s.PerModel, wantPerModel) {
				t.Fatalf("per_model = %+v, want %+v", s.PerModel, wantPerModel)
			}
			if len(s.PerDay) != 1 || len(s.PerDay[0].Models) != 2 {
				t.Fatalf("per_day = %+v, want 1 day with 2 model parts", s.PerDay)
			}
			wantModels := []UsageByModel{
				{Model: "m1", TotalTokens: 50, Requests: 2},
				{Model: "m2", TotalTokens: 2, Requests: 1},
			}
			if !reflect.DeepEqual(s.PerDay[0].Models, wantModels) {
				t.Fatalf("per_day models = %+v, want %+v", s.PerDay[0].Models, wantModels)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("writer did not commit in time (requests = %d)", s.Requests)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUsageSummaryWindow(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	db.RecordUsage(UsageEvent{TS: now, Provider: "a", TotalTokens: 10, Status: 200})
	db.RecordUsage(UsageEvent{TS: now - 31*24*3600*1000, Provider: "a", TotalTokens: 999, Status: 200})

	deadline := time.Now().Add(2 * time.Second)
	for {
		s, err := db.UsageSummary(now-7*24*3600*1000, now+3600_000, UsageFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if s.Requests >= 1 {
			if s.Requests != 1 || s.TotalTokens != 10 {
				t.Fatalf("window summary = %+v, want only the fresh event", s)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("writer did not commit in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUsageSummaryHourly(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	day := time.Date(2025, 1, 15, 0, 0, 0, 0, time.Local)
	at := func(h, m int) int64 {
		return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute).UnixMilli()
	}
	events := []UsageEvent{
		{TS: at(0, 5), Provider: "a", Model: "m1", TotalTokens: 10, Status: 200},
		{TS: at(9, 10), Provider: "a", Model: "m1", TotalTokens: 20, Status: 200},
		{TS: at(9, 50), Provider: "b", Model: "m2", TotalTokens: 30, Status: 500},
		{TS: at(23, 30), Provider: "a", Model: "m1", TotalTokens: 5, Status: 200},
		{TS: day.Add(-time.Hour).UnixMilli(), Provider: "a", Model: "m1", TotalTokens: 999, Status: 200},
	}
	for _, e := range events {
		db.RecordUsage(e)
	}

	from, to := day.UnixMilli(), day.Add(24*time.Hour).UnixMilli()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s, err := db.UsageSummaryHourly(from, to, UsageFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if s.Requests == 4 {
			if s.TotalTokens != 65 {
				t.Fatalf("total_tokens = %d, want 65", s.TotalTokens)
			}
			want := []UsageByHour{
				{Hour: 0, TotalTokens: 10, Requests: 1, Models: []UsageByModel{{Model: "m1", TotalTokens: 10, Requests: 1}}},
				{Hour: 9, TotalTokens: 50, Requests: 2, Models: []UsageByModel{
					{Model: "m2", TotalTokens: 30, Requests: 1},
					{Model: "m1", TotalTokens: 20, Requests: 1},
				}},
				{Hour: 23, TotalTokens: 5, Requests: 1, Models: []UsageByModel{{Model: "m1", TotalTokens: 5, Requests: 1}}},
			}
			if !reflect.DeepEqual(s.PerHour, want) {
				t.Fatalf("per_hour = %+v, want %+v", s.PerHour, want)
			}
			filtered, err := db.UsageSummaryHourly(from, to, UsageFilter{Provider: "b"})
			if err != nil {
				t.Fatal(err)
			}
			wantFiltered := []UsageByHour{
				{Hour: 9, TotalTokens: 30, Requests: 1, Models: []UsageByModel{{Model: "m2", TotalTokens: 30, Requests: 1}}},
			}
			if filtered.Requests != 1 || !reflect.DeepEqual(filtered.PerHour, wantFiltered) {
				t.Fatalf("filtered per_hour = %+v, want %+v", filtered.PerHour, wantFiltered)
			}
			plain, err := db.UsageSummary(from, to, UsageFilter{})
			if err != nil {
				t.Fatal(err)
			}
			if plain.PerHour == nil || len(plain.PerHour) != 0 {
				t.Fatalf("plain per_hour = %#v, want empty non-nil", plain.PerHour)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("writer did not commit in time (requests = %d)", s.Requests)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUsageEventsPaging(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	for i := 0; i < 25; i++ {
		db.RecordUsage(UsageEvent{
			TS: now - int64(i)*1000, Provider: "a", Model: "m",
			PromptTokens: 1, CompletionTokens: 2, TotalTokens: 3,
			Status: 200, LatencyMs: int64(i), TraceID: fmt.Sprintf("t%d", i),
		})
	}
	db.RecordUsage(UsageEvent{TS: now, Provider: "b", TotalTokens: 99, Status: 500})

	deadline := time.Now().Add(2 * time.Second)
	var page UsageEventsPage
	for {
		page, err = db.UsageEvents(now-3600_000, now+3600_000, UsageFilter{Provider: "a"}, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total == 25 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("writer did not commit in time (total = %d)", page.Total)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if len(page.Events) != 10 {
		t.Fatalf("page size = %d, want 10", len(page.Events))
	}
	if page.Events[0].TraceID != "t24" || page.Events[1].TraceID != "t23" {
		t.Fatalf("order = %s, %s; want t24, t23", page.Events[0].TraceID, page.Events[1].TraceID)
	}
	if !page.Events[0].Stream == false {
		t.Fatal("stream field not scanned")
	}

	page, err = db.UsageEvents(now-3600_000, now+3600_000, UsageFilter{Provider: "a"}, 20, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 5 || page.Total != 25 {
		t.Fatalf("last page = %d rows (total %d), want 5/25", len(page.Events), page.Total)
	}

	all, err := db.UsageEvents(now-3600_000, now+3600_000, UsageFilter{Provider: ""}, 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 26 || all.Events[0].Provider != "b" {
		t.Fatalf("unfiltered = total %d first %q, want 26/b", all.Total, all.Events[0].Provider)
	}
}

func TestPruneUsage(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	old := now - 100*24*3600*1000
	db.RecordUsage(UsageEvent{TS: old, Provider: "a", TotalTokens: 1, Status: 200})
	db.RecordUsage(UsageEvent{TS: old, Provider: "a", TotalTokens: 2, Status: 200})
	db.RecordUsage(UsageEvent{TS: now, Provider: "a", TotalTokens: 3, Status: 200})

	deadline := time.Now().Add(2 * time.Second)
	for {
		n, err := db.PruneUsage(90 * 24 * 3600 * 1000)
		if err != nil {
			t.Fatal(err)
		}
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("prune deleted %d rows, want 2", n)
		}
		time.Sleep(10 * time.Millisecond)
	}

	page, err := db.UsageEvents(now-3600_000, now+3600_000, UsageFilter{Provider: ""}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Events[0].TotalTokens != 3 {
		t.Fatalf("after prune: total %d first %+v, want only the fresh row", page.Total, page.Events)
	}
}

func TestUsageSummaryEmptyWindow(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	s, err := db.UsageSummary(0, 1, UsageFilter{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"per_provider":null`) || strings.Contains(string(b), `"per_model":null`) ||
		strings.Contains(string(b), `"per_day":null`) || strings.Contains(string(b), `"per_hour":null`) {
		t.Fatalf("empty summary serializes null arrays: %s", b)
	}
}

func TestUsageHostRoundTrip(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	db.RecordUsage(UsageEvent{TS: time.Now().UnixMilli(), Provider: "a", Host: "10.1.2.3", TTFBMs: 123, Status: 200})
	waitUsageHost(t, db, "10.1.2.3")

	page, err := db.UsageEvents(0, time.Now().UnixMilli()+1000, UsageFilter{Provider: ""}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(page.Events))
	}
	if got := page.Events[0].Host; got != "10.1.2.3" {
		t.Fatalf("host = %q, want 10.1.2.3", got)
	}
	if got := page.Events[0].TTFBMs; got != 123 {
		t.Fatalf("ttfb_ms = %d, want 123", got)
	}
}

func waitUsageHost(t *testing.T, db *DB, host string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		page, err := db.UsageEvents(0, time.Now().UnixMilli()+1000, UsageFilter{Provider: ""}, 0, 10)
		if err == nil && len(page.Events) == 1 && page.Events[0].Host == host {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("writer did not commit host %q in time", host)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUsageHostMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`CREATE TABLE usage_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ts INTEGER NOT NULL,
		provider TEXT NOT NULL,
		model TEXT NOT NULL DEFAULT '',
		prompt_tokens INTEGER NOT NULL DEFAULT 0,
		completion_tokens INTEGER NOT NULL DEFAULT 0,
		total_tokens INTEGER NOT NULL DEFAULT 0,
		stream INTEGER NOT NULL DEFAULT 0,
		route TEXT NOT NULL DEFAULT '',
		status INTEGER NOT NULL DEFAULT 0,
		latency_ms INTEGER NOT NULL DEFAULT 0,
		trace_id TEXT NOT NULL DEFAULT ''
	);`); err != nil {
		t.Fatal(err)
	}
	raw.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open old database: %v", err)
	}
	defer db.Close()

	var hostCol string
	err = db.sql.QueryRow("SELECT name FROM pragma_table_info('usage_events') WHERE name='host'").Scan(&hostCol)
	if err != nil || hostCol != "host" {
		t.Fatalf("host column missing after migration (err %v)", err)
	}
	var ttfbCol string
	err = db.sql.QueryRow("SELECT name FROM pragma_table_info('usage_events') WHERE name='ttfb_ms'").Scan(&ttfbCol)
	if err != nil || ttfbCol != "ttfb_ms" {
		t.Fatalf("ttfb_ms column missing after migration (err %v)", err)
	}
	db.RecordUsage(UsageEvent{TS: time.Now().UnixMilli(), Provider: "a", Host: "10.9.9.9", Status: 200})
	waitUsageHost(t, db, "10.9.9.9")
}

func TestUsageFilterNarrowing(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UnixMilli()
	db.RecordUsage(UsageEvent{TS: now, Provider: "a", Model: "m1", Host: "10.0.0.1", TotalTokens: 10, Status: 200})
	db.RecordUsage(UsageEvent{TS: now, Provider: "a", Model: "m2", Host: "10.0.0.1", TotalTokens: 20, Status: 200})
	db.RecordUsage(UsageEvent{TS: now, Provider: "b", Model: "m1", Host: "10.0.0.2", TotalTokens: 30, Status: 200})

	waitFor := func(want int, f UsageFilter) UsageSummary {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			s, err := db.UsageSummary(now-1000, now+1000, f)
			if err == nil && s.Requests == want {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("summary with filter %+v did not reach %d requests", f, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	if s := waitFor(1, UsageFilter{Provider: "b"}); s.TotalTokens != 30 {
		t.Fatalf("provider filter: tokens = %d, want 30", s.TotalTokens)
	}
	if s := waitFor(2, UsageFilter{Model: "m1"}); s.TotalTokens != 40 {
		t.Fatalf("model filter: tokens = %d, want 40", s.TotalTokens)
	}
	if s := waitFor(2, UsageFilter{Host: "10.0.0.1"}); s.TotalTokens != 30 {
		t.Fatalf("host filter: tokens = %d, want 30", s.TotalTokens)
	}
	if s := waitFor(1, UsageFilter{Provider: "a", Model: "m1"}); s.TotalTokens != 10 {
		t.Fatalf("combined filter: tokens = %d, want 10", s.TotalTokens)
	}
	s := waitFor(1, UsageFilter{Provider: "b"})
	if len(s.PerProvider) != 1 || s.PerProvider[0].Provider != "b" {
		t.Fatalf("per_provider under filter = %+v, want only b", s.PerProvider)
	}
	if len(s.PerDay) != 1 {
		t.Fatalf("per_day under filter = %+v, want 1 bucket", s.PerDay)
	}
	if s.PerDay[0].Requests != 1 {
		t.Fatalf("per_day requests under filter = %d, want 1", s.PerDay[0].Requests)
	}

	page, err := db.UsageEvents(now-1000, now+1000, UsageFilter{Model: "m2"}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Events) != 1 || page.Events[0].Model != "m2" {
		t.Fatalf("events model filter: total = %d, events = %+v, want 1 m2 row", page.Total, page.Events)
	}
}
