package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"k8s.io/client-go/rest"
)

const oauthCookie = "kubekit_oauth"
const authorizationLifetime = time.Minute

var errIdentityRejected = errors.New("OpenShift identity rejected")
var errVerification = errors.New("OpenShift verification unavailable")

type OpenShiftConfig struct {
	PublicURL, OAuthURL, ClientID, ClientSecret, CAFile string
	AllowedGroups, AdminGroups                          []string
	PKCE                                                bool
}

func httpsOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" {
		return "", errors.New("must be an HTTPS origin without path, credentials, query or fragment")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// OpenShiftConfigFromEnv does not read OAuth files for disabled installations.
func OpenShiftConfigFromEnv() (*OpenShiftConfig, error) {
	enabled, err := strconv.ParseBool(Env("AUTH_OPENSHIFT_ENABLED", "false"))
	if err != nil {
		return nil, errors.New("invalid AUTH_OPENSHIFT_ENABLED")
	}
	if !enabled {
		return nil, nil
	}
	c := &OpenShiftConfig{PublicURL: os.Getenv("AUTH_OPENSHIFT_PUBLIC_URL"), OAuthURL: os.Getenv("AUTH_OPENSHIFT_OAUTH_URL"), ClientID: os.Getenv("AUTH_OPENSHIFT_CLIENT_ID"), CAFile: os.Getenv("AUTH_OPENSHIFT_CA_FILE")}
	c.PKCE, err = strconv.ParseBool(Env("AUTH_OPENSHIFT_PKCE", "false"))
	if err != nil {
		return nil, errors.New("invalid AUTH_OPENSHIFT_PKCE")
	}
	if err = json.Unmarshal([]byte(os.Getenv("AUTH_OPENSHIFT_ALLOWED_GROUPS")), &c.AllowedGroups); err != nil {
		return nil, errors.New("AUTH_OPENSHIFT_ALLOWED_GROUPS must be a JSON string array")
	}
	if raw := strings.TrimSpace(os.Getenv("AUTH_OPENSHIFT_ADMIN_GROUPS")); raw != "" {
		if err = json.Unmarshal([]byte(raw), &c.AdminGroups); err != nil {
			return nil, errors.New("AUTH_OPENSHIFT_ADMIN_GROUPS must be a JSON string array")
		}
	}
	secret, err := os.ReadFile(Env("AUTH_OPENSHIFT_CLIENT_SECRET_FILE", "/etc/kubekit/openshift/clientSecret"))
	if err != nil {
		return nil, errors.New("OpenShift client secret file is required")
	}
	c.ClientSecret = strings.TrimSpace(string(secret))
	return c, nil
}

type openShiftIdentity struct {
	ID, Username string
	Groups       []string
	Projects     []string
	Admin        bool
}
type openShiftProvider interface {
	AuthURL(state, verifier string) string
	Exchange(context.Context, string, string) (*oauth2.Token, error)
	Identity(context.Context, string) (openShiftIdentity, error)
}
type openShiftClient struct {
	oauth               oauth2.Config
	oauthHTTP, apiHTTP  *http.Client
	apiURL              string
	groups, adminGroups map[string]bool
	pkce                bool
}

// ConfigureOpenShift uses the user's token for identity/projects, never the pod's
// bearer token. Existing Kubernetes resource operations keep their own client.
func (a *Auth) ConfigureOpenShift(c *OpenShiftConfig, cluster *rest.Config) error {
	if c == nil {
		return nil
	}
	if !a.secure {
		return errors.New("OpenShift login requires secure HTTPS cookies")
	}
	public, err := httpsOrigin(c.PublicURL)
	if err != nil {
		return errors.New("invalid OpenShift publicURL: " + err.Error())
	}
	issuer, err := httpsOrigin(c.OAuthURL)
	if err != nil {
		return errors.New("invalid OpenShift oauthURL: " + err.Error())
	}
	if strings.TrimSpace(c.ClientID) == "" || strings.TrimSpace(c.ClientSecret) == "" || len(c.AllowedGroups)+len(c.AdminGroups) == 0 {
		return errors.New("OpenShift clientID, client secret and at least one allowedGroups or adminGroups entry are required")
	}
	groups, adminGroups := map[string]bool{}, map[string]bool{}
	for _, g := range c.AllowedGroups {
		if strings.TrimSpace(g) == "" {
			return errors.New("OpenShift allowedGroups cannot contain empty groups")
		}
		groups[g] = true
	}
	for _, g := range c.AdminGroups {
		if strings.TrimSpace(g) == "" {
			return errors.New("OpenShift adminGroups cannot contain empty groups")
		}
		adminGroups[g] = true
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil || !pool.AppendCertsFromPEM(pem) {
			return errors.New("invalid OpenShift OAuth CA bundle")
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if cluster == nil || cluster.TLSClientConfig.Insecure {
		return errors.New("OpenShift API requires a trusted in-cluster configuration")
	}
	apiConfig := rest.CopyConfig(cluster)
	apiConfig.BearerToken, apiConfig.BearerTokenFile, apiConfig.Username, apiConfig.Password = "", "", "", ""
	apiConfig.AuthProvider, apiConfig.ExecProvider = nil, nil
	apiConfig.TLSClientConfig.CertData, apiConfig.TLSClientConfig.KeyData = nil, nil
	apiConfig.TLSClientConfig.CertFile, apiConfig.TLSClientConfig.KeyFile = "", ""
	apiTransport, err := rest.TransportFor(apiConfig)
	if err != nil {
		return errors.New("could not configure OpenShift API TLS")
	}
	api, err := httpsOrigin(cluster.Host)
	if err != nil {
		return errors.New("invalid OpenShift API origin")
	}
	noRedirect := func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	a.openshift = &openShiftClient{
		oauth:     oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: public + "/api/auth/openshift/callback", Scopes: []string{"user:info", "user:list-projects"}, Endpoint: oauth2.Endpoint{AuthURL: issuer + "/oauth/authorize", TokenURL: issuer + "/oauth/token", AuthStyle: oauth2.AuthStyleInParams}},
		oauthHTTP: &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: noRedirect},
		apiHTTP:   &http.Client{Transport: apiTransport, Timeout: 15 * time.Second, CheckRedirect: noRedirect}, apiURL: api, groups: groups, adminGroups: adminGroups, pkce: c.PKCE,
	}
	a.transactions = make(map[[32]byte]oauthTransaction)
	return nil
}

func (c *openShiftClient) AuthURL(state, verifier string) string {
	if c.pkce {
		return c.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
	}
	return c.oauth.AuthCodeURL(state)
}
func (c *openShiftClient) Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.oauthHTTP)
	if c.pkce {
		return c.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	}
	return c.oauth.Exchange(ctx, code)
}
func (c *openShiftClient) get(ctx context.Context, path, token string, output any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL+path, nil)
	if err != nil {
		return errVerification
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := c.apiHTTP.Do(req)
	if err != nil {
		return errVerification
	}
	defer res.Body.Close()
	if res.StatusCode == 401 {
		return errIdentityRejected
	}
	if res.StatusCode != 200 {
		return errVerification
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4*1024*1024+1))
	if err != nil || len(data) > 4*1024*1024 || json.Unmarshal(data, output) != nil {
		return errVerification
	}
	return nil
}
func (c *openShiftClient) Identity(ctx context.Context, token string) (openShiftIdentity, error) {
	var user struct {
		Metadata struct{ Name, UID string } `json:"metadata"`
		Groups   []string                   `json:"groups"`
	}
	if err := c.get(ctx, "/apis/user.openshift.io/v1/users/~", token, &user); err != nil {
		return openShiftIdentity{}, err
	}
	admitted, admin := false, false
	for _, group := range user.Groups {
		if c.adminGroups[group] {
			admitted, admin = true, true
		}
		if c.groups[group] {
			admitted = true
		}
	}
	if !admitted || user.Metadata.Name == "" || user.Metadata.UID == "" {
		return openShiftIdentity{}, errIdentityRejected
	}
	groups := append([]string{}, user.Groups...)
	sort.Strings(groups)
	identity := openShiftIdentity{ID: user.Metadata.UID, Username: user.Metadata.Name, Groups: groups, Projects: []string{}, Admin: admin}
	if admin {
		return identity, nil
	}
	continuation := ""
	seen := map[string]bool{}
	for page := 0; page < 1000; page++ {
		q := url.Values{"limit": {"500"}}
		if continuation != "" {
			q.Set("continue", continuation)
		}
		var list struct {
			Metadata struct {
				Continue string `json:"continue"`
			} `json:"metadata"`
			Items []struct {
				Metadata struct {
					Name string `json:"name"`
				} `json:"metadata"`
			} `json:"items"`
		}
		if err := c.get(ctx, "/apis/project.openshift.io/v1/projects?"+q.Encode(), token, &list); err != nil {
			return openShiftIdentity{}, err
		}
		for _, project := range list.Items {
			if project.Metadata.Name == "" {
				return openShiftIdentity{}, errVerification
			}
			identity.Projects = append(identity.Projects, project.Metadata.Name)
		}
		if list.Metadata.Continue == "" {
			sort.Strings(identity.Projects)
			return identity, nil
		}
		if seen[list.Metadata.Continue] {
			return openShiftIdentity{}, errVerification
		}
		seen[list.Metadata.Continue] = true
		continuation = list.Metadata.Continue
	}
	return openShiftIdentity{}, errVerification
}

type oauthTransaction struct {
	Binding   [32]byte
	Verifier  string
	ExpiresAt time.Time
}
type sessionRefresh struct {
	sync.Mutex
	failedAt     time.Time
	failedStatus int
}

func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func transactionCookie(w http.ResponseWriter, value string, expiry time.Time) {
	age := 300
	if value == "" {
		age = -1
		expiry = time.Unix(1, 0)
	}
	http.SetCookie(w, &http.Cookie{Name: oauthCookie, Value: value, Path: "/api/auth/openshift", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: age, Expires: expiry})
}
func (a *Auth) openShiftStart(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		fail(w, 403, "same-origin access required")
		return
	}
	state, err := randomToken()
	if err != nil {
		fail(w, 500, "could not start authentication")
		return
	}
	binding, err := randomToken()
	if err != nil {
		fail(w, 500, "could not start authentication")
		return
	}
	verifier := oauth2.GenerateVerifier()
	now := a.now()
	a.mu.Lock()
	for k, tx := range a.transactions {
		if !now.Before(tx.ExpiresAt) {
			delete(a.transactions, k)
		}
	}
	if len(a.transactions) >= 128 {
		a.mu.Unlock()
		fail(w, 429, "too many pending logins")
		return
	}
	if old, err := r.Cookie(oauthCookie); err == nil {
		oldHash := sha256.Sum256([]byte(old.Value))
		for k, tx := range a.transactions {
			if tx.Binding == oldHash {
				delete(a.transactions, k)
			}
		}
	}
	expiry := now.Add(5 * time.Minute)
	a.transactions[sha256.Sum256([]byte(state))] = oauthTransaction{sha256.Sum256([]byte(binding)), verifier, expiry}
	a.mu.Unlock()
	transactionCookie(w, binding, expiry)
	http.Redirect(w, r, a.openshift.AuthURL(state, verifier), http.StatusFound)
}
func (a *Auth) openShiftCallback(w http.ResponseWriter, r *http.Request) {
	failure := func() { http.Redirect(w, r, "/?authError=openshift", http.StatusSeeOther) }
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie(oauthCookie)
	if err != nil || len(state) != 64 || len(cookie.Value) != 64 {
		failure()
		return
	}
	key, binding := sha256.Sum256([]byte(state)), sha256.Sum256([]byte(cookie.Value))
	a.mu.Lock()
	tx, ok := a.transactions[key]
	if ok && subtle.ConstantTimeCompare(tx.Binding[:], binding[:]) == 1 {
		delete(a.transactions, key)
	} else {
		ok = false
	}
	a.mu.Unlock()
	if !ok || !a.now().Before(tx.ExpiresAt) {
		failure()
		return
	}
	transactionCookie(w, "", time.Time{})
	q := r.URL.Query()
	if q.Get("error") != "" || q.Get("code") == "" || len(q["code"]) != 1 || len(q["state"]) != 1 {
		failure()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	token, err := a.openshift.Exchange(ctx, q.Get("code"), tx.Verifier)
	if err != nil || token == nil || token.AccessToken == "" || !strings.EqualFold(token.Type(), "Bearer") {
		failure()
		return
	}
	verifiedAt := a.now()
	identity, err := a.openshift.Identity(ctx, token.AccessToken)
	if err != nil {
		failure()
		return
	}
	now := a.now()
	expiry := now.Add(sessionLifetime)
	if !token.Expiry.IsZero() && token.Expiry.Before(expiry) {
		expiry = token.Expiry
	}
	if !now.Before(expiry) {
		failure()
		return
	}
	s := loginSession{ExpiresAt: expiry, created: now, Provider: "openshift", Username: identity.Username, UserID: identity.ID, accessToken: token.AccessToken, groups: identity.Groups, projects: identity.Projects, admin: identity.Admin, verifiedAt: verifiedAt, refresh: &sessionRefresh{}}
	if err := a.issueSession(w, r, s); err != nil {
		failure()
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// authorizedSession coalesces refreshes per session without blocking local users
// or unrelated users. An expired snapshot is never used on provider failure.
func (a *Auth) authorizedSession(r *http.Request) (loginSession, int) {
	s, ok := a.session(r)
	if !ok {
		return loginSession{}, 401
	}
	if s.Provider != "openshift" {
		return s, 200
	}
	if s.refresh == nil || a.openshift == nil {
		return loginSession{}, 401
	}
	s.refresh.Lock()
	defer s.refresh.Unlock()
	s, ok = a.session(r)
	if !ok {
		return loginSession{}, 401
	}
	if a.now().Before(s.verifiedAt.Add(authorizationLifetime)) {
		return s, 200
	}
	// Coalesce failed checks too, without granting access to stale data.
	if s.refresh.failedStatus != 0 && a.now().Before(s.refresh.failedAt.Add(time.Second)) {
		return loginSession{}, s.refresh.failedStatus
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	verifiedAt := a.now()
	identity, err := a.openshift.Identity(ctx, s.accessToken)
	if errors.Is(err, errIdentityRejected) || (err == nil && identity.ID != s.UserID) {
		a.revoke(r)
		return loginSession{}, 401
	}
	if err != nil {
		s.refresh.failedAt, s.refresh.failedStatus = a.now(), http.StatusServiceUnavailable
		return loginSession{}, 503
	}
	cookie, _ := r.Cookie(sessionCookie)
	key := sha256.Sum256([]byte(cookie.Value))
	a.mu.Lock()
	defer a.mu.Unlock()
	current, ok := a.sessions[key]
	if !ok || current.refresh != s.refresh || !a.now().Before(current.ExpiresAt) {
		return loginSession{}, 401
	}
	s.projects, s.groups, s.admin, s.Username, s.verifiedAt = identity.Projects, identity.Groups, identity.Admin, identity.Username, verifiedAt
	s.refresh.failedStatus = 0
	a.sessions[key] = s
	return s, 200
}
