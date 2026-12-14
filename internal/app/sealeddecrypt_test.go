package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sealedcrypto "github.com/bitnami-labs/sealed-secrets/pkg/crypto"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

func sealedFixture(t *testing.T, scope, label string) (*unstructured.Unstructured, []core.Secret) {
	t.Helper()
	fields := map[string]any{}
	var secrets []core.Secret
	for _, name := range []string{"old", "new"} {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, core.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "operator", Labels: map[string]string{"sealedsecrets.bitnami.com/sealed-secrets-key": "active"}}, Data: map[string][]byte{"tls.key": pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})}})
		plain := []byte{0, 255}
		if name == "new" {
			plain = []byte{}
		}
		encrypted, err := sealedcrypto.HybridEncrypt(rand.Reader, &key.PublicKey, plain, []byte(label))
		if err != nil {
			t.Fatal(err)
		}
		fields[name] = base64.StdEncoding.EncodeToString(encrypted)
	}
	item := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": map[string]any{"name": "example", "namespace": "team-a", "resourceVersion": "7"}, "spec": map[string]any{"encryptedData": fields}}}
	if scope != "" {
		item.SetAnnotations(map[string]string{"sealedsecrets.bitnami.com/" + scope: "true"})
	}
	return item, secrets
}

func TestOpenSealedFields(t *testing.T) {
	for scope, label := range map[string]string{"": "team-a/example", "namespace-wide": "team-a", "cluster-wide": ""} {
		item, keys := sealedFixture(t, scope, label)
		fields, err := openSealedFields(context.Background(), item, keys)
		if err != nil || len(fields) != 2 || string(fields["old"]) != "\x00\xff" || fields["new"] == nil || len(fields["new"]) != 0 {
			t.Fatal(scope, err)
		}
		if _, err := openSealedFields(context.Background(), item, keys[1:]); err == nil {
			t.Fatal("missing key accepted")
		}
		if err := unstructured.SetNestedField(item.Object, "AAAA", "spec", "encryptedData", "new"); err != nil {
			t.Fatal(err)
		}
		if fields, err := openSealedFields(context.Background(), item, keys); err == nil || fields != nil {
			t.Fatal("partial result")
		}
	}
}

func TestSealedDecrypt(t *testing.T) {
	item, keys := sealedFixture(t, "", "team-a/example")
	a := testApp(t)
	a.configureSealedSecrets(dynamicfake.NewSimpleDynamicClient(runtime.NewScheme(), item), nil, "operator")
	client := a.Client.(*fake.Clientset)
	for i := range keys {
		if err := client.Tracker().Add(&keys[i]); err != nil {
			t.Fatal(err)
		}
	}
	a.review = func(_ context.Context, _ loginSession, ns string, p accessPermission) (bool, error) {
		return ns == "team-a" && (p == permListSealedSecrets || p == (accessPermission{Verb: "get", Resource: "secrets", Name: "example"})), nil
	}
	h := a.Handler(t.TempDir())
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"example", `{"resourceVersion":"7"}`, 200},
		{"other", `{"resourceVersion":"7"}`, 404},
		{"example", `{"resourceVersion":"6"}`, 409},
		{"example", `{"resourceVersion":"7","spec":{}}`, 400},
		{"example", `{"resourceVersion":"7"}{}`, 400},
		{"example", `{}`, 400},
	} {
		client.ClearActions()
		req := httptest.NewRequest(http.MethodPost, "/api/sealed-secrets/team-a/"+tc.name+"/decrypt", strings.NewReader(tc.body)).WithContext(openShiftRequest().Context())
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tc, w.Code, w.Body.String())
		}
		if tc.status == 200 {
			if strings.TrimSpace(w.Body.String()) != `{"new":"","old":"AP8="}` {
				t.Fatal("unexpected fields")
			}
		} else if len(client.Actions()) > 0 {
			t.Fatal("unexpected controller read")
		}
	}
	if allowed, err := a.permitted(openShiftRequest(), "team-a", getSecretPermission("other")); allowed || err != nil {
		t.Fatal("different names shared a grant")
	}
}
