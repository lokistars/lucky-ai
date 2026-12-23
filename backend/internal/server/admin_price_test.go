package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAdminModelPrices(t *testing.T) {
	_, do := adminEnv(t, "k", true)

	body := `{"provider":"p","model":"m","input_price":"0.000002","output_price":"0.000008","cache_read_price":"","cache_write_price":"0.00001"}`
	w := do(http.MethodPut, "/admin/model-prices", body)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body %s", w.Code, w.Body.String())
	}
	var saved modelPriceView
	if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Provider != "p" || saved.Model != "m" || saved.InputPrice != "0.000002" ||
		saved.OutputPrice != "0.000008" || saved.CacheReadPrice != "" || saved.CacheWritePrice != "0.00001" {
		t.Fatalf("saved = %+v", saved)
	}

	w = do(http.MethodGet, "/admin/model-prices", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body %s", w.Code, w.Body.String())
	}
	var list []modelPriceView
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != saved {
		t.Fatalf("list = %+v, want [%+v]", list, saved)
	}

	w = do(http.MethodPut, "/admin/model-prices",
		`{"provider":"p","model":"m","input_price":"-0.1","output_price":"","cache_read_price":"","cache_write_price":""}`)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "invalid_price") {
		t.Fatalf("invalid price = %d %s", w.Code, w.Body.String())
	}

	w = do(http.MethodPut, "/admin/model-prices",
		`{"provider":"p","model":"m","input_price":"","output_price":"","cache_read_price":"","cache_write_price":""}`)
	if w.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body %s", w.Code, w.Body.String())
	}
	w = do(http.MethodGet, "/admin/model-prices", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET after clear = %d", w.Code)
	}
	list = nil
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("list after clear = %+v, want empty", list)
	}
}
