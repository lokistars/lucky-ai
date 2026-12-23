package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/lokistars/lucky-ai/backend/internal/store"
)

type modelPriceView struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	InputPrice      string `json:"input_price"`
	OutputPrice     string `json:"output_price"`
	CacheReadPrice  string `json:"cache_read_price"`
	CacheWritePrice string `json:"cache_write_price"`
}

func priceViewOf(p store.ModelPrice) modelPriceView {
	return modelPriceView{
		Provider:        p.Provider,
		Model:           p.Model,
		InputPrice:      store.FormatPriceNano(p.InputPriceNano),
		OutputPrice:     store.FormatPriceNano(p.OutputPriceNano),
		CacheReadPrice:  store.FormatPriceNano(p.CacheReadPriceNano),
		CacheWritePrice: store.FormatPriceNano(p.CacheWritePriceNano),
	}
}

func (s *Server) handleAdminListModelPrices(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	prices, err := s.store.ListModelPrices()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	out := make([]modelPriceView, 0, len(prices))
	for _, p := range prices {
		out = append(out, priceViewOf(p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAdminSetModelPrice(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusNotImplemented, "no_store", "no settings store attached")
		return
	}
	var body struct {
		Provider        string `json:"provider"`
		Model           string `json:"model"`
		InputPrice      string `json:"input_price"`
		OutputPrice     string `json:"output_price"`
		CacheReadPrice  string `json:"cache_read_price"`
		CacheWritePrice string `json:"cache_write_price"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "bad JSON body: "+err.Error())
		return
	}
	provider := strings.TrimSpace(body.Provider)
	model := strings.TrimSpace(body.Model)
	if provider == "" || model == "" {
		writeError(w, http.StatusUnprocessableEntity, "invalid_model_price", "provider and model are required")
		return
	}
	parse := func(field, raw string) (*int64, bool) {
		v, err := store.ParsePriceNano(raw)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_price", field+": "+err.Error())
			return nil, false
		}
		return v, true
	}
	inputPrice, ok := parse("input_price", body.InputPrice)
	if !ok {
		return
	}
	outputPrice, ok := parse("output_price", body.OutputPrice)
	if !ok {
		return
	}
	cacheReadPrice, ok := parse("cache_read_price", body.CacheReadPrice)
	if !ok {
		return
	}
	cacheWritePrice, ok := parse("cache_write_price", body.CacheWritePrice)
	if !ok {
		return
	}
	in := store.ModelPrice{
		Provider:            provider,
		Model:               model,
		InputPriceNano:      inputPrice,
		OutputPriceNano:     outputPrice,
		CacheReadPriceNano:  cacheReadPrice,
		CacheWritePriceNano: cacheWritePrice,
	}
	if err := s.store.SetModelPrice(in); err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	saved, exists, err := s.store.GetModelPrice(provider, model)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if !exists {
		saved = store.ModelPrice{Provider: provider, Model: model}
	}
	writeJSON(w, http.StatusOK, priceViewOf(saved))
}
