// Generates ephemeral test keys and uses upstream HybridEncrypt/HybridDecrypt.
// This program is test-only and is never included in the application image.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	upstream "github.com/bitnami-labs/sealed-secrets/pkg/crypto"
	"math/big"
	"os"
	"time"
)

type key struct {
	Name        string `json:"name"`
	PrivateKey  string `json:"privateKey"`
	Certificate string `json:"certificate"`
}
type fixture struct {
	Keys      []key                    `json:"keys"`
	Manifests []map[string]interface{} `json:"manifests"`
	Values    map[string]string        `json:"values"`
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func makeKey(name string, start time.Time, end time.Time, pkcs8 bool) (key, *rsa.PrivateKey) {
	private, e := rsa.GenerateKey(rand.Reader, 2048)
	must(e)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(start.Unix()), Subject: pkix.Name{CommonName: name}, NotBefore: start, NotAfter: end, KeyUsage: x509.KeyUsageKeyEncipherment}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &private.PublicKey, private)
	must(e)
	block := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)}
	if pkcs8 {
		b, e := x509.MarshalPKCS8PrivateKey(private)
		must(e)
		block = &pem.Block{Type: "PRIVATE KEY", Bytes: b}
	}
	return key{name, string(pem.EncodeToMemory(block)), string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}, private
}
func main() {
	if len(os.Args) < 2 {
		panic("generate or verify required")
	}
	if os.Args[1] == "generate" {
		namespace := os.Getenv("CM_FIXTURE_NAMESPACE")
		if namespace == "" {
			namespace = "test-ns"
		}
		now := time.Now()
		old, oldPrivate := makeKey("old", now.Add(-48*time.Hour), now.Add(-24*time.Hour), false)
		current, _ := makeKey("current", now.Add(-time.Hour), now.Add(24*time.Hour), true)
		f := fixture{Keys: []key{old, current}, Values: map[string]string{"password": base64.StdEncoding.EncodeToString([]byte("pässword\nline2")), "binary": base64.StdEncoding.EncodeToString([]byte{0, 255, 200, 128, 10}), "empty": ""}}
		for _, scope := range []string{"strict", "namespace-wide", "cluster-wide"} {
			annotations := map[string]string{"custom": "preserved"}
			label := []byte(namespace + "/demo")
			if scope == "namespace-wide" {
				annotations["sealedsecrets.bitnami.com/namespace-wide"] = "true"
				label = []byte(namespace)
			}
			if scope == "cluster-wide" {
				annotations["sealedsecrets.bitnami.com/cluster-wide"] = "true"
				label = nil
			}
			data := map[string]string{}
			for name, value := range f.Values {
				plain, e := base64.StdEncoding.DecodeString(value)
				must(e)
				sealed, e := upstream.HybridEncrypt(rand.Reader, &oldPrivate.PublicKey, plain, label)
				must(e)
				data[name] = base64.StdEncoding.EncodeToString(sealed)
			}
			f.Manifests = append(f.Manifests, map[string]interface{}{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": map[string]interface{}{"namespace": namespace, "name": "demo", "annotations": annotations, "uid": "remove-me", "resourceVersion": "42"}, "spec": map[string]interface{}{"encryptedData": data, "template": map[string]interface{}{"metadata": map[string]interface{}{"labels": map[string]string{"keep": "true"}}, "type": "Opaque", "immutable": false}}})
		}
		must(json.NewEncoder(os.Stdout).Encode(f))
		return
	}
	if os.Args[1] == "verify" {
		var input struct {
			Key   string            `json:"key"`
			Data  map[string]string `json:"data"`
			Label string            `json:"label"`
		}
		must(json.NewDecoder(os.Stdin).Decode(&input))
		block, _ := pem.Decode([]byte(input.Key))
		if block == nil {
			panic("missing key")
		}
		var private *rsa.PrivateKey
		if block.Type == "RSA PRIVATE KEY" {
			p, e := x509.ParsePKCS1PrivateKey(block.Bytes)
			must(e)
			private = p
		} else {
			p, e := x509.ParsePKCS8PrivateKey(block.Bytes)
			must(e)
			private = p.(*rsa.PrivateKey)
		}
		values := map[string]string{}
		for name, value := range input.Data {
			sealed, e := base64.StdEncoding.DecodeString(value)
			must(e)
			plain, e := upstream.HybridDecrypt(rand.Reader, map[string]*rsa.PrivateKey{"test": private}, sealed, []byte(input.Label))
			must(e)
			values[name] = base64.StdEncoding.EncodeToString(plain)
		}
		must(json.NewEncoder(os.Stdout).Encode(values))
		return
	}
	fmt.Fprintln(os.Stderr, "unknown mode")
	os.Exit(1)
}
