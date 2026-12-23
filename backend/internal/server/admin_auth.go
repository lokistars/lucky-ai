package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	adminUsername       = "lucky"
	adminPasswordLength = 8
	adminTokenTTL       = 72 * time.Hour
	adminTokenIssuer    = "lucky-ai"
	adminJWTAlg         = "HS256"
	adminAuthCookieName = "lucky_admin_token"
)

var (
	adminPasswordEnvNames  = []string{"LUCKY_ADMIN_PASSWORD", "ADMIN_PASSWORD"}
	adminJWTSecretEnvNames = []string{"LUCKY_JWT_SECRET", "JWT_SECRET"}
)

const (
	adminPasswordLetters  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	adminPasswordDigits   = "0123456789"
	adminPasswordAlphabet = adminPasswordLetters + adminPasswordDigits
)

type adminAuth struct {
	username string
	password string
	secret   []byte
	ttl      time.Duration
	now      func() time.Time

	mu      sync.Mutex
	revoked map[string]int64
}

type adminJWTHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type adminJWTClaims struct {
	Iss string `json:"iss"`
	Sub string `json:"sub"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
	Jti string `json:"jti"`
}

type adminLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type adminLoginResponse struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"`
	ExpiresAt int64  `json:"expires_at"`
	Username  string `json:"username"`
}

func newAdminAuth(logger *slog.Logger) (*adminAuth, error) {
	password, passwordEnv := firstEnv(adminPasswordEnvNames...)
	generatedPassword := false
	if password == "" {
		p, err := generateAdminPassword()
		if err != nil {
			return nil, fmt.Errorf("generate admin password: %w", err)
		}
		password = p
		generatedPassword = true
	}

	secret, secretFromEnv, err := adminJWTSecret()
	if err != nil {
		return nil, fmt.Errorf("init admin jwt secret: %w", err)
	}

	a := &adminAuth{
		username: adminUsername,
		password: password,
		secret:   secret,
		ttl:      adminTokenTTL,
		now:      time.Now,
		revoked:  make(map[string]int64),
	}

	if logger != nil {
		if generatedPassword {
			logger.Warn("admin login password generated; set LUCKY_ADMIN_PASSWORD to override",
				"username", adminUsername, "password", password)
		} else {
			logger.Info("admin login password configured via environment", "username", adminUsername, "env", passwordEnv)
		}
		logger.Debug("admin JWT configured", "issuer", adminTokenIssuer, "ttl", adminTokenTTL.String(), "secret_from_env", secretFromEnv)
	}
	return a, nil
}

func firstEnv(names ...string) (string, string) {
	for _, name := range names {
		if v, ok := os.LookupEnv(name); ok && v != "" {
			return v, name
		}
	}
	return "", ""
}

func adminJWTSecret() ([]byte, bool, error) {
	if v, _ := firstEnv(adminJWTSecretEnvNames...); v != "" {
		sum := sha256.Sum256([]byte(v))
		return sum[:], true, nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, false, err
	}
	return b, false, nil
}

func cryptoRandInt(max int) (int, error) {
	if max <= 0 {
		return 0, errors.New("invalid random bound")
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0, err
	}
	return int(n.Int64()), nil
}

func randomFromAlphabet(alphabet string) (byte, error) {
	i, err := cryptoRandInt(len(alphabet))
	if err != nil {
		return 0, err
	}
	return alphabet[i], nil
}

func generateAdminPassword() (string, error) {
	chars := make([]byte, adminPasswordLength)
	letter, err := randomFromAlphabet(adminPasswordLetters)
	if err != nil {
		return "", err
	}
	digit, err := randomFromAlphabet(adminPasswordDigits)
	if err != nil {
		return "", err
	}
	chars[0] = letter
	chars[1] = digit
	for i := 2; i < len(chars); i++ {
		c, err := randomFromAlphabet(adminPasswordAlphabet)
		if err != nil {
			return "", err
		}
		chars[i] = c
	}
	for i := len(chars) - 1; i > 0; i-- {
		j, err := cryptoRandInt(i + 1)
		if err != nil {
			return "", err
		}
		chars[i], chars[j] = chars[j], chars[i]
	}
	return string(chars), nil
}

func secureStringEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

func (a *adminAuth) currentTime() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *adminAuth) sign(input string) []byte {
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(input))
	return mac.Sum(nil)
}

func (a *adminAuth) issueToken() (string, time.Time, error) {
	now := a.currentTime()
	claims := adminJWTClaims{
		Iss: adminTokenIssuer,
		Sub: a.username,
		Iat: now.Unix(),
		Exp: now.Add(a.ttl).Unix(),
		Jti: randomHex(16),
	}
	headerBytes, err := json.Marshal(adminJWTHeader{Alg: adminJWTAlg, Typ: "JWT"})
	if err != nil {
		return "", time.Time{}, err
	}
	claimsBytes, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	enc := base64.RawURLEncoding.EncodeToString
	signingInput := enc(headerBytes) + "." + enc(claimsBytes)
	token := signingInput + "." + enc(a.sign(signingInput))
	return token, time.Unix(claims.Exp, 0), nil
}

func (a *adminAuth) verifyToken(token string) (adminJWTClaims, bool) {
	var zero adminJWTClaims
	token = strings.TrimSpace(token)
	if token == "" {
		return zero, false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return zero, false
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return zero, false
	}
	var header adminJWTHeader
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != adminJWTAlg {
		return zero, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return zero, false
	}
	expected := a.sign(parts[0] + "." + parts[1])
	if !hmac.Equal(sig, expected) {
		return zero, false
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return zero, false
	}
	var claims adminJWTClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return zero, false
	}
	now := a.currentTime().Unix()
	if claims.Iss != adminTokenIssuer || claims.Sub != a.username || claims.Jti == "" {
		return zero, false
	}
	if claims.Exp <= now {
		return zero, false
	}
	if a.isRevoked(claims.Jti, now) {
		return zero, false
	}
	return claims, true
}

func (a *adminAuth) isRevoked(jti string, now int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.revoked[jti]
	if !ok {
		return false
	}
	if exp <= now {
		delete(a.revoked, jti)
		return false
	}
	return true
}

func (a *adminAuth) revoke(token string) {
	claims, ok := a.verifyToken(token)
	if !ok {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.revoked == nil {
		a.revoked = make(map[string]int64)
	}
	a.revoked[claims.Jti] = claims.Exp
	now := a.currentTime().Unix()
	for jti, exp := range a.revoked {
		if exp <= now {
			delete(a.revoked, jti)
		}
	}
}

func requestIsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = proto[:i]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

func setAdminAuthCookie(w http.ResponseWriter, r *http.Request, token string, ttl time.Duration) {
	if ttl <= 0 {
		ttl = adminTokenTTL
	}
	http.SetCookie(w, &http.Cookie{
		Name:     adminAuthCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl.Seconds()),
	})
}

func clearAdminAuthCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     adminAuthCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *Server) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if s.adminAuth == nil {
		writeError(w, http.StatusServiceUnavailable, "auth_unavailable", "admin auth not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var body adminLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "bad JSON body: "+err.Error())
		return
	}
	if !secureStringEqual(body.Username, s.adminAuth.username) ||
		!secureStringEqual(body.Password, s.adminAuth.password) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码错误")
		return
	}
	token, expiresAt, err := s.adminAuth.issueToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error", "failed to issue token")
		return
	}
	setAdminAuthCookie(w, r, token, s.adminAuth.ttl)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, adminLoginResponse{
		Token:     token,
		TokenType: "Bearer",
		ExpiresAt: expiresAt.Unix(),
		Username:  s.adminAuth.username,
	})
}

func (s *Server) handleAdminMe(w http.ResponseWriter, r *http.Request) {
	username := adminUsername
	var expiresAt int64
	if claims, ok := r.Context().Value(adminClaimsContextKey{}).(adminJWTClaims); ok {
		if claims.Sub != "" {
			username = claims.Sub
		}
		expiresAt = claims.Exp
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username":   username,
		"expires_at": expiresAt,
	})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if s.adminAuth != nil {
		if token := adminTokenFromRequest(r, true); token != "" {
			s.adminAuth.revoke(token)
		}
	}
	clearAdminAuthCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

type adminClaimsContextKey struct{}

func (s *Server) adminAuthMiddleware(next http.Handler) http.Handler {
	return s.adminAuthMiddlewareWithOptions(next, false)
}

func (s *Server) adminEventAuthMiddleware(next http.Handler) http.Handler {
	return s.adminAuthMiddlewareWithOptions(next, true)
}

func (s *Server) adminAuthMiddlewareWithOptions(next http.Handler, allowCookieOrQuery bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.adminAuth == nil {
			writeError(w, http.StatusServiceUnavailable, "auth_unavailable", "admin auth not configured")
			return
		}
		token := adminTokenFromRequest(r, allowCookieOrQuery)
		claims, ok := s.adminAuth.verifyToken(token)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized", "未登录或登录已过期")
			return
		}
		ctx := context.WithValue(r.Context(), adminClaimsContextKey{}, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func adminTokenFromRequest(r *http.Request, allowCookieOrQuery bool) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		const prefix = "Bearer "
		if strings.HasPrefix(auth, prefix) {
			if token := strings.TrimSpace(strings.TrimPrefix(auth, prefix)); token != "" {
				return token
			}
		}
	}
	if allowCookieOrQuery {
		if c, err := r.Cookie(adminAuthCookieName); err == nil && c.Value != "" {
			return c.Value
		}
		if token := r.URL.Query().Get("token"); token != "" {
			return token
		}
	}
	return ""
}
