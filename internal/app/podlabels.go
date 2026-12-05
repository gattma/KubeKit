package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

func reservedProbeLabel(key string) bool {
	return strings.HasPrefix(key, "connection-master/") || strings.HasPrefix(key, "batch.kubernetes.io/") || key == "controller-uid" || key == "job-name"
}

// Labels that change service-mesh treatment of the probe, e.g. opting out of
// sidecar injection and thereby mesh egress controls.
var meshLabelPrefixes = []string{"sidecar.istio.io/", "istio.io/", "linkerd.io/", "kuma.io/", "consul.hashicorp.com/"}

func meshProbeLabel(key string) bool {
	if key == "istio-injection" {
		return true
	}
	for _, prefix := range meshLabelPrefixes {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// ParseProbeLabelPatterns reads the Helm allowlist (a JSON string array) of
// label-key glob patterns; `*` matches any characters except `/`.
func ParseProbeLabelPatterns(raw string) ([]string, error) {
	patterns := []string{}
	if strings.TrimSpace(raw) == "" {
		return patterns, nil
	}
	if err := json.Unmarshal([]byte(raw), &patterns); err != nil || patterns == nil {
		return nil, errors.New("PROBE_LABEL_ALLOWED_KEY_PATTERNS must be a JSON string array")
	}
	for _, p := range patterns {
		if strings.TrimSpace(p) != p || p == "" || len(p) > 317 {
			return nil, fmt.Errorf("invalid probe label pattern %q", p)
		}
		if _, err := path.Match(p, ""); err != nil {
			return nil, fmt.Errorf("invalid probe label pattern %q: %v", p, err)
		}
	}
	return patterns, nil
}
func (a *App) allowlistedProbeLabel(key string) bool {
	for _, p := range a.ProbeLabelPatterns {
		if ok, _ := path.Match(p, key); ok {
			return true
		}
	}
	return false
}

// validateProbeLabels performs the static checks; label provenance is checked
// against the namespace's Pods by checkProbeLabelSources.
func (a *App) validateProbeLabels(labels map[string]string) error {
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
		if meshProbeLabel(key) && !a.allowlistedProbeLabel(key) {
			return fmt.Errorf("label %q controls service-mesh behavior and is only allowed through probeLabels.allowedKeyPatterns", key)
		}
	}
	return nil
}

var errProbeLabelLookup = errors.New("pod labels could not be verified")

// checkProbeLabelSources accepts allowlisted keys and otherwise requires the
// exact key/value on a Pod in the namespace that KubeKit did not create, so a
// running probe cannot vouch for its own labels.
func (a *App) checkProbeLabelSources(ctx context.Context, namespace string, labels map[string]string) error {
	pending := map[string]string{}
	for key, value := range labels {
		if !a.allowlistedProbeLabel(key) {
			pending[key] = value
		}
	}
	if len(pending) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pods, err := a.Client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return errProbeLabelLookup
	}
	for _, p := range pods.Items {
		managed := false
		for key := range p.Labels {
			if strings.HasPrefix(key, "connection-master/") {
				managed = true
			}
		}
		if managed {
			continue
		}
		for key, value := range pending {
			if v, ok := p.Labels[key]; ok && v == value {
				delete(pending, key)
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	keys := make([]string, 0, len(pending))
	for key := range pending {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return fmt.Errorf("label %s=%s is not set on any pod in namespace %s and its key is not allowed by probeLabels.allowedKeyPatterns", keys[0], pending[keys[0]], namespace)
}
func (a *App) podLabels(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	if !a.authorize(w, r, namespace, permListPods) {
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
