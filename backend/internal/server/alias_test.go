package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestReplaceModelField(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		newModel string
		want     string
	}{
		{
			name:     "plain",
			body:     `{"model":"old","messages":[{"role":"user","content":"hi"}],"temperature":0.7}`,
			newModel: "new-model",
			want:     `{"model":"new-model","messages":[{"role":"user","content":"hi"}],"temperature":0.7}`,
		},
		{
			name:     "whitespace and field order preserved",
			body:     "{\n  \"temperature\": 0.7,\n  \"model\" : \"old\"\n}",
			newModel: "m2",
			want:     "{\n  \"temperature\": 0.7,\n  \"model\" : \"m2\"\n}",
		},
		{
			name:     "nested model key untouched",
			body:     `{"model":"old","tools":[{"function":{"name":"f","parameters":{"model":"nested"}}}]}`,
			newModel: "top",
			want:     `{"model":"top","tools":[{"function":{"name":"f","parameters":{"model":"nested"}}}]}`,
		},
		{
			name:     "model before a nested object value",
			body:     `{"model":"old","metadata":{"k":"v","model":"deep"}}`,
			newModel: "x",
			want:     `{"model":"x","metadata":{"k":"v","model":"deep"}}`,
		},
		{
			name:     "escaped content elsewhere does not derail the scan",
			body:     `{"model":"old","content":"quote \" and slash \\ and , } {"}`,
			newModel: "y",
			want:     `{"model":"y","content":"quote \" and slash \\ and , } {"}`,
		},
		{
			name:     "value already equal returns the same slice",
			body:     `{"model":"same","messages":[]}`,
			newModel: "same",
			want:     `{"model":"same","messages":[]}`,
		},
		{
			name:     "model not first",
			body:     `{"messages":[{"role":"user"}],"model":"old"}`,
			newModel: "z",
			want:     `{"messages":[{"role":"user"}],"model":"z"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(replaceModelField([]byte(tc.body), tc.newModel))
			if got != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestReplaceModelFieldSameSlice(t *testing.T) {
	body := []byte(`{"model":"m","messages":[]}`)
	if got := replaceModelField(body, "m"); string(got) != string(body) {
		t.Fatal("same-value body was rewritten")
	}
}

func TestReplaceModelFieldNonString(t *testing.T) {
	body := []byte(`{"model":123,"messages":[]}`)
	if got := string(replaceModelField(body, "m")); got != string(body) {
		t.Fatalf("non-string model value was touched: %s", got)
	}
}

func TestRealModelWinsOverAlias(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	if res := do(http.MethodPost, "/admin/providers", `{"name":"a","type":"mock","models":["m","only-a"]}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/providers", `{"name":"b","type":"mock","models":["other"]}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"m","provider":"b","model":"other"}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if p, real, ok := s.resolve("m"); !ok || p.Name() != "a" || real != "m" {
		t.Fatalf("resolve(m) = %v/%q/%v, want a/m/true (real model wins over alias)", p, real, ok)
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"free","provider":"b","model":"other"}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if p, real, ok := s.resolve("free"); !ok || p.Name() != "b" || real != "other" {
		t.Fatalf("resolve(free) = %v/%q/%v, want b/other/true", p, real, ok)
	}
}

func TestAliasRoutesToRealModel(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	res := do(http.MethodPost, "/admin/providers", `{"name":"up","type":"mock","models":["real-m"]}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create provider: %d %s", res.Code, res.Body.String())
	}
	res = do(http.MethodPost, "/admin/aliases", `{"alias":"nice-name","provider":"up","model":"real-m"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create alias: %d %s", res.Code, res.Body.String())
	}

	if p, real, ok := s.resolve("nice-name"); !ok || p.Name() != "up" || real != "real-m" {
		t.Fatalf("resolve(nice-name) = %v/%q/%v, want up/real-m/true", p, real, ok)
	}
	if p, real, ok := s.resolve("real-m"); !ok || p.Name() != "up" || real != "real-m" {
		t.Fatalf("resolve(real-m) = %v/%q/%v, want up/real-m/true", p, real, ok)
	}

	w := do(http.MethodPost, "/v1/chat/completions", `{"model":"nice-name","messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("chat via alias: %d %s", w.Code, w.Body.String())
	}
}

func TestModelsListIncludesAliases(t *testing.T) {
	_, do := adminEnv(t, "k", true)
	if res := do(http.MethodPost, "/admin/providers", `{"name":"a","type":"mock","models":["m1"]}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"nice","provider":"a","model":"m1"}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"off-alias","provider":"a","model":"m1","enabled":false}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}

	var list modelList
	res := do(http.MethodGet, "/v1/models", "")
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, e := range list.Data {
		ids[e.ID] = e.OwnedBy
	}
	if ids["m1"] != "a" {
		t.Fatalf("real model m1 = %+v, want owned_by a", ids)
	}
	if ids["nice"] != "a" {
		t.Fatalf("alias nice = %+v, want owned_by a", ids)
	}
	if _, ok := ids["off-alias"]; ok {
		t.Fatal("disabled alias leaked into /v1/models")
	}

	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"m1","provider":"a","model":"m1"}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	res = do(http.MethodGet, "/v1/models", "")
	var list2 modelList
	if err := json.Unmarshal(res.Body.Bytes(), &list2); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range list2.Data {
		if e.ID == "m1" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("m1 appears %d times, want once (real name shadows alias)", n)
	}
}

func TestAliasStaleTargetFallsThrough(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	if res := do(http.MethodPost, "/admin/providers", `{"name":"up","type":"mock","models":["real-m"]}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"nice-name","provider":"up","model":"real-m"}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodDelete, "/admin/providers/1", ""); res.Code != http.StatusNoContent {
		t.Fatal(res.Body.String())
	}
	if _, _, ok := s.resolve("nice-name"); ok {
		t.Fatal("stale alias still resolved")
	}
	if _, _, ok := s.resolve("real-m"); ok {
		t.Fatal("removed provider still serves its model")
	}
}

func TestAliasDisabledNotRouted(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	if res := do(http.MethodPost, "/admin/providers", `{"name":"up","type":"mock","models":["real-m"]}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"nice-name","provider":"up","model":"real-m","enabled":false}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if _, _, ok := s.resolve("nice-name"); ok {
		t.Fatal("disabled alias still resolved")
	}
}

func TestAliasAdminValidation(t *testing.T) {
	s, do := adminEnv(t, "k", true)
	if res := do(http.MethodPost, "/admin/providers", `{"name":"up","type":"mock","models":["m1","m2"]}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"a","provider":"nope","model":"m1"}`); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown provider: %d %s", res.Code, res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"a","provider":"up","model":"m3"}`); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown model: %d %s", res.Code, res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"bad name","provider":"up","model":"m1"}`); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad alias name: %d %s", res.Code, res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"a","provider":"up","model":"m1"}`); res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body.String())
	}
	if res := do(http.MethodPost, "/admin/aliases", `{"alias":"a","provider":"up","model":"m2"}`); res.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d %s", res.Code, res.Body.String())
	}
	res := do(http.MethodGet, "/admin/aliases", "")
	var list []aliasView
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Resolved || list[0].Alias != "a" {
		t.Fatalf("list = %+v", list)
	}
	if res := do(http.MethodPut, "/admin/aliases/1", `{"alias":"b","provider":"up","model":"m2"}`); res.Code != http.StatusOK {
		t.Fatalf("update: %d %s", res.Code, res.Body.String())
	}
	if _, real, ok := s.resolve("b"); !ok || real != "m2" {
		t.Fatalf("resolve(b) = %q/%v, want m2/true", real, ok)
	}
	if _, _, ok := s.resolve("a"); ok {
		t.Fatal("old alias name still resolves")
	}
	if res := do(http.MethodDelete, "/admin/aliases/1", ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body.String())
	}
	if res := do(http.MethodGet, "/admin/aliases", ""); !strings.Contains(res.Body.String(), `[]`) {
		t.Fatalf("list after delete = %s", res.Body.String())
	}
}
