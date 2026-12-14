package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func TestDebugInventoryLatency(t *testing.T) {
	if os.Getenv("KUBEKIT_DEBUG_BENCH") != "1" {
		t.Skip("manual measurement")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			fmt.Fprint(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SubjectAccessReview","status":{"allowed":true}}`)
			return
		}
		fmt.Fprint(w, `{"apiVersion":"batch/v1","kind":"JobList","items":[]}`)
	}))
	defer server.Close()
	for _, provider := range []string{"local", "openshift"} {
		var times []time.Duration
		for range 3 {
			a, auth := debugTestApp(t)
			cfg := &rest.Config{Host: server.URL}
			a.Client = kubernetes.NewForConfigOrDie(cfg)
			if err := a.ConfigureDebug(debugTestConfig(), cfg, auth); err != nil {
				t.Fatal(err)
			}
			a.review = nil
			a.Namespaces = nil
			for i := range 25 {
				a.Namespaces = append(a.Namespaces, fmt.Sprintf("ns-%d", i))
			}
			s := loginSession{Provider: provider, Username: "sample", UserID: "1", projects: a.Namespaces}
			r := httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(context.Background(), accessContextKey{}, s))
			w := httptest.NewRecorder()
			start := time.Now()
			a.Debug.inventory(w, r)
			times = append(times, time.Since(start))
			if w.Code != 200 || w.Body.String() != "{\"errors\":{},\"items\":[]}\n" {
				t.Fatal(w.Code, w.Body.String())
			}
		}
		slices.Sort(times)
		t.Log(provider, times)
	}
}
