package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	ktesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/remotecommand"
)

func debugTestConfig() DebugConfig {
	return DebugConfig{Enabled: true, Installation: "diagnostics/test", MaxLifetimeSeconds: 7200, CleanupAfterSeconds: 300, Images: []DebugImage{{ID: "curl-debug", DisplayName: "curl Debug", Image: "curlimages/curl:8.16.0"}}}
}
func debugTestApp(t *testing.T) (*App, *Auth) {
	t.Helper()
	a := testApp(t)
	auth := testAuth(t, false)
	if err := a.ConfigureDebug(debugTestConfig(), nil, auth); err != nil {
		t.Fatal(err)
	}
	return a, auth
}
func debugSession(t *testing.T, auth *Auth, provider, id string) *http.Cookie {
	t.Helper()
	s := loginSession{Provider: provider, UserID: id, Username: "same-name", ExpiresAt: time.Now().Add(time.Hour), created: time.Now(), projects: []string{"team-a", "team-b"}, verifiedAt: time.Now(), refresh: &sessionRefresh{}}
	w := httptest.NewRecorder()
	if err := auth.issueSession(w, httptest.NewRequest("GET", "https://kubekit.test", nil), s); err != nil {
		t.Fatal(err)
	}
	return w.Result().Cookies()[0]
}
func debugRequest(a *App, auth *Auth, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://kubekit.test"+path, strings.NewReader(body))
	if cookie != nil {
		r.AddCookie(cookie)
	}
	r.Header.Set("Origin", "https://kubekit.test")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	auth.Wrap(a.Handler("")).ServeHTTP(w, r)
	return w
}
func seedDebug(t *testing.T, a *App, provider, owner, id, ns string, running bool) (*batch.Job, *core.Pod) {
	t.Helper()
	r := httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(context.Background(), accessContextKey{}, loginSession{Provider: provider, UserID: owner}))
	j := a.Debug.job(r, id, ns, a.Debug.config.Images[0])
	j.UID = types.UID("job-" + id)
	j.CreationTimestamp = metav1.Now()
	j.Status.StartTime = ptr(metav1.Now())
	if _, err := a.Client.BatchV1().Jobs(ns).Create(context.Background(), j, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	p := &core.Pod{ObjectMeta: metav1.ObjectMeta{Name: "pod-" + id, Namespace: ns, UID: types.UID("pod-uid-" + id), Labels: j.Spec.Template.Labels, Annotations: j.Spec.Template.Annotations, OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: j.Name, UID: j.UID, Controller: ptr(true)}}}, Spec: j.Spec.Template.Spec}
	if running {
		p.Status.Phase = core.PodRunning
		p.Status.ContainerStatuses = []core.ContainerStatus{{Name: "debug", State: core.ContainerState{Running: &core.ContainerStateRunning{StartedAt: metav1.Now()}}}}
	}
	if _, err := a.Client.CoreV1().Pods(ns).Create(context.Background(), p, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	return j, p
}
func TestDebugConfigValidation(t *testing.T) {
	for _, bad := range []string{
		`{"enabled":true}`, `{"maxLifetimeSeconds":0}`, `{"maxLifetimeSeconds":1.5}`, `{"cleanupAfterSeconds":-1}`, `{"wat":true}`,
		`{"images":[{"id":"bad/ID","displayName":"x","image":"a"}]}`, `{"images":[{"id":"a","displayName":" ","image":"a"}]}`,
		`{"images":[{"id":"a","displayName":"x","image":"a b"}]}`, `{"images":[{"id":"a","displayName":"x","image":"a","shell":[]}]}`,
		`{"images":[{"id":"a","displayName":"x","image":"a"},{"id":"a","displayName":"x","image":"b"}]}`,
		`{"imagePullSecrets":[{"name":"bad/name"}]}`, `{"images":[{"id":"a","displayName":"x","image":"a","shell":["\u0000"]}]}`,
	} {
		t.Run(bad, func(t *testing.T) {
			t.Setenv("DEBUG_PODS_CONFIG", bad)
			t.Setenv("DEBUG_PODS_INSTALLATION", "")
			if _, err := DebugConfigFromEnv(); err == nil {
				t.Fatal("accepted invalid config")
			}
		})
	}
	t.Setenv("DEBUG_PODS_CONFIG", "")
	c, err := DebugConfigFromEnv()
	if err != nil || c.Enabled || c.MaxLifetimeSeconds != 7200 || c.CleanupAfterSeconds != 300 {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	c = debugTestConfig()
	if err := c.validate(); err != nil || len(c.Images[0].Shell) != 1 {
		t.Fatal("shell default", err)
	}
}
func TestDebugLaunchAndSecurity(t *testing.T) {
	a, auth := debugTestApp(t)
	cookie := debugSession(t, auth, "local", "admin")
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"namespace":"team-a","imageId":"curl-debug"}`, 201},
		{`{"namespace":"kube-system","imageId":"curl-debug"}`, 403},
		{`{"namespace":"team-a","imageId":"unknown"}`, 400},
		{`{"namespace":"team-a","imageId":"curl-debug","image":"bad"}`, 400},
		{`{"namespace":"team-a","imageId":"curl-debug","owner":"other"}`, 400},
		{`{"namespace":"team-a","imageId":"curl-debug"} {}`, 400},
	} {
		w := debugRequest(a, auth, cookie, "POST", "/api/debug-pods", tc.body)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body)
		}
	}
	jobs, _ := a.Client.BatchV1().Jobs("team-a").List(context.Background(), metav1.ListOptions{})
	if len(jobs.Items) != 1 {
		t.Fatal("unexpected creates")
	}
	j := jobs.Items[0]
	p := j.Spec.Template.Spec
	c := p.Containers[0]
	if *j.Spec.ActiveDeadlineSeconds != 7200 || *j.Spec.TTLSecondsAfterFinished != 300 || *j.Spec.BackoffLimit != 0 || p.RestartPolicy != core.RestartPolicyNever {
		t.Fatal("unbounded Job")
	}
	if !*p.SecurityContext.RunAsNonRoot || p.SecurityContext.RunAsUser != nil || *p.AutomountServiceAccountToken || !*c.SecurityContext.ReadOnlyRootFilesystem || *c.SecurityContext.AllowPrivilegeEscalation || len(c.SecurityContext.Capabilities.Drop) != 1 || c.SecurityContext.Capabilities.Drop[0] != "ALL" {
		t.Fatal("unsafe Pod")
	}
	if len(p.Volumes) != 1 || p.Volumes[0].EmptyDir.SizeLimit.String() != "64Mi" || c.Resources.Limits.Memory().String() != "128Mi" || c.WorkingDir != "/tmp" {
		t.Fatal("missing bounds/tmp")
	}
	if j.Annotations[debugOwner] == "" || j.Annotations[debugShell] != `["/bin/sh"]` {
		t.Fatal("missing persistent metadata")
	}
}
func TestDebugPersonalInventoryAndRestart(t *testing.T) {
	a, auth := debugTestApp(t)
	cookie := debugSession(t, auth, "openshift", "alice")
	auth.openshift = mockOpenShift{}
	mine, _ := seedDebug(t, a, "openshift", "alice", "mine", "team-a", true)
	seedDebug(t, a, "openshift", "bob", "foreign", "team-a", true)
	seedDebug(t, a, "local", "alice", "local", "team-a", true)
	other, _ := seedDebug(t, a, "openshift", "alice", "installation", "team-a", false)
	other.Labels[debugInstallation] = "other"
	_, _ = a.Client.BatchV1().Jobs(other.Namespace).Update(context.Background(), other, metav1.UpdateOptions{})
	seedDebug(t, a, "openshift", "alice", "hidden", "team-b", true)
	key := sha256.Sum256([]byte(cookie.Value))
	auth.mu.Lock()
	s := auth.sessions[key]
	s.projects = []string{"team-a"}
	auth.sessions[key] = s
	auth.mu.Unlock()
	check := func() {
		w := debugRequest(a, auth, cookie, "GET", "/api/debug-pods", "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		var result struct {
			Items []DebugPod `json:"items"`
		}
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != 1 || result.Items[0].ID != mine.Name || !result.Items[0].Terminal {
			t.Fatal(w.Body)
		}
	}
	check()
	// Lose process-local service state and remove the current image catalog.
	c := debugTestConfig()
	c.Images = nil
	if err := a.ConfigureDebug(c, nil, auth); err != nil {
		t.Fatal(err)
	}
	check()
	for _, id := range []string{"kk-debug-foreign", "kk-debug-local", "kk-debug-installation"} {
		for _, method := range []string{"DELETE", "GET"} {
			suffix := ""
			if method == "GET" {
				suffix = "/terminal"
				a.Debug.exec = func(context.Context, string, string, []string, remotecommand.StreamOptions) error { return nil }
			}
			w := debugRequest(a, auth, cookie, method, "/api/debug-pods/team-a/"+id+suffix, "")
			if w.Code != 404 {
				t.Fatalf("foreign %s %s: %d", method, id, w.Code)
			}
		}
	}
	w := debugRequest(a, auth, cookie, "DELETE", "/api/debug-pods/team-b/kk-debug-hidden", "")
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	// A new session for the same stable identity can find the original workload.
	cookie = debugSession(t, auth, "openshift", "alice")
	key = sha256.Sum256([]byte(cookie.Value))
	auth.mu.Lock()
	s = auth.sessions[key]
	s.projects = []string{"team-a"}
	auth.sessions[key] = s
	auth.mu.Unlock()
	check()
}
func TestDebugInventoryDiagnosticsAndDeletion(t *testing.T) {
	a, auth := debugTestApp(t)
	cookie := debugSession(t, auth, "local", "alice")
	j, p := seedDebug(t, a, "local", "alice", "pull", "team-a", false)
	p.Status.ContainerStatuses = []core.ContainerStatus{{Name: "debug", State: core.ContainerState{Waiting: &core.ContainerStateWaiting{Reason: "ImagePullBackOff"}}}}
	_, _ = a.Client.CoreV1().Pods(p.Namespace).UpdateStatus(context.Background(), p, metav1.UpdateOptions{})
	w := debugRequest(a, auth, cookie, "GET", "/api/debug-pods", "")
	if !strings.Contains(w.Body.String(), "ImagePullBackOff") || strings.Contains(w.Body.String(), `"terminal":true`) {
		t.Fatal(w.Body)
	}
	fakeClient := a.Client.(*fake.Clientset)
	fakeClient.PrependReactor("list", "jobs", func(action ktesting.Action) (bool, runtime.Object, error) {
		if action.GetNamespace() == "team-b" {
			return true, nil, io.ErrUnexpectedEOF
		}
		return false, nil, nil
	})
	w = debugRequest(a, auth, cookie, "GET", "/api/debug-pods", "")
	if !strings.Contains(w.Body.String(), `"team-b"`) || !strings.Contains(w.Body.String(), j.Name) {
		t.Fatal(w.Body)
	}
	deleted := false
	fakeClient.PrependReactor("delete", "jobs", func(action ktesting.Action) (bool, runtime.Object, error) {
		opts := action.(ktesting.DeleteAction).GetDeleteOptions()
		if opts.Preconditions == nil || *opts.Preconditions.UID != j.UID || *opts.PropagationPolicy != metav1.DeletePropagationForeground {
			t.Fatal("unsafe delete")
		}
		deleted = true
		return false, nil, nil
	})
	w = debugRequest(a, auth, cookie, "DELETE", "/api/debug-pods/team-a/"+j.Name, "")
	if w.Code != 202 || !deleted {
		t.Fatal(w.Code, w.Body)
	}
	w = debugRequest(a, auth, cookie, "DELETE", "/api/debug-pods/team-a/"+j.Name, "")
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
func TestDebugDisabledNoKubernetesAccess(t *testing.T) {
	a, auth := debugTestApp(t)
	cookie := debugSession(t, auth, "local", "admin")
	a.Debug.config.Enabled = false
	for _, path := range []string{"/api/debug-pods", "/api/debug-pods/team-a/kk-debug-id/terminal"} {
		w := debugRequest(a, auth, cookie, "GET", path, "")
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
	w := debugRequest(a, auth, cookie, "GET", "/api/debug-pods/config", "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"enabled":false}` {
		t.Fatal(w.Code, w.Body)
	}
	if len(a.Client.(*fake.Clientset).Actions()) != 0 {
		t.Fatal("disabled touched Kubernetes")
	}
}

func TestDebugInventoryReviews(t *testing.T) {
	for _, mode := range []string{"local", "denied", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			a, auth := debugTestApp(t)
			auth.openshift = mockOpenShift{}
			provider := "openshift"
			if mode == "local" {
				provider = "local"
			}
			a.review = func(_ context.Context, _ loginSession, ns string, p accessPermission) (bool, error) {
				if mode == "local" || p != permListJobs {
					t.Error("unexpected review", p)
				}
				if mode == "unavailable" && ns == "team-b" {
					return false, errors.New("private")
				}
				return ns == "team-a", nil
			}
			w := debugRequest(a, auth, debugSession(t, auth, provider, "alice"), "GET", "/api/debug-pods", "")
			actions := a.Client.(*fake.Clientset).Actions()
			if mode == "unavailable" {
				if w.Code != 503 || len(actions) != 0 || strings.Contains(w.Body.String(), "private") {
					t.Fatal(w.Code, w.Body.String(), actions)
				}
				return
			}
			if w.Code != 200 || len(actions) == 0 {
				t.Fatal(w.Code, w.Body.String())
			}
			if mode == "denied" && (len(actions) != 1 || actions[0].GetNamespace() != "team-a") {
				t.Fatal(actions)
			}
			if mode == "local" && len(actions) != 2 {
				t.Fatal(actions)
			}
		})
	}
}

func TestDebugInventorySharedLimit(t *testing.T) {
	a, _ := debugTestApp(t)
	for i := range 16 {
		a.Namespaces = append(a.Namespaces, fmt.Sprintf("ns-%d", i))
	}
	started := make(chan struct{}, 64)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer server.Close()
	a.Debug.inventoryClient = kubernetes.NewForConfigOrDie(&rest.Config{Host: server.URL, QPS: -1})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			a.Debug.inventory(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/", nil))
			done <- struct{}{}
		}()
	}
	for range 8 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("missing concurrent calls")
		}
	}
	select {
	case <-started:
		t.Fatal("shared limit exceeded")
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	for range 2 {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("did not cancel")
		}
	}
	if len(started) != 0 || len(a.Debug.inventorySlots) != 0 {
		t.Fatal("work continued after cancellation")
	}
}

func TestDebugInventoryPartialResults(t *testing.T) {
	a, auth := debugTestApp(t)
	cookie := debugSession(t, auth, "local", "alice")
	seedDebug(t, a, "local", "alice", "first", "team-a", true)
	seedDebug(t, a, "local", "alice", "second", "team-b", true)
	a.Namespaces = append(a.Namespaces, "team-c")
	a.Client.(*fake.Clientset).PrependReactor("list", "*", func(action ktesting.Action) (bool, runtime.Object, error) {
		if action.GetNamespace() == "team-c" || action.GetNamespace() == "team-b" && action.GetResource().Resource == "pods" {
			return true, nil, errors.New("internal")
		}
		return false, nil, nil
	})
	w := debugRequest(a, auth, cookie, "GET", "/api/debug-pods", "")
	var got struct {
		Items  []DebugPod
		Errors map[string]string
	}
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Items) != 2 || len(got.Errors) != 2 || got.Errors["team-b"] == "" || got.Errors["team-c"] == "" || strings.Contains(w.Body.String(), "internal") {
		t.Fatal(w.Body.String())
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	w = httptest.NewRecorder()
	a.Debug.inventory(w, httptest.NewRequestWithContext(ctx, "GET", "/", nil))
	got.Errors = nil
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Errors) != 3 {
		t.Fatal(w.Body.String())
	}
}
