package app

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

type mockOpenShift struct {
	identity func(context.Context, string) (openShiftIdentity, error)
	exchange func(context.Context, string, string) (*oauth2.Token, error)
}

func (m mockOpenShift) AuthURL(state, verifier string) string {
	return "https://oauth.test/oauth/authorize?state=" + state
}
func (m mockOpenShift) Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error) {
	if m.exchange != nil {
		return m.exchange(ctx, code, verifier)
	}
	return &oauth2.Token{AccessToken: "server-only-token", TokenType: "Bearer"}, nil
}
func (m mockOpenShift) Identity(ctx context.Context, token string) (openShiftIdentity, error) {
	if m.identity != nil {
		return m.identity(ctx, token)
	}
	return openShiftIdentity{ID: "uid-alice", Username: "admin", Projects: []string{"team-a"}}, nil
}
func openShiftSession(t *testing.T, a *Auth, projects ...string) *http.Cookie {
	t.Helper()
	a.openshift = mockOpenShift{}
	a.transactions = map[[32]byte]oauthTransaction{}
	r := httptest.NewRequest("GET", "https://kubekit.test/", nil)
	w := httptest.NewRecorder()
	s := loginSession{Provider: "openshift", Username: "admin", UserID: "uid-alice", accessToken: "server-only-token", projects: projects, verifiedAt: a.now(), created: a.now(), ExpiresAt: a.now().Add(time.Hour), refresh: &sessionRefresh{}}
	if err := a.issueSession(w, r, s); err != nil {
		t.Fatal(err)
	}
	return w.Result().Cookies()[0]
}

func TestOpenShiftConfiguration(t *testing.T) {
	a := testAuth(t, false)
	valid := OpenShiftConfig{PublicURL: "https://kubekit.test", OAuthURL: "https://oauth.test", ClientID: "kubekit", ClientSecret: "secret", AllowedGroups: []string{"admins"}}
	cluster := &rest.Config{Host: "https://api.test"}
	if err := a.ConfigureOpenShift(&valid, cluster); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://host", "https://u:p@host", "https://host/path", "https://host?x=1", "https://host/#x", "https://host?"} {
		c := valid
		c.PublicURL = bad
		if err := a.ConfigureOpenShift(&c, cluster); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	for _, edit := range []func(*OpenShiftConfig){func(c *OpenShiftConfig) { c.ClientSecret = "" }, func(c *OpenShiftConfig) { c.AllowedGroups = nil }, func(c *OpenShiftConfig) { c.AllowedGroups = []string{" "} }, func(c *OpenShiftConfig) { c.CAFile = filepath.Join(t.TempDir(), "missing") }} {
		c := valid
		edit(&c)
		if a.ConfigureOpenShift(&c, cluster) == nil {
			t.Fatal("accepted invalid configuration")
		}
	}
	if testAuth(t, true).ConfigureOpenShift(&valid, cluster) == nil {
		t.Fatal("accepted insecure cookies")
	}
	cluster.Insecure = true
	if a.ConfigureOpenShift(&valid, cluster) == nil {
		t.Fatal("accepted insecure API TLS")
	}
	t.Setenv("AUTH_OPENSHIFT_ENABLED", "false")
	t.Setenv("AUTH_OPENSHIFT_CLIENT_SECRET_FILE", "/missing")
	if c, err := OpenShiftConfigFromEnv(); err != nil || c != nil {
		t.Fatal("disabled mode read OAuth secret")
	}
	t.Setenv("AUTH_OPENSHIFT_ENABLED", "true")
	t.Setenv("AUTH_OPENSHIFT_ALLOWED_GROUPS", `["admins"]`)
	secret := filepath.Join(t.TempDir(), "clientSecret")
	os.WriteFile(secret, []byte("secret\n"), 0600)
	t.Setenv("AUTH_OPENSHIFT_CLIENT_SECRET_FILE", secret)
	if c, err := OpenShiftConfigFromEnv(); err != nil || c.ClientSecret != "secret" {
		t.Fatal("secret loading failed")
	}
}

func TestOpenShiftCallbackTransactions(t *testing.T) {
	for _, variant := range []string{"success", "missing", "mismatch", "other-browser", "expired", "denied", "exchange-failure", "group-denied", "expired-token"} {
		t.Run(variant, func(t *testing.T) {
			a := testAuth(t, false)
			a.openshift = mockOpenShift{}
			a.transactions = map[[32]byte]oauthTransaction{}
			h := a.Wrap(http.NotFoundHandler())
			start := authRequest(h, "GET", "/api/auth/openshift/start", "", nil, "")
			if start.Code != 302 {
				t.Fatal(start.Code)
			}
			cookie := start.Result().Cookies()[0]
			if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatal("unsafe transaction cookie")
			}
			location, _ := url.Parse(start.Header().Get("Location"))
			state := location.Query().Get("state")
			query := url.Values{"state": {state}, "code": {"code"}}
			switch variant {
			case "missing":
				query.Del("state")
			case "mismatch":
				query.Set("state", strings.Repeat("a", 64))
			case "other-browser":
				cookie.Value = strings.Repeat("b", 64)
			case "expired":
				a.now = func() time.Time { return time.Now().Add(6 * time.Minute) }
			case "denied":
				query.Set("error", "access_denied")
			case "exchange-failure":
				a.openshift = mockOpenShift{exchange: func(context.Context, string, string) (*oauth2.Token, error) {
					return nil, errors.New("sensitive-provider-error")
				}}
			case "group-denied":
				a.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
					return openShiftIdentity{}, errIdentityRejected
				}}
			case "expired-token":
				a.openshift = mockOpenShift{exchange: func(context.Context, string, string) (*oauth2.Token, error) {
					return &oauth2.Token{AccessToken: "secret", Expiry: time.Now().Add(-time.Minute)}, nil
				}}
			}
			callback := "/api/auth/openshift/callback?" + query.Encode()
			w := authRequest(h, "GET", callback, "", cookie, "")
			if w.Code != 303 {
				t.Fatal(w.Code)
			}
			if variant != "success" {
				if len(a.sessions) != 0 || w.Header().Get("Location") != "/?authError=openshift" {
					t.Fatal("failed callback created session")
				}
				return
			}
			var sessionCookieValue *http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == sessionCookie {
					sessionCookieValue = c
				}
			}
			if sessionCookieValue == nil {
				t.Fatal("missing session")
			}
			response := authRequest(h, "GET", "/api/auth/session", "", sessionCookieValue, "")
			if !strings.Contains(response.Body.String(), `"provider":"openshift"`) || !strings.Contains(response.Body.String(), `"canDecrypt":false`) || strings.Contains(response.Body.String(), "server-only-token") {
				t.Fatal(response.Body.String())
			}
			authRequest(h, "GET", callback, "", cookie, "")
			if len(a.sessions) != 1 {
				t.Fatal("replay created session")
			}
			authRequest(h, "POST", "/api/auth/logout", "https://kubekit.test", sessionCookieValue, "")
			if len(a.sessions) != 0 {
				t.Fatal("logout retained OAuth token")
			}
		})
	}
}

func TestPersonalNamespaceBoundaries(t *testing.T) {
	a := testAuth(t, false)
	application := testApp(t)
	application.results = map[string]Result{"visible": {ID: "visible", Request: Request{Namespace: "team-a"}}, "hidden": {ID: "hidden", Request: Request{Namespace: "team-b"}}}
	h := a.Wrap(application.Handler(t.TempDir()))
	cookie := openShiftSession(t, a, "team-a", "outside")
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/api/namespaces", "", 200},
		{"GET", "/api/namespaces/team-b/services", "", 403},
		{"GET", "/api/namespaces/team-b/pods", "", 403},
		{"POST", "/api/tests", `{"namespace":"team-b","url":"https://example.com"}`, 403},
		{"GET", "/api/tests", "", 200},
		{"GET", "/api/tests/hidden", "", 404},
		{"GET", "/api/tests/visible", "", 200},
		{"GET", "/api/sealed-secrets/keys", "", 403},
	} {
		w := authRequest(h, tc.method, tc.path, "https://kubekit.test", cookie, tc.body)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
		if w.Code == 200 && (strings.Contains(w.Body.String(), "team-b") || strings.Contains(w.Body.String(), "outside")) {
			t.Fatal("hidden namespace leaked", w.Body.String())
		}
	}
	if len(application.Client.(*fake.Clientset).Actions()) != 0 {
		t.Fatal("denied operation reached Kubernetes")
	}
	second := openShiftSession(t, a, "team-b")
	w := authRequest(h, "GET", "/api/namespaces", "", second, "")
	if !strings.Contains(w.Body.String(), "team-b") || strings.Contains(w.Body.String(), "team-a") {
		t.Fatal("users share namespace visibility")
	}
	empty := openShiftSession(t, a, "outside")
	if w := authRequest(h, "GET", "/api/namespaces", "", empty, ""); !strings.Contains(w.Body.String(), `"namespaces":[]`) {
		t.Fatal(w.Body.String())
	}
	local := signIn(t, a, h)
	if w := authRequest(h, "GET", "/api/namespaces", "", local, ""); !strings.Contains(w.Body.String(), "team-b") {
		t.Fatal("local access restricted")
	}
}

func TestRestrictedAggregateCollection(t *testing.T) {
	a := testAuth(t, false)
	application := testApp(t)
	manifest := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": map[string]interface{}{"name": "sealed", "namespace": "team-a"}}}
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{sealedSecretResource: "SealedSecretList"}, manifest)
	application.configureSealedSecrets(dynamicClient, nil, "operator")
	client := fake.NewSimpleClientset(&core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}}, &core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-b"}})
	application.Client = client
	h := a.Wrap(application.Handler(t.TempDir()))
	cookie := openShiftSession(t, a, "team-a")
	for _, path := range []string{"/api/network-policy-topology", "/api/sealed-secrets"} {
		w := authRequest(h, "GET", path, "", cookie, "")
		if w.Code != 200 || strings.Contains(w.Body.String(), "team-b") {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	for _, action := range client.Actions() {
		if action.GetNamespace() == "team-b" {
			t.Fatal("hidden namespace fetched")
		}
	}
	for _, action := range dynamicClient.Actions() {
		if action.GetNamespace() != "team-a" {
			t.Fatal("hidden inventory fetched")
		}
	}
}

func TestOpenShiftRefresh(t *testing.T) {
	for _, outcome := range []string{"revoked-project", "token-rejected", "group-removed", "outage", "identity-changed"} {
		t.Run(outcome, func(t *testing.T) {
			a := testAuth(t, false)
			now := time.Now()
			a.now = func() time.Time { return now }
			cookie := openShiftSession(t, a, "team-a")
			a.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
				switch outcome {
				case "token-rejected", "group-removed":
					return openShiftIdentity{}, errIdentityRejected
				case "outage":
					return openShiftIdentity{}, errVerification
				case "identity-changed":
					return openShiftIdentity{ID: "other"}, nil
				}
				return openShiftIdentity{ID: "uid-alice", Username: "alice", Projects: []string{}}, nil
			}}
			h := a.Wrap(testApp(t).Handler(t.TempDir()))
			before := authRequest(h, "GET", "/api/namespaces", "", cookie, "")
			if before.Code != 200 || !strings.Contains(before.Body.String(), "team-a") {
				t.Fatal("valid snapshot not used")
			}
			now = now.Add(time.Minute)
			w := authRequest(h, "GET", "/api/namespaces", "", cookie, "")
			expected := 401
			if outcome == "outage" {
				expected = 503
			}
			if outcome == "revoked-project" {
				expected = 200
			}
			if w.Code != expected || strings.Contains(w.Body.String(), "team-a") {
				t.Fatal(w.Code, w.Body.String())
			}
			if outcome == "outage" {
				if len(a.sessions) != 1 {
					t.Fatal("transient outage deleted session")
				}
				if w = authRequest(h, "GET", "/api/namespaces", "", cookie, ""); w.Code != 503 {
					t.Fatal("stale snapshot reused")
				}
			}
		})
	}
}

func TestConcurrentRefreshAndLogout(t *testing.T) {
	for _, logout := range []bool{false, true} {
		a := testAuth(t, false)
		now := time.Now()
		a.now = func() time.Time { return now }
		cookie := openShiftSession(t, a, "team-a")
		now = now.Add(time.Minute)
		entered, release := make(chan struct{}), make(chan struct{})
		var calls atomic.Int32
		a.openshift = mockOpenShift{identity: func(ctx context.Context, token string) (openShiftIdentity, error) {
			if calls.Add(1) == 1 {
				close(entered)
			}
			<-release
			return openShiftIdentity{ID: "uid-alice", Username: "alice", Projects: []string{"team-b"}}, nil
		}}
		h := a.Wrap(testApp(t).Handler(t.TempDir()))
		var wg sync.WaitGroup
		responses := make(chan int, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); responses <- authRequest(h, "GET", "/api/namespaces", "", cookie, "").Code }()
		}
		<-entered
		if logout {
			authRequest(h, "POST", "/api/auth/logout", "https://kubekit.test", cookie, "")
		}
		close(release)
		wg.Wait()
		close(responses)
		for status := range responses {
			expected := 200
			if logout {
				expected = 401
			}
			if status != expected {
				t.Fatalf("status %d logout %v", status, logout)
			}
		}
		if calls.Load() != 1 {
			t.Fatal("refresh not coalesced", calls.Load())
		}
		if logout && len(a.sessions) != 0 {
			t.Fatal("refresh resurrected session")
		}
	}
}

func TestOpenShiftHTTPIdentityAndPagination(t *testing.T) {
	var mode string
	var calls int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer personal-token" {
			t.Error("wrong identity token")
			w.WriteHeader(401)
			return
		}
		if mode == "reject" {
			w.WriteHeader(401)
			return
		}
		if mode == "outage" {
			w.WriteHeader(503)
			return
		}
		if strings.Contains(r.URL.Path, "users") {
			groups := []string{"admins"}
			if mode == "group-denied" {
				groups = []string{"other"}
			}
			json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{"name": "alice", "uid": "uid-alice"}, "groups": groups})
			return
		}
		calls++
		continuation := "next"
		name := "team-a"
		if r.URL.Query().Get("continue") == "next" {
			continuation = ""
			name = "team-b"
		}
		if mode == "page-error" && name == "team-b" {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{"continue": continuation}, "items": []any{map[string]any{"metadata": map[string]string{"name": name}}}})
	}))
	defer server.Close()
	c := &openShiftClient{apiURL: server.URL, apiHTTP: server.Client(), groups: map[string]bool{"admins": true}}
	for _, scenario := range []string{"success", "reject", "outage", "group-denied", "page-error"} {
		mode = scenario
		calls = 0
		identity, err := c.Identity(context.Background(), "personal-token")
		if mode == "success" {
			if err != nil || len(identity.Projects) != 2 || calls != 2 || strings.Join(identity.Groups, ",") != "admins" {
				t.Fatal(identity, err, calls)
			}
		} else if err == nil {
			t.Fatal("verification failure accepted", mode)
		}
	}
}

func TestConfiguredOAuthClientUsesPersonalTokenAndTLS(t *testing.T) {
	var exchanged bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/oauth/token":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("client_id") != "kubekit" || r.Form.Get("client_secret") != "client-secret" || r.Form.Get("redirect_uri") != "https://kubekit.test/api/auth/openshift/callback" || r.Form.Get("code_verifier") != "verifier" {
				t.Error("invalid token exchange")
			}
			exchanged = true
			w.Write([]byte(`{"access_token":"personal-token","token_type":"Bearer","expires_in":120}`))
		case "/apis/user.openshift.io/v1/users/~":
			if r.Header.Get("Authorization") != "Bearer personal-token" {
				t.Error("pod token replaced personal token")
			}
			w.Write([]byte(`{"metadata":{"uid":"uid","name":"alice"},"groups":["admins"]}`))
		case "/apis/project.openshift.io/v1/projects":
			if r.Header.Get("Authorization") != "Bearer personal-token" {
				t.Error("wrong Projects token")
			}
			w.Write([]byte(`{"items":[{"metadata":{"name":"team-a"}}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	caPath := filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(caPath, ca, 0600); err != nil {
		t.Fatal(err)
	}
	a := testAuth(t, false)
	cfg := OpenShiftConfig{PublicURL: "https://kubekit.test", OAuthURL: server.URL, ClientID: "kubekit", ClientSecret: "client-secret", AllowedGroups: []string{"admins"}, CAFile: caPath, PKCE: true}
	cluster := &rest.Config{Host: server.URL, BearerToken: "pod-token", TLSClientConfig: rest.TLSClientConfig{CAData: ca}}
	if err := a.ConfigureOpenShift(&cfg, cluster); err != nil {
		t.Fatal(err)
	}
	authorize, _ := url.Parse(a.openshift.AuthURL("state", "verifier"))
	if authorize.Query().Get("code_challenge_method") != "S256" || authorize.Query().Get("scope") != "user:info user:list-projects" {
		t.Fatal("wrong scopes or PKCE")
	}
	token, err := a.openshift.Exchange(context.Background(), "code", "verifier")
	if err != nil || !exchanged || token.Expiry.IsZero() {
		t.Fatal(token, err)
	}
	identity, err := a.openshift.Identity(context.Background(), token.AccessToken)
	if err != nil || identity.Username != "alice" || len(identity.Projects) != 1 {
		t.Fatal(identity, err)
	}
	// Removing the explicitly trusted CA must fail closed, not skip verification.
	client := a.openshift.(*openShiftClient)
	client.oauthHTTP = &http.Client{Timeout: time.Second}
	if _, err := client.Exchange(context.Background(), "code", "verifier"); err == nil {
		t.Fatal("untrusted TLS accepted")
	}
}

func TestSealedDecryptRequiresSession(t *testing.T) {
	h := testAuth(t, false).Wrap(testApp(t).Handler(t.TempDir()))
	w := authRequest(h, "POST", "/api/sealed-secrets/team-a/example/decrypt", "https://kubekit.test", nil, `{"resourceVersion":"7"}`)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
