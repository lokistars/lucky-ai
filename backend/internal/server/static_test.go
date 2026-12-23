package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lokistars/lucky-ai/backend/internal/config"
)

func TestWebHandlerServesSPA(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join("dist", "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("dist", "index.html"), []byte("<html>lucky-ai</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := New(config.Config{
		Server: config.Server{Listen: "127.0.0.1:8889", AllowAnonymous: true},
		Providers: []config.Provider{{
			Name: "mock", Type: "mock", Models: []string{"m"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	cases := []struct {
		path     string
		wantCode int
		wantBody string
		wantLoc  string
	}{
		{"/", http.StatusNotFound, "", ""},
		{"/ui", http.StatusMovedPermanently, "", "/ui/"},
		{"/ui/", http.StatusOK, "<html>lucky-ai</html>", ""},
		{"/ui/some/spa/route", http.StatusOK, "<html>lucky-ai</html>", ""},
		{"/v1/nope", http.StatusNotFound, "not_found", ""},
		{"/admin/nope", http.StatusUnauthorized, "unauthorized", ""},
		{"/nope", http.StatusNotFound, "", ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != c.wantCode {
			t.Errorf("%s: status = %d, want %d (body %q)", c.path, w.Code, c.wantCode, w.Body.String())
			continue
		}
		if c.wantLoc != "" && w.Header().Get("Location") != c.wantLoc {
			t.Errorf("%s: Location = %q, want %q", c.path, w.Header().Get("Location"), c.wantLoc)
		}
		if c.wantBody != "" && !strings.Contains(w.Body.String(), c.wantBody) {
			t.Errorf("%s: body = %q, want it to contain %q", c.path, w.Body.String(), c.wantBody)
		}
	}
}

func TestWebHandlerNoDist(t *testing.T) {
	t.Chdir(t.TempDir())
	s, err := New(config.Config{
		Server: config.Server{Listen: "127.0.0.1:8889", AllowAnonymous: true},
		Providers: []config.Provider{{
			Name: "mock", Type: "mock", Models: []string{"m"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/ui/", "/ui"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404 (body %q)", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "not_found") {
			t.Fatalf("%s: body = %q, want not_found JSON", path, w.Body.String())
		}
	}
}

func TestWebBaseURLCustomPrefix(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join("dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("dist", "index.html"), []byte("<html>custom-prefix</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := New(config.Config{
		Server: config.Server{Listen: "127.0.0.1:8889", WebBaseURL: "console"},
		Providers: []config.Provider{{
			Name: "mock", Type: "mock", Models: []string{"m"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()

	cases := []struct {
		path     string
		wantCode int
		wantBody string
		wantLoc  string
	}{
		{"/", http.StatusNotFound, "", ""},
		{"/console", http.StatusMovedPermanently, "", "/console/"},
		{"/console/", http.StatusOK, "<html>custom-prefix</html>", ""},
		{"/console/spa/route", http.StatusOK, "<html>custom-prefix</html>", ""},
		{"/ui/", http.StatusNotFound, "", ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != c.wantCode {
			t.Errorf("%s: status = %d, want %d (body %q)", c.path, w.Code, c.wantCode, w.Body.String())
			continue
		}
		if c.wantLoc != "" && w.Header().Get("Location") != c.wantLoc {
			t.Errorf("%s: Location = %q, want %q", c.path, w.Header().Get("Location"), c.wantLoc)
		}
		if c.wantBody != "" && !strings.Contains(w.Body.String(), c.wantBody) {
			t.Errorf("%s: body = %q, want it to contain %q", c.path, w.Body.String(), c.wantBody)
		}
	}
}
