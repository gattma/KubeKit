package app

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestBlockedTargets(t *testing.T) {
	a := testApp(t)
	a.APIServiceHost = "10.96.0.1"
	for _, url := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.170.2/v2/credentials",
		"http://[fe80::1]/", "http://[fe80::1%25eth0]/",
		"http://[fd00:ec2::254]/",
		"http://100.100.100.200/",
		"http://metadata/", "http://metadata.google.internal/computeMetadata/v1/", "http://METADATA.GOOGLE.INTERNAL./", "http://metadata.goog/",
		"http://instance-data/", "http://instance-data.ec2.internal/",
		"http://localhost:15000/config_dump", "http://api.localhost/", "http://127.0.0.1/", "http://127.1.2.3/",
		"http://[::1]/", "http://0.0.0.0/", "http://[::]/",
		"https://kubernetes/", "https://kubernetes.default/", "https://kubernetes.default.svc/", "https://kubernetes.default.svc.cluster.local/",
		"https://openshift.default.svc/", "https://10.96.0.1/api",
		"http://[::ffff:169.254.169.254]/", "http://[::a9fe:a9fe]/", "http://[64:ff9b::a9fe:a9fe]/",
		"http://2852039166/", "http://0xa9fea9fe/", "http://0169.254.169.254/", "http://169.254.43518/", "http://0x7f.1/",
	} {
		r := Request{Namespace: "team-a", URL: url}
		if err := a.validate(&r); err == nil || !(strings.Contains(err.Error(), "blocked") || strings.Contains(err.Error(), "canonical")) {
			t.Errorf("%s accepted: %v", url, err)
		}
	}
	for _, url := range []string{
		"https://example.org/", "http://payments.team-a.svc.cluster.local:8080/health", "http://service:8080/",
		"http://10.0.0.5/", "http://[2001:db8::1]/", "https://169.254.169.254.example.org/",
		"http://kubernetes.example.org/", "http://metadata.example.org/", "http://0x.example.org/",
	} {
		r := Request{Namespace: "team-a", URL: url}
		if err := a.validate(&r); err != nil {
			t.Errorf("%s rejected: %v", url, err)
		}
	}
}

func TestProbeLabelPatternsConfiguration(t *testing.T) {
	for raw, ok := range map[string]bool{
		"": true, "[]": true, `["policy.liwest.at/egressip","policy.liwest.at/*"]`: true,
		"null": false, "{}": false, `["[a-"]`: false, `[""]`: false, `[" x"]`: false, "not json": false,
	} {
		patterns, err := ParseProbeLabelPatterns(raw)
		if (err == nil) != ok || (ok && patterns == nil) {
			t.Errorf("%q: %v %v", raw, patterns, err)
		}
	}
	a := testApp(t)
	a.ProbeLabelPatterns = []string{"policy.liwest.at/*", "istio.io/rev"}
	for key, want := range map[string]bool{
		"policy.liwest.at/egressip": true, "policy.liwest.at/a/b": false, "evil.at/policy.liwest.at/x": false,
		"istio.io/rev": true, "istio.io/dataplane-mode": false, "role": false,
	} {
		if a.allowlistedProbeLabel(key) != want {
			t.Errorf("%s: want %v", key, want)
		}
	}
}

func TestMeshAndReservedProbeLabels(t *testing.T) {
	a := testApp(t)
	for _, key := range []string{"sidecar.istio.io/inject", "istio.io/rev", "istio.io/dataplane-mode", "istio-injection", "linkerd.io/inject", "kuma.io/sidecar-injection", "consul.hashicorp.com/connect-inject"} {
		r := Request{Namespace: "team-a", URL: "https://example.org", Labels: map[string]string{key: "false"}}
		if err := a.validate(&r); err == nil || !strings.Contains(err.Error(), "service-mesh") {
			t.Errorf("%s accepted: %v", key, err)
		}
	}
	a.ProbeLabelPatterns = []string{"istio.io/rev", "connection-master/*"}
	r := Request{Namespace: "team-a", URL: "https://example.org", Labels: map[string]string{"istio.io/rev": "canary"}}
	if err := a.validate(&r); err != nil {
		t.Fatal("allowlisted mesh label rejected", err)
	}
	r.Labels = map[string]string{"connection-master/test-id": "spoof"}
	if err := a.validate(&r); err == nil {
		t.Fatal("allowlist unlocked a reserved label")
	}
}

func TestProbePodNeverReady(t *testing.T) {
	gates := testApp(t).job("1", Request{Namespace: "team-a", URL: "https://example.org"}).Spec.Template.Spec.ReadinessGates
	if len(gates) != 1 || gates[0].ConditionType != probeNeverReady {
		t.Fatal(gates)
	}
}

func labelTestApp(t *testing.T) (*App, *fake.Clientset) {
	t.Helper()
	a := testApp(t)
	client := fake.NewSimpleClientset(
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "payments", Namespace: "team-a", Labels: map[string]string{"app": "payments", "sidecar.istio.io/inject": "false"}}},
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "other-ns", Namespace: "team-b", Labels: map[string]string{"role": "db-client"}}},
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "cm-probe", Namespace: "team-a", Labels: map[string]string{"connection-master/test-id": "x", "role": "db-client"}}},
		&core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "debug", Namespace: "team-a", Labels: map[string]string{"connection-master/workload": "debug", "tier": "admin"}}},
	)
	a.Client = client
	a.ProbeLabelPatterns = []string{"policy.liwest.at/*"}
	return a, client
}

func postTest(a *App, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/tests", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	a.Handler("").ServeHTTP(w, r)
	return w
}

func jobsCreated(client *fake.Clientset) int {
	n := 0
	for _, action := range client.Actions() {
		if action.GetVerb() == "create" && action.GetResource().Resource == "jobs" {
			n++
		}
	}
	return n
}

func TestProbeLabelSources(t *testing.T) {
	for _, tc := range []struct {
		name, labels string
		status       int
		contains     string
	}{
		{"copied from pod", `{"app":"payments"}`, 202, ""},
		{"different value", `{"app":"billing"}`, 400, "app=billing is not set on any pod in namespace team-a"},
		{"invented", `{"role":"db-client"}`, 400, "role=db-client"},
		{"only on kubekit debug pod", `{"tier":"admin"}`, 400, "tier=admin"},
		{"allowlisted key", `{"policy.liwest.at/egressip":"proxy"}`, 202, ""},
		{"mesh label on existing pod", `{"sidecar.istio.io/inject":"false"}`, 400, "service-mesh"},
		{"mixed", `{"app":"payments","role":"db-client"}`, 400, "role=db-client"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, client := labelTestApp(t)
			w := postTest(a, `{"namespace":"team-a","url":"https://example.org","labels":`+tc.labels+`}`)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.status != 202 && jobsCreated(client) != 0 {
				t.Fatal("rejected labels created a Job")
			}
		})
	}
	// Allowlisted-only labels do not need a Pod lookup.
	a, client := labelTestApp(t)
	if w := postTest(a, `{"namespace":"team-a","url":"https://example.org","labels":{"policy.liwest.at/egressip":"proxy"}}`); w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, action := range client.Actions() {
		if action.GetVerb() == "list" && action.GetResource().Resource == "pods" {
			t.Fatal("pods listed for allowlisted labels")
		}
	}
	// Lookup failures fail closed and do not disclose upstream errors.
	a, client = labelTestApp(t)
	client.PrependReactor("list", "pods", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("upstream secret detail")
	})
	w := postTest(a, `{"namespace":"team-a","url":"https://example.org","labels":{"app":"payments"}}`)
	if w.Code != 502 || strings.Contains(w.Body.String(), "secret detail") || jobsCreated(client) != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestProbeLabelsRequirePodListForOpenShift(t *testing.T) {
	a, client := labelTestApp(t)
	auth := testAuth(t, false)
	cookie := openShiftSession(t, auth, "team-a")
	rr := &recordingReviewer{denied: map[accessPermission]bool{permListPods: true}}
	a.review = rr.review
	h := auth.Wrap(a.Handler(""))
	w := authRequest(h, "POST", "/api/tests", "https://kubekit.test", cookie, `{"namespace":"team-a","url":"https://example.org","labels":{"app":"payments"}}`)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "list pods") || len(client.Actions()) != 0 {
		t.Fatal(w.Code, w.Body.String(), client.Actions())
	}
	// Without labels the Pod list permission is not needed.
	w = authRequest(h, "POST", "/api/tests", "https://kubekit.test", cookie, `{"namespace":"team-a","url":"https://example.org"}`)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
}
