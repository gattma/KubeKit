package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestSealedDisabled(t *testing.T) {
	a := testApp(t)
	h := a.Handler(t.TempDir())
	for _, path := range []string{"", "/certificates", "/keys"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, localSealedRequest("GET", "/api/sealed-secrets"+path, nil))
		expected := 409
		if path == "" {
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
func TestSealedInventoryReadOnlyAndPartialErrors(t *testing.T) {
	a := testApp(t)
	manifest := &unstructured.Unstructured{Object: map[string]interface{}{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": map[string]interface{}{"name": "demo", "namespace": "team-a"}, "spec": map[string]interface{}{"encryptedData": map[string]interface{}{"password": "sealed"}}}}
	outside := manifest.DeepCopy()
	outside.SetNamespace("outside")
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{sealedSecretResource: "SealedSecretList"}, manifest, outside)
	a.ConfigureSealedSecrets(client, "operator")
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
	a.ConfigureSealedSecrets(nil, "operator")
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

// Handler-level tests supply the explicit local identity normally set by Auth.Wrap.
func localSealedRequest(method, target string, body io.Reader) *http.Request {
	return httptest.NewRequest(method, target, body).WithContext(context.WithValue(context.Background(), accessContextKey{}, loginSession{Provider: "local"}))
}
