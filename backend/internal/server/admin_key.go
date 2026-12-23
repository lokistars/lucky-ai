package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func decodeKeyBody(w http.ResponseWriter, r *http.Request) (name string, models []string, enabled *bool, ok bool) {
	var in struct {
		Name    string   `json:"name"`
		Models  []string `json:"models"`
		Enabled *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return "", nil, nil, false
	}
	name = strings.TrimSpace(in.Name)
	if len(name) > 128 {
		writeError(w, http.StatusUnprocessableEntity, "invalid_key", "key name is too long (max 128 characters)")
		return "", nil, nil, false
	}
	seen := map[string]bool{}
	models = []string{}
	for _, m := range in.Models {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if len(m) > 128 {
			writeError(w, http.StatusUnprocessableEntity, "invalid_key", "model name is too long (max 128 characters)")
			return "", nil, nil, false
		}
		if seen[m] {
			continue
		}
		seen[m] = true
		models = append(models, m)
	}
	return name, models, in.Enabled, true
}

func (s *Server) handleAdminListKeys(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	keys, err := s.store.ListAPIKeys()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

func (s *Server) handleAdminCreateKey(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	name, models, enabledIn, ok := decodeKeyBody(w, r)
	if !ok {
		return
	}
	enabled := true
	if enabledIn != nil {
		enabled = *enabledIn
	}
	rec := store.APIKeyRecord{Name: name, Enabled: enabled, Models: models}
	var saved store.APIKeyRecord
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		rec.Key = "sk-" + randomHex(16)
		saved, err = s.store.CreateAPIKey(rec)
		if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
			break
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if err := s.reloadKeys(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "saved but not applied: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleAdminUpdateKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	existing, err := s.store.GetAPIKey(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "key_not_found", err.Error())
		return
	}
	name, models, enabledIn, ok := decodeKeyBody(w, r)
	if !ok {
		return
	}
	existing.Name = name
	existing.Models = models
	if enabledIn != nil {
		existing.Enabled = *enabledIn
	}
	saved, err := s.store.UpdateAPIKey(id, existing)
	if err != nil {
		writeError(w, http.StatusNotFound, "key_not_found", err.Error())
		return
	}
	if err := s.reloadKeys(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "saved but not applied: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleAdminDeleteKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	if err := s.store.DeleteAPIKey(id); err != nil {
		writeError(w, http.StatusNotFound, "key_not_found", err.Error())
		return
	}
	if err := s.reloadKeys(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "deleted but not applied: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
