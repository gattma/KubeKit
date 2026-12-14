package app

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	sealedcrypto "github.com/bitnami-labs/sealed-secrets/pkg/crypto"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/util/keyutil"
)

var errSealedData = errors.New("SealedSecret could not be decrypted")

func openSealedFields(ctx context.Context, item *unstructured.Unstructured, secrets []core.Secret) (map[string][]byte, error) {
	legacy, _, err := unstructured.NestedFieldNoCopy(item.Object, "spec", "data")
	data, found, dataErr := unstructured.NestedStringMap(item.Object, "spec", "encryptedData")
	if item.GetAPIVersion() != "bitnami.com/v1alpha1" || item.GetKind() != "SealedSecret" || legacy != nil || err != nil || !found || dataErr != nil {
		return nil, errSealedData
	}
	label := item.GetNamespace() + "/" + item.GetName()
	annotations := item.GetAnnotations()
	switch {
	case annotations["sealedsecrets.bitnami.com/cluster-wide"] == "true":
		label = ""
	case annotations["sealedsecrets.bitnami.com/namespace-wide"] == "true":
		label = item.GetNamespace()
	}
	keys := make(map[string]*rsa.PrivateKey)
	for _, s := range secrets {
		key, err := keyutil.ParsePrivateKeyPEM(s.Data[core.TLSPrivateKeyKey])
		if k, ok := key.(*rsa.PrivateKey); err == nil && ok {
			keys[s.Name] = k
		}
	}
	if len(keys) == 0 {
		return nil, errSealedData
	}
	values := make(map[string][]byte, len(data))
	for name, value := range data {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ciphertext, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return nil, errSealedData
		}
		plain, err := sealedcrypto.HybridDecrypt(rand.Reader, keys, ciphertext, []byte(label))
		if err != nil {
			return nil, errSealedData
		}
		values[name] = append([]byte{}, plain...)
	}
	return values, nil
}

// sealedDecrypt accepts an object version only. Never accept caller-supplied encrypted data.
func (a *App) sealedDecrypt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, ok := r.Context().Value(accessContextKey{}).(loginSession)
	if !ok || session.Provider != "openshift" {
		fail(w, 403, "OpenShift session required")
		return
	}
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		fail(w, 415, "application/json required")
		return
	}
	var input struct {
		Version string `json:"resourceVersion"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || input.Version == "" || dec.Decode(new(any)) != io.EOF {
		fail(w, 400, "resourceVersion required")
		return
	}
	item := a.loadSealed(w, r, getSecretPermission(r.PathValue("name")))
	if item == nil {
		return
	}
	if item.GetResourceVersion() != input.Version {
		fail(w, 409, "SealedSecret changed")
		return
	}
	secrets, ok := a.readControllerSecrets(w, r)
	if !ok {
		return
	}
	values, err := openSealedFields(r.Context(), item, secrets)
	if err != nil {
		fail(w, 422, errSealedData.Error())
		return
	}
	respond(w, 200, values)
}
