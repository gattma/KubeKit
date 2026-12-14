// Command sealed-compat supplies ephemeral test fixtures for the browser crypto tests.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"os"
	"time"

	sealedcrypto "github.com/bitnami-labs/sealed-secrets/pkg/crypto"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func generate() any {
	keys := map[string]*rsa.PrivateKey{}
	var materials []map[string]string
	for _, name := range []string{"old", "current"} {
		key := must(rsa.GenerateKey(rand.Reader, 2048))
		keys[name] = key
		start := time.Now().Add(-time.Minute)
		if name == "old" {
			start = start.Add(-48 * time.Hour)
		}
		cert := must(sealedcrypto.SignKeyWithNotBefore(rand.Reader, key, start, 24*time.Hour, name))
		materials = append(materials, map[string]string{
			"name":        name,
			"certificate": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})),
			"privateKey":  string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
		})
	}
	values := map[string][]byte{"password": []byte("synthetic"), "binary": {255, 0}, "empty": {}}
	var manifests []any
	for i, scope := range []string{"", "namespace-wide", "cluster-wide"} {
		annotations := map[string]string{}
		if scope != "" {
			annotations["sealedsecrets.bitnami.com/"+scope] = "true"
		}
		data := map[string][]byte{}
		for field, value := range values {
			key := keys["current"]
			if field == "binary" {
				key = keys["old"]
			}
			label := []string{"team-a/example", "team-a", ""}[i]
			data[field] = must(sealedcrypto.HybridEncrypt(rand.Reader, &key.PublicKey, value, []byte(label)))
		}
		manifests = append(manifests, map[string]any{
			"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret",
			"metadata": map[string]any{"name": "example", "namespace": "team-a", "annotations": annotations, "resourceVersion": "7", "uid": "example-uid"},
			"spec":     map[string]any{"encryptedData": data, "template": map[string]any{"metadata": map[string]string{"name": "example", "namespace": "team-a"}, "type": "Opaque"}},
		})
	}
	return map[string]any{"keys": materials, "values": values, "manifests": manifests}
}

func verify() any {
	var input struct {
		Key, Label string
		Data       map[string][]byte
	}
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		panic(err)
	}
	block, _ := pem.Decode([]byte(input.Key))
	key := must(x509.ParsePKCS1PrivateKey(block.Bytes))
	for name, data := range input.Data {
		plain := must(sealedcrypto.HybridDecrypt(rand.Reader, map[string]*rsa.PrivateKey{"current": key}, data, []byte(input.Label)))
		input.Data[name] = append([]byte{}, plain...)
	}
	return input.Data
}

func main() {
	var result any
	switch os.Args[1] {
	case "generate":
		result = generate()
	case "verify":
		result = verify()
	default:
		os.Exit(2)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		panic(err)
	}
}
