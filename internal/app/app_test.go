package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a, e := New(context.Background(), fake.NewSimpleClientset(), []string{"team-a", "team-b"}, "connection-master-probe:0.1.0", "cluster.local")
	if e != nil {
		t.Fatal(e)
	}
	// Fake clientsets cannot evaluate SubjectAccessReviews; tests that cover
	// per-action authorization replace this permissive reviewer.
	a.review = allowAllAccess
	return a
}
func allowAllAccess(context.Context, loginSession, string, accessPermission) (bool, error) {
	return true, nil
}
func TestValidation(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct {
		name string
		r    Request
		bad  bool
	}{
		{"defaults", Request{Namespace: "team-a", URL: "https://example.org"}, false},
		{"namespace", Request{Namespace: "kube-system", URL: "https://example.org"}, true},
		{"protocol", Request{Namespace: "team-a", URL: "file:///etc/passwd"}, true},
		{"credentials", Request{Namespace: "team-a", URL: "https://user:secret@example.org"}, true},
		{"method", Request{Namespace: "team-a", URL: "https://example.org", Method: "DELETE"}, true},
		{"timeout", Request{Namespace: "team-a", URL: "https://example.org", Timeout: 61}, true},
		{"connect timeout", Request{Namespace: "team-a", URL: "https://example.org", ConnectTimeout: 30, Timeout: 20}, true},
		{"negative", Request{Namespace: "team-a", URL: "https://example.org", Timeout: -1}, true},
		{"head", Request{Namespace: "team-b", URL: "http://service:8080/health", Method: "HEAD", Insecure: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := a.validate(&tc.r)
			if (err != nil) != tc.bad {
				t.Fatalf("error = %v", err)
			}
		})
	}
	r := Request{Namespace: "team-a", URL: "http://example.org"}
	a.validate(&r)
	if r.Timeout != 20 || r.ConnectTimeout != 5 || r.Method != "GET" {
		t.Fatal(r)
	}
	if _, e := New(context.Background(), nil, []string{""}, "", ""); e == nil {
		t.Fatal("empty namespace allowed")
	}
}
func TestJobIsolation(t *testing.T) {
	a := testApp(t)
	r := Request{Namespace: "team-a", URL: "https://example.org/?x=$(touch%20/tmp/x)&y=--output", Method: "HEAD", ConnectTimeout: 5, Timeout: 20, Insecure: true}
	j := a.job("123", r)
	p := j.Spec.Template.Spec
	c := p.Containers[0]
	if j.Namespace != "team-a" || *j.Spec.BackoffLimit != 0 || *j.Spec.ActiveDeadlineSeconds != 50 || *j.Spec.TTLSecondsAfterFinished != 120 {
		t.Fatal("job lifecycle incorrect")
	}
	if *p.AutomountServiceAccountToken || !*p.SecurityContext.RunAsNonRoot || *c.SecurityContext.AllowPrivilegeEscalation || !*c.SecurityContext.ReadOnlyRootFilesystem {
		t.Fatal("unsafe pod configuration")
	}
	if len(c.Command) != 1 || c.Command[0] != "curl" {
		t.Fatal("shell execution must not be used")
	}
	found := false
	for i, arg := range c.Args {
		if arg == "--url" && c.Args[i+1] == r.URL {
			found = true
		}
		if arg == "--location" || arg == "--fail" {
			t.Fatal("redirects or HTTP failure conflated")
		}
	}
	if !found {
		t.Fatal("URL is not a distinct argument")
	}
}
func TestParseOutput(t *testing.T) {
	output, m := parseOutput("HTTP/1.1 404 Not Found\nbody" + marker + `{"http_code":404,"exitcode":0}`)
	if !strings.Contains(output, "body") || m["http_code"] != float64(404) {
		t.Fatal(output, m)
	}
	_, m = parseOutput("bad" + marker + "invalid")
	if m != nil {
		t.Fatal(m)
	}
}
func TestAPI(t *testing.T) {
	a := testApp(t)
	h := a.Handler(t.TempDir())
	for _, tc := range []struct {
		method, path, body, content string
		status                      int
	}{
		{"GET", "/api/namespaces", "", "", 200},
		{"GET", "/api/namespaces/kube-system/services", "", "", 403},
		{"GET", "/api/tests/unknown", "", "", 404},
		{"POST", "/api/tests", `{}`, "text/plain", 415},
		{"POST", "/api/tests", `{"namespace":"kube-system","url":"http://example.org"}`, "application/json", 403},
		{"POST", "/api/tests", `{"namespace":"team-a","url":"http://example.org","extra":true}`, "application/json", 400},
		{"POST", "/api/tests", `{"namespace":"team-a","url":"http://example.org"} {}`, "application/json", 400},
	} {
		t.Run(tc.method+tc.path+tc.body, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", tc.content)
			h.ServeHTTP(w, r)
			if w.Code != tc.status {
				t.Fatalf("%d: %s", w.Code, w.Body.String())
			}
		})
	}
	a.active = 5
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/tests", strings.NewReader(`{"namespace":"team-a","url":"http://example.org"}`))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatal(w.Code)
	}
}
func TestServiceDiscovery(t *testing.T) {
	a := testApp(t)
	_, err := a.Client.CoreV1().Services("team-a").Create(context.Background(), &core.Service{ObjectMeta: metav1.ObjectMeta{Name: "web"}, Spec: core.ServiceSpec{Ports: []core.ServicePort{{Port: 80, Protocol: core.ProtocolTCP}, {Port: 53, Protocol: core.ProtocolUDP}}}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	a.Handler(t.TempDir()).ServeHTTP(w, httptest.NewRequest("GET", "/api/namespaces/team-a/services", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), "UDP") || !strings.Contains(w.Body.String(), "web") {
		t.Fatal(w.Body.String())
	}
}

// Exercise real client-go HTTP/log decoding, not a mocked result parser.
func TestLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name, phase, logs, state string
		createDenied             bool
	}{
		{"http404", "Succeeded", "HTTP/1.1 404 Not Found\n" + marker + `{"http_code":404,"exitcode":0}`, "completed", false},
		{"dns", "Failed", "curl: (6) Could not resolve host" + marker + `{"http_code":0,"exitcode":6}`, "failed", false},
		{"missing metrics", "Succeeded", "no metrics", "failed", false},
		{"RBAC", "", "", "failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var deleted atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == "DELETE":
					deleted.Store(true)
					fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Success"}`)
				case r.Method == "POST":
					if tc.createDenied {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","message":"denied","code":403}`)
						return
					}
					var j batch.Job
					json.NewDecoder(r.Body).Decode(&j)
					json.NewEncoder(w).Encode(j)
				case strings.HasSuffix(r.URL.Path, "/log"):
					w.Header().Set("Content-Type", "text/plain")
					fmt.Fprint(w, tc.logs)
				case strings.HasSuffix(r.URL.Path, "/pods"):
					json.NewEncoder(w).Encode(core.PodList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []core.Pod{{ObjectMeta: metav1.ObjectMeta{Name: "probe"}, Status: core.PodStatus{Phase: core.PodPhase(tc.phase), ContainerStatuses: []core.ContainerStatus{{Name: "curl", State: core.ContainerState{Terminated: &core.ContainerStateTerminated{ExitCode: 6}}}}}}}})
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			client, e := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
			if e != nil {
				t.Fatal(e)
			}
			a, _ := New(context.Background(), client, []string{"team-a"}, "curl", "cluster.local")
			req := Request{Namespace: "team-a", URL: "http://example.org", Timeout: 1, ConnectTimeout: 1}
			a.results["test"] = Result{ID: "test", Request: req, State: "waiting"}
			a.active = 1
			a.run("test", req)
			got := a.results["test"]
			if got.State != tc.state || got.Finished == nil || a.active != 0 || !deleted.Load() {
				t.Fatalf("result=%+v active=%d deleted=%v", got, a.active, deleted.Load())
			}
		})
	}
}
func TestHistoryEviction(t *testing.T) {
	a := testApp(t)
	for i := 0; i < 100; i++ {
		now := time.Now().Add(time.Duration(i) * time.Second)
		a.results[fmt.Sprint(i)] = Result{ID: fmt.Sprint(i), Created: now, Finished: &now}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.ctx = ctx
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/tests", strings.NewReader(`{"namespace":"team-a","url":"http://example.org"}`))
	r.Header.Set("Content-Type", "application/json")
	a.Handler(t.TempDir()).ServeHTTP(w, r)
	a.mu.Lock()
	defer a.mu.Unlock()
	if w.Code != 202 || len(a.results) != 100 {
		t.Fatal(w.Code, len(a.results))
	}
	if _, ok := a.results["0"]; ok {
		t.Fatal("oldest result not evicted")
	}
}
