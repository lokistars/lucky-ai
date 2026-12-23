package server

import (
	"net/http"
	"sort"
)

type modelEntry struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

type modelList struct {
	Object string       `json:"object"`
	Data   []modelEntry `json:"data"`
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	key := apiKeyOf(r)
	s.providersMu.RLock()
	providers := s.providers
	aliases := s.aliases
	s.providersMu.RUnlock()

	data := make([]modelEntry, 0, len(providers)+len(aliases))
	seen := make(map[string]bool)
	live := make(map[string]bool, len(providers))
	for _, p := range providers {
		live[p.Name()] = true
		for _, m := range p.Models() {
			if seen[m] || !key.allows(m) {
				continue
			}
			seen[m] = true
			data = append(data, modelEntry{ID: m, Object: "model", Created: s.created, OwnedBy: p.Name()})
		}
	}
	names := make([]string, 0, len(aliases))
	for name := range aliases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		tgt := aliases[name]
		if seen[name] || !live[tgt.Provider] || !key.allows(name) {
			continue
		}
		seen[name] = true
		data = append(data, modelEntry{ID: name, Object: "model", Created: s.created, OwnedBy: tgt.Provider})
	}
	writeJSON(w, http.StatusOK, modelList{Object: "list", Data: data})
}
