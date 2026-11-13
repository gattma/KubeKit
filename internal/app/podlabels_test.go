package app

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestProbeLabelValidation(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct {
		name   string
		labels map[string]string
		bad    bool
	}{
		{"none", nil, false}, {"empty", map[string]string{}, false},
		{"custom and empty value", map[string]string{"app.kubernetes.io/name": "api", "team": ""}, false},
		{"invalid key", map[string]string{"not a key": "api"}, true},
		{"empty key", map[string]string{"": "api"}, true},
		{"invalid value", map[string]string{"app": "has spaces"}, true},
		{"long value", map[string]string{"app": strings.Repeat("a", 64)}, true},
		{"tracking", map[string]string{"connection-master/test-id": "other"}, true},
		{"job controller", map[string]string{"batch.kubernetes.io/controller-uid": "other"}, true},
		{"job name", map[string]string{"job-name": "other"}, true},
		{"legacy uid", map[string]string{"controller-uid": "other"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Request{Namespace: "team-a", URL: "https://example.org", Labels: tc.labels}
			if err := a.validate(&r); (err != nil) != tc.bad {
				t.Fatalf("validation error = %v", err)
			}
		})
	}
}
func TestJobUsesCustomLabelsOnlyOnPod(t *testing.T) {
	a := testApp(t)
	r := Request{Namespace: "team-a", URL: "https://example.org", Labels: map[string]string{"app.kubernetes.io/name": "source-app", "role": "backend", "empty": ""}}
	j := a.job("123", r)
	podLabels := j.Spec.Template.Labels
	if podLabels["role"] != "backend" || podLabels["app.kubernetes.io/name"] != "source-app" || podLabels["connection-master/test-id"] != "123" {
		t.Fatal(podLabels)
	}
	if _, ok := podLabels["empty"]; !ok {
		t.Fatal("empty-valued label was lost")
	}
	if _, ok := j.Labels["role"]; ok {
		t.Fatal("workload labels leaked to Job metadata")
	}
	if j.Labels["app.kubernetes.io/name"] != "connection-master-probe" {
		t.Fatal("default Job labels changed")
	}
	podLabels["role"] = "modified"
	if r.Labels["role"] != "backend" {
		t.Fatal("request labels mutated")
	}
	plain := a.job("456", Request{})
	if plain.Spec.Template.Labels["app.kubernetes.io/name"] != "connection-master-probe" || plain.Spec.Template.Labels["connection-master/test-id"] != "456" {
		t.Fatal("default behavior changed")
	}
}
func TestPodLabelDiscovery(t *testing.T) {
	a := testApp(t)
	client := fake.NewSimpleClientset(
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "z-pod", Namespace: "team-a", Labels: map[string]string{"app": "api", "empty": "", "job-name": "source-job", "batch.kubernetes.io/controller-uid": "old", "connection-master/test-id": "old"}}},
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "a-pod", Namespace: "team-a"}},
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "outside", Namespace: "team-b", Labels: map[string]string{"app": "other"}}},
	)
	a.Client = client
	handler := a.Handler(t.TempDir())
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/namespaces/team-a/pods", nil))
	var pods []struct {
		Name           string
		Labels         map[string]string
		ExcludedLabels []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &pods); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(pods) != 2 || pods[0].Name != "a-pod" || pods[1].Name != "z-pod" {
		t.Fatal(w.Code, pods)
	}
	if len(pods[1].Labels) != 2 || pods[1].Labels["app"] != "api" || len(pods[1].ExcludedLabels) != 3 {
		t.Fatal(pods)
	}
	for _, action := range client.Actions() {
		if action.GetVerb() != "list" || action.GetNamespace() != "team-a" {
			t.Fatal("unexpected API access")
		}
	}
	client.ClearActions()
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/namespaces/kube-system/pods", nil))
	if w.Code != 403 || len(client.Actions()) != 0 {
		t.Fatal("allowlist bypass")
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/namespaces/team-b/pods", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "outside") {
		t.Fatal("wrong namespace listing")
	}
	client.PrependReactor("list", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", fmt.Errorf("denied"))
	})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/namespaces/team-a/pods", nil))
	if w.Code != 502 {
		t.Fatal("missing permission error")
	}
}
func TestInvalidProbeLabelsDoNotStartJob(t *testing.T) {
	a := testApp(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/tests", strings.NewReader(`{"namespace":"team-a","url":"https://example.org","labels":{"connection-master/test-id":"spoof"}}`))
	r.Header.Set("Content-Type", "application/json")
	a.Handler(t.TempDir()).ServeHTTP(w, r)
	if w.Code != 400 || len(a.Client.(*fake.Clientset).Actions()) != 0 {
		t.Fatal("invalid labels created a Job", w.Code)
	}
}
