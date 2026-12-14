package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"
)

func TestSealedDisabled(t *testing.T) {
	a := testApp(t)
	h := a.Handler(t.TempDir())
	for _, path := range []string{"", "?view=summary", "/certificates", "/keys"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets"+path, nil))
		expected := 409
		if !strings.HasPrefix(path, "/") {
			expected = 200
			if !strings.Contains(w.Body.String(), `"enabled":false`) {
				t.Fatal("missing feature state")
			}
		}
		if w.Code != expected {
			t.Fatal(path, w.Code)
		}
	}
	if len(a.Client.(*fake.Clientset).Actions()) != 0 {
		t.Fatal("disabled feature contacted cluster")
	}
}

type sealedTestTransport func(*http.Request) (*http.Response, error)

func (f sealedTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func testSealedMetadata(t *testing.T, transport sealedTestTransport) metadata.Interface {
	t.Helper()
	client, err := metadata.NewForConfigAndClient(&rest.Config{Host: "https://kubernetes.test", QPS: -1}, &http.Client{Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func sealedTestResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}
}

func TestSealedInventorySummary(t *testing.T) {
	a := testApp(t)
	a.Namespaces = []string{"team-c", "team-b", "team-a"}
	fullManifest := &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret",
		"metadata": map[string]interface{}{"name": "fallback", "namespace": "team-b"},
		"spec":     map[string]interface{}{"encryptedData": map[string]interface{}{"password": "sealed"}},
	}}
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{sealedSecretResource: "SealedSecretList"}, fullManifest)
	summaryClient := testSealedMetadata(t, func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.Header.Get("Accept"), "as=PartialObjectMetadataList") || r.Method != "GET" {
			return nil, errors.New("expected a metadata list")
		}
		switch r.URL.Path {
		case "/apis/bitnami.com/v1alpha1/namespaces/team-a/sealedsecrets":
			return sealedTestResponse(r, 200, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[{"metadata":{"name":"zeta","namespace":"team-a","labels":{"custom":"label"}}},{"metadata":{"name":"alpha","namespace":"team-a"}}]}`), nil
		case "/apis/bitnami.com/v1alpha1/namespaces/team-b/sealedsecrets":
			return sealedTestResponse(r, 406, `{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"NotAcceptable","code":406}`), nil
		case "/apis/bitnami.com/v1alpha1/namespaces/team-c/sealedsecrets":
			return sealedTestResponse(r, 403, `{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"Forbidden","code":403}`), nil
		default:
			return nil, fmt.Errorf("unexpected request %s", r.URL.Path)
		}
	})
	a.configureSealedSecrets(client, summaryClient, "operator")
	h := a.Handler(t.TempDir())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets?view=summary", nil))
	var result struct {
		Enabled bool
		Items   []map[string]string
		Errors  []sealedNamespaceError
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || !result.Enabled || len(result.Items) != 3 || len(result.Errors) != 1 || result.Errors[0].Namespace != "team-c" {
		t.Fatal(w.Code, w.Body.String())
	}
	for i, want := range []sealedSummaryItem{{"alpha", "team-a"}, {"zeta", "team-a"}, {"fallback", "team-b"}} {
		got := result.Items[i]
		if len(got) != 2 || got["name"] != want.Name || got["namespace"] != want.Namespace {
			t.Fatalf("item %d: got %v want %v", i, got, want)
		}
	}
	actions := client.Actions()
	if len(actions) != 1 || actions[0].GetNamespace() != "team-b" || actions[0].GetVerb() != "list" {
		t.Fatal("full manifests should be fetched only for the HTTP 406 fallback", actions)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"encryptedData":{"password":"sealed"}`) {
		t.Fatal(w.Code, w.Body.String())
	}
}

const emptySealedMetadata = `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[]}`

func TestSealedInventorySummaryBoundsConcurrentRequests(t *testing.T) {
	a := testApp(t)
	for i := range sealedInventoryConcurrency * 2 {
		a.Namespaces = append(a.Namespaces, fmt.Sprintf("ns-%02d", i))
	}
	started := make(chan struct{}, len(a.Namespaces)*2)
	stopped := make(chan struct{}, len(a.Namespaces)*2)
	summaryClient := testSealedMetadata(t, func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-r.Context().Done()
		stopped <- struct{}{}
		return nil, r.Context().Err()
	})
	a.configureSealedSecrets(dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), summaryClient, "operator")
	h := a.Handler(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	completed := make(chan struct{}, 2)
	for range 2 {
		go func() {
			h.ServeHTTP(httptest.NewRecorder(), localSealedRequest("GET", "/api/sealed-secrets?view=summary", nil).WithContext(ctx))
			completed <- struct{}{}
		}()
	}
	wait := time.After(3 * time.Second)
	for range sealedInventoryConcurrency {
		select {
		case <-started:
		case <-wait:
			t.Fatal("inventory calls did not run concurrently")
		}
	}
	select {
	case <-started:
		t.Fatal("overlapping requests exceeded the shared concurrency limit")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	for range 2 {
		select {
		case <-completed:
		case <-wait:
			t.Fatal("canceled inventory did not return")
		}
	}
	if len(stopped) != sealedInventoryConcurrency || len(started) != 0 {
		t.Fatal("cancellation did not stop in-flight work or started queued work")
	}
}

func TestSealedInventorySummaryAuthorization(t *testing.T) {
	a := testApp(t)
	a.Namespaces = []string{"team-a", "team-b", "outside"}
	now := time.Now()
	a.accessCache.now = func() time.Time { return now }
	var reviews, lists atomic.Int32
	a.review = func(_ context.Context, _ loginSession, ns string, permission accessPermission) (bool, error) {
		reviews.Add(1)
		if permission != permListSealedSecrets || ns == "outside" {
			t.Error("unexpected access review", ns, permission)
		}
		return ns == "team-a", nil
	}
	summaryClient := testSealedMetadata(t, func(r *http.Request) (*http.Response, error) {
		lists.Add(1)
		if !strings.Contains(r.URL.Path, "/team-a/") {
			t.Error("namespace was listed without authorization", r.URL.Path)
		}
		return sealedTestResponse(r, 200, emptySealedMetadata), nil
	})
	a.configureSealedSecrets(dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), summaryClient, "operator")
	h := a.Handler(t.TempDir())
	session := loginSession{Provider: "openshift", Username: "alice", projects: []string{"team-a", "team-b"}}
	req := httptest.NewRequest("GET", "/api/sealed-secrets?view=summary", nil)
	req = req.WithContext(context.WithValue(req.Context(), accessContextKey{}, session))
	for _, wantReviews := range []int32{2, 2, 4} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 || reviews.Load() != wantReviews || strings.Contains(w.Body.String(), "team-b") {
			t.Fatal(w.Code, w.Body.String(), reviews.Load())
		}
		now = now.Add(authorizationLifetime / 2)
	}
	if lists.Load() != 3 {
		t.Fatal("expected a fresh list of the allowed namespace per request", lists.Load())
	}
}

func TestSealedInventorySummaryOnDeadlineOrReviewFailure(t *testing.T) {
	for _, scenario := range []struct {
		name, provider string
		status         int
		reviewFails    bool
	}{
		{"local list deadline", "local", 200, false},
		{"OpenShift pending review", "openshift", 503, false},
		{"OpenShift failed review", "openshift", 503, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			a := testApp(t)
			listed := make(chan struct{})
			var reviews atomic.Int32
			a.review = func(ctx context.Context, _ loginSession, ns string, _ accessPermission) (bool, error) {
				reviews.Add(1)
				if ns == "team-a" {
					return true, nil
				}
				select {
				case <-listed:
				case <-ctx.Done():
				}
				if !scenario.reviewFails {
					<-ctx.Done()
				}
				return false, errors.New("private review error")
			}
			summaryClient := testSealedMetadata(t, func(r *http.Request) (*http.Response, error) {
				if strings.Contains(r.URL.Path, "/team-a/") {
					close(listed)
					return sealedTestResponse(r, 200, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[{"metadata":{"name":"protected-item"}}]}`), nil
				}
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
			a.configureSealedSecrets(dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), summaryClient, "operator")
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
			defer cancel()
			session := loginSession{Provider: scenario.provider, Username: "alice", projects: a.Namespaces}
			req := httptest.NewRequest("GET", "/api/sealed-secrets?view=summary", nil).WithContext(context.WithValue(ctx, accessContextKey{}, session))
			w := httptest.NewRecorder()
			a.Handler(t.TempDir()).ServeHTTP(w, req)
			body := w.Body.String()
			if w.Code != scenario.status || strings.Contains(body, "private review error") {
				t.Fatal(w.Code, body)
			}
			if scenario.status == 503 && strings.Contains(body, "protected-item") {
				t.Fatal("protected data returned after failed review", body)
			}
			if scenario.status == 200 && (reviews.Load() != 0 || !strings.Contains(body, "protected-item") || !strings.Contains(body, "team-b")) {
				t.Fatal("local request lost partial results or performed reviews", body)
			}
		})
	}
}
func TestSealedInventoryReadOnlyAndPartialErrors(t *testing.T) {
	a := testApp(t)
	manifest := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": map[string]interface{}{"name": "demo", "namespace": "team-a"}, "spec": map[string]interface{}{"encryptedData": map[string]interface{}{"password": "sealed"}}}}
	outside := manifest.DeepCopy()
	outside.SetNamespace("outside")
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{sealedSecretResource: "SealedSecretList"}, manifest, outside)
	a.configureSealedSecrets(client, nil, "operator")
	client.PrependReactor("list", "sealedsecrets", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if action.GetNamespace() == "team-b" {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "bitnami.com", Resource: "sealedsecrets"}, "", fmt.Errorf("denied"))
		}
		return false, nil, nil
	})
	w := httptest.NewRecorder()
	a.Handler(t.TempDir()).ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets", nil))
	var result struct {
		Enabled bool
		Items   []map[string]interface{}
		Errors  []sealedNamespaceError
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || !result.Enabled || len(result.Items) != 1 || len(result.Errors) != 1 || result.Errors[0].Namespace != "team-b" {
		t.Fatal("incorrect inventory or partial errors")
	}
	for _, action := range client.Actions() {
		if action.GetVerb() != "list" || !a.allowed(action.GetNamespace()) {
			t.Fatal("unexpected cluster access", action.GetVerb(), action.GetNamespace())
		}
	}
	if len(a.Client.(*fake.Clientset).Actions()) != 0 {
		t.Fatal("inventory read generated Secrets")
	}
	// Missing CRD is a per-namespace error, not an empty successful namespace.
	client.PrependReactor("list", "sealedsecrets", func(action clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(schema.GroupResource{Group: "bitnami.com", Resource: "sealedsecrets"}, "")
	})
	w = httptest.NewRecorder()
	a.Handler(t.TempDir()).ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets", nil))
	if !strings.Contains(w.Body.String(), "not found") {
		t.Fatal("missing CRD not reported")
	}
}
func TestControllerMaterialReadOnlyAndNoCache(t *testing.T) {
	a := testApp(t)
	labels := map[string]string{"sealedsecrets.bitnami.com/sealed-secrets-key": "active"}
	client := fake.NewSimpleClientset(
		&core.Secret{ObjectMeta: metav1.ObjectMeta{Name: "active", Namespace: "operator", Labels: labels}, Data: map[string][]byte{"tls.key": []byte("SYNTHETIC_PRIVATE"), "tls.crt": []byte("SYNTHETIC_CERT"), "unrelated": []byte("EXCLUDED")}},
		&core.Secret{ObjectMeta: metav1.ObjectMeta{Name: "missing", Namespace: "operator", Labels: labels}},
		&core.Secret{ObjectMeta: metav1.ObjectMeta{Name: "unlabeled", Namespace: "operator"}, Data: map[string][]byte{"tls.key": []byte("NOT_SELECTED"), "tls.crt": []byte("NOT_SELECTED")}},
	)
	a.Client = client
	a.configureSealedSecrets(nil, nil, "operator")
	h := a.Handler(t.TempDir())
	for _, path := range []string{"certificates", "keys"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets/"+path, nil))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(path, w.Code)
		}
		body := w.Body.String()
		if strings.Contains(body, "EXCLUDED") || strings.Contains(body, "NOT_SELECTED") {
			t.Fatal("unrelated material exposed")
		}
		if path == "certificates" && strings.Contains(body, "SYNTHETIC_PRIVATE") {
			t.Fatal("private key in certificate response")
		}
		if path == "keys" && !strings.Contains(body, "SYNTHETIC_PRIVATE") {
			t.Fatal("private key missing")
		}
		if !strings.Contains(body, "missing") {
			t.Fatal("incomplete key not reported")
		}
	}
	for _, action := range client.Actions() {
		if action.GetVerb() != "list" || action.GetResource().Resource != "secrets" || action.GetNamespace() != "operator" {
			t.Fatal("unexpected key access")
		}
		if action.(clienttesting.ListAction).GetListRestrictions().Labels.String() != sealedKeySelector {
			t.Fatal("missing controller key selector")
		}
	}
	w := httptest.NewRecorder()
	req := localSealedRequest("GET", "/api/sealed-secrets/keys", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("cross-site access")
	}
	client.PrependReactor("list", "secrets", func(action clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", fmt.Errorf("denied"))
	})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets/keys", nil))
	if w.Code != 502 {
		t.Fatal("permission failure not reported")
	}
	// Unsupported methods never translate into Kubernetes writes.
	w = httptest.NewRecorder()
	h.ServeHTTP(w, localSealedRequest("POST", "/api/sealed-secrets/keys", strings.NewReader("{}")))
	if w.Code < 400 {
		t.Fatal("write method accepted")
	}
	for _, action := range client.Actions() {
		if action.GetVerb() != "list" {
			t.Fatal("mutation attempted")
		}
	}
}

func TestSealedDetailAuthorization(t *testing.T) {
	for _, scenario := range []struct {
		label, provider, namespace, name string
		allowed                          bool
		reviewError                      error
		status                           int
		get                              bool
	}{
		{"local", "local", "team-a", "example", false, nil, 200, true},
		{"openshift both", "openshift", "team-a", "example", true, nil, 200, true},
		{"openshift list allowed", "openshift", "team-a", "example", true, nil, 200, true},
		{"openshift denied", "openshift", "team-a", "example", false, nil, 404, false},
		{"project hidden", "openshift", "team-b", "example", true, nil, 404, false},
		{"namespace not configured", "local", "outside", "example", true, nil, 404, false},
		{"resource gone", "openshift", "team-a", "gone", true, nil, 404, true},
		{"review unavailable", "openshift", "team-a", "example", true, errors.New("sensitive review error"), 503, false},
	} {
		t.Run(scenario.label, func(t *testing.T) {
			a := testApp(t)
			manifest := &unstructured.Unstructured{Object: map[string]interface{}{
				"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret",
				"metadata": map[string]interface{}{"name": "example", "namespace": "team-a"},
				"spec":     map[string]interface{}{"encryptedData": map[string]interface{}{"password": "sealed"}},
			}}
			client := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), manifest)
			a.configureSealedSecrets(client, nil, "operator")
			a.review = func(_ context.Context, _ loginSession, ns string, permission accessPermission) (bool, error) {
				if scenario.provider == "openshift" && ns == "team-a" && permission == getSecretPermission("example") {
					return scenario.label == "openshift both", nil
				}
				if scenario.provider == "local" || ns != "team-a" || permission != permListSealedSecrets {
					t.Fatal("unexpected access review", ns, permission)
				}
				return scenario.allowed, scenario.reviewError
			}
			req := httptest.NewRequest("GET", "/api/sealed-secrets/"+scenario.namespace+"/"+scenario.name, nil)
			session := loginSession{Provider: scenario.provider, Username: "alice", projects: []string{"team-a"}}
			req = req.WithContext(context.WithValue(req.Context(), accessContextKey{}, session))
			w := httptest.NewRecorder()
			a.Handler(t.TempDir()).ServeHTTP(w, req)
			if got := w.Header().Get("X-KubeKit-Can-Decrypt") == "true"; got != (scenario.label == "local" || scenario.label == "openshift both") {
				t.Fatal("unexpected permission header", got)
			}
			body := w.Body.String()
			if w.Code != scenario.status || (w.Code == 200) != strings.Contains(body, `"encryptedData":{"password":"sealed"}`) || strings.Contains(body, "sensitive review error") {
				t.Fatal(w.Code, body)
			}
			actions := client.Actions()
			if scenario.get {
				if len(actions) != 1 || actions[0].GetVerb() != "get" || actions[0].GetNamespace() != scenario.namespace {
					t.Fatal("expected one namespaced get", actions)
				}
			} else if len(actions) != 0 {
				t.Fatal("unexpected cluster reads", actions)
			}
		})
	}
}

// Handler-level tests supply the explicit local identity normally set by Auth.Wrap.
func localSealedRequest(method, target string, body io.Reader) *http.Request {
	return httptest.NewRequest(method, target, body).WithContext(context.WithValue(context.Background(), accessContextKey{}, loginSession{Provider: "local"}))
}

func TestSealedDecryptAuthorization(t *testing.T) {
	const body = `{"resourceVersion":"7"}`
	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"hidden", "team-b/example", 404}, {"deleted", "team-a/gone", 404}, {"list denied", "team-a/example", 404}, {"revoked", "team-a/example", 404}, {"review failed", "team-a/example", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.configureSealedSecrets(dynamicfake.NewSimpleDynamicClient(runtime.NewScheme()), nil, "operator")
			now := time.Now()
			a.accessCache.now = func() time.Time { return now }
			session := loginSession{Provider: "openshift", Username: "alice", projects: []string{"team-a"}}
			req := httptest.NewRequest("POST", "/api/sealed-secrets/"+tc.path+"/decrypt", strings.NewReader(body))
			req = req.WithContext(context.WithValue(req.Context(), accessContextKey{}, session))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-KubeKit-Can-Decrypt", "true")
			if tc.name == "revoked" {
				if ok, err := a.permitted(req, "team-a", permListSealedSecrets, getSecretPermission("example")); !ok || err != nil {
					t.Fatal(err)
				}
				now = now.Add(authorizationLifetime)
			}
			a.review = func(_ context.Context, _ loginSession, ns string, p accessPermission) (bool, error) {
				if ns != "team-a" {
					t.Fatal("hidden namespace reviewed")
				}
				if p == permListSealedSecrets {
					return tc.name != "list denied", nil
				}
				if tc.name == "review failed" {
					return false, errors.New("sensitive")
				}
				return tc.name != "revoked", nil
			}
			w := httptest.NewRecorder()
			a.Handler(t.TempDir()).ServeHTTP(w, req)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "sensitive") || len(a.Client.(*fake.Clientset).Actions()) != 0 {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.name != "deleted" && len(a.SealedClient.(*dynamicfake.FakeDynamicClient).Actions()) != 0 {
				t.Fatal("unauthorized read")
			}
		})
	}
}
