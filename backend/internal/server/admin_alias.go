package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/lokistars/lucky-ai/backend/internal/store"
)

var aliasNameRE = regexp.MustCompile(`^[A-Za-z0-9._\-:/]+$`)

type aliasView struct {
	store.AliasRecord
	Resolved bool `json:"resolved"`
}

func (s *Server) listAliases() ([]aliasView, error) {
	aliases, err := s.store.ListAliases()
	if err != nil {
		return nil, err
	}
	providers, err := s.store.ListProviders()
	if err != nil {
		return nil, err
	}
	modelOf := map[string][]string{}
	for _, p := range providers {
		modelOf[p.Name] = p.Models
	}
	out := make([]aliasView, 0, len(aliases))
	for _, a := range aliases {
		v := aliasView{AliasRecord: a}
		if models, ok := modelOf[a.Provider]; ok {
			for _, m := range models {
				if m == a.Model {
					v.Resolved = true
					break
				}
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) handleAdminListAliases(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	out, err := s.listAliases()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) validateAliasTarget(alias, providerName, model string) string {
	if alias == "" {
		return "别名不能为空"
	}
	if len(alias) > 128 {
		return "别名过长（最多 128 字符）"
	}
	if !aliasNameRE.MatchString(alias) {
		return "别名只能包含字母、数字、点、下划线、连字符、冒号和斜杠"
	}
	if providerName == "" || model == "" {
		return "目标供应商与模型不能为空"
	}
	providers, err := s.store.ListProviders()
	if err != nil {
		return "读取供应商失败：" + err.Error()
	}
	for _, p := range providers {
		if p.Name != providerName {
			continue
		}
		for _, m := range p.Models {
			if m == model {
				return ""
			}
		}
		return "供应商 " + providerName + " 的模型列表中不存在 " + model
	}
	return "供应商 " + providerName + " 不存在"
}

func decodeAliasBody(w http.ResponseWriter, r *http.Request) (store.AliasRecord, bool) {
	var in struct {
		Alias    string `json:"alias"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Enabled  *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return store.AliasRecord{}, false
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	return store.AliasRecord{
		Alias:    strings.TrimSpace(in.Alias),
		Provider: strings.TrimSpace(in.Provider),
		Model:    strings.TrimSpace(in.Model),
		Enabled:  enabled,
	}, true
}

func (s *Server) handleAdminCreateAlias(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	in, ok := decodeAliasBody(w, r)
	if !ok {
		return
	}
	if msg := s.validateAliasTarget(in.Alias, in.Provider, in.Model); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "invalid_alias", msg)
		return
	}
	saved, err := s.store.CreateAlias(in)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "duplicate_alias", "别名 "+in.Alias+" 已存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if err := s.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "saved but not applied: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, aliasView{AliasRecord: saved, Resolved: true})
}

func (s *Server) handleAdminUpdateAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	in, ok := decodeAliasBody(w, r)
	if !ok {
		return
	}
	if msg := s.validateAliasTarget(in.Alias, in.Provider, in.Model); msg != "" {
		writeError(w, http.StatusUnprocessableEntity, "invalid_alias", msg)
		return
	}
	saved, err := s.store.UpdateAlias(id, in)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "duplicate_alias", "别名 "+in.Alias+" 已存在")
			return
		}
		writeError(w, http.StatusNotFound, "alias_not_found", err.Error())
		return
	}
	if err := s.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "saved but not applied: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, aliasView{AliasRecord: saved, Resolved: true})
}

func (s *Server) handleAdminDeleteAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	if err := s.store.DeleteAlias(id); err != nil {
		writeError(w, http.StatusNotFound, "alias_not_found", err.Error())
		return
	}
	if err := s.Reload(); err != nil {
		writeError(w, http.StatusInternalServerError, "reload_error", "deleted but not applied: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
