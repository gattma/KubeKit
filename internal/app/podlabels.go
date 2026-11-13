package app

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

func reservedProbeLabel(key string) bool {
	return strings.HasPrefix(key, "connection-master/") || strings.HasPrefix(key, "batch.kubernetes.io/") || key == "controller-uid" || key == "job-name"
}
func validateProbeLabels(labels map[string]string) error {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if reservedProbeLabel(key) {
			return fmt.Errorf("label %q is reserved for test tracking or Kubernetes Jobs", key)
		}
		if errors := validation.IsQualifiedName(key); len(errors) > 0 {
			return fmt.Errorf("invalid label key %q: %s", key, strings.Join(errors, "; "))
		}
		if errors := validation.IsValidLabelValue(labels[key]); len(errors) > 0 {
			return fmt.Errorf("invalid value for label %q: %s", key, strings.Join(errors, "; "))
		}
	}
	return nil
}
func (a *App) podLabels(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	if !a.requestAllowed(r, namespace) {
		fail(w, 403, "namespace is not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	pods, err := a.Client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	type pod struct {
		Name           string            `json:"name"`
		Labels         map[string]string `json:"labels"`
		ExcludedLabels []string          `json:"excludedLabels"`
	}
	items := make([]pod, 0, len(pods.Items))
	for _, p := range pods.Items {
		item := pod{Name: p.Name, Labels: map[string]string{}, ExcludedLabels: []string{}}
		for key, value := range p.Labels {
			if reservedProbeLabel(key) {
				item.ExcludedLabels = append(item.ExcludedLabels, key)
			} else {
				item.Labels[key] = value
			}
		}
		sort.Strings(item.ExcludedLabels)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	respond(w, 200, items)
}
