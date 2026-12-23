package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/lokistars/lucky-ai/backend/internal/store"
)

type apiKeyAuth struct {
	ID     int64
	Name   string
	Models map[string]struct{}
}

func (k apiKeyAuth) allows(model string) bool {
	if len(k.Models) == 0 {
		return true
	}
	_, ok := k.Models[model]
	return ok
}

type apiKeyCtxKey struct{}

func withAPIKey(ctx context.Context, k apiKeyAuth) context.Context {
	return context.WithValue(ctx, apiKeyCtxKey{}, k)
}

func apiKeyFrom(ctx context.Context) (apiKeyAuth, bool) {
	k, ok := ctx.Value(apiKeyCtxKey{}).(apiKeyAuth)
	return k, ok
}

func apiKeyOf(r *http.Request) apiKeyAuth {
	if k, ok := apiKeyFrom(r.Context()); ok {
		return k
	}
	return apiKeyAuth{}
}

func ensureInitialAPIKey(st *store.DB) error {
	n, err := st.CountAPIKeys()
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	key, err := st.GetSetting("gateway_api_key")
	if err != nil {
		return fmt.Errorf("read legacy gateway api_key: %w", err)
	}
	migrated := key != ""
	if key == "" {
		key = "sk-" + randomHex(16)
	}
	rec, err := st.CreateAPIKey(store.APIKeyRecord{
		Name:    "default",
		Key:     key,
		Enabled: true,
		Models:  []string{},
	})
	if err != nil {
		return fmt.Errorf("seed default api key: %w", err)
	}
	if migrated {
		slog.Info("migrated legacy gateway api_key into api_keys", "id", rec.ID, "name", rec.Name)
	} else {
		slog.Info("generated default gateway api_key (persisted in the api_keys table)", "api_key", rec.Key)
	}
	return nil
}

func (s *Server) reloadKeys() error {
	if s.store == nil {
		return nil
	}
	recs, err := s.store.ListAPIKeys()
	if err != nil {
		return err
	}
	index := make(map[string]apiKeyAuth, len(recs))
	for _, rec := range recs {
		if !rec.Enabled || rec.Key == "" {
			continue
		}
		var models map[string]struct{}
		if len(rec.Models) > 0 {
			models = make(map[string]struct{}, len(rec.Models))
			for _, m := range rec.Models {
				models[m] = struct{}{}
			}
		}
		index[rec.Key] = apiKeyAuth{ID: rec.ID, Name: rec.Name, Models: models}
	}
	s.keysMu.Lock()
	s.keys = index
	s.keysMu.Unlock()
	return nil
}

func (s *Server) lookupAPIKey(value string) (apiKeyAuth, bool) {
	if value == "" {
		return apiKeyAuth{}, false
	}
	s.keysMu.RLock()
	defer s.keysMu.RUnlock()
	k, ok := s.keys[value]
	return k, ok
}
