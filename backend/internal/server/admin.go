package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/provider"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

type providerView struct {
	store.ProviderRecord
	HasAPIKey bool `json:"has_api_key"`
}

func viewOf(rec store.ProviderRecord) providerView {
	has := rec.APIKey != ""
	rec.APIKey = ""
	return providerView{
		ProviderRecord: rec,
		HasAPIKey:      has,
	}
}

func (s *Server) handleAdminProviderTypes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"types": provider.RegisteredTypes()})
}

func (s *Server) handleAdminGateway(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"allow_anonymous": s.cfg.Server.AllowAnonymous,
		"base_url":        gatewayBaseURL(r, s.cfg.Server.Listen),
	})
}

func (s *Server) handleAdminUsageSummary(w http.ResponseWriter, r *http.Request) {
	from, to, ok := s.usageRange(w, r)
	if !ok {
		return
	}
	bucket := r.URL.Query().Get("bucket")
	if bucket != "" && bucket != "day" && bucket != "hour" {
		writeError(w, http.StatusBadRequest, "invalid_bucket", "bucket must be day or hour")
		return
	}
	var (
		sum store.UsageSummary
		err error
	)
	if bucket == "hour" {
		sum, err = s.store.UsageSummaryHourly(from, to, usageFilter(r))
	} else {
		sum, err = s.store.UsageSummary(from, to, usageFilter(r))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "usage_query_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) handleAdminUsageEvents(w http.ResponseWriter, r *http.Request) {
	from, to, ok := s.usageRange(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	limit := 20
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 100 {
			limit = n
		}
	}
	offset := 0
	if v := q.Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}
	page, err := s.store.UsageEvents(from, to, usageFilter(r), offset, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "usage_query_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func usageFilter(r *http.Request) store.UsageFilter {
	q := r.URL.Query()
	f := store.UsageFilter{
		Provider: strings.TrimSpace(q.Get("provider")),
		Model:    strings.TrimSpace(q.Get("model")),
		Host:     strings.TrimSpace(q.Get("host")),
		TraceID:  strings.TrimSpace(q.Get("trace_id")),
	}
	if v := strings.TrimSpace(q.Get("key_id")); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
			f.KeyID = id
		}
	}
	return f
}

const usageMaxRangeDays = 366

func (s *Server) usageRange(w http.ResponseWriter, r *http.Request) (from, to int64, ok bool) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "no_store",
			"usage statistics require the settings store")
		return 0, 0, false
	}
	q := r.URL.Query()

	if fs, ts := q.Get("from"), q.Get("to"); fs != "" || ts != "" {
		f, err1 := strconv.ParseInt(fs, 10, 64)
		t, err2 := strconv.ParseInt(ts, 10, 64)
		if err1 != nil || err2 != nil {
			writeError(w, http.StatusBadRequest, "invalid_range", "from/to must be unix milliseconds")
			return 0, 0, false
		}
		if f >= t {
			writeError(w, http.StatusBadRequest, "invalid_range", "from must be earlier than to")
			return 0, 0, false
		}
		if t-f > usageMaxRangeDays*24*3600*1000 {
			writeError(w, http.StatusBadRequest, "invalid_range",
				fmt.Sprintf("range must be at most %d days", usageMaxRangeDays))
			return 0, 0, false
		}
		return f, t, true
	}

	days := 7
	if v := q.Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && (n == 1 || n == 7 || n == 30) {
			days = n
		}
	}
	now := time.Now()
	from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -(days - 1)).UnixMilli()
	to = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, 1).UnixMilli()
	return from, to, true
}

func gatewayBaseURL(r *http.Request, listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		host, port = listen, ""
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host, _, err = net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
	}
	if port == "" {
		port = "80"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

type adminFetchModelsRequest struct {
	Type       string `json:"type"`
	BaseURL    string `json:"base_url"`
	APIKey     string `json:"api_key"`
	AuthHeader string `json:"auth_header"`
	ProviderID int64  `json:"provider_id"`
}

func (s *Server) handleAdminFetchModels(w http.ResponseWriter, r *http.Request) {
	var body adminFetchModelsRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	body.Type = strings.TrimSpace(body.Type)
	if body.Type == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "type is required")
		return
	}

	apiKey := body.APIKey
	if apiKey == "" && body.ProviderID > 0 && s.store != nil {
		if rec, err := s.store.GetProvider(body.ProviderID); err == nil {
			apiKey = rec.APIKey
		}
	}

	p, err := provider.New(config.Provider{
		Name:       "model-probe",
		Type:       body.Type,
		BaseURL:    body.BaseURL,
		APIKey:     apiKey,
		AuthHeader: body.AuthHeader,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_provider", err.Error())
		return
	}
	lister, ok := p.(provider.ModelLister)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "unsupported",
			fmt.Sprintf("type %q does not support model enumeration", body.Type))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	models, err := lister.ListModels(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (s *Server) handleAdminListProviders(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	recs, err := s.store.ListProviders()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	views := make([]providerView, 0, len(recs))
	for _, rec := range recs {
		views = append(views, viewOf(rec))
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": views})
}

func (s *Server) handleAdminCreateProvider(w http.ResponseWriter, r *http.Request) {
	rec, err := decodeProviderBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if msg := validateProviderRecord(rec); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "invalid_provider", msg)
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	if err := s.dryRun(rec, 0); err != nil {
		writeDryRunError(w, err)
		return
	}
	saved, err := s.store.CreateProvider(rec)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "duplicate_provider", "provider name "+rec.Name+" already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if err := s.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "saved but not applied: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, viewOf(saved))
}

func (s *Server) handleAdminUpdateProvider(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	rec, err := decodeProviderBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if msg := validateProviderRecord(rec); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "invalid_provider", msg)
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	old, err := s.store.GetProvider(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "provider_not_found", err.Error())
		return
	}
	if rec.APIKey == "" {
		rec.APIKey = old.APIKey
	}
	if rec.Headers == nil {
		rec.Headers = old.Headers
	}
	if rec.Models == nil {
		rec.Models = old.Models
	}
	if rec.Extra == nil {
		rec.Extra = old.Extra
	}
	if err := s.dryRun(rec, id); err != nil {
		writeDryRunError(w, err)
		return
	}
	saved, err := s.store.UpdateProvider(id, rec)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "duplicate_provider", "provider name "+rec.Name+" already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if err := s.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "saved but not applied: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, viewOf(saved))
}

func (s *Server) handleAdminDeleteProvider(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	if err := s.store.DeleteProvider(id); err != nil {
		writeError(w, http.StatusNotFound, "provider_not_found", err.Error())
		return
	}
	if err := s.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "deleted but not applied: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dryRun(rec store.ProviderRecord, id int64) error {
	recs, err := s.store.ListProviders()
	if err != nil {
		return err
	}
	cfgs := make([]config.Provider, 0, len(recs)+1)
	for _, r := range recs {
		if r.ID == id {
			continue
		}
		cfgs = append(cfgs, r.ToConfig())
	}
	cfgs = append(cfgs, rec.ToConfig())
	_, err = buildProviders(cfgs)
	return err
}

func writeDryRunError(w http.ResponseWriter, err error) {
	if strings.Contains(err.Error(), "duplicate provider name") {
		writeError(w, http.StatusConflict, "duplicate_provider", err.Error())
		return
	}
	writeError(w, http.StatusUnprocessableEntity, "invalid_provider", err.Error())
}

func validateProviderRecord(rec store.ProviderRecord) string {
	if rec.Name == "" {
		return "name is required"
	}
	if rec.Type == "" {
		return "type is required"
	}
	known := false
	for _, t := range provider.RegisteredTypes() {
		if t == rec.Type {
			known = true
			break
		}
	}
	if !known {
		return "unknown provider type " + rec.Type + " (registered: " + strings.Join(provider.RegisteredTypes(), ", ") + ")"
	}
	if len(rec.Models) == 0 && rec.DefaultModel == "" {
		return "provider must declare models or a default_model"
	}
	return ""
}

func decodeProviderBody(w http.ResponseWriter, r *http.Request) (store.ProviderRecord, error) {
	var rec store.ProviderRecord
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rec); err != nil {
		return rec, errors.New("bad JSON body: " + err.Error())
	}
	return rec, nil
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_id", "provider id must be a positive integer")
		return 0, false
	}
	return id, true
}
