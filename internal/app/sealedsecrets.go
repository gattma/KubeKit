package app

import (
	"context"
	"net/http"
	"sort"
	"time"

	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var sealedSecretResource = schema.GroupVersionResource{Group: "bitnami.com", Version: "v1alpha1", Resource: "sealedsecrets"}

const sealedKeySelector = "sealedsecrets.bitnami.com/sealed-secrets-key=active"

type sealedNamespaceError struct {
	Namespace string `json:"namespace"`
	Error     string `json:"error"`
}
type controllerCertificate struct {
	Name string `json:"name"`
	PEM  string `json:"pem"`
}
type controllerPrivateKey struct {
	Name        string `json:"name"`
	PrivateKey  string `json:"privateKey"`
	Certificate string `json:"certificate"`
}

// Inventory returns only SealedSecret custom resources, never the generated Secrets.
func (a *App) sealedInventory(w http.ResponseWriter, r *http.Request) {
	result := struct {
		Enabled bool                     `json:"enabled"`
		Items   []map[string]interface{} `json:"items"`
		Errors  []sealedNamespaceError   `json:"errors"`
	}{a.SealedEnabled, []map[string]interface{}{}, []sealedNamespaceError{}}
	if !a.SealedEnabled {
		respond(w, 200, result)
		return
	}
	if a.SealedClient == nil {
		fail(w, 503, "SealedSecrets client is not configured")
		return
	}
	namespaces, err := a.authorizedNamespaces(r, permListSealedSecrets)
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	for _, namespace := range namespaces {
		list, err := a.SealedClient.Resource(sealedSecretResource).Namespace(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			result.Errors = append(result.Errors, sealedNamespaceError{namespace, err.Error()})
			continue
		}
		for _, item := range list.Items {
			result.Items = append(result.Items, item.Object)
		}
	}
	sort.Slice(result.Items, func(i, j int) bool {
		mi, _ := result.Items[i]["metadata"].(map[string]interface{})
		mj, _ := result.Items[j]["metadata"].(map[string]interface{})
		ni, _ := mi["namespace"].(string)
		nj, _ := mj["namespace"].(string)
		si, _ := mi["name"].(string)
		sj, _ := mj["name"].(string)
		return ni+"/"+si < nj+"/"+sj
	})
	respond(w, 200, result)
}
func (a *App) readControllerSecrets(w http.ResponseWriter, r *http.Request) ([]core.Secret, bool) {
	if !a.SealedEnabled {
		fail(w, 409, "SealedSecrets is disabled; configure sealedSecrets.enabled and sealedSecrets.operatorNamespace")
		return nil, false
	}
	if a.SealedOperatorNamespace == "" {
		fail(w, 503, "SealedSecrets operator namespace is not configured")
		return nil, false
	}
	// Do not cache private material or expose it to cross-site fetch requests.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		fail(w, 403, "same-origin access required")
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	list, err := a.Client.CoreV1().Secrets(a.SealedOperatorNamespace).List(ctx, metav1.ListOptions{LabelSelector: sealedKeySelector})
	if err != nil {
		fail(w, 502, err.Error())
		return nil, false
	}
	sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].Name < list.Items[j].Name })
	return list.Items, true
}
func (a *App) sealedCertificates(w http.ResponseWriter, r *http.Request) {
	secrets, ok := a.readControllerSecrets(w, r)
	if !ok {
		return
	}
	result := struct {
		Certificates []controllerCertificate `json:"certificates"`
		Errors       []string                `json:"errors"`
	}{[]controllerCertificate{}, []string{}}
	for _, s := range secrets {
		if len(s.Data["tls.crt"]) == 0 {
			result.Errors = append(result.Errors, s.Name+": tls.crt is missing")
			continue
		}
		result.Certificates = append(result.Certificates, controllerCertificate{s.Name, string(s.Data["tls.crt"])})
	}
	respond(w, 200, result)
}
func (a *App) sealedPrivateKeys(w http.ResponseWriter, r *http.Request) {
	s, ok := r.Context().Value(accessContextKey{}).(loginSession)
	if !ok || s.Provider != "local" {
		fail(w, 403, "local administrator session required")
		return
	}
	secrets, ok := a.readControllerSecrets(w, r)
	if !ok {
		return
	}
	result := struct {
		Keys   []controllerPrivateKey `json:"keys"`
		Errors []string               `json:"errors"`
	}{[]controllerPrivateKey{}, []string{}}
	for _, s := range secrets {
		if len(s.Data["tls.key"]) == 0 || len(s.Data["tls.crt"]) == 0 {
			result.Errors = append(result.Errors, s.Name+": tls.key or tls.crt is missing")
			continue
		}
		result.Keys = append(result.Keys, controllerPrivateKey{s.Name, string(s.Data["tls.key"]), string(s.Data["tls.crt"])})
	}
	respond(w, 200, result)
}

// Keep the dynamic client type in this feature so disabled installations do not
// need SealedSecrets discovery or any extra RBAC.
func (a *App) ConfigureSealedSecrets(client dynamic.Interface, namespace string) {
	a.SealedClient = client
	a.SealedOperatorNamespace = namespace
	a.SealedEnabled = true
}
