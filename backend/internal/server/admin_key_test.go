package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func listModelsWithKey(t *testing.T, h http.Handler, key string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAdminKeyLifecycleAndModelAllowList(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	if w := do(http.MethodPost, "/admin/providers", `{"name":"p","type":"mock","models":["m1","m2"]}`); w.Code != http.StatusCreated {
		t.Fatalf("create provider: %d %s", w.Code, w.Body.String())
	}
	h := s.Handler()

	w := do(http.MethodPost, "/admin/keys", `{"name":"k1","models":["m1"]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", w.Code, w.Body.String())
	}
	var created store.APIKeyRecord
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(created.Key, "sk-") || len(created.Key) != len("sk-")+32 {
		t.Fatalf("generated key = %q, want sk- + 32 chars", created.Key)
	}
	if len(created.Models) != 1 || created.Models[0] != "m1" || !created.Enabled {
		t.Fatalf("created key = %+v", created)
	}

	w = do(http.MethodGet, "/admin/keys", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), created.Key) {
		t.Fatalf("list keys: %d %s", w.Code, w.Body.String())
	}

	w = listModelsWithKey(t, h, created.Key)
	if w.Code != http.StatusOK {
		t.Fatalf("models: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"m1"`) || strings.Contains(w.Body.String(), `"m2"`) {
		t.Fatalf("models = %s, want only m1", w.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"m2","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+created.Key)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "model_not_allowed") {
		t.Fatalf("disallowed model: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"m1","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+created.Key)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("allowed model: %d %s", w.Code, w.Body.String())
	}

	w = do(http.MethodPut, fmt.Sprintf("/admin/keys/%d", created.ID), `{"name":"k1","models":["m2"],"enabled":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("update key: %d %s", w.Code, w.Body.String())
	}
	w = listModelsWithKey(t, h, created.Key)
	if strings.Contains(w.Body.String(), `"m1"`) || !strings.Contains(w.Body.String(), `"m2"`) {
		t.Fatalf("models after update = %s, want only m2", w.Body.String())
	}

	w = do(http.MethodPut, fmt.Sprintf("/admin/keys/%d", created.ID), `{"name":"k1","models":["m2"],"enabled":false}`)
	if w.Code != http.StatusOK {
		t.Fatalf("disable key: %d %s", w.Code, w.Body.String())
	}
	if w := listModelsWithKey(t, h, created.Key); w.Code != http.StatusUnauthorized {
		t.Fatalf("disabled key models status = %d, want 401", w.Code)
	}

	w = do(http.MethodPost, "/admin/keys", `{"name":"all","models":[]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create all-models key: %d %s", w.Code, w.Body.String())
	}
	var allKey store.APIKeyRecord
	if err := json.Unmarshal(w.Body.Bytes(), &allKey); err != nil {
		t.Fatal(err)
	}
	w = listModelsWithKey(t, h, allKey.Key)
	if !strings.Contains(w.Body.String(), `"m1"`) || !strings.Contains(w.Body.String(), `"m2"`) {
		t.Fatalf("all-models key models = %s, want m1 and m2", w.Body.String())
	}

	for _, id := range []int64{created.ID, allKey.ID} {
		if w := do(http.MethodDelete, fmt.Sprintf("/admin/keys/%d", id), ""); w.Code != http.StatusNoContent {
			t.Fatalf("delete key %d: %d %s", id, w.Code, w.Body.String())
		}
	}
	if w := listModelsWithKey(t, h, allKey.Key); w.Code != http.StatusUnauthorized {
		t.Fatalf("deleted key status = %d, want 401", w.Code)
	}
}

func TestAdminUsageFilterByKey(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	now := time.Now().UnixMilli()
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", Model: "m", KeyID: 1, KeyName: "alpha", TotalTokens: 10, Status: 200})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "a", Model: "m", KeyID: 2, KeyName: "beta", TotalTokens: 20, Status: 200})
	s.store.RecordUsage(store.UsageEvent{TS: now, Provider: "b", Model: "m2", TotalTokens: 30, Status: 200})

	from, to := fmt.Sprintf("%d", now-1000), fmt.Sprintf("%d", now+1000)
	deadline := time.Now().Add(2 * time.Second)
	for {
		w := do(http.MethodGet, "/admin/usage/events?from="+from+"&to="+to+"&key_id=2", "")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", w.Code, w.Body.String())
		}
		var page store.UsageEventsPage
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.Total == 1 {
			if page.Events[0].KeyID != 2 || page.Events[0].KeyName != "beta" {
				t.Fatalf("filtered event = %+v, want key 2/beta", page.Events[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("events did not settle (total %d)", page.Total)
		}
		time.Sleep(10 * time.Millisecond)
	}

	w := do(http.MethodGet, "/admin/usage/summary?from="+from+"&to="+to+"&key_id=1", "")
	if w.Code != http.StatusOK {
		t.Fatalf("summary status = %d", w.Code)
	}
	var sum store.UsageSummary
	if err := json.Unmarshal(w.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if sum.Requests != 1 || sum.TotalTokens != 10 {
		t.Fatalf("key_id=1 summary = %+v, want 1 request / 10 tokens", sum)
	}
}
