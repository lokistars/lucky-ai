package store

import (
	"testing"
	"time"
)

func i64(n int64) *int64 { return &n }

func TestParsePriceNano(t *testing.T) {
	cases := []struct {
		raw     string
		want    *int64
		wantErr bool
	}{
		{"", nil, false},
		{"   ", nil, false},
		{"0", i64(0), false},
		{"0.000002", i64(2000), false},
		{"2", i64(2_000_000_000), false},
		{"0.000000075", i64(75), false},
		{" 0.000075 ", i64(75000), false},
		{"-1", nil, true},
		{"abc", nil, true},
		{"0.1234567890", nil, true},
		{"1.", nil, true},
		{".5", nil, true},
	}
	for _, c := range cases {
		got, err := ParsePriceNano(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParsePriceNano(%q) = %v, want error", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParsePriceNano(%q) error: %v", c.raw, err)
			continue
		}
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("ParsePriceNano(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}

func TestFormatPriceNano(t *testing.T) {
	cases := []struct {
		in   *int64
		want string
	}{
		{nil, ""},
		{i64(0), "0"},
		{i64(2000), "0.000002"},
		{i64(75), "0.000000075"},
		{i64(75000), "0.000075"},
		{i64(2_000_000_000), "2"},
	}
	for _, c := range cases {
		if got := FormatPriceNano(c.in); got != c.want {
			t.Errorf("FormatPriceNano(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCalculateUsageCost(t *testing.T) {
	p := ModelPrice{
		InputPriceNano:     i64(2000),
		OutputPriceNano:    i64(8000),
		CacheReadPriceNano: i64(500),
	}
	in, out, cr, cw, total := CalculateUsageCost(p, 1000, 500, 200, 100)
	if in != 700*2000 {
		t.Errorf("input cost = %d, want %d", in, 700*2000)
	}
	if out != 500*8000 {
		t.Errorf("output cost = %d, want %d", out, 500*8000)
	}
	if cr != 200*500 {
		t.Errorf("cache read cost = %d, want %d", cr, 200*500)
	}
	if cw != 0 {
		t.Errorf("cache write cost = %d, want 0 (blank = free)", cw)
	}
	if total != in+out+cr+cw {
		t.Errorf("total = %d, want %d", total, in+out+cr+cw)
	}
}

func TestModelPriceAndCostSnapshot(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.SetModelPrice(ModelPrice{
		Provider:            "p",
		Model:               "m",
		InputPriceNano:      i64(2000),
		OutputPriceNano:     i64(8000),
		CacheReadPriceNano:  i64(500),
		CacheWritePriceNano: nil,
	}); err != nil {
		t.Fatal(err)
	}
	got, exists, err := db.GetModelPrice("p", "m")
	if err != nil || !exists {
		t.Fatalf("GetModelPrice = %+v, %v, %v; want exists", got, exists, err)
	}
	if got.InputPriceNano == nil || *got.InputPriceNano != 2000 {
		t.Fatalf("GetModelPrice input = %v, want 2000", got.InputPriceNano)
	}
	if got.CacheWritePriceNano != nil {
		t.Fatalf("GetModelPrice cache write = %v, want nil", got.CacheWritePriceNano)
	}

	now := time.Now().UnixMilli()
	db.RecordUsage(UsageEvent{
		TS: now, Provider: "p", Model: "alias-m", UpstreamModel: "m",
		PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500,
		CacheReadTokens: 200, CacheWriteTokens: 100, Status: 200,
	})
	db.RecordUsage(UsageEvent{
		TS: now, Provider: "p", Model: "other",
		PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15, Status: 200,
	})

	waitSummary := func(wantRequests int) UsageSummary {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			s, err := db.UsageSummary(now-1000, now+3600_000, UsageFilter{})
			if err != nil {
				t.Fatal(err)
			}
			if s.Requests == wantRequests {
				return s
			}
			if time.Now().After(deadline) {
				t.Fatalf("writer did not commit (requests = %d, want %d)", s.Requests, wantRequests)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	s := waitSummary(2)
	if s.InputCostNano != 1_400_000 || s.OutputCostNano != 4_000_000 ||
		s.CacheReadCostNano != 100_000 || s.CacheWriteCostNano != 0 ||
		s.CostNano != 5_500_000 {
		t.Fatalf("cost breakdown = %+v", s)
	}
	if s.CacheReadTokens != 200 || s.CacheWriteTokens != 100 {
		t.Fatalf("cache tokens = read %d write %d, want 200/100", s.CacheReadTokens, s.CacheWriteTokens)
	}
	if s.UnpricedRequests != 1 {
		t.Fatalf("unpriced = %d, want 1", s.UnpricedRequests)
	}
	for _, m := range s.PerModel {
		if m.Model == "alias-m" {
			if m.CostNano != 5_500_000 || m.UnpricedRequests != 0 {
				t.Fatalf("priced model row = %+v", m)
			}
		}
		if m.Model == "other" && (m.CostNano != 0 || m.UnpricedRequests != 1) {
			t.Fatalf("unpriced model row = %+v", m)
		}
	}

	page, err := db.UsageEvents(now-1000, now+3600_000, UsageFilter{}, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(page.Events))
	}
	var pricedRow, unpricedRow *UsageEventRow
	for i := range page.Events {
		switch page.Events[i].Model {
		case "alias-m":
			pricedRow = &page.Events[i]
		case "other":
			unpricedRow = &page.Events[i]
		}
	}
	if pricedRow == nil || !pricedRow.Priced || pricedRow.TotalCostNano != 5_500_000 ||
		pricedRow.CacheReadTokens != 200 || pricedRow.CacheWriteTokens != 100 {
		t.Fatalf("priced event row = %+v", pricedRow)
	}
	if unpricedRow == nil || unpricedRow.Priced || unpricedRow.TotalCostNano != 0 {
		t.Fatalf("unpriced event row = %+v", unpricedRow)
	}

	if err := db.SetModelPrice(ModelPrice{
		Provider:        "p",
		Model:           "m",
		InputPriceNano:  i64(4000),
		OutputPriceNano: i64(8000),
	}); err != nil {
		t.Fatal(err)
	}
	db.RecordUsage(UsageEvent{
		TS: now, Provider: "p", Model: "alias-m", UpstreamModel: "m",
		PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500, Status: 200,
	})
	s = waitSummary(3)
	if s.CostNano != 5_500_000+8_000_000 {
		t.Fatalf("cost after price change = %d, want %d", s.CostNano, 5_500_000+8_000_000)
	}

	if err := db.SetModelPrice(ModelPrice{Provider: "p", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := db.GetModelPrice("p", "m"); err != nil || exists {
		t.Fatalf("price row still exists after clear: exists=%v err=%v", exists, err)
	}
}
