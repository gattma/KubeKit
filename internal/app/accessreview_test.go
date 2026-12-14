package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	authorization "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/remotecommand"
)

// recordingReviewer allows everything except the denied permissions and
// records every review it receives.
type recordingReviewer struct {
	mu      sync.Mutex
	denied  map[accessPermission]bool
	fail    bool
	reviews []string
}

func (rr *recordingReviewer) review(_ context.Context, s loginSession, namespace string, p accessPermission) (bool, error) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.reviews = append(rr.reviews, s.Username+" "+namespace+" "+p.String())
	if rr.fail {
		return false, errors.New("review API down")
	}
	return !rr.denied[p], nil
}
func (rr *recordingReviewer) seen() []string {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	return append([]string{}, rr.reviews...)
}

func openShiftRequest(groups ...string) *http.Request {
	s := loginSession{Provider: "openshift", Username: "alice", UserID: "uid-alice", groups: groups, projects: []string{"team-a", "team-b"}}
	return httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(context.Background(), accessContextKey{}, s))
}

func TestSubjectAccessReviewPayloadAndDecision(t *testing.T) {
	for _, tc := range []struct {
		name            string
		allowed, denied bool
		err             error
		wantAllowed     bool
		wantErr         bool
	}{
		{"allowed", true, false, nil, true, false},
		{"not allowed", false, false, nil, false, false},
		{"explicitly denied", true, true, nil, false, false},
		{"api error", false, false, errors.New("boom"), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fake.NewSimpleClientset()
			var got authorization.SubjectAccessReviewSpec
			client.PrependReactor("create", "subjectaccessreviews", func(action clienttesting.Action) (bool, runtime.Object, error) {
				review := action.(clienttesting.CreateAction).GetObject().(*authorization.SubjectAccessReview)
				got = review.Spec
				if tc.err != nil {
					return true, nil, tc.err
				}
				review.Status = authorization.SubjectAccessReviewStatus{Allowed: tc.allowed, Denied: tc.denied}
				return true, review, nil
			})
			s := loginSession{Provider: "openshift", Username: "alice", UserID: "uid-alice", groups: []string{"team-a-devs", "system:authenticated"}}
			allowed, err := subjectAccessReview(client.AuthorizationV1().SubjectAccessReviews())(context.Background(), s, "team-a", permExecPods)
			if allowed != tc.wantAllowed || (err != nil) != tc.wantErr {
				t.Fatal(allowed, err)
			}
			if tc.wantErr && !errors.Is(err, errAccessUnavailable) {
				t.Fatal("unsanitized error", err)
			}
			attrs := got.ResourceAttributes
			if got.User != "alice" || got.UID != "uid-alice" || strings.Join(got.Groups, ",") != "system:authenticated,system:authenticated:oauth,team-a-devs" ||
				attrs == nil || attrs.Namespace != "team-a" || attrs.Verb != "create" || attrs.Group != "" || attrs.Resource != "pods" || attrs.Subresource != "exec" {
				t.Fatalf("%+v %+v", got, attrs)
			}
		})
	}
}

func TestAccessReviewCacheAndFailure(t *testing.T) {
	a := testApp(t)
	rr := &recordingReviewer{}
	a.review = rr.review
	now := time.Now()
	a.accessCache.now = func() time.Time { return now }
	r := openShiftRequest("devs")
	check := func(want bool) {
		t.Helper()
		_, allowed, err := a.reviewAccess(r, "team-a", permCreateJobs)
		if err != nil || allowed != want {
			t.Fatal(allowed, err)
		}
	}
	check(true)
	check(true)
	if n := len(rr.seen()); n != 1 {
		t.Fatal("decision not cached", n)
	}
	// Different groups or namespaces are separate decisions.
	if _, _, err := a.reviewAccess(openShiftRequest("other"), "team-a", permCreateJobs); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.reviewAccess(r, "team-b", permCreateJobs); err != nil {
		t.Fatal(err)
	}
	if n := len(rr.seen()); n != 3 {
		t.Fatal("cache key too broad", n)
	}
	// A revoked permission takes effect once the cached decision expires.
	rr.denied = map[accessPermission]bool{permCreateJobs: true}
	now = now.Add(authorizationLifetime - time.Second)
	check(true)
	now = now.Add(2 * time.Second)
	check(false)
	// Failures fail closed and are not cached.
	now = now.Add(authorizationLifetime)
	rr.fail = true
	if _, allowed, err := a.reviewAccess(r, "team-a", permCreateJobs); !errors.Is(err, errAccessUnavailable) || allowed {
		t.Fatal("review failure did not fail closed", allowed, err)
	}
	rr.fail = false
	before := len(rr.seen())
	check(false)
	if len(rr.seen()) != before+1 {
		t.Fatal("failure was cached")
	}
	// Local sessions and requests without a session are never reviewed.
	before = len(rr.seen())
	local := httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(context.Background(), accessContextKey{}, loginSession{Provider: "local"}))
	if _, allowed, err := a.reviewAccess(local, "team-a", permCreateJobs); !allowed || err != nil {
		t.Fatal("local session reviewed or denied")
	}
	if len(rr.seen()) != before {
		t.Fatal("local session triggered a review")
	}
}

func TestAccessCacheBounded(t *testing.T) {
	c := newAccessCache()
	for i := 0; i < accessCacheLimit+10; i++ {
		c.put(accessCacheKey{user: "u", namespace: strings.Repeat("n", i%300), uid: string(rune(i))}, true)
	}
	if len(c.entries) > accessCacheLimit {
		t.Fatal("cache unbounded", len(c.entries))
	}
}

func TestPerActionAuthorization(t *testing.T) {
	type call struct {
		method, path, body string
	}
	for _, tc := range []struct {
		name     string
		call     call
		denied   accessPermission
		status   int
		contains string
	}{
		{"services", call{"GET", "/api/namespaces/team-a/services", ""}, permListServices, 403, "list services"},
		{"pod labels", call{"GET", "/api/namespaces/team-a/pods", ""}, permListPods, 403, "list pods"},
		{"start test without jobs", call{"POST", "/api/tests", `{"namespace":"team-a","url":"https://example.org"}`}, permCreateJobs, 403, "create jobs.batch in namespace team-a"},
		{"start test without logs", call{"POST", "/api/tests", `{"namespace":"team-a","url":"https://example.org"}`}, permReadPodLogs, 403, "get pods/log"},
		{"test result", call{"GET", "/api/tests/result-a", ""}, permReadPodLogs, 404, "test not found"},
		{"test history", call{"GET", "/api/tests", ""}, permReadPodLogs, 200, "[]"},
		{"debug launch without jobs", call{"POST", "/api/debug-pods", `{"imageId":"curl-debug","namespace":"team-a"}`}, permCreateJobs, 403, "create jobs.batch"},
		{"debug launch without exec", call{"POST", "/api/debug-pods", `{"imageId":"curl-debug","namespace":"team-a"}`}, permExecPods, 403, "create pods/exec"},
		{"debug inventory", call{"GET", "/api/debug-pods", ""}, permListJobs, 200, `"items":[]`},
		{"debug delete", call{"DELETE", "/api/debug-pods/team-a/kk-debug-mine", ""}, permDeleteJobs, 404, "debug workload not found"},
		{"debug terminal", call{"GET", "/api/debug-pods/team-a/kk-debug-mine/terminal", ""}, permExecPods, 404, "debug workload not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, auth := debugTestApp(t)
			a.Namespaces = []string{"team-a"}
			seedDebug(t, a, "openshift", "alice", "mine", "team-a", true)
			a.Debug.exec = func(context.Context, string, string, []string, remotecommand.StreamOptions) error { return nil }
			a.results = map[string]Result{"result-a": {ID: "result-a", Request: Request{Namespace: "team-a"}}}
			client := a.Client.(*fake.Clientset)
			client.ClearActions()
			rr := &recordingReviewer{denied: map[accessPermission]bool{tc.denied: true}}
			a.review = rr.review
			cookie := debugSession(t, auth, "openshift", "alice")
			auth.openshift = mockOpenShift{}
			w := debugRequest(a, auth, cookie, tc.call.method, tc.call.path, tc.call.body)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatal(w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "result-a") || strings.Contains(w.Body.String(), "kk-debug-mine") {
				t.Fatal("denied resource disclosed", w.Body.String())
			}
			if actions := client.Actions(); len(actions) != 0 {
				t.Fatalf("denied request reached Kubernetes: %v", actions)
			}
			// Review failures fail closed without touching Kubernetes.
			rr.fail = true
			a.accessCache = newAccessCache()
			w = debugRequest(a, auth, cookie, tc.call.method, tc.call.path, tc.call.body)
			if w.Code != 503 || !strings.Contains(w.Body.String(), "authorization verification unavailable") || strings.Contains(w.Body.String(), "review API down") {
				t.Fatal("review failure", w.Code, w.Body.String())
			}
			if len(client.Actions()) != 0 {
				t.Fatal("operation performed without verified authorization")
			}
			rr.fail = false
			// With every permission the same request passes authorization (the
			// terminal then fails only because this is no WebSocket upgrade).
			rr.denied = nil
			a.accessCache = newAccessCache()
			if w := debugRequest(a, auth, cookie, tc.call.method, tc.call.path, tc.call.body); w.Code == 403 || w.Code == 404 || w.Code == 503 {
				t.Fatal("permitted request rejected", w.Code, w.Body.String())
			}
		})
	}
}

func TestPerActionAuthorizationRequestsMappedPermissions(t *testing.T) {
	a, auth := debugTestApp(t)
	a.Namespaces = []string{"team-a"}
	rr := &recordingReviewer{}
	a.review = rr.review
	cookie := debugSession(t, auth, "openshift", "alice")
	auth.openshift = mockOpenShift{}
	// debugSession uses the display name "same-name" as Kubernetes user name.
	for _, tc := range []struct {
		method, path, body string
		want               []string
	}{
		{"POST", "/api/tests", `{"namespace":"team-a","url":"https://example.org"}`, []string{"create jobs.batch", "get pods/log"}},
		{"GET", "/api/network-policy-topology", "", []string{"list pods", "list networkpolicies.networking.k8s.io"}},
		{"POST", "/api/debug-pods", `{"imageId":"curl-debug","namespace":"team-a"}`, []string{"create jobs.batch", "create pods/exec"}},
		{"GET", "/api/debug-pods", "", []string{"list jobs.batch"}},
	} {
		a.accessCache = newAccessCache()
		rr.reviews = nil
		w := debugRequest(a, auth, cookie, tc.method, tc.path, tc.body)
		if w.Code >= 400 {
			t.Fatal(tc.path, w.Code, w.Body.String())
		}
		got := rr.seen()
		if len(got) != len(tc.want) {
			t.Fatal(tc.path, got)
		}
		for i, p := range tc.want {
			if got[i] != "same-name team-a "+p {
				t.Fatal(tc.path, got)
			}
		}
	}
}

func TestAggregatesOmitDeniedNamespaces(t *testing.T) {
	a := testAuth(t, false)
	application := testApp(t)
	manifest := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": map[string]interface{}{"name": "sealed-b", "namespace": "team-b"}}}
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{sealedSecretResource: "SealedSecretList"}, manifest)
	application.configureSealedSecrets(dynamicClient, nil, "operator")
	application.results = map[string]Result{"result-b": {ID: "result-b", Request: Request{Namespace: "team-b"}}}
	// The user sees both projects but holds native read permissions only in team-a.
	application.review = func(_ context.Context, _ loginSession, namespace string, _ accessPermission) (bool, error) {
		return namespace == "team-a", nil
	}
	h := a.Wrap(application.Handler(t.TempDir()))
	cookie := openShiftSession(t, a, "team-a", "team-b")
	for _, path := range []string{"/api/network-policy-topology", "/api/sealed-secrets", "/api/tests"} {
		w := authRequest(h, "GET", path, "", cookie, "")
		if w.Code != 200 || strings.Contains(w.Body.String(), "team-b") || strings.Contains(w.Body.String(), "result-b") {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	for _, action := range application.Client.(*fake.Clientset).Actions() {
		if action.GetNamespace() == "team-b" {
			t.Fatal("denied namespace fetched", action)
		}
	}
	for _, action := range dynamicClient.Actions() {
		if action.GetNamespace() == "team-b" {
			t.Fatal("denied inventory fetched")
		}
	}
}

func TestSessionGroupsFollowRefresh(t *testing.T) {
	a := testAuth(t, false)
	now := time.Now()
	a.now = func() time.Time { return now }
	cookie := openShiftSession(t, a, "team-a")
	a.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
		return openShiftIdentity{ID: "uid-alice", Username: "alice", Groups: []string{"team-a-devs"}, Projects: []string{"team-a"}}, nil
	}}
	application := testApp(t)
	var groups atomic.Value
	application.review = func(_ context.Context, s loginSession, _ string, _ accessPermission) (bool, error) {
		groups.Store(strings.Join(reviewGroups(s.groups), ","))
		return true, nil
	}
	h := a.Wrap(application.Handler(t.TempDir()))
	now = now.Add(time.Minute)
	if w := authRequest(h, "GET", "/api/namespaces/team-a/services", "", cookie, ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if groups.Load() != "system:authenticated,system:authenticated:oauth,team-a-devs" {
		t.Fatal("refreshed groups not used", groups.Load())
	}
}

func TestDebugTerminalClosesWhenExecPermissionRevoked(t *testing.T) {
	a, auth, cookie, srv, path := terminalServer(t)
	key := sha256.Sum256([]byte(cookie.Value))
	auth.mu.Lock()
	s := auth.sessions[key]
	s.Provider, s.refresh, s.verifiedAt, s.projects = "openshift", &sessionRefresh{}, time.Now(), []string{"team-a"}
	auth.sessions[key] = s
	auth.mu.Unlock()
	auth.openshift = mockOpenShift{identity: func(context.Context, string) (openShiftIdentity, error) {
		return openShiftIdentity{ID: "alice", Username: "same-name", Projects: []string{"team-a"}}, nil
	}}
	// Re-own the seeded workload for the OpenShift identity.
	req := httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(context.Background(), accessContextKey{}, s))
	owner := ownerFingerprint(req)
	ctx := context.Background()
	j, err := a.Client.BatchV1().Jobs("team-a").Get(ctx, "kk-debug-terminal", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	j.Annotations[debugOwner] = owner
	if _, err := a.Client.BatchV1().Jobs("team-a").Update(ctx, j, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	p, err := a.Client.CoreV1().Pods("team-a").Get(ctx, "pod-terminal", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p.Annotations[debugOwner] = owner
	if _, err := a.Client.CoreV1().Pods("team-a").Update(ctx, p, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	var denied atomic.Bool
	a.review = func(_ context.Context, _ loginSession, _ string, p accessPermission) (bool, error) {
		return !(denied.Load() && p == permExecPods), nil
	}
	now := time.Now()
	var clock sync.Mutex
	a.accessCache.now = func() time.Time { clock.Lock(); defer clock.Unlock(); return now }
	started, done := make(chan struct{}), make(chan struct{})
	a.Debug.exec = func(ctx context.Context, _, _ string, _ []string, _ remotecommand.StreamOptions) error {
		close(started)
		defer close(done)
		<-ctx.Done()
		return ctx.Err()
	}
	dialDebug(t, cookie, srv, path)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("exec not started")
	}
	denied.Store(true)
	select {
	case <-done:
		t.Fatal("cached decision ignored")
	case <-time.After(50 * time.Millisecond):
	}
	clock.Lock()
	now = now.Add(authorizationLifetime)
	clock.Unlock()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal kept running after exec permission was revoked")
	}
}

func TestSecretReviewIncludesObjectName(t *testing.T) {
	client := fake.NewSimpleClientset()
	review := subjectAccessReview(client.AuthorizationV1().SubjectAccessReviews())
	_, err := review(context.Background(), loginSession{Provider: "openshift", Username: "alice"}, "team-a", getSecretPermission("example"))
	if err != nil {
		t.Fatal(err)
	}
	request := client.Actions()[0].(clienttesting.CreateAction).GetObject().(*authorization.SubjectAccessReview)
	attrs := request.Spec.ResourceAttributes
	if attrs == nil || attrs.Group != "" || attrs.Verb != "get" || attrs.Resource != "secrets" || attrs.Namespace != "team-a" || attrs.Name != "example" {
		t.Fatalf("unexpected Secret review: %+v", attrs)
	}
}
