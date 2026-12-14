package app

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	authorizationclient "k8s.io/client-go/kubernetes/typed/authorization/v1"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/util/flowcontrol"
)

var sealedSecretResource = schema.GroupVersionResource{Group: "bitnami.com", Version: "v1alpha1", Resource: "sealedsecrets"}

const sealedKeySelector = "sealedsecrets.bitnami.com/sealed-secrets-key=active"
const sealedInventoryConcurrency = 8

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
	if r.URL.Query().Get("view") == "summary" {
		a.sealedInventorySummary(w, r)
		return
	}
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

type sealedSummaryItem struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

type sealedSummary struct {
	Enabled bool                   `json:"enabled"`
	Items   []sealedSummaryItem    `json:"items"`
	Errors  []sealedNamespaceError `json:"errors"`
}

func (a *App) sealedInventorySummary(w http.ResponseWriter, r *http.Request) {
	result := sealedSummary{a.SealedEnabled, []sealedSummaryItem{}, []sealedNamespaceError{}}
	if !a.SealedEnabled {
		respond(w, 200, result)
		return
	}
	if a.SealedClient == nil || a.sealedMetadata == nil {
		fail(w, 503, "SealedSecrets client is not configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	namespaces := a.requestNamespaces(r)
	results := a.collectSealedSummaries(r.WithContext(ctx), cancel, namespaces)
	if r.Context().Err() == context.Canceled {
		return
	}
	session, _ := r.Context().Value(accessContextKey{}).(loginSession)
	for index, ns := range results {
		if session.Provider == "openshift" && !ns.reviewed {
			fail(w, 503, errAccessUnavailable.Error())
			return
		}
		if !ns.reviewed {
			result.Errors = append(result.Errors, sealedNamespaceError{namespaces[index], "SealedSecrets list timed out"})
			continue
		}
		if ns.err != nil {
			result.Errors = append(result.Errors, sealedNamespaceError{namespaces[index], ns.err.Error()})
		}
		result.Items = append(result.Items, ns.items...)
	}
	sort.Slice(result.Items, func(i, j int) bool {
		left, right := result.Items[i], result.Items[j]
		if left.Namespace != right.Namespace {
			return left.Namespace < right.Namespace
		}
		return left.Name < right.Name
	})
	respond(w, 200, result)
}

type sealedNamespaceSummary struct {
	reviewed bool
	items    []sealedSummaryItem
	err      error
}

func (a *App) collectSealedSummaries(r *http.Request, cancel context.CancelFunc, namespaces []string) []sealedNamespaceSummary {
	results := make([]sealedNamespaceSummary, len(namespaces))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(len(namespaces), sealedInventoryConcurrency) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				results[index] = a.readSealedNamespaceSummary(r, cancel, namespaces[index])
			}
		}()
	}
sendJobs:
	for index := range namespaces {
		select {
		case jobs <- index:
		case <-r.Context().Done():
			break sendJobs
		}
	}
	close(jobs)
	workers.Wait()
	return results
}

func (a *App) readSealedNamespaceSummary(r *http.Request, cancel context.CancelFunc, namespace string) sealedNamespaceSummary {
	ctx := r.Context()
	select {
	case a.sealedInventorySlots <- struct{}{}:
		defer func() { <-a.sealedInventorySlots }()
	case <-ctx.Done():
		return sealedNamespaceSummary{}
	}
	if ctx.Err() != nil {
		return sealedNamespaceSummary{}
	}
	_, allowed, err := a.reviewAccessWith(r, a.sealedSummaryReview, namespace, permListSealedSecrets)
	if err != nil {
		cancel()
		return sealedNamespaceSummary{}
	}
	if !allowed {
		return sealedNamespaceSummary{reviewed: true}
	}
	items, err := a.listSealedSummaries(ctx, namespace)
	return sealedNamespaceSummary{reviewed: true, items: items, err: err}
}

func (a *App) listSealedSummaries(ctx context.Context, namespace string) ([]sealedSummaryItem, error) {
	list, err := a.sealedMetadata.Resource(sealedSecretResource).Namespace(namespace).List(ctx, metav1.ListOptions{})
	if apierrors.IsNotAcceptable(err) {
		fullList, err := a.sealedSummaryFallback.Resource(sealedSecretResource).Namespace(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]sealedSummaryItem, 0, len(fullList.Items))
		for _, item := range fullList.Items {
			items = append(items, sealedSummaryItem{item.GetName(), namespace})
		}
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	items := make([]sealedSummaryItem, 0, len(list.Items))
	for _, item := range list.Items {
		items = append(items, sealedSummaryItem{item.Name, namespace})
	}
	return items, nil
}

func (a *App) sealedDetail(w http.ResponseWriter, r *http.Request) {
	item := a.loadSealed(w, r)
	if item == nil {
		return
	}
	allowed, err := a.permitted(r, item.GetNamespace(), getSecretPermission(item.GetName()))
	if err == nil && allowed {
		w.Header().Set("X-KubeKit-Can-Decrypt", "true")
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, item.Object)
}

func getSecretPermission(name string) accessPermission {
	return accessPermission{Verb: "get", Resource: "secrets", Name: name}
}

func (a *App) loadSealed(w http.ResponseWriter, r *http.Request, extra ...accessPermission) *unstructured.Unstructured {
	if !a.SealedEnabled {
		fail(w, 409, "SealedSecrets is disabled")
		return nil
	}
	namespace, name := r.PathValue("namespace"), r.PathValue("name")
	if len(validation.IsDNS1123Subdomain(name)) != 0 {
		fail(w, 404, "SealedSecret not found")
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	allowed, err := a.permitted(r.WithContext(ctx), namespace, append([]accessPermission{permListSealedSecrets}, extra...)...)
	if err != nil {
		fail(w, 503, errAccessUnavailable.Error())
		return nil
	}
	if !allowed {
		fail(w, 404, "SealedSecret not found")
		return nil
	}
	if a.SealedClient == nil {
		fail(w, 503, "SealedSecrets client is not configured")
		return nil
	}
	item, err := a.SealedClient.Resource(sealedSecretResource).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		fail(w, 404, "SealedSecret not found")
		return nil
	}
	if err != nil {
		fail(w, 502, "SealedSecret could not be read")
		return nil
	}
	if item.GetName() != name || item.GetNamespace() != namespace {
		fail(w, 502, "unexpected SealedSecret identity")
		return nil
	}
	return item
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
		fail(w, 502, "controller keys unavailable")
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

// ConfigureSealedSecrets is called only for enabled installations.
func (a *App) ConfigureSealedSecrets(cfg *rest.Config, namespace string) error {
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		return err
	}
	client, err := dynamic.NewForConfigAndClient(cfg, httpClient)
	if err != nil {
		return err
	}

	// The default client-go rate (5 QPS) would serialize most of a large
	// inventory even with parallel workers. Share one budget for all summary
	// operations so concurrent scans do not multiply the rate.
	inventoryCfg := rest.CopyConfig(cfg)
	inventoryCfg.RateLimiter = flowcontrol.NewTokenBucketRateLimiter(30, sealedInventoryConcurrency)
	summaryClient, err := metadata.NewForConfigAndClient(inventoryCfg, httpClient)
	if err != nil {
		return err
	}
	fallback, err := dynamic.NewForConfigAndClient(inventoryCfg, httpClient)
	if err != nil {
		return err
	}
	authorization, err := authorizationclient.NewForConfigAndClient(inventoryCfg, httpClient)
	if err != nil {
		return err
	}
	a.configureSealedSecrets(client, summaryClient, namespace)
	a.sealedSummaryFallback = fallback
	a.sealedSummaryReview = subjectAccessReview(authorization.SubjectAccessReviews())
	return nil
}

func (a *App) configureSealedSecrets(client dynamic.Interface, summaryClient metadata.Interface, namespace string) {
	a.SealedClient = client
	a.sealedMetadata = summaryClient
	a.sealedSummaryFallback = client
	a.sealedInventorySlots = make(chan struct{}, sealedInventoryConcurrency)
	a.SealedOperatorNamespace = namespace
	a.SealedEnabled = true
}
