package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"
)

const marker = "\n__CONNECTION_MASTER_METRICS__"
const probeNeverReady core.PodConditionType = "connection-master/probe-never-ready"

type Request struct {
	Labels         map[string]string `json:"labels,omitempty"`
	Namespace      string            `json:"namespace"`
	URL            string            `json:"url"`
	Method         string            `json:"method"`
	ConnectTimeout int               `json:"connectTimeout"`
	Timeout        int               `json:"timeout"`
	Insecure       bool              `json:"insecure"`
}
type Result struct {
	ID       string                 `json:"id"`
	Request  Request                `json:"request"`
	State    string                 `json:"state"`
	Created  time.Time              `json:"created"`
	Finished *time.Time             `json:"finished,omitempty"`
	Output   string                 `json:"output"`
	Error    string                 `json:"error,omitempty"`
	Metrics  map[string]interface{} `json:"metrics,omitempty"`
}
type App struct {
	Debug                   *DebugService
	SealedEnabled           bool
	SealedOperatorNamespace string
	SealedClient            dynamic.Interface
	topologySlots           chan struct{}
	topologyClient          kubernetes.Interface
	topologyReview          accessReviewFunc
	sealedMetadata          metadata.Interface
	sealedSummaryFallback   dynamic.Interface
	sealedSummaryReview     accessReviewFunc
	sealedInventorySlots    chan struct{}
	Client                  kubernetes.Interface
	Namespaces              []string
	Image                   string
	ClusterDomain           string
	// APIServiceHost is the Kubernetes API Service IP (KUBERNETES_SERVICE_HOST).
	APIServiceHost string
	// ProbeLabelPatterns are Helm-approved glob patterns for probe label keys.
	ProbeLabelPatterns []string
	mu                 sync.Mutex
	results            map[string]Result
	active             int
	ctx                context.Context
	// review overrides the SubjectAccessReview client (tests); nil uses Client.
	review      accessReviewFunc
	accessCache *accessCache
}

func New(ctx context.Context, client kubernetes.Interface, namespaces []string, image, domain string) (*App, error) {
	if len(namespaces) == 0 {
		return nil, errors.New("ALLOWED_NAMESPACES must contain at least one namespace")
	}
	seen := map[string]bool{}
	clean := []string{}
	for _, n := range namespaces {
		n = strings.TrimSpace(n)
		if len(validation.IsDNS1123Label(n)) > 0 {
			return nil, fmt.Errorf("invalid namespace %q", n)
		}
		if !seen[n] {
			clean = append(clean, n)
			seen[n] = true
		}
	}
	sort.Strings(clean)
	return &App{Client: client, Namespaces: clean, Image: image, ClusterDomain: domain, results: map[string]Result{}, ctx: ctx, accessCache: newAccessCache(), topologySlots: make(chan struct{}, topologyConcurrency)}, nil
}
func (a *App) allowed(n string) bool {
	for _, v := range a.Namespaces {
		if n == v {
			return true
		}
	}
	return false
}
func (a *App) validate(r *Request) error {
	if !a.allowed(r.Namespace) {
		return errors.New("namespace is not allowed")
	}
	u, err := url.Parse(r.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" || len(r.URL) > 4096 {
		return errors.New("provide an HTTP(S) URL without credentials or fragment")
	}
	if err := a.checkTarget(u.Hostname()); err != nil {
		return err
	}
	if r.Method == "" {
		r.Method = "GET"
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return errors.New("method must be GET or HEAD")
	}
	if r.ConnectTimeout == 0 {
		r.ConnectTimeout = 5
	}
	if r.Timeout == 0 {
		r.Timeout = 20
	}
	if r.ConnectTimeout < 1 || r.Timeout < 1 || r.Timeout > 60 || r.ConnectTimeout > r.Timeout {
		return errors.New("timeouts must be between 1 and 60 seconds; connection timeout must not exceed total timeout")
	}
	return a.validateProbeLabels(r.Labels)
}
func ptr[T any](v T) *T { return &v }
func (a *App) job(id string, r Request) *batch.Job {
	args := []string{"--silent", "--show-error", "--include", "--globoff", "--noproxy", "*", "--proto", "=http,https", "--connect-timeout", fmt.Sprint(r.ConnectTimeout), "--max-time", fmt.Sprint(r.Timeout), "--max-filesize", "65536", "--write-out", marker + "%{json}", "--url", r.URL}
	if r.Method == "HEAD" {
		args = append(args, "--head")
	}
	if r.Insecure {
		args = append(args, "--insecure")
	}
	labels := map[string]string{"app.kubernetes.io/name": "connection-master-probe", "connection-master/test-id": id}
	podLabels := map[string]string{}
	for key, value := range labels {
		podLabels[key] = value
	}
	for key, value := range r.Labels {
		podLabels[key] = value
	}
	return &batch.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "cm-" + id, Namespace: r.Namespace, Labels: labels},
		Spec: batch.JobSpec{
			BackoffLimit: ptr(int32(0)), ActiveDeadlineSeconds: ptr(int64(r.Timeout + 30)),
			TTLSecondsAfterFinished: ptr(int32(120)),
			Template: core.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: podLabels},
				Spec: core.PodSpec{
					RestartPolicy:                core.RestartPolicyNever,
					AutomountServiceAccountToken: ptr(false),
					// Never satisfied: probes with copied labels must not become
					// Ready endpoints of Services that select those labels.
					ReadinessGates: []core.PodReadinessGate{{ConditionType: probeNeverReady}},
					SecurityContext: &core.PodSecurityContext{
						RunAsNonRoot:   ptr(true),
						SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault},
					},
					Containers: []core.Container{{
						Name: "curl", Image: a.Image, Command: []string{"curl"}, Args: args,
						SecurityContext: &core.SecurityContext{
							AllowPrivilegeEscalation: ptr(false), ReadOnlyRootFilesystem: ptr(true),
							Capabilities: &core.Capabilities{Drop: []core.Capability{"ALL"}},
						},
						Resources: core.ResourceRequirements{
							Requests: core.ResourceList{core.ResourceCPU: resourceQuantity("10m"), core.ResourceMemory: resourceQuantity("16Mi")},
							Limits:   core.ResourceList{core.ResourceCPU: resourceQuantity("100m"), core.ResourceMemory: resourceQuantity("64Mi")},
						},
					}},
				},
			},
		},
	}
}
func (a *App) update(id string, f func(*Result)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.results[id]
	f(&r)
	a.results[id] = r
}
func (a *App) run(id string, r Request) {
	ctx, cancel := context.WithTimeout(a.ctx, time.Duration(r.Timeout+50)*time.Second)
	defer cancel()
	defer func() {
		cleanup, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		policy := metav1.DeletePropagationBackground
		err := a.Client.BatchV1().Jobs(r.Namespace).Delete(cleanup, "cm-"+id, metav1.DeleteOptions{PropagationPolicy: &policy})
		if err != nil && !apierrors.IsNotFound(err) {
			a.update(id, func(v *Result) { v.Error += "; job cleanup: " + err.Error() })
		}
		a.mu.Lock()
		a.active--
		v := a.results[id]
		now := time.Now().UTC()
		v.Finished = &now
		a.results[id] = v
		a.mu.Unlock()
	}()
	finish := func(state, msg string) {
		a.update(id, func(v *Result) { v.State = state; v.Error = msg })
	}
	if _, err := a.Client.BatchV1().Jobs(r.Namespace).Create(ctx, a.job(id, r), metav1.CreateOptions{}); err != nil {
		finish("failed", err.Error())
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastStatus := ""
	for {
		select {
		case <-ctx.Done():
			finish("failed", "test deadline exceeded or server stopped: "+lastStatus)
			return
		case <-ticker.C:
		}
		pods, err := a.Client.CoreV1().Pods(r.Namespace).List(ctx, metav1.ListOptions{LabelSelector: "connection-master/test-id=" + id})
		if err != nil {
			finish("failed", err.Error())
			return
		}
		for _, pod := range pods.Items {
			for _, s := range pod.Status.ContainerStatuses {
				if s.State.Waiting != nil {
					lastStatus = s.State.Waiting.Reason + ": " + s.State.Waiting.Message
					a.update(id, func(v *Result) { v.Error = lastStatus })
				}
			}
			if pod.Status.Phase == core.PodRunning {
				a.update(id, func(v *Result) { v.State = "running"; v.Error = "" })
			}
			if pod.Status.Phase != core.PodSucceeded && pod.Status.Phase != core.PodFailed {
				continue
			}
			stream, e := a.Client.CoreV1().Pods(r.Namespace).GetLogs(pod.Name, &core.PodLogOptions{Container: "curl", LimitBytes: ptr(int64(262144))}).Stream(ctx)
			if e != nil {
				finish("failed", "read logs: "+e.Error())
				return
			}
			data, e := io.ReadAll(io.LimitReader(stream, 262144))
			stream.Close()
			if e != nil {
				finish("failed", e.Error())
				return
			}
			output, metrics := parseOutput(string(data))
			a.update(id, func(v *Result) { v.Output = output; v.Metrics = metrics })
			if pod.Status.Phase == core.PodFailed {
				finish("failed", terminationError(pod))
				return
			}
			if metrics == nil {
				finish("failed", "curl did not produce valid metrics")
				return
			}
			finish("completed", "")
			return
		}
		job, e := a.Client.BatchV1().Jobs(r.Namespace).Get(ctx, "cm-"+id, metav1.GetOptions{})
		if e != nil {
			finish("failed", e.Error())
			return
		}
		for _, c := range job.Status.Conditions {
			if c.Type == batch.JobFailed && c.Status == core.ConditionTrue {
				finish("failed", c.Reason+": "+c.Message+" "+lastStatus)
				return
			}
		}
	}
}
func terminationError(p core.Pod) string {
	for _, s := range p.Status.ContainerStatuses {
		if t := s.State.Terminated; t != nil {
			return fmt.Sprintf("curl exited with code %d: %s %s", t.ExitCode, t.Reason, t.Message)
		}
	}
	return p.Status.Reason + ": " + p.Status.Message
}
func parseOutput(raw string) (string, map[string]interface{}) {
	i := strings.LastIndex(raw, marker)
	if i < 0 {
		return raw, nil
	}
	var m map[string]interface{}
	if json.Unmarshal([]byte(strings.TrimSpace(raw[i+len(marker):])), &m) != nil {
		return raw, nil
	}
	return raw[:i], m
}
func respond(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"error": msg})
}
func (a *App) Handler(static string) http.Handler {
	mux := http.NewServeMux()
	a.debugRoutes(mux)
	mux.HandleFunc("GET /api/namespaces/{namespace}/pods", a.podLabels)
	mux.HandleFunc("GET /api/sealed-secrets", a.sealedInventory)
	mux.HandleFunc("GET /api/sealed-secrets/certificates", a.sealedCertificates)
	mux.HandleFunc("GET /api/sealed-secrets/keys", a.sealedPrivateKeys)
	mux.HandleFunc("GET /api/sealed-secrets/{namespace}/{name}", a.sealedDetail)
	mux.HandleFunc("POST /api/sealed-secrets/{namespace}/{name}/decrypt", a.sealedDecrypt)
	mux.HandleFunc("GET /api/network-policy-topology", a.topologyHandler)
	mux.HandleFunc("GET /api/network-policy-topology/details", a.topologyDetailHandler)
	mux.HandleFunc("GET /api/network-policy-topology/gateways", a.topologyGatewayHandler)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/namespaces", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]interface{}{"namespaces": a.requestNamespaces(r), "clusterDomain": a.ClusterDomain})
	})
	mux.HandleFunc("GET /api/namespaces/{namespace}/services", func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("namespace")
		if !a.authorize(w, r, n, permListServices) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		list, err := a.Client.CoreV1().Services(n).List(ctx, metav1.ListOptions{})
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		type service struct {
			Name  string             `json:"name"`
			Ports []core.ServicePort `json:"ports"`
		}
		items := []service{}
		for _, s := range list.Items {
			ports := []core.ServicePort{}
			for _, p := range s.Spec.Ports {
				if p.Protocol == core.ProtocolTCP {
					ports = append(ports, p)
				}
			}
			items = append(items, service{s.Name, ports})
		}
		respond(w, 200, items)
	})
	mux.HandleFunc("POST /api/tests", func(w http.ResponseWriter, r *http.Request) {
		// Browser clients must use same-origin JSON requests; no CORS is enabled.
		if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
			fail(w, 415, "application/json required")
			return
		}
		var req Request
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			fail(w, 400, "invalid request JSON")
			return
		}
		var extra interface{}
		if dec.Decode(&extra) != io.EOF {
			fail(w, 400, "expected one JSON object")
			return
		}
		// Starting a test needs the user's own Job permission and access to the
		// probe output it returns.
		if !a.authorize(w, r, req.Namespace, permCreateJobs, permReadPodLogs) {
			return
		}
		if err := a.validate(&req); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if len(req.Labels) > 0 {
			// The label check reveals which labels exist on the namespace's Pods.
			if !a.authorize(w, r, req.Namespace, permListPods) {
				return
			}
			if err := a.checkProbeLabelSources(r.Context(), req.Namespace, req.Labels); errors.Is(err, errProbeLabelLookup) {
				fail(w, 502, err.Error())
				return
			} else if err != nil {
				fail(w, 400, err.Error())
				return
			}
		}
		idBytes := make([]byte, 12)
		if _, err := rand.Read(idBytes); err != nil {
			fail(w, 500, "cannot create test ID")
			return
		}
		id := hex.EncodeToString(idBytes)
		a.mu.Lock()
		if a.active >= 5 {
			a.mu.Unlock()
			fail(w, 429, "five tests are already active")
			return
		}
		if len(a.results) >= 100 {
			oldID := ""
			var oldest time.Time
			for k, v := range a.results {
				if v.Finished != nil && (oldID == "" || v.Created.Before(oldest)) {
					oldID = k
					oldest = v.Created
				}
			}
			delete(a.results, oldID)
		}
		result := Result{ID: id, Request: req, State: "waiting", Created: time.Now().UTC(), Output: ""}
		a.results[id] = result
		a.active++
		a.mu.Unlock()
		go a.run(id, req)
		respond(w, 202, result)
	})
	mux.HandleFunc("GET /api/tests", func(w http.ResponseWriter, r *http.Request) {
		// Results are probe Pod log output; reviews run outside the lock.
		a.mu.Lock()
		all := make([]Result, 0, len(a.results))
		for _, v := range a.results {
			all = append(all, v)
		}
		a.mu.Unlock()
		visible, err := a.authorizedNamespaces(r, permReadPodLogs)
		if err != nil {
			fail(w, 503, err.Error())
			return
		}
		allowed := map[string]bool{}
		for _, n := range visible {
			allowed[n] = true
		}
		items := make([]Result, 0, len(all))
		for _, v := range all {
			if allowed[v.Request.Namespace] {
				items = append(items, v)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
		respond(w, 200, items)
	})
	mux.HandleFunc("GET /api/tests/{id}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		v, ok := a.results[r.PathValue("id")]
		a.mu.Unlock()
		if !ok {
			fail(w, 404, "test not found")
			return
		}
		if allowed, err := a.permitted(r, v.Request.Namespace, permReadPodLogs); err != nil {
			fail(w, 503, err.Error())
			return
		} else if !allowed {
			fail(w, 404, "test not found")
			return
		}
		respond(w, 200, v)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "endpoint not found") })
	mux.Handle("/", frontendHandler(static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
}
func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
