package store

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const nanoPerUSD = 1_000_000_000

type ModelPrice struct {
	Provider            string
	Model               string
	InputPriceNano      *int64
	OutputPriceNano     *int64
	CacheReadPriceNano  *int64
	CacheWritePriceNano *int64
}

func (p ModelPrice) Configured() bool {
	return p.InputPriceNano != nil || p.OutputPriceNano != nil ||
		p.CacheReadPriceNano != nil || p.CacheWritePriceNano != nil
}

func ParsePriceNano(raw string) (*int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	intPart, fracPart, hasDot := strings.Cut(s, ".")
	if intPart == "" || !allDigits(intPart) {
		return nil, fmt.Errorf("price %q must be a non-negative decimal like 0.000002", raw)
	}
	if hasDot {
		if fracPart == "" || !allDigits(fracPart) {
			return nil, fmt.Errorf("price %q must be a non-negative decimal like 0.000002", raw)
		}
		if len(fracPart) > 9 {
			return nil, fmt.Errorf("price %q has more than 9 decimal places", raw)
		}
	}
	combined := intPart + fracPart + strings.Repeat("0", 9-len(fracPart))
	n, err := strconv.ParseInt(combined, 10, 64)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("price %q is out of range", raw)
	}
	return &n, nil
}

func FormatPriceNano(price *int64) string {
	if price == nil {
		return ""
	}
	whole := *price / nanoPerUSD
	frac := *price % nanoPerUSD
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	s := strconv.FormatInt(frac, 10)
	s = strings.Repeat("0", 9-len(s)) + s
	return strconv.FormatInt(whole, 10) + "." + strings.TrimRight(s, "0")
}

func CalculateUsageCost(p ModelPrice, promptTokens, completionTokens, cacheReadTokens, cacheWriteTokens int) (input, output, cacheRead, cacheWrite, total int64) {
	uncached := promptTokens - cacheReadTokens - cacheWriteTokens
	if uncached < 0 {
		uncached = 0
	}
	input = int64(uncached) * derefPrice(p.InputPriceNano)
	output = int64(completionTokens) * derefPrice(p.OutputPriceNano)
	cacheRead = int64(cacheReadTokens) * derefPrice(p.CacheReadPriceNano)
	cacheWrite = int64(cacheWriteTokens) * derefPrice(p.CacheWritePriceNano)
	return input, output, cacheRead, cacheWrite, input + output + cacheRead + cacheWrite
}

func derefPrice(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

const modelPriceColumns = "provider, model, input_price_nano, output_price_nano, cache_read_price_nano, cache_write_price_nano"

func scanModelPrice(scanner interface{ Scan(...any) error }) (ModelPrice, error) {
	var p ModelPrice
	var in, out, cr, cw sql.NullInt64
	if err := scanner.Scan(&p.Provider, &p.Model, &in, &out, &cr, &cw); err != nil {
		return ModelPrice{}, err
	}
	p.InputPriceNano = nullInt64Ptr(in)
	p.OutputPriceNano = nullInt64Ptr(out)
	p.CacheReadPriceNano = nullInt64Ptr(cr)
	p.CacheWritePriceNano = nullInt64Ptr(cw)
	return p, nil
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func (db *DB) ListModelPrices() ([]ModelPrice, error) {
	rows, err := db.sql.Query("SELECT " + modelPriceColumns + " FROM model_prices ORDER BY provider, model")
	if err != nil {
		return nil, fmt.Errorf("list model prices: %w", err)
	}
	defer rows.Close()
	var out []ModelPrice
	for rows.Next() {
		p, err := scanModelPrice(rows)
		if err != nil {
			return nil, fmt.Errorf("scan model price: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (db *DB) GetModelPrice(provider, model string) (ModelPrice, bool, error) {
	row := db.sql.QueryRow("SELECT "+modelPriceColumns+" FROM model_prices WHERE provider = ? AND model = ?", provider, model)
	p, err := scanModelPrice(row)
	if err == sql.ErrNoRows {
		return ModelPrice{}, false, nil
	}
	if err != nil {
		return ModelPrice{}, false, fmt.Errorf("get model price %s/%s: %w", provider, model, err)
	}
	return p, true, nil
}

func (db *DB) SetModelPrice(p ModelPrice) error {
	provider := strings.TrimSpace(p.Provider)
	model := strings.TrimSpace(p.Model)
	if provider == "" || model == "" {
		return fmt.Errorf("provider and model are required")
	}
	if !p.Configured() {
		return db.DeleteModelPrice(provider, model)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := db.sql.Exec(`
		INSERT INTO model_prices
			(provider, model, input_price_nano, output_price_nano,
			 cache_read_price_nano, cache_write_price_nano, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(provider, model) DO UPDATE SET
			input_price_nano = excluded.input_price_nano,
			output_price_nano = excluded.output_price_nano,
			cache_read_price_nano = excluded.cache_read_price_nano,
			cache_write_price_nano = excluded.cache_write_price_nano,
			updated_at = excluded.updated_at`,
		provider, model, nullablePrice(p.InputPriceNano), nullablePrice(p.OutputPriceNano),
		nullablePrice(p.CacheReadPriceNano), nullablePrice(p.CacheWritePriceNano), now, now)
	if err != nil {
		return fmt.Errorf("set model price %s/%s: %w", provider, model, err)
	}
	return nil
}

func nullablePrice(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func (db *DB) DeleteModelPrice(provider, model string) error {
	_, err := db.sql.Exec("DELETE FROM model_prices WHERE provider = ? AND model = ?", provider, model)
	if err != nil {
		return fmt.Errorf("delete model price %s/%s: %w", provider, model, err)
	}
	return nil
}
