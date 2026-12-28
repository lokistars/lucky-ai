package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

type DB struct {
	sql     *sql.DB
	usageCh chan UsageEvent
	wg      sync.WaitGroup
	done    chan struct{}
}

type ProviderRecord struct {
	ID           int64             `json:"id"`
	Name         string            `json:"name"`
	Type         string            `json:"type"`
	Enabled      *bool             `json:"enabled"`
	BaseURL      string            `json:"base_url"`
	APIKey       string            `json:"api_key"`
	AuthHeader   string            `json:"auth_header"`
	Headers      map[string]string `json:"headers"`
	Models       []string          `json:"models"`
	DefaultModel string            `json:"default_model"`
	Delay        string            `json:"delay"`
	DelayMin     string            `json:"delay_min"`
	DelayMax     string            `json:"delay_max"`
	Extra        map[string]any    `json:"extra"`
	CreatedAt    string            `json:"created_at"`
	UpdatedAt    string            `json:"updated_at"`
}

const schema = `
CREATE TABLE IF NOT EXISTS providers (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	name          TEXT NOT NULL UNIQUE,
	type          TEXT NOT NULL,
	enabled       INTEGER NOT NULL DEFAULT 1,
	base_url      TEXT NOT NULL DEFAULT '',
	api_key       TEXT NOT NULL DEFAULT '',
	auth_header   TEXT NOT NULL DEFAULT '',
	headers       TEXT NOT NULL DEFAULT '{}',
	models        TEXT NOT NULL DEFAULT '[]',
	default_model TEXT NOT NULL DEFAULT '',
	delay         TEXT NOT NULL DEFAULT '',
	delay_min     TEXT NOT NULL DEFAULT '',
	delay_max     TEXT NOT NULL DEFAULT '',
	extra         TEXT NOT NULL DEFAULT '{}',
	created_at    TEXT NOT NULL,
	updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS model_aliases (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	alias      TEXT NOT NULL UNIQUE,
	provider   TEXT NOT NULL,
	model      TEXT NOT NULL,
	enabled    INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS api_keys (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	name       TEXT NOT NULL DEFAULT '',
	key        TEXT NOT NULL UNIQUE,
	enabled    INTEGER NOT NULL DEFAULT 1,
	models     TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS model_prices (
	id                     INTEGER PRIMARY KEY AUTOINCREMENT,
	provider               TEXT NOT NULL,
	model                  TEXT NOT NULL,
	input_price_nano       INTEGER,
	output_price_nano      INTEGER,
	cache_read_price_nano  INTEGER,
	cache_write_price_nano INTEGER,
	created_at             TEXT NOT NULL,
	updated_at             TEXT NOT NULL,
	UNIQUE(provider, model)
);

CREATE TABLE IF NOT EXISTS usage_events (
	id                     INTEGER PRIMARY KEY AUTOINCREMENT,
	ts                     INTEGER NOT NULL,
	provider               TEXT NOT NULL,
	model                  TEXT NOT NULL DEFAULT '',
	prompt_tokens          INTEGER NOT NULL DEFAULT 0,
	completion_tokens      INTEGER NOT NULL DEFAULT 0,
	total_tokens           INTEGER NOT NULL DEFAULT 0,
	stream                 INTEGER NOT NULL DEFAULT 0,
	route                  TEXT NOT NULL DEFAULT '',
	status                 INTEGER NOT NULL DEFAULT 0,
	latency_ms             INTEGER NOT NULL DEFAULT 0,
	ttfb_ms                INTEGER NOT NULL DEFAULT 0,
	trace_id               TEXT NOT NULL DEFAULT '',
	host                   TEXT NOT NULL DEFAULT '',
	upstream_model         TEXT NOT NULL DEFAULT '',
	key_id                 INTEGER NOT NULL DEFAULT 0,
	key_name               TEXT NOT NULL DEFAULT '',
	cache_read_tokens      INTEGER NOT NULL DEFAULT 0,
	cache_write_tokens     INTEGER NOT NULL DEFAULT 0,
	input_cost_nano        INTEGER NOT NULL DEFAULT 0,
	output_cost_nano       INTEGER NOT NULL DEFAULT 0,
	cache_read_cost_nano   INTEGER NOT NULL DEFAULT 0,
	cache_write_cost_nano  INTEGER NOT NULL DEFAULT 0,
	total_cost_nano        INTEGER NOT NULL DEFAULT 0,
	priced                 INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_usage_ts ON usage_events(ts);
CREATE INDEX IF NOT EXISTS idx_usage_provider ON usage_events(provider);
`

func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA foreign_keys = ON",
	}
	for _, p := range pragmas {
		if _, err := sqlDB.Exec(p); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("%s: %w", p, err)
		}
	}
	if _, err := sqlDB.Exec(schema); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := ensureUsageColumn(sqlDB, "host", "TEXT NOT NULL DEFAULT ''"); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := ensureUsageColumn(sqlDB, "ttfb_ms", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := ensureUsageColumn(sqlDB, "upstream_model", "TEXT NOT NULL DEFAULT ''"); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := ensureUsageColumn(sqlDB, "key_id", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := ensureUsageColumn(sqlDB, "key_name", "TEXT NOT NULL DEFAULT ''"); err != nil {
		sqlDB.Close()
		return nil, err
	}
	for _, col := range []struct{ name, ddl string }{
		{"cache_read_tokens", "INTEGER NOT NULL DEFAULT 0"},
		{"cache_write_tokens", "INTEGER NOT NULL DEFAULT 0"},
		{"input_cost_nano", "INTEGER NOT NULL DEFAULT 0"},
		{"output_cost_nano", "INTEGER NOT NULL DEFAULT 0"},
		{"cache_read_cost_nano", "INTEGER NOT NULL DEFAULT 0"},
		{"cache_write_cost_nano", "INTEGER NOT NULL DEFAULT 0"},
		{"total_cost_nano", "INTEGER NOT NULL DEFAULT 0"},
		{"priced", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if err := ensureUsageColumn(sqlDB, col.name, col.ddl); err != nil {
			sqlDB.Close()
			return nil, err
		}
	}
	if _, err := sqlDB.Exec("CREATE INDEX IF NOT EXISTS idx_usage_key ON usage_events(key_id)"); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create usage key index: %w", err)
	}
	db := &DB{
		sql:     sqlDB,
		usageCh: make(chan UsageEvent, 1024),
		done:    make(chan struct{}),
	}
	db.wg.Add(1)
	go db.usageWriter()
	return db, nil
}

func (db *DB) Close() error {
	close(db.done)
	db.wg.Wait()
	return db.sql.Close()
}

func ensureUsageColumn(sqlDB *sql.DB, column, ddl string) error {
	rows, err := sqlDB.Query("PRAGMA table_info(usage_events)")
	if err != nil {
		return fmt.Errorf("inspect usage_events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("scan table_info: %w", err)
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate table_info: %w", err)
	}
	if _, err := sqlDB.Exec("ALTER TABLE usage_events ADD COLUMN " + column + " " + ddl); err != nil {
		return fmt.Errorf("add column %s: %w", column, err)
	}
	return nil
}

func (db *DB) GetSetting(key string) (string, error) {
	var v string
	err := db.sql.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return v, nil
}

func (db *DB) SetSetting(key, value string) error {
	_, err := db.sql.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (db *DB) ListProviders() ([]ProviderRecord, error) {
	rows, err := db.sql.Query(`SELECT id, name, type, enabled, base_url, api_key,
		auth_header, headers, models, default_model, delay, delay_min, delay_max,
		extra, created_at, updated_at FROM providers ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	defer rows.Close()

	var out []ProviderRecord
	for rows.Next() {
		rec, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (db *DB) CountProviders() (int, error) {
	var n int
	err := db.sql.QueryRow(`SELECT COUNT(*) FROM providers`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count providers: %w", err)
	}
	return n, nil
}

func (db *DB) CreateProvider(in ProviderRecord) (ProviderRecord, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	in.ID = 0
	in.CreatedAt, in.UpdatedAt = now, now
	enabled := enabledOrDefault(in.Enabled)
	in.Enabled = &enabled
	res, err := db.sql.Exec(`INSERT INTO providers
		(name, type, enabled, base_url, api_key, auth_header, headers, models,
		 default_model, delay, delay_min, delay_max, extra, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Name, in.Type, boolInt(enabledOrDefault(in.Enabled)), in.BaseURL, in.APIKey, in.AuthHeader,
		mustJSON(in.Headers), mustJSON(in.Models), in.DefaultModel,
		in.Delay, in.DelayMin, in.DelayMax, mustJSON(in.Extra), now, now)
	if err != nil {
		return ProviderRecord{}, fmt.Errorf("create provider %q: %w", in.Name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ProviderRecord{}, fmt.Errorf("create provider %q: %w", in.Name, err)
	}
	in.ID = id
	return in, nil
}

func (db *DB) UpdateProvider(id int64, in ProviderRecord) (ProviderRecord, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	in.ID = id
	in.UpdatedAt = now
	old, err := db.GetProvider(id)
	if err != nil {
		return ProviderRecord{}, err
	}
	renamed := old.Name != in.Name
	tx, err := db.sql.Begin()
	if err != nil {
		return ProviderRecord{}, fmt.Errorf("update provider %d: %w", id, err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE providers SET
		name = ?, type = ?, enabled = ?, base_url = ?, api_key = ?, auth_header = ?,
		headers = ?, models = ?, default_model = ?, delay = ?, delay_min = ?,
		delay_max = ?, extra = ?, updated_at = ?
		WHERE id = ?`,
		in.Name, in.Type, boolInt(enabledOrDefault(in.Enabled)), in.BaseURL, in.APIKey, in.AuthHeader,
		mustJSON(in.Headers), mustJSON(in.Models), in.DefaultModel,
		in.Delay, in.DelayMin, in.DelayMax, mustJSON(in.Extra), now, id); err != nil {
		return ProviderRecord{}, fmt.Errorf("update provider %d: %w", id, err)
	}
	if renamed {
		if _, err := tx.Exec(`UPDATE model_prices SET provider = ? WHERE provider = ?`, in.Name, old.Name); err != nil {
			return ProviderRecord{}, fmt.Errorf("rename provider prices: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return ProviderRecord{}, fmt.Errorf("update provider %d: %w", id, err)
	}
	rec, err := db.GetProvider(id)
	if err != nil {
		return ProviderRecord{}, err
	}
	return rec, nil
}

func (db *DB) GetProvider(id int64) (ProviderRecord, error) {
	row := db.sql.QueryRow(`SELECT id, name, type, enabled, base_url, api_key,
		auth_header, headers, models, default_model, delay, delay_min, delay_max,
		extra, created_at, updated_at FROM providers WHERE id = ?`, id)
	rec, err := scanProvider(row)
	if err != nil {
		return ProviderRecord{}, fmt.Errorf("get provider %d: %w", id, err)
	}
	return rec, nil
}

func (db *DB) DeleteProvider(id int64) error {
	var name string
	if err := db.sql.QueryRow(`SELECT name FROM providers WHERE id = ?`, id).Scan(&name); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("provider %d not found", id)
		}
		return fmt.Errorf("delete provider %d: %w", id, err)
	}
	res, err := db.sql.Exec(`DELETE FROM providers WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete provider %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete provider %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("provider %d not found", id)
	}
	if _, err := db.sql.Exec(`DELETE FROM model_prices WHERE provider = ?`, name); err != nil {
		return fmt.Errorf("delete provider prices: %w", err)
	}
	return nil
}

type AliasRecord struct {
	ID        int64  `json:"id"`
	Alias     string `json:"alias"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (db *DB) ListAliases() ([]AliasRecord, error) {
	rows, err := db.sql.Query(`SELECT id, alias, provider, model, enabled, created_at, updated_at
		FROM model_aliases ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list aliases: %w", err)
	}
	defer rows.Close()
	var out []AliasRecord
	for rows.Next() {
		rec, err := scanAlias(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (db *DB) CreateAlias(in AliasRecord) (AliasRecord, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	in.ID = 0
	in.CreatedAt, in.UpdatedAt = now, now
	res, err := db.sql.Exec(`INSERT INTO model_aliases
		(alias, provider, model, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		in.Alias, in.Provider, in.Model, boolInt(in.Enabled), now, now)
	if err != nil {
		return AliasRecord{}, fmt.Errorf("create alias %q: %w", in.Alias, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return AliasRecord{}, fmt.Errorf("create alias %q: %w", in.Alias, err)
	}
	in.ID = id
	return in, nil
}

func (db *DB) UpdateAlias(id int64, in AliasRecord) (AliasRecord, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := db.sql.Exec(`UPDATE model_aliases SET
		alias = ?, provider = ?, model = ?, enabled = ?, updated_at = ?
		WHERE id = ?`,
		in.Alias, in.Provider, in.Model, boolInt(in.Enabled), now, id)
	if err != nil {
		return AliasRecord{}, fmt.Errorf("update alias %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return AliasRecord{}, fmt.Errorf("update alias %d: %w", id, err)
	}
	if n == 0 {
		return AliasRecord{}, fmt.Errorf("alias %d not found", id)
	}
	in.ID = id
	in.UpdatedAt = now
	return in, nil
}

func (db *DB) DeleteAlias(id int64) error {
	res, err := db.sql.Exec(`DELETE FROM model_aliases WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete alias %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete alias %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("alias %d not found", id)
	}
	return nil
}

func scanAlias(row *sql.Rows) (AliasRecord, error) {
	var a AliasRecord
	var enabled int
	err := row.Scan(&a.ID, &a.Alias, &a.Provider, &a.Model, &enabled, &a.CreatedAt, &a.UpdatedAt)
	a.Enabled = enabled != 0
	return a, err
}

type APIKeyRecord struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Key       string   `json:"key"`
	Enabled   bool     `json:"enabled"`
	Models    []string `json:"models"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
}

func (db *DB) ListAPIKeys() ([]APIKeyRecord, error) {
	rows, err := db.sql.Query(`SELECT id, name, key, enabled, models, created_at, updated_at
		FROM api_keys ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	defer rows.Close()
	out := []APIKeyRecord{}
	for rows.Next() {
		rec, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (db *DB) CountAPIKeys() (int, error) {
	var n int
	err := db.sql.QueryRow(`SELECT COUNT(*) FROM api_keys`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count api keys: %w", err)
	}
	return n, nil
}

func (db *DB) GetAPIKey(id int64) (APIKeyRecord, error) {
	row := db.sql.QueryRow(`SELECT id, name, key, enabled, models, created_at, updated_at
		FROM api_keys WHERE id = ?`, id)
	rec, err := scanAPIKey(row)
	if err != nil {
		return APIKeyRecord{}, fmt.Errorf("get api key %d: %w", id, err)
	}
	return rec, nil
}

func (db *DB) CreateAPIKey(in APIKeyRecord) (APIKeyRecord, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	in.ID = 0
	in.CreatedAt, in.UpdatedAt = now, now
	if in.Models == nil {
		in.Models = []string{}
	}
	res, err := db.sql.Exec(`INSERT INTO api_keys
		(name, key, enabled, models, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		in.Name, in.Key, boolInt(in.Enabled), mustJSON(in.Models), now, now)
	if err != nil {
		return APIKeyRecord{}, fmt.Errorf("create api key %q: %w", in.Name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return APIKeyRecord{}, fmt.Errorf("create api key %q: %w", in.Name, err)
	}
	in.ID = id
	return in, nil
}

func (db *DB) UpdateAPIKey(id int64, in APIKeyRecord) (APIKeyRecord, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if in.Models == nil {
		in.Models = []string{}
	}
	res, err := db.sql.Exec(`UPDATE api_keys SET
		name = ?, enabled = ?, models = ?, updated_at = ?
		WHERE id = ?`,
		in.Name, boolInt(in.Enabled), mustJSON(in.Models), now, id)
	if err != nil {
		return APIKeyRecord{}, fmt.Errorf("update api key %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return APIKeyRecord{}, fmt.Errorf("update api key %d: %w", id, err)
	}
	if n == 0 {
		return APIKeyRecord{}, fmt.Errorf("api key %d not found", id)
	}
	return db.GetAPIKey(id)
}

func (db *DB) DeleteAPIKey(id int64) error {
	res, err := db.sql.Exec(`DELETE FROM api_keys WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete api key %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete api key %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("api key %d not found", id)
	}
	return nil
}

func scanAPIKey(row scanner) (APIKeyRecord, error) {
	var rec APIKeyRecord
	var models string
	var enabled int
	if err := row.Scan(&rec.ID, &rec.Name, &rec.Key, &enabled, &models,
		&rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return APIKeyRecord{}, fmt.Errorf("scan api key: %w", err)
	}
	rec.Enabled = enabled != 0
	rec.Models = []string{}
	unmarshalMaybe(models, &rec.Models)
	return rec, nil
}

func FromConfig(pc config.Provider) ProviderRecord {
	enabled := true
	if pc.Enabled != nil {
		enabled = *pc.Enabled
	}
	return ProviderRecord{
		Name:         pc.Name,
		Type:         pc.Type,
		Enabled:      &enabled,
		BaseURL:      pc.BaseURL,
		APIKey:       pc.APIKey,
		AuthHeader:   pc.AuthHeader,
		Headers:      pc.Headers,
		Models:       pc.Models,
		DefaultModel: pc.DefaultModel,
		Delay:        durString(pc.Delay),
		DelayMin:     durString(pc.DelayMin),
		DelayMax:     durString(pc.DelayMax),
		Extra:        pc.Extra,
	}
}

func durString(d config.Duration) string {
	if d <= 0 {
		return ""
	}
	return d.String()
}

func (r ProviderRecord) ToConfig() config.Provider {
	pc := config.Provider{
		Name:         r.Name,
		Type:         r.Type,
		Enabled:      r.Enabled,
		BaseURL:      r.BaseURL,
		APIKey:       r.APIKey,
		AuthHeader:   r.AuthHeader,
		Headers:      r.Headers,
		Models:       r.Models,
		DefaultModel: r.DefaultModel,
		Extra:        r.Extra,
	}
	if d, err := time.ParseDuration(r.Delay); err == nil && d > 0 {
		pc.Delay = config.Duration(d)
	}
	if d, err := time.ParseDuration(r.DelayMin); err == nil && d > 0 {
		pc.DelayMin = config.Duration(d)
	}
	if d, err := time.ParseDuration(r.DelayMax); err == nil && d > 0 {
		pc.DelayMax = config.Duration(d)
	}
	return pc
}

type scanner interface {
	Scan(dest ...any) error
}

func scanProvider(sc scanner) (ProviderRecord, error) {
	var rec ProviderRecord
	var headers, models, extra string
	var enabled bool
	if err := sc.Scan(&rec.ID, &rec.Name, &rec.Type, &enabled, &rec.BaseURL,
		&rec.APIKey, &rec.AuthHeader, &headers, &models, &rec.DefaultModel,
		&rec.Delay, &rec.DelayMin, &rec.DelayMax, &extra,
		&rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return ProviderRecord{}, fmt.Errorf("scan provider: %w", err)
	}
	rec.Enabled = &enabled
	rec.Headers = map[string]string{}
	rec.Models = []string{}
	rec.Extra = map[string]any{}
	unmarshalMaybe(headers, &rec.Headers)
	unmarshalMaybe(models, &rec.Models)
	unmarshalMaybe(extra, &rec.Extra)
	return rec, nil
}

func unmarshalMaybe(s string, v any) {
	if s != "" {
		_ = json.Unmarshal([]byte(s), v)
	}
}

func mustJSON(v any) string {
	if v == nil {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func enabledOrDefault(b *bool) bool {
	return b == nil || *b
}

type UsageEvent struct {
	TS               int64
	Provider         string
	Model            string
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CacheReadTokens  int
	CacheWriteTokens int
	Stream           bool
	Route            string
	Status           int
	LatencyMs        int64
	TTFBMs           int64
	TraceID          string
	Host             string
	UpstreamModel    string
	KeyID            int64
	KeyName          string
}

const usageFlushBatch = 64

func (db *DB) RecordUsage(e UsageEvent) {
	select {
	case db.usageCh <- e:
	default:
		db.insertUsage([]UsageEvent{e})
	}
}

func (db *DB) usageWriter() {
	defer db.wg.Done()
	buf := make([]UsageEvent, 0, usageFlushBatch)
	flush := func() {
		if len(buf) == 0 {
			return
		}
		db.insertUsage(buf)
		buf = buf[:0]
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case e := <-db.usageCh:
			buf = append(buf, e)
			if len(buf) >= usageFlushBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-db.done:
			for {
				select {
				case e := <-db.usageCh:
					buf = append(buf, e)
					continue
				default:
				}
				break
			}
			flush()
			return
		}
	}
}

func (db *DB) insertUsage(batch []UsageEvent) {
	type eventCost struct {
		input, output, cacheRead, cacheWrite, total int64
		priced                                      int
	}
	costs := make([]eventCost, len(batch))
	type priceKey struct{ provider, model string }
	prices := map[priceKey]ModelPrice{}
	for i, e := range batch {
		model := e.UpstreamModel
		if model == "" {
			model = e.Model
		}
		key := priceKey{e.Provider, model}
		p, ok := prices[key]
		if !ok {
			if found, exists, err := db.GetModelPrice(key.provider, key.model); err == nil && exists && found.Configured() {
				p = found
			}
			prices[key] = p
		}
		if !p.Configured() {
			continue
		}
		in, out, cr, cw, total := CalculateUsageCost(p, e.PromptTokens, e.CompletionTokens, e.CacheReadTokens, e.CacheWriteTokens)
		costs[i] = eventCost{input: in, output: out, cacheRead: cr, cacheWrite: cw, total: total, priced: 1}
	}
	tx, err := db.sql.Begin()
	if err != nil {
		return
	}
	stmt, err := tx.Prepare(`INSERT INTO usage_events
		(ts, provider, model, prompt_tokens, completion_tokens, total_tokens,
		 stream, route, status, latency_ms, ttfb_ms, trace_id, host, upstream_model,
		 key_id, key_name, cache_read_tokens, cache_write_tokens,
		 input_cost_nano, output_cost_nano, cache_read_cost_nano, cache_write_cost_nano,
		 total_cost_nano, priced)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tx.Rollback()
		return
	}
	defer stmt.Close()
	for i, e := range batch {
		stream := 0
		if e.Stream {
			stream = 1
		}
		c := costs[i]
		if _, err := stmt.Exec(e.TS, e.Provider, e.Model, e.PromptTokens,
			e.CompletionTokens, e.TotalTokens, stream, e.Route, e.Status,
			e.LatencyMs, e.TTFBMs, e.TraceID, e.Host, e.UpstreamModel,
			e.KeyID, e.KeyName, e.CacheReadTokens, e.CacheWriteTokens,
			c.input, c.output, c.cacheRead, c.cacheWrite, c.total, c.priced); err != nil {
			tx.Rollback()
			return
		}
	}
	tx.Commit()
}

type UsageSummary struct {
	Requests           int                 `json:"requests"`
	Failures           int                 `json:"failures"`
	PromptTokens       int                 `json:"prompt_tokens"`
	CompletionTokens   int                 `json:"completion_tokens"`
	TotalTokens        int                 `json:"total_tokens"`
	CacheReadTokens    int                 `json:"cache_read_tokens"`
	CacheWriteTokens   int                 `json:"cache_write_tokens"`
	InputCostNano      int64               `json:"input_cost_nano"`
	OutputCostNano     int64               `json:"output_cost_nano"`
	CacheReadCostNano  int64               `json:"cache_read_cost_nano"`
	CacheWriteCostNano int64               `json:"cache_write_cost_nano"`
	CostNano           int64               `json:"cost_nano"`
	UnpricedRequests   int                 `json:"unpriced_requests"`
	AvgLatencyMs       int64               `json:"avg_latency_ms"`
	AvgTTFBMs          int64               `json:"avg_ttfb_ms"`
	PerProvider        []UsageByProvider   `json:"per_provider"`
	PerModel           []UsageByModelTotal `json:"per_model"`
	PerDay             []UsageByDay        `json:"per_day"`
	PerHour            []UsageByHour       `json:"per_hour"`
}

type UsageByProvider struct {
	Provider         string `json:"provider"`
	Requests         int    `json:"requests"`
	Failures         int    `json:"failures"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	CostNano         int64  `json:"cost_nano"`
}

type UsageByModelTotal struct {
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	Requests         int    `json:"requests"`
	Failures         int    `json:"failures"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens"`
	CacheWriteTokens int    `json:"cache_write_tokens"`
	CostNano         int64  `json:"cost_nano"`
	UnpricedRequests int    `json:"unpriced_requests"`
}

func (db *DB) PruneUsage(maxAgeMilliseconds int64) (int64, error) {
	cutoff := time.Now().UnixMilli() - maxAgeMilliseconds
	res, err := db.sql.Exec("DELETE FROM usage_events WHERE ts < ?", cutoff)
	if err != nil {
		return 0, fmt.Errorf("prune usage: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("prune rows affected: %w", err)
	}
	return n, nil
}

type UsageByModel struct {
	Model       string `json:"model"`
	TotalTokens int    `json:"total_tokens"`
	Requests    int    `json:"requests"`
}

type UsageByDay struct {
	Day         string         `json:"day"`
	TotalTokens int            `json:"total_tokens"`
	Requests    int            `json:"requests"`
	Models      []UsageByModel `json:"models"`
}

type UsageByHour struct {
	Hour        int            `json:"hour"`
	TotalTokens int            `json:"total_tokens"`
	Requests    int            `json:"requests"`
	Models      []UsageByModel `json:"models"`
}

type UsageFilter struct {
	Provider string
	Model    string
	Host     string
	TraceID  string
	KeyID    int64
}

func usageWhere(from, to int64, f UsageFilter) (string, []any) {
	where := "WHERE ts >= ? AND ts < ?"
	args := []any{from, to}
	if f.Provider != "" {
		where += " AND provider = ?"
		args = append(args, f.Provider)
	}
	if f.Model != "" {
		where += " AND model = ?"
		args = append(args, f.Model)
	}
	if f.Host != "" {
		where += " AND host = ?"
		args = append(args, f.Host)
	}
	if f.TraceID != "" {
		where += " AND trace_id = ?"
		args = append(args, f.TraceID)
	}
	if f.KeyID > 0 {
		where += " AND key_id = ?"
		args = append(args, f.KeyID)
	}
	return where, args
}

func (db *DB) UsageSummary(from, to int64, f UsageFilter) (UsageSummary, error) {
	return db.usageSummary(from, to, f, false)
}

func (db *DB) UsageSummaryHourly(from, to int64, f UsageFilter) (UsageSummary, error) {
	return db.usageSummary(from, to, f, true)
}

func (db *DB) usageSummary(from, to int64, f UsageFilter, hourly bool) (UsageSummary, error) {
	s := UsageSummary{
		PerProvider: []UsageByProvider{},
		PerModel:    []UsageByModelTotal{},
		PerDay:      []UsageByDay{},
		PerHour:     []UsageByHour{},
	}
	where, args := usageWhere(from, to, f)
	err := db.sql.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(prompt_tokens), 0),
		       COALESCE(SUM(completion_tokens), 0),
		       COALESCE(SUM(total_tokens), 0),
		       COALESCE(SUM(status >= 400), 0),
		       COALESCE(SUM(cache_read_tokens), 0),
		       COALESCE(SUM(cache_write_tokens), 0),
		       COALESCE(SUM(input_cost_nano), 0),
		       COALESCE(SUM(output_cost_nano), 0),
		       COALESCE(SUM(cache_read_cost_nano), 0),
		       COALESCE(SUM(cache_write_cost_nano), 0),
		       COALESCE(SUM(total_cost_nano), 0),
		       COALESCE(SUM(CASE WHEN priced = 0 THEN 1 ELSE 0 END), 0),
		       CAST(COALESCE(AVG(latency_ms), 0) AS INTEGER),
		       CAST(COALESCE(AVG(CASE WHEN ttfb_ms > 0 THEN ttfb_ms END), 0) AS INTEGER)
		FROM usage_events `+where, args...).
		Scan(&s.Requests, &s.PromptTokens, &s.CompletionTokens,
			&s.TotalTokens, &s.Failures,
			&s.CacheReadTokens, &s.CacheWriteTokens,
			&s.InputCostNano, &s.OutputCostNano,
			&s.CacheReadCostNano, &s.CacheWriteCostNano,
			&s.CostNano, &s.UnpricedRequests,
			&s.AvgLatencyMs, &s.AvgTTFBMs)
	if err != nil {
		return s, fmt.Errorf("usage totals: %w", err)
	}

	rows, err := db.sql.Query(`
		SELECT provider, COUNT(*),
		       COALESCE(SUM(prompt_tokens), 0),
		       COALESCE(SUM(completion_tokens), 0),
		       COALESCE(SUM(total_tokens), 0),
		       COALESCE(SUM(status >= 400), 0),
		       COALESCE(SUM(cache_read_tokens), 0),
		       COALESCE(SUM(cache_write_tokens), 0),
		       COALESCE(SUM(total_cost_nano), 0)
		FROM usage_events `+where+`
		GROUP BY provider
		ORDER BY COALESCE(SUM(total_tokens), 0) DESC, provider`, args...)
	if err != nil {
		return s, fmt.Errorf("usage per provider: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var p UsageByProvider
		if err := rows.Scan(&p.Provider, &p.Requests, &p.PromptTokens,
			&p.CompletionTokens, &p.TotalTokens, &p.Failures,
			&p.CacheReadTokens, &p.CacheWriteTokens, &p.CostNano); err != nil {
			return s, fmt.Errorf("scan provider row: %w", err)
		}
		s.PerProvider = append(s.PerProvider, p)
	}
	if err := rows.Err(); err != nil {
		return s, fmt.Errorf("iterate provider rows: %w", err)
	}

	rows, err = db.sql.Query(`
		SELECT provider, model, COUNT(*),
		       COALESCE(SUM(prompt_tokens), 0),
		       COALESCE(SUM(completion_tokens), 0),
		       COALESCE(SUM(total_tokens), 0),
		       COALESCE(SUM(status >= 400), 0),
		       COALESCE(SUM(cache_read_tokens), 0),
		       COALESCE(SUM(cache_write_tokens), 0),
		       COALESCE(SUM(total_cost_nano), 0),
		       COALESCE(SUM(CASE WHEN priced = 0 THEN 1 ELSE 0 END), 0)
		FROM usage_events `+where+`
		GROUP BY provider, model
		ORDER BY COALESCE(SUM(total_tokens), 0) DESC, model, provider`, args...)
	if err != nil {
		return s, fmt.Errorf("usage per model: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m UsageByModelTotal
		if err := rows.Scan(&m.Provider, &m.Model, &m.Requests, &m.PromptTokens,
			&m.CompletionTokens, &m.TotalTokens, &m.Failures,
			&m.CacheReadTokens, &m.CacheWriteTokens, &m.CostNano,
			&m.UnpricedRequests); err != nil {
			return s, fmt.Errorf("scan model row: %w", err)
		}
		s.PerModel = append(s.PerModel, m)
	}
	if err := rows.Err(); err != nil {
		return s, fmt.Errorf("iterate model rows: %w", err)
	}

	rows, err = db.sql.Query(`
		SELECT date(ts / 1000, 'unixepoch', 'localtime') AS day,
		       model,
		       COALESCE(SUM(total_tokens), 0),
		       COUNT(*)
		FROM usage_events `+where+`
		GROUP BY day, model
		ORDER BY day, COALESCE(SUM(total_tokens), 0) DESC, model`, args...)
	if err != nil {
		return s, fmt.Errorf("usage per day: %w", err)
	}
	defer rows.Close()
	dayIdx := map[string]int{}
	for rows.Next() {
		var day, model string
		var tokens, requests int
		if err := rows.Scan(&day, &model, &tokens, &requests); err != nil {
			return s, fmt.Errorf("scan day row: %w", err)
		}
		i, ok := dayIdx[day]
		if !ok {
			i = len(s.PerDay)
			dayIdx[day] = i
			s.PerDay = append(s.PerDay, UsageByDay{Day: day, Models: []UsageByModel{}})
		}
		d := &s.PerDay[i]
		d.TotalTokens += tokens
		d.Requests += requests
		d.Models = append(d.Models, UsageByModel{Model: model, TotalTokens: tokens, Requests: requests})
	}
	if err := rows.Err(); err != nil {
		return s, fmt.Errorf("iterate day rows: %w", err)
	}

	if hourly {
		rows, err = db.sql.Query(`
			SELECT CAST(strftime('%H', ts / 1000, 'unixepoch', 'localtime') AS INTEGER) AS hour,
			       model,
			       COALESCE(SUM(total_tokens), 0),
			       COUNT(*)
			FROM usage_events `+where+`
			GROUP BY hour, model
			ORDER BY hour, COALESCE(SUM(total_tokens), 0) DESC, model`, args...)
		if err != nil {
			return s, fmt.Errorf("usage per hour: %w", err)
		}
		defer rows.Close()
		hourIdx := map[int]int{}
		for rows.Next() {
			var hour, tokens, requests int
			var model string
			if err := rows.Scan(&hour, &model, &tokens, &requests); err != nil {
				return s, fmt.Errorf("scan hour row: %w", err)
			}
			i, ok := hourIdx[hour]
			if !ok {
				i = len(s.PerHour)
				hourIdx[hour] = i
				s.PerHour = append(s.PerHour, UsageByHour{Hour: hour, Models: []UsageByModel{}})
			}
			h := &s.PerHour[i]
			h.TotalTokens += tokens
			h.Requests += requests
			h.Models = append(h.Models, UsageByModel{Model: model, TotalTokens: tokens, Requests: requests})
		}
		if err := rows.Err(); err != nil {
			return s, fmt.Errorf("iterate hour rows: %w", err)
		}
	}
	return s, nil
}

type UsageEventRow struct {
	ID                 int64  `json:"id"`
	TS                 int64  `json:"ts"`
	Provider           string `json:"provider"`
	Model              string `json:"model"`
	PromptTokens       int    `json:"prompt_tokens"`
	CompletionTokens   int    `json:"completion_tokens"`
	TotalTokens        int    `json:"total_tokens"`
	CacheReadTokens    int    `json:"cache_read_tokens"`
	CacheWriteTokens   int    `json:"cache_write_tokens"`
	InputCostNano      int64  `json:"input_cost_nano"`
	OutputCostNano     int64  `json:"output_cost_nano"`
	CacheReadCostNano  int64  `json:"cache_read_cost_nano"`
	CacheWriteCostNano int64  `json:"cache_write_cost_nano"`
	TotalCostNano      int64  `json:"total_cost_nano"`
	Priced             bool   `json:"priced"`
	Stream             bool   `json:"stream"`
	Route              string `json:"route"`
	Status             int    `json:"status"`
	LatencyMs          int64  `json:"latency_ms"`
	TTFBMs             int64  `json:"ttfb_ms"`
	TraceID            string `json:"trace_id"`
	Host               string `json:"host"`
	UpstreamModel      string `json:"upstream_model"`
	KeyID              int64  `json:"key_id"`
	KeyName            string `json:"key_name"`
}

type UsageEventsPage struct {
	Events []UsageEventRow `json:"events"`
	Total  int             `json:"total"`
	Offset int             `json:"offset"`
	Limit  int             `json:"limit"`
}

func (db *DB) UsageEvents(from, to int64, f UsageFilter, offset, limit int) (UsageEventsPage, error) {
	page := UsageEventsPage{
		Events: []UsageEventRow{},
		Offset: offset,
		Limit:  limit,
	}

	where, args := usageWhere(from, to, f)

	if err := db.sql.QueryRow(
		"SELECT COUNT(*) FROM usage_events "+where, args...).Scan(&page.Total); err != nil {
		return page, fmt.Errorf("usage count: %w", err)
	}

	rows, err := db.sql.Query(`
		SELECT id, ts, provider, model, prompt_tokens, completion_tokens,
		       total_tokens, stream, route, status, latency_ms, ttfb_ms, trace_id,
		       host, upstream_model, key_id, key_name,
		       cache_read_tokens, cache_write_tokens,
		       input_cost_nano, output_cost_nano, cache_read_cost_nano,
		       cache_write_cost_nano, total_cost_nano, priced
		FROM usage_events `+where+`
		ORDER BY id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return page, fmt.Errorf("usage events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e UsageEventRow
		var stream, priced int
		if err := rows.Scan(&e.ID, &e.TS, &e.Provider, &e.Model, &e.PromptTokens,
			&e.CompletionTokens, &e.TotalTokens, &stream, &e.Route, &e.Status,
			&e.LatencyMs, &e.TTFBMs, &e.TraceID, &e.Host, &e.UpstreamModel,
			&e.KeyID, &e.KeyName, &e.CacheReadTokens, &e.CacheWriteTokens,
			&e.InputCostNano, &e.OutputCostNano, &e.CacheReadCostNano,
			&e.CacheWriteCostNano, &e.TotalCostNano, &priced); err != nil {
			return page, fmt.Errorf("scan usage event: %w", err)
		}
		e.Stream = stream != 0
		e.Priced = priced != 0
		page.Events = append(page.Events, e)
	}
	if err := rows.Err(); err != nil {
		return page, fmt.Errorf("iterate usage events: %w", err)
	}
	return page, nil
}
