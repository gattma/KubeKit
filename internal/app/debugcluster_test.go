package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// Opt-in: creates one generated namespace in the selected kubeconfig context,
// and deletes it on exit. Never run implicitly against an arbitrary cluster.
func TestDebugClusterAcceptance(t *testing.T) {
	if os.Getenv("KUBEKIT_DEBUG_CLUSTER") != "1" {
		t.Skip("set KUBEKIT_DEBUG_CLUSTER=1 for isolated real-cluster acceptance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(), &clientcmd.ConfigOverrides{}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ns, err := client.CoreV1().Namespaces().Create(ctx, &core.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "kubekit-debug-acceptance-", Labels: map[string]string{"pod-security.kubernetes.io/enforce": "restricted"}}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, c := context.WithTimeout(context.Background(), 15*time.Second)
		defer c()
		if err := client.CoreV1().Namespaces().Delete(cleanup, ns.Name, metav1.DeleteOptions{}); err != nil {
			t.Errorf("namespace cleanup: %v", err)
		}
	})
	a, err := New(ctx, client, []string{ns.Name}, "unused", "cluster.local")
	if err != nil {
		t.Fatal(err)
	}
	// Simulated OpenShift identities do not exist in the test cluster's RBAC.
	a.review = allowAllAccess
	auth := testAuth(t, true)
	c := debugTestConfig()
	c.MaxLifetimeSeconds = 180
	c.CleanupAfterSeconds = 5
	c.Images[0].Image = Env("KUBEKIT_DEBUG_IMAGE", "kubekit-debug-curl:acceptance")
	if err := a.ConfigureDebug(c, cfg, auth); err != nil {
		t.Fatal(err)
	}
	a.Debug.checkInterval = time.Second
	srv := httptest.NewServer(auth.Wrap(a.Handler("../../web/dist")))
	defer srv.Close()
	if module := os.Getenv("KUBEKIT_PLAYWRIGHT_MODULE"); module != "" {
		command := exec.CommandContext(ctx, "node", filepath.Join("..", "..", "tests", "debug-pods-browser.mjs"))
		command.Env = append(os.Environ(), "KUBEKIT_TEST_URL="+srv.URL, "KUBEKIT_TEST_NAMESPACE="+ns.Name)
		output, err := command.CombinedOutput()
		t.Log(string(output))
		if err != nil {
			t.Fatalf("browser acceptance: %v", err)
		}
	}
	// Simulated personal OpenShift identities exercise the real API/workloads;
	// target-provider OAuth/group/SCC validation is documented separately.
	auth.openshift = mockOpenShift{}
	alice := debugSession(t, auth, "openshift", "alice")
	bob := debugSession(t, auth, "openshift", "bob")
	for _, cookie := range []*http.Cookie{alice, bob} {
		key := sha256.Sum256([]byte(cookie.Value))
		auth.mu.Lock()
		s := auth.sessions[key]
		s.projects = []string{ns.Name}
		auth.sessions[key] = s
		auth.mu.Unlock()
	}
	launch := func(cookie *http.Cookie) DebugPod {
		body, _ := json.Marshal(map[string]string{"namespace": ns.Name, "imageId": "curl-debug"})
		w := debugRequest(a, auth, cookie, "POST", "/api/debug-pods", string(body))
		if w.Code != 201 {
			t.Fatal(w.Code, w.Body)
		}
		var v DebugPod
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Body)
		}
		return v
	}
	mine := launch(alice)
	theirs := launch(bob)
	for _, cookie := range []*http.Cookie{alice, bob} {
		w := debugRequest(a, auth, cookie, "GET", "/api/debug-pods", "")
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		var result struct {
			Items []DebugPod `json:"items"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		if len(result.Items) != 1 {
			t.Fatal("personal inventory", w.Body)
		}
	}
	for _, method := range []string{"DELETE", "GET"} {
		suffix := ""
		if method == "GET" {
			suffix = "/terminal"
		}
		w := debugRequest(a, auth, bob, method, "/api/debug-pods/"+ns.Name+"/"+mine.ID+suffix, "")
		if w.Code != 404 {
			t.Fatal("foreign resource access", w.Code, w.Body)
		}
	}
	w := debugRequest(a, auth, bob, "DELETE", "/api/debug-pods/"+ns.Name+"/"+theirs.ID, "")
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	waitFor := func(description string, check func() bool) {
		t.Helper()
		until := time.Now().Add(60 * time.Second)
		for time.Now().Before(until) && ctx.Err() == nil {
			if check() {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Fatal("timed out: " + description)
	}
	waitFor("running debug pod", func() bool {
		j, e := client.BatchV1().Jobs(ns.Name).Get(ctx, mine.ID, metav1.GetOptions{})
		if e != nil {
			return false
		}
		ps, e := client.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{})
		return e == nil && debugView(j, ps.Items).Terminal
	})
	original, err := client.BatchV1().Jobs(ns.Name).Get(ctx, mine.ID, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// A fresh backend/auth instance discovers the same identity's resource.
	restarted, err := New(ctx, client, []string{ns.Name}, "unused", "cluster.local")
	if err != nil {
		t.Fatal(err)
	}
	newAuth := testAuth(t, true)
	newAuth.openshift = mockOpenShift{}
	if err := restarted.ConfigureDebug(c, cfg, newAuth); err != nil {
		t.Fatal(err)
	}
	newAlice := debugSession(t, newAuth, "openshift", "alice")
	key := sha256.Sum256([]byte(newAlice.Value))
	newAuth.mu.Lock()
	session := newAuth.sessions[key]
	session.projects = []string{ns.Name}
	newAuth.sessions[key] = session
	newAuth.mu.Unlock()
	restartServer := httptest.NewServer(newAuth.Wrap(restarted.Handler("../../web/dist")))
	ws := dialDebug(t, newAlice, restartServer, "/api/debug-pods/"+ns.Name+"/"+mine.ID+"/terminal")
	_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	output := ""
	commandSent := false
	for !strings.Contains(output, "libcurl/") || !strings.Contains(output, "RESTART_OK") {
		var f terminalFrame
		if err := ws.ReadJSON(&f); err != nil {
			t.Fatal(err, output)
		}
		if f.Type == "output" {
			data, _ := base64.StdEncoding.DecodeString(f.Data)
			output += string(data)
			if !commandSent && strings.Contains(output, "\x1b[6n") {
				// Emulate the browser's terminal-position response before entering
				// a command; BusyBox asks for it before enabling line editing.
				_ = ws.WriteJSON(terminalFrame{Type: "input", Data: "\x1b[1;1R"})
				time.Sleep(100 * time.Millisecond)
				_ = ws.WriteJSON(terminalFrame{Type: "input", Data: "curl --version; echo RESTART_OK\r"})
				commandSent = true
			}
		}
	}
	ws.Close()
	restartServer.Close()
	after, err := client.BatchV1().Jobs(ns.Name).Get(ctx, mine.ID, metav1.GetOptions{})
	if err != nil || after.Status.StartTime == nil || !after.Status.StartTime.Equal(original.Status.StartTime) || *after.Spec.ActiveDeadlineSeconds != *original.Spec.ActiveDeadlineSeconds {
		t.Fatal("restart/reconnect extended deadline", err)
	}
	w = debugRequest(restarted, newAuth, newAlice, "DELETE", "/api/debug-pods/"+ns.Name+"/"+mine.ID, "")
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	waitFor("manual cascading deletion", func() bool {
		_, e := client.BatchV1().Jobs(ns.Name).Get(ctx, mine.ID, metav1.GetOptions{})
		return apierrors.IsNotFound(e)
	})
	// Start a short-lived Job and remove the HTTP backend. Native controllers
	// must terminate and clean it without any in-process deletion timer.
	a.Debug.config.MaxLifetimeSeconds = 8
	expiry := launch(alice)
	srv.Close()
	deadlineObserved := false
	waitFor("native active deadline and TTL without backend", func() bool {
		job, e := client.BatchV1().Jobs(ns.Name).Get(ctx, expiry.ID, metav1.GetOptions{})
		if e == nil {
			for _, condition := range job.Status.Conditions {
				if (condition.Type == batch.JobFailed || condition.Type == batch.JobFailureTarget) && condition.Reason == "DeadlineExceeded" && condition.Status == core.ConditionTrue {
					deadlineObserved = true
				}
			}
		}
		pods, pe := client.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{LabelSelector: "batch.kubernetes.io/job-name=" + expiry.ID})
		if pe != nil || len(pods.Items) > 1 {
			t.Fatal("unexpected replacement Pods", pe)
		}
		return apierrors.IsNotFound(e)
	})
	if !deadlineObserved {
		t.Fatal("TTL cleanup without observed DeadlineExceeded")
	}
	ps, err := client.CoreV1().Pods(ns.Name).List(ctx, metav1.ListOptions{LabelSelector: "batch.kubernetes.io/job-name=" + expiry.ID})
	if err != nil || len(ps.Items) != 0 {
		t.Fatal("expired Pod not cleaned", err)
	}
	t.Log("Real Kubernetes acceptance passed: restricted namespace, two personal identities, forbidden direct access, real SPDY curl exec after backend restart, native deadline and TTL with HTTP backend stopped.")
}
