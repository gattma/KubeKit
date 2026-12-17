package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

func TestAdminGroupConfiguration(t *testing.T) {
	cluster := &rest.Config{Host: "https://api.test"}
	valid := OpenShiftConfig{PublicURL: "https://kubekit.test", OAuthURL: "https://oauth.test", ClientID: "kubekit", ClientSecret: "secret"}
	for name, tc := range map[string]struct {
		allowed, admin []string
		ok             bool
	}{
		"admin only":  {nil, []string{"ops"}, true},
		"mixed":       {[]string{"dev"}, []string{"ops"}, true},
		"legacy":      {[]string{"dev"}, nil, true},
		"both empty":  {nil, nil, false},
		"blank admin": {[]string{"dev"}, []string{" "}, false},
	} {
		c := valid
		c.AllowedGroups, c.AdminGroups = tc.allowed, tc.admin
		if err := testAuth(t, false).ConfigureOpenShift(&c, cluster); (err == nil) != tc.ok {
			t.Fatal(name, err)
		}
	}
	secret := filepath.Join(t.TempDir(), "clientSecret")
	os.WriteFile(secret, []byte("secret\n"), 0600)
	t.Setenv("AUTH_OPENSHIFT_ENABLED", "true")
	t.Setenv("AUTH_OPENSHIFT_CLIENT_SECRET_FILE", secret)
	t.Setenv("AUTH_OPENSHIFT_ALLOWED_GROUPS", `[]`)
	if c, err := OpenShiftConfigFromEnv(); err != nil || len(c.AdminGroups) != 0 {
		t.Fatal("legacy environment rejected", err)
	}
	t.Setenv("AUTH_OPENSHIFT_ADMIN_GROUPS", `["ops"]`)
	if c, err := OpenShiftConfigFromEnv(); err != nil || len(c.AdminGroups) != 1 {
		t.Fatal("admin groups not read", err)
	}
	t.Setenv("AUTH_OPENSHIFT_ADMIN_GROUPS", `ops`)
	if _, err := OpenShiftConfigFromEnv(); err == nil {
		t.Fatal("malformed admin groups accepted")
	}
}

func TestAdminRoleFromVerifiedGroups(t *testing.T) {
	var groups []string
	var projectCalls int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "users") {
			json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{"name": "alice", "uid": "uid-alice"}, "groups": groups})
			return
		}
		atomic.AddInt32(&projectCalls, 1)
		json.NewEncoder(w).Encode(map[string]any{"metadata": map[string]string{}, "items": []any{map[string]any{"metadata": map[string]string{"name": "team-a"}}}})
	}))
	defer server.Close()
	c := &openShiftClient{apiURL: server.URL, apiHTTP: server.Client(), groups: map[string]bool{"dev": true}, adminGroups: map[string]bool{"ops": true}}
	for _, tc := range []struct {
		name     string
		groups   []string
		admin    bool
		rejected bool
		projects int32
	}{
		{"admin only", []string{"ops"}, true, false, 0},
		{"admin and allowed", []string{"dev", "ops"}, true, false, 0},
		{"allowed only", []string{"dev"}, false, false, 1},
		{"case differs", []string{"OPS"}, false, true, 0},
		{"no match", []string{"other"}, false, true, 0},
	} {
		groups, projectCalls = tc.groups, 0
		identity, err := c.Identity(context.Background(), "token")
		if (err != nil) != tc.rejected || (err == nil && identity.Admin != tc.admin) || projectCalls != tc.projects {
			t.Fatal(tc.name, identity, err, projectCalls)
		}
	}
}

func adminSession(t *testing.T, a *Auth, admin bool, projects ...string) *http.Cookie {
	t.Helper()
	a.transactions = map[[32]byte]oauthTransaction{}
	s := loginSession{Provider: "openshift", Username: "alice", UserID: "uid-alice", accessToken: "token", admin: admin, projects: projects, verifiedAt: a.now(), created: a.now(), ExpiresAt: a.now().Add(time.Hour), refresh: &sessionRefresh{}}
	w := httptest.NewRecorder()
	if err := a.issueSession(w, httptest.NewRequest("GET", "https://kubekit.test/", nil), s); err != nil {
		t.Fatal(err)
	}
	return w.Result().Cookies()[0]
}

func TestAdminSessionNeedsNoPersonalGrants(t *testing.T) {
	auth := testAuth(t, false)
	auth.openshift = mockOpenShift{}
	app := testApp(t)
	labels := map[string]string{"sealedsecrets.bitnami.com/sealed-secrets-key": "active"}
	app.Client = fake.NewSimpleClientset(&core.Secret{ObjectMeta: metav1.ObjectMeta{Name: "active", Namespace: "operator", Labels: labels}, Data: map[string][]byte{"tls.key": []byte("KEY"), "tls.crt": []byte("CERT")}})
	app.configureSealedSecrets(nil, nil, "operator")
	var reviews int32
	app.review = func(context.Context, loginSession, string, accessPermission) (bool, error) {
		atomic.AddInt32(&reviews, 1)
		return false, nil
	}
	app.results = map[string]Result{"a": {ID: "a", Request: Request{Namespace: "team-a"}}, "x": {ID: "x", Request: Request{Namespace: "unconfigured"}}}
	h := auth.Wrap(app.Handler(t.TempDir()))
	admin, ordinary := adminSession(t, auth, true), adminSession(t, auth, false, "team-a")
	for _, tc := range []struct {
		name, path string
		cookie     *http.Cookie
		status     int
	}{
		{"admin sees all configured namespaces", "/api/namespaces", admin, 200},
		{"admin services without review", "/api/namespaces/team-b/services", admin, 200},
		{"admin outside configuration", "/api/namespaces/unconfigured/services", admin, 403},
		{"admin own results only in scope", "/api/tests/a", admin, 200},
		{"admin hidden out-of-scope result", "/api/tests/x", admin, 404},
		{"admin controller keys", "/api/sealed-secrets/keys", admin, 200},
		{"ordinary controller keys", "/api/sealed-secrets/keys", ordinary, 403},
		{"ordinary denied by review", "/api/namespaces/team-a/services", ordinary, 403},
	} {
		w := authRequest(h, "GET", tc.path, "", tc.cookie, "")
		if w.Code != tc.status {
			t.Fatal(tc.name, w.Code, w.Body.String())
		}
		if tc.cookie == admin && tc.status == 200 && tc.path == "/api/namespaces" && (!strings.Contains(w.Body.String(), "team-a") || !strings.Contains(w.Body.String(), "team-b")) {
			t.Fatal(w.Body.String())
		}
	}
	if reviews != 1 {
		t.Fatal("only the ordinary user may be reviewed, got", reviews)
	}
	var session struct {
		Provider   string
		CanDecrypt bool
	}
	json.Unmarshal(authRequest(h, "GET", "/api/auth/session", "", admin, "").Body.Bytes(), &session)
	if session.Provider != "openshift" || !session.CanDecrypt {
		t.Fatal(session)
	}
	json.Unmarshal(authRequest(h, "GET", "/api/auth/session", "", ordinary, "").Body.Bytes(), &session)
	if session.CanDecrypt {
		t.Fatal("ordinary session can decrypt")
	}
}

func TestAdminRoleFollowsRefresh(t *testing.T) {
	auth := testAuth(t, false)
	now := time.Now()
	auth.now = func() time.Time { return now }
	admin := true
	var projects []string
	auth.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
		return openShiftIdentity{ID: "uid-alice", Username: "alice", Admin: admin, Projects: projects}, nil
	}}
	app := testApp(t)
	var reviews int32
	app.review = func(context.Context, loginSession, string, accessPermission) (bool, error) {
		atomic.AddInt32(&reviews, 1)
		return true, nil
	}
	h := auth.Wrap(app.Handler(t.TempDir()))
	cookie := adminSession(t, auth, true)
	version := func() string {
		return authRequest(h, "GET", "/api/namespaces", "", cookie, "").Header().Get("X-KubeKit-Access-Version")
	}
	adminVersion := version()
	now = now.Add(time.Minute)
	admin, projects = false, []string{"team-a", "team-b"}
	if w := authRequest(h, "GET", "/api/sealed-secrets/keys", "", cookie, ""); w.Code != 403 {
		t.Fatal("demoted session kept admin rights", w.Code)
	}
	if version() == adminVersion {
		t.Fatal("access version ignored role change with identical namespaces")
	}
	var session struct{ CanDecrypt bool }
	json.Unmarshal(authRequest(h, "GET", "/api/auth/session", "", cookie, "").Body.Bytes(), &session)
	if session.CanDecrypt {
		t.Fatal("demoted session still advertises decryption")
	}
	before := reviews
	authRequest(h, "GET", "/api/namespaces/team-a/services", "", cookie, "")
	if reviews == before {
		t.Fatal("demoted session was not reviewed")
	}
	now = now.Add(time.Minute)
	admin, projects = true, nil
	if w := authRequest(h, "GET", "/api/namespaces", "", cookie, ""); !strings.Contains(w.Body.String(), "team-b") {
		t.Fatal("promotion ignored", w.Body.String())
	}
	now = now.Add(time.Minute)
	auth.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
		return openShiftIdentity{}, errIdentityRejected
	}}
	if w := authRequest(h, "GET", "/api/namespaces", "", cookie, ""); w.Code != 401 {
		t.Fatal("lost admission kept admin session", w.Code)
	}
}

func TestAdminDebugPodsStayPersonal(t *testing.T) {
	a, auth := debugTestApp(t)
	var reviews int32
	a.review = func(context.Context, loginSession, string, accessPermission) (bool, error) {
		atomic.AddInt32(&reviews, 1)
		return false, nil
	}
	auth.openshift = mockOpenShift{}
	own, _ := seedDebug(t, a, "openshift", "uid-alice", "own", "team-a", true)
	other, _ := seedDebug(t, a, "openshift", "uid-bob", "other", "team-a", true)
	cookie := adminSession(t, auth, true)
	w := debugRequest(a, auth, cookie, "GET", "/api/debug-pods", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), own.Name) || strings.Contains(w.Body.String(), other.Name) {
		t.Fatal("admin must see only own workloads", w.Code, w.Body.String())
	}
	if w := debugRequest(a, auth, cookie, "DELETE", "/api/debug-pods/team-a/"+other.Name, ""); w.Code != 404 {
		t.Fatal("foreign workload reachable", w.Code)
	}
	if w := debugRequest(a, auth, cookie, "DELETE", "/api/debug-pods/team-a/"+own.Name, ""); w.Code != 202 {
		t.Fatal("own workload not deletable", w.Code, w.Body.String())
	}
	if reviews != 0 {
		t.Fatal("admin was reviewed", reviews)
	}
	ordinary := adminSession(t, auth, false, "team-a")
	if w := debugRequest(a, auth, ordinary, "DELETE", "/api/debug-pods/team-a/"+other.Name, ""); w.Code != 404 || reviews == 0 {
		t.Fatal("ordinary session must still be reviewed", w.Code, reviews)
	}
}

func TestAdminLabelsStillValidated(t *testing.T) {
	auth := testAuth(t, false)
	auth.openshift = mockOpenShift{}
	app := testApp(t)
	app.review = func(context.Context, loginSession, string, accessPermission) (bool, error) { return false, nil }
	h := auth.Wrap(app.Handler(t.TempDir()))
	admin := adminSession(t, auth, true)
	for label, status := range map[string]int{`"connection-master/test-id":"x"`: 400, `"sidecar.istio.io/inject":"false"`: 400} {
		w := authRequest(h, "POST", "/api/tests", "https://kubekit.test", admin, `{"namespace":"team-a","url":"https://example.org","labels":{`+label+`}}`)
		if w.Code != status {
			t.Fatal(label, w.Code, w.Body.String())
		}
	}
}
