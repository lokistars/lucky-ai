package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

const (
	minUsageRetentionDays = 1
	maxUsageRetentionDays = 3650
)

type adminSettings struct {
	UsageRetentionDays int `json:"usage_retention_days"`
}

func (s *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, adminSettings{UsageRetentionDays: s.usageRetentionDays()})
}

func (s *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	var body adminSettings
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "bad JSON body: "+err.Error())
		return
	}
	if body.UsageRetentionDays < minUsageRetentionDays || body.UsageRetentionDays > maxUsageRetentionDays {
		writeError(w, http.StatusUnprocessableEntity, "invalid_settings",
			fmt.Sprintf("usage_retention_days must be between %d and %d", minUsageRetentionDays, maxUsageRetentionDays))
		return
	}
	if err := s.store.SetSetting(usageRetentionSettingKey, strconv.Itoa(body.UsageRetentionDays)); err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	pruned := s.pruneUsage()
	writeJSON(w, http.StatusOK, map[string]any{
		"usage_retention_days": body.UsageRetentionDays,
		"pruned":               pruned,
	})
}
