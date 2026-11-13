package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func testAuth(t *testing.T, insecure bool) *Auth {
	t.Helper()
	dir := t.TempDir()
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string][]byte{"username": []byte("admin\n"), "passwordHash": hash} {
		if err := os.WriteFile(filepath.Join(dir, key), value, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a, err := NewAuth(dir, insecure)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func authRequest(h http.Handler, method, path, origin string, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	base := "https://kubekit.test"
	if strings.HasPrefix(origin, "http://") {
		base = "http://kubekit.test"
	}
	r := httptest.NewRequest(method, base+path, strings.NewReader(body))
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func signIn(t *testing.T, a *Auth, h http.Handler) *http.Cookie {
	t.Helper()
	w := authRequest(h, "POST", "/api/auth/login", "https://kubekit.test", nil, `{"username":"admin","password":"correct-password"}`)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("expected session cookie")
	}
	return cookies[0]
}
func TestAuthConfiguration(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewAuth(dir, false); err == nil {
		t.Fatal("missing credentials accepted")
	}
	os.WriteFile(filepath.Join(dir, "username"), []byte("admin"), 0600)
	os.WriteFile(filepath.Join(dir, "passwordHash"), []byte("plaintext"), 0600)
	if _, err := NewAuth(dir, false); err == nil {
		t.Fatal("plaintext password accepted")
	}
	os.WriteFile(filepath.Join(dir, "passwordHash"), []byte("$2b$99$"+strings.Repeat("a", 53)), 0600)
	if _, err := NewAuth(dir, false); err == nil {
		t.Fatal("invalid bcrypt cost accepted")
	}
}
func TestAuthProtectsApplicationAPIs(t *testing.T) {
	a := testAuth(t, false)
	// A real application handler: unauthenticated requests must never reach Kubernetes.
	app := &App{}
	h := a.Wrap(app.Handler(t.TempDir()))
	for _, path := range []string{"/api", "/api/namespaces", "/api/namespaces/a/services", "/api/tests", "/api/tests/1", "/api/network-policy-topology", "/api/sealed-secrets", "/api/sealed-secrets/certificates", "/api/sealed-secrets/keys"} {
		for _, method := range []string{"GET", "POST"} {
			w := authRequest(h, method, path, "", nil, "")
			if w.Code != 401 {
				t.Errorf("%s %s: %d", method, path, w.Code)
			}
		}
	}
	if w := authRequest(h, "GET", "/healthz", "", nil, ""); w.Code != 200 {
		t.Fatal("health probe protected")
	}
	if w := authRequest(h, "GET", "/kubekit.svg", "", nil, ""); w.Code == 401 {
		t.Fatal("static files protected")
	}
}
func TestAuthSessionLifecycle(t *testing.T) {
	a := testAuth(t, false)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	var calls atomic.Int32
	h := a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(204) }))
	cookie := signIn(t, a, h)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.MaxAge != 28800 || len(cookie.Value) != 64 {
		t.Fatalf("bad cookie settings: %#v", cookie)
	}
	if len(a.sessions) != 1 {
		t.Fatal("missing session")
	}
	if _, exists := a.sessions[[32]byte{}]; exists {
		t.Fatal("invalid session key")
	}
	w := authRequest(h, "GET", "/api/auth/session", "", cookie, "")
	var session struct {
		Username  string
		ExpiresAt time.Time
	}
	json.Unmarshal(w.Body.Bytes(), &session)
	if w.Code != 200 || session.Username != "admin" || !session.ExpiresAt.Equal(now.Add(8*time.Hour)) {
		t.Fatal("wrong session response")
	}
	if w := authRequest(h, "POST", "/api/tests", "https://kubekit.test", cookie, `{}`); w.Code != 204 {
		t.Fatal("authenticated API rejected")
	}
	if w := authRequest(h, "POST", "/api/tests", "https://evil.test", cookie, `{}`); w.Code != 403 {
		t.Fatal("cross-origin mutation allowed")
	}
	if w := authRequest(h, "POST", "/api/tests", "", cookie, `{}`); w.Code != 403 {
		t.Fatal("mutation without Origin allowed")
	}
	if w := authRequest(h, "GET", "/api/sealed-secrets/keys", "", cookie, ""); w.Code != 204 {
		t.Fatal("authenticated read rejected")
	}
	if calls.Load() != 2 {
		t.Fatal("unexpected application calls")
	}
	now = now.Add(8 * time.Hour)
	if w := authRequest(h, "GET", "/api/tests", "", cookie, ""); w.Code != 401 {
		t.Fatal("expired session accepted")
	}
	if len(a.sessions) != 0 {
		t.Fatal("expired session retained")
	}
	cookie = signIn(t, a, h)
	w = authRequest(h, "POST", "/api/auth/logout", "https://kubekit.test", cookie, "")
	if w.Code != 204 || w.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("logout did not clear cookie")
	}
	if w := authRequest(h, "GET", "/api/tests", "", cookie, ""); w.Code != 401 {
		t.Fatal("revoked token accepted")
	}
	if w := authRequest(h, "POST", "/api/auth/logout", "https://kubekit.test", nil, ""); w.Code != 204 {
		t.Fatal("anonymous logout failed")
	}
}
func TestAuthLoginFailuresAndRateLimit(t *testing.T) {
	a := testAuth(t, false)
	now := time.Now()
	a.now = func() time.Time { return now }
	h := a.Wrap(http.NotFoundHandler())
	for _, origin := range []string{"", "null", "http://kubekit.test", "https://evil.test"} {
		if w := authRequest(h, "POST", "/api/auth/login", origin, nil, `{}`); w.Code != 403 {
			t.Fatal("bad login origin accepted")
		}
	}
	for i := 0; i < 5; i++ {
		username := "admin"
		if i%2 == 0 {
			username = "unknown"
		}
		w := authRequest(h, "POST", "/api/auth/login", "https://kubekit.test", nil, fmt.Sprintf(`{"username":%q,"password":"wrong"}`, username))
		if w.Code != 401 || !strings.Contains(w.Body.String(), "invalid credentials") {
			t.Fatal("credential enumeration or wrong error")
		}
	}
	w := authRequest(h, "POST", "/api/auth/login", "https://kubekit.test", nil, `{}`)
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("rate limit missing")
	}
	now = now.Add(time.Minute)
	cookie := signIn(t, a, h)
	// A new Auth process cannot accept old in-memory tokens.
	fresh := testAuth(t, false)
	if w := authRequest(fresh.Wrap(http.NotFoundHandler()), "GET", "/api/tests", "", cookie, ""); w.Code != 401 {
		t.Fatal("restart retained sessions")
	}
}
func TestAuthHTTPModeAndRequestValidation(t *testing.T) {
	a := testAuth(t, true)
	h := a.Wrap(http.NotFoundHandler())
	w := authRequest(h, "POST", "/api/auth/login", "http://kubekit.test", nil, `{"username":"admin","password":"correct-password"}`)
	if w.Code != 200 || w.Result().Cookies()[0].Secure {
		t.Fatal("HTTP opt-in not honored")
	}
	cookie := w.Result().Cookies()[0]
	if w := authRequest(h, "POST", "/api/auth/logout", "https://evil.test", cookie, ""); w.Code != 403 {
		t.Fatal("cross-site logout allowed")
	}
	for _, path := range []string{"login", "logout", "session"} {
		if w := authRequest(h, "DELETE", "/api/auth/"+path, "https://kubekit.test", nil, ""); w.Code != 405 {
			t.Fatal("unexpected auth method allowed")
		}
	}
	for _, body := range []string{`{} {}`, `{"extra":true}`, strings.Repeat("x", 5000)} {
		if w := authRequest(h, "POST", "/api/auth/login", "http://kubekit.test", nil, body); w.Code != 400 {
			t.Fatal("malformed request accepted")
		}
	}
	r := httptest.NewRequest("POST", "http://kubekit.test/api/auth/login", bytes.NewReader(nil))
	r.Header.Set("Origin", "http://kubekit.test")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 415 {
		t.Fatal("non-json accepted")
	}
}
func TestAuthSessionLimit(t *testing.T) {
	a := testAuth(t, false)
	now := time.Now()
	a.now = func() time.Time { return now }
	for i := 0; i < 128; i++ {
		var key [32]byte
		key[0] = byte(i)
		a.sessions[key] = loginSession{ExpiresAt: now.Add(time.Hour), created: now.Add(time.Duration(i-128) * time.Second)}
	}
	h := a.Wrap(http.NotFoundHandler())
	signIn(t, a, h)
	if len(a.sessions) != 128 {
		t.Fatal("session limit not respected")
	}
	if _, ok := a.sessions[[32]byte{}]; ok {
		t.Fatal("oldest session not evicted")
	}
}

func TestAuthHTTPClientCookieRoundTrip(t *testing.T) {
	a := testAuth(t, true)
	server := httptest.NewServer(a.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })))
	defer server.Close()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	client.Jar = jar
	request := func(method, path, body string, origin bool) int {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if origin {
			req.Header.Set("Origin", server.URL)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}
	if request("GET", "/api/sealed-secrets/keys", "", false) != 401 {
		t.Fatal("anonymous keys allowed")
	}
	if request("POST", "/api/auth/login", `{"username":"admin","password":"correct-password"}`, true) != 200 {
		t.Fatal("login failed")
	}
	if request("GET", "/api/auth/session", "", false) != 200 {
		t.Fatal("cookie not accepted")
	}
	if request("GET", "/api/sealed-secrets/keys", "", false) != 204 {
		t.Fatal("authenticated keys rejected")
	}
	if request("POST", "/api/tests", `{}`, false) != 403 {
		t.Fatal("missing origin accepted")
	}
	if request("POST", "/api/tests", `{}`, true) != 204 {
		t.Fatal("authenticated write rejected")
	}
	if request("POST", "/api/auth/logout", "", true) != 204 {
		t.Fatal("logout failed")
	}
	if request("GET", "/api/sealed-secrets/keys", "", false) != 401 {
		t.Fatal("logged-out keys allowed")
	}
}

func TestAuthRejectsOversizedPasswordsAndForgedTokens(t *testing.T) {
	a := testAuth(t, false)
	h := a.Wrap(http.NotFoundHandler())
	body := `{"username":"admin","password":"` + strings.Repeat("x", 73) + `"}`
	if w := authRequest(h, "POST", "/api/auth/login", "https://kubekit.test", nil, body); w.Code != 401 {
		t.Fatal("oversized password accepted")
	}
	for _, token := range []string{"short", strings.Repeat("g", 64), strings.Repeat("a", 64)} {
		if w := authRequest(h, "GET", "/api/tests", "", &http.Cookie{Name: sessionCookie, Value: token}, ""); w.Code != 401 {
			t.Fatal("forged session accepted")
		}
	}
}
