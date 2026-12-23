package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func clearAdminAuthEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"LUCKY_ADMIN_PASSWORD", "ADMIN_PASSWORD",
		"LUCKY_JWT_SECRET", "JWT_SECRET",
	} {
		t.Setenv(name, "")
	}
}

func newAdminAuthTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s, err := NewWithStore(config.Config{
		Server: config.Server{Listen: "127.0.0.1:8889"},
	}, st)
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Handler()
}

func TestGenerateAdminPassword(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		pw, err := generateAdminPassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(pw) != adminPasswordLength {
			t.Fatalf("password %q length = %d, want %d", pw, len(pw), adminPasswordLength)
		}
		hasLetter, hasDigit := false, false
		for _, r := range pw {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				t.Fatalf("password %q contains non-alphanumeric %q", pw, r)
			}
			if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				hasLetter = true
			}
			if r >= '0' && r <= '9' {
				hasDigit = true
			}
		}
		if !hasLetter || !hasDigit {
			t.Fatalf("password %q must contain both a letter and a digit", pw)
		}
		seen[pw] = true
	}
	if len(seen) < 100 {
		t.Fatalf("generated only %d distinct passwords out of 200", len(seen))
	}
}

func TestNewAdminAuthGeneratedPasswordLogged(t *testing.T) {
	clearAdminAuthEnv(t)
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	auth, err := newAdminAuth(logger)
	if err != nil {
		t.Fatal(err)
	}
	if auth.username != "lucky" {
		t.Fatalf("username = %q, want lucky", auth.username)
	}
	if len(auth.password) != adminPasswordLength {
		t.Fatalf("generated password %q length = %d", auth.password, len(auth.password))
	}
	hasLetter, hasDigit := false, false
	for _, r := range auth.password {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			hasLetter = true
		}
		if r >= '0' && r <= '9' {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		t.Fatalf("generated password %q must mix letters and digits", auth.password)
	}
	if !strings.Contains(buf.String(), auth.password) {
		t.Fatalf("startup log does not contain generated password %q:\n%s", auth.password, buf.String())
	}
}

func TestNewAdminAuthEnvPasswordNotLogged(t *testing.T) {
	clearAdminAuthEnv(t)
	t.Setenv("LUCKY_ADMIN_PASSWORD", "CustomPass9")
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	auth, err := newAdminAuth(logger)
	if err != nil {
		t.Fatal(err)
	}
	if auth.password != "CustomPass9" {
		t.Fatalf("password = %q, want env value", auth.password)
	}
	if strings.Contains(buf.String(), "CustomPass9") {
		t.Fatalf("env password must not be logged:\n%s", buf.String())
	}
}

func TestAdminLoginAndJWTFlow(t *testing.T) {
	clearAdminAuthEnv(t)
	t.Setenv("LUCKY_ADMIN_PASSWORD", "EnvPass123")
	_, h := newAdminAuthTestServer(t)

	for _, path := range []string{"/admin/providers", "/admin/auth/me"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s without token: %d %s", path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "unauthorized") {
			t.Fatalf("%s body = %s", path, w.Body.String())
		}
	}

	for _, body := range []string{
		`{"username":"lucky","password":"wrong"}`,
		`{"username":"other","password":"EnvPass123"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/admin/auth/login", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "invalid_credentials") {
			t.Fatalf("bad login %s: %d %s", body, w.Code, w.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/admin/auth/login", strings.NewReader(`{"username":"lucky","password":"EnvPass123"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	var resp adminLoginResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Token == "" || resp.TokenType != "Bearer" || resp.Username != "lucky" {
		t.Fatalf("login response = %+v", resp)
	}
	if resp.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("expires_at = %d, want in the future", resp.ExpiresAt)
	}
	parts := strings.Split(resp.Token, ".")
	if len(parts) != 3 {
		t.Fatalf("token is not a three-part JWT: %q", resp.Token)
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	var header adminJWTHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		t.Fatal(err)
	}
	if header.Alg != "HS256" || header.Typ != "JWT" {
		t.Fatalf("JWT header = %+v", header)
	}

	var authCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == adminAuthCookieName {
			authCookie = c
			break
		}
	}
	if authCookie == nil {
		t.Fatal("login did not set the admin auth cookie")
	}
	if authCookie.Value != resp.Token || !authCookie.HttpOnly || authCookie.SameSite != http.SameSiteLaxMode || authCookie.Path != "/" {
		t.Fatalf("auth cookie = %+v", authCookie)
	}

	req = httptest.NewRequest(http.MethodGet, "/admin/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+resp.Token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"username":"lucky"`) {
		t.Fatalf("me: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	req.Header.Set("Authorization", "Bearer "+resp.Token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("providers with token: %d %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	req.AddCookie(authCookie)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("cookie-only providers: %d %s", w.Code, w.Body.String())
	}

	tampered := resp.Token[:len(resp.Token)-1]
	if resp.Token[len(resp.Token)-1] == 'a' {
		tampered += "b"
	} else {
		tampered += "a"
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+tampered)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("tampered token: %d %s", w.Code, w.Body.String())
	}
}

func TestAdminJWTExpiryAndLogout(t *testing.T) {
	clearAdminAuthEnv(t)
	t.Setenv("LUCKY_ADMIN_PASSWORD", "EnvPass123")
	s, h := newAdminAuthTestServer(t)
	fakeNow := time.Now()
	s.adminAuth.now = func() time.Time { return fakeNow }

	token := loginAdminForTest(t, h, "EnvPass123")

	fakeNow = fakeNow.Add(adminTokenTTL + time.Second)
	req := httptest.NewRequest(http.MethodGet, "/admin/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expired token: %d %s", w.Code, w.Body.String())
	}

	fakeNow = time.Now()
	token = loginAdminForTest(t, h, "EnvPass123")
	req = httptest.NewRequest(http.MethodPost, "/admin/auth/logout", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", w.Code, w.Body.String())
	}
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.Name == adminAuthCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the admin auth cookie")
	}
	req = httptest.NewRequest(http.MethodGet, "/admin/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d %s", w.Code, w.Body.String())
	}
}

func TestAdminSSECookieAuth(t *testing.T) {
	clearAdminAuthEnv(t)
	t.Setenv("LUCKY_ADMIN_PASSWORD", "EnvPass123")
	s, h := newAdminAuthTestServer(t)
	token := loginAdminForTest(t, h, "EnvPass123")

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/concurrency/stream", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("SSE without auth: %d %s", w.Code, w.Body.String())
	}

	ctx, cancel := context.WithCancel(context.Background())
	req = httptest.NewRequest(http.MethodGet, "/admin/usage/concurrency/stream", nil).WithContext(ctx)
	req.AddCookie(&http.Cookie{Name: adminAuthCookieName, Value: token})
	w = httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		h.ServeHTTP(w, req)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for !strings.Contains(w.Body.String(), "event: snapshot") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(w.Body.String(), "event: snapshot") {
		t.Fatalf("SSE with cookie did not send snapshot: %s", w.Body.String())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("SSE handler did not stop on context cancel")
	}

	ctx, cancel = context.WithCancel(context.Background())
	req = httptest.NewRequest(http.MethodGet, "/admin/usage/concurrency/stream?token="+token, nil).WithContext(ctx)
	w = httptest.NewRecorder()
	done = make(chan struct{})
	go func() {
		h.ServeHTTP(w, req)
		close(done)
	}()
	deadline = time.Now().Add(time.Second)
	for !strings.Contains(w.Body.String(), "event: snapshot") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !strings.Contains(w.Body.String(), "event: snapshot") {
		t.Fatalf("SSE with query token did not send snapshot: %s", w.Body.String())
	}
	cancel()
	<-done

	_ = s
}

func TestAdminJWTSecretEnvStable(t *testing.T) {
	clearAdminAuthEnv(t)
	t.Setenv("LUCKY_ADMIN_PASSWORD", "EnvPass123")
	t.Setenv("LUCKY_JWT_SECRET", "fixed-test-secret")
	s1, _ := newAdminAuthTestServer(t)
	s2, _ := newAdminAuthTestServer(t)

	token := loginAdminForTest(t, s1.Handler(), "EnvPass123")
	if _, ok := s2.adminAuth.verifyToken(token); !ok {
		t.Fatal("token signed with the configured secret should verify on another instance")
	}
}
