package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "kubekit_session"
const sessionLifetime = 8 * time.Hour

type loginSession struct {
	ExpiresAt   time.Time `json:"expiresAt"`
	created     time.Time
	Provider    string
	Username    string
	UserID      string
	accessToken string
	groups      []string // OpenShift groups, used for SubjectAccessReviews
	projects    []string
	admin       bool // verified OpenShift adminGroups member
	verifiedAt  time.Time
	refresh     *sessionRefresh
	revoked     chan struct{}
}

// Auth owns process-local sessions. Restarting the server revokes every session.
type Auth struct {
	openshift    openShiftProvider
	transactions map[[32]byte]oauthTransaction
	username     string
	passwordHash []byte
	secure       bool
	mu           sync.Mutex
	sessions     map[[32]byte]loginSession
	attempts     int
	window       time.Time
	now          func() time.Time
}

func NewAuth(directory string, allowInsecureHTTP bool) (*Auth, error) {
	username, err := os.ReadFile(filepath.Join(directory, "username"))
	if err != nil {
		return nil, errors.New("authentication username file is required")
	}
	hash, err := os.ReadFile(filepath.Join(directory, "passwordHash"))
	if err != nil {
		return nil, errors.New("authentication passwordHash file is required")
	}
	name := strings.TrimSpace(string(username))
	hash = []byte(strings.TrimSpace(string(hash)))
	if name == "" || len(name) > 128 {
		return nil, errors.New("authentication username must contain 1–128 bytes")
	}
	if !regexp.MustCompile(`^\$2[aby]\$[0-9]{2}\$[./A-Za-z0-9]{53}$`).Match(hash) {
		return nil, errors.New("authentication passwordHash must be a bcrypt hash")
	}
	if _, err := bcrypt.Cost(hash); err != nil {
		return nil, errors.New("authentication passwordHash is invalid")
	}
	return &Auth{username: name, passwordHash: hash, secure: !allowInsecureHTTP, sessions: make(map[[32]byte]loginSession), now: time.Now}, nil
}

func (a *Auth) cookie(w http.ResponseWriter, token string, expires time.Time) {
	maxAge := int(expires.Sub(a.now()).Seconds())
	if token != "" && maxAge < 1 {
		maxAge = 1
	}
	if token == "" {
		maxAge = -1
		expires = time.Unix(1, 0)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode, MaxAge: maxAge, Expires: expires})
}
func (a *Auth) session(r *http.Request) (loginSession, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) != 64 {
		return loginSession{}, false
	}
	if _, err := hex.DecodeString(c.Value); err != nil {
		return loginSession{}, false
	}
	key := sha256.Sum256([]byte(c.Value))
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[key]
	if !ok || !a.now().Before(session.ExpiresAt) {
		a.dropSessionLocked(key)
		return loginSession{}, false
	}
	return session, true
}
func (a *Auth) revoke(r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		a.dropSessionLocked(sha256.Sum256([]byte(c.Value)))
		a.mu.Unlock()
	}
}

// Caller holds mu. Closing this channel also revokes upgraded terminal streams.
func (a *Auth) dropSessionLocked(key [32]byte) {
	if s, ok := a.sessions[key]; ok && s.revoked != nil {
		close(s.revoked)
	}
	delete(a.sessions, key)
}
func (a *Auth) sameOrigin(r *http.Request) bool {
	scheme := "https"
	if !a.secure {
		scheme = "http"
		if r.TLS != nil || strings.HasPrefix(r.Header.Get("Origin"), "https://") {
			scheme = "https"
		}
	}
	return r.Header.Get("Sec-Fetch-Site") != "cross-site" && r.Header.Get("Origin") == scheme+"://"+r.Host
}
func (a *Auth) sessionJSON(w http.ResponseWriter, session loginSession) {
	respond(w, http.StatusOK, map[string]any{"username": session.Username, "provider": session.Provider, "expiresAt": session.ExpiresAt, "canDecrypt": session.privileged(), "accessVersion": session.accessVersion()})
}
func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	if !a.sameOrigin(r) {
		fail(w, 403, "same-origin access required")
		return
	}
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		fail(w, 415, "application/json required")
		return
	}
	a.mu.Lock()
	now := a.now()
	if a.window.IsZero() || !now.Before(a.window.Add(time.Minute)) {
		a.window = now
		a.attempts = 0
	}
	if a.attempts >= 5 {
		retry := int(math.Ceil(a.window.Add(time.Minute).Sub(now).Seconds()))
		a.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		fail(w, 429, "too many login attempts")
		return
	}
	a.attempts++
	a.mu.Unlock()
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		fail(w, 400, "invalid login request")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		fail(w, 400, "expected one JSON object")
		return
	}
	username := sha256.Sum256([]byte(input.Username))
	expected := sha256.Sum256([]byte(a.username))
	// Always verify bcrypt, even for an unknown username.
	passwordErr := bcrypt.CompareHashAndPassword(a.passwordHash, []byte(input.Password))
	valid := subtle.ConstantTimeCompare(username[:], expected[:]) == 1 && passwordErr == nil && len(input.Password) > 0 && len(input.Password) <= 72
	input.Password = ""
	if !valid {
		fail(w, 401, "invalid credentials")
		return
	}
	session := loginSession{ExpiresAt: a.now().Add(sessionLifetime), created: a.now(), Provider: "local", Username: a.username, UserID: a.username}
	if err := a.issueSession(w, r, session); err != nil {
		fail(w, 500, "could not create session")
		return
	}
	a.sessionJSON(w, session)
}

func (a *Auth) issueSession(w http.ResponseWriter, r *http.Request, session loginSession) error {
	token, err := randomToken()
	if err != nil {
		return err
	}
	a.revoke(r)
	session.revoked = make(chan struct{})
	a.mu.Lock()
	defer a.mu.Unlock()
	for key, s := range a.sessions {
		if !a.now().Before(s.ExpiresAt) {
			a.dropSessionLocked(key)
		}
	}
	if len(a.sessions) >= 128 {
		var oldest [32]byte
		var created time.Time
		for key, s := range a.sessions {
			if created.IsZero() || s.created.Before(created) {
				oldest, created = key, s.created
			}
		}
		a.dropSessionLocked(oldest)
	}
	a.sessions[sha256.Sum256([]byte(token))] = session
	a.cookie(w, token, session.ExpiresAt)
	return nil
}

func (a *Auth) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		switch r.URL.Path {
		case "/api/auth/providers", "/api/auth/openshift/start", "/api/auth/openshift/callback":
			if r.Method != "GET" {
				w.Header().Set("Allow", "GET")
				fail(w, 405, "method not allowed")
				return
			}
			if r.URL.Path == "/api/auth/providers" {
				respond(w, 200, map[string]bool{"local": true, "openshift": a.openshift != nil})
				return
			}
			if a.openshift == nil {
				fail(w, 404, "provider not configured")
				return
			}
			if r.URL.Path == "/api/auth/openshift/start" {
				a.openShiftStart(w, r)
			} else {
				a.openShiftCallback(w, r)
			}
			return
		case "/api/auth/login":
			if r.Method != "POST" {
				w.Header().Set("Allow", "POST")
				fail(w, 405, "method not allowed")
				return
			}
			a.login(w, r)
			return
		case "/api/auth/session":
			if r.Method != "GET" {
				w.Header().Set("Allow", "GET")
				fail(w, 405, "method not allowed")
				return
			}
			if session, status := a.authorizedSession(r); status == 200 {
				a.sessionJSON(w, session)
			} else {
				a.authFailure(w, status)
			}
			return
		case "/api/auth/logout":
			if r.Method != "POST" {
				w.Header().Set("Allow", "POST")
				fail(w, 405, "method not allowed")
				return
			}
			if !a.sameOrigin(r) {
				fail(w, 403, "same-origin access required")
				return
			}
			a.revoke(r)
			a.cookie(w, "", time.Time{})
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			session, status := a.authorizedSession(r)
			if status != 200 {
				a.authFailure(w, status)
				return
			}
			w.Header().Set("X-KubeKit-Access-Version", session.accessVersion())
			r = r.WithContext(context.WithValue(r.Context(), accessContextKey{}, session))
			if r.Method != "GET" && r.Method != "HEAD" && !a.sameOrigin(r) {
				fail(w, 403, "same-origin access required")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *Auth) authFailure(w http.ResponseWriter, status int) {
	if status == 401 {
		a.cookie(w, "", time.Time{})
		fail(w, 401, "authentication required")
		return
	}
	fail(w, 503, "authorization verification unavailable")
}

type accessContextKey struct{}

func (s loginSession) accessVersion() string {
	// Hash sorted project names rather than expose the complete OpenShift list.
	data, _ := json.Marshal(struct {
		Provider, ID     string
		Admin            bool
		Groups, Projects []string
	}{s.Provider, s.UserID, s.privileged(), s.groups, s.projects})
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// privileged sessions are local administrators and verified OpenShift admins.
func (s loginSession) privileged() bool {
	return s.Provider == "local" || (s.Provider == "openshift" && s.admin)
}

// needsReview is true for ordinary OpenShift users, who must hold personal RBAC.
func (s loginSession) needsReview() bool { return s.Provider == "openshift" && !s.admin }

func (a *App) requestNamespaces(r *http.Request) []string {
	s, ok := r.Context().Value(accessContextKey{}).(loginSession)
	if !ok || s.privileged() {
		return append([]string{}, a.Namespaces...)
	}
	projects := make(map[string]bool, len(s.projects))
	for _, n := range s.projects {
		projects[n] = true
	}
	namespaces := []string{}
	if s.Provider == "openshift" {
		for _, n := range a.Namespaces {
			if projects[n] {
				namespaces = append(namespaces, n)
			}
		}
	}
	return namespaces
}
func (a *App) requestAllowed(r *http.Request, namespace string) bool {
	for _, n := range a.requestNamespaces(r) {
		if n == namespace {
			return true
		}
	}
	return false
}
