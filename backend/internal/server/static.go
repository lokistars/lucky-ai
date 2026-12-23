package server

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func findWebDist() string {
	for _, dir := range []string{"./dist", "../frontend/dist", "./frontend/dist"} {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func (s *Server) uiHandler() http.Handler {
	dist := s.dist
	fs := http.FileServer(http.Dir(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/"+s.webBase)
		if p == "" || !strings.HasPrefix(p, "/") {
			p = "/" + strings.TrimPrefix(p, "/")
		}
		if p != "/" {
			name := strings.TrimPrefix(path.Clean(p), "/")
			if _, err := os.Stat(filepath.Join(dist, filepath.FromSlash(name))); err != nil {
				p = "/"
			}
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = p
		fs.ServeHTTP(w, r2)
	})
}

func (s *Server) handleUIRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/"+s.webBase+"/", http.StatusMovedPermanently)
}
