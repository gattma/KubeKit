package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/util/flowcontrol"
)

const (
	debugKind         = "connection-master/workload"
	debugInstallation = "connection-master/installation"
	debugOwner        = "connection-master/debug-owner"
	debugImageID      = "connection-master/debug-image"
	debugShell        = "connection-master/debug-shell"
)

type debugExec func(context.Context, string, string, []string, remotecommand.StreamOptions) error

const debugInventoryConcurrency = 8

type DebugService struct {
	inventorySlots  chan struct{}
	inventoryClient kubernetes.Interface
	app             *App
	config          DebugConfig
	auth            *Auth
	exec            debugExec
	checkInterval   time.Duration
	mu              sync.Mutex
	streams         map[types.UID]map[*debugStream]struct{}
}
type DebugPod struct {
	ID        string       `json:"id"`
	Namespace string       `json:"namespace"`
	Pod       string       `json:"pod,omitempty"`
	ImageID   string       `json:"imageId"`
	Image     string       `json:"image"`
	Created   metav1.Time  `json:"created"`
	Started   *metav1.Time `json:"started,omitempty"`
	ExpiresAt *time.Time   `json:"expiresAt,omitempty"`
	State     string       `json:"state"`
	Message   string       `json:"message,omitempty"`
	Terminal  bool         `json:"terminal"`
}

func (a *App) ConfigureDebug(c DebugConfig, cfg *rest.Config, auth *Auth) error {
	if err := c.validate(); err != nil {
		return err
	}
	d := &DebugService{app: a, config: c, auth: auth, checkInterval: 5 * time.Second, streams: map[types.UID]map[*debugStream]struct{}{}}
	d.inventorySlots = make(chan struct{}, debugInventoryConcurrency)
	d.inventoryClient = a.Client
	if cfg != nil && c.Enabled {
		// Share one rate budget for inventory reads and reviews across all users.
		inventoryConfig := rest.CopyConfig(cfg)
		inventoryConfig.RateLimiter = flowcontrol.NewTokenBucketRateLimiter(30, debugInventoryConcurrency)
		client, err := kubernetes.NewForConfig(inventoryConfig)
		if err != nil {
			return err
		}
		d.inventoryClient = client
		streamConfig := rest.CopyConfig(cfg)
		streamConfig.Timeout = 0
		d.exec = func(ctx context.Context, ns, pod string, shell []string, options remotecommand.StreamOptions) error {
			u := a.Client.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(pod).SubResource("exec").URL()
			q := u.Query()
			q.Set("container", "debug")
			q.Set("stdin", "true")
			q.Set("stdout", "true")
			q.Set("tty", "true")
			for _, arg := range shell {
				q.Add("command", arg)
			}
			u.RawQuery = q.Encode()
			executor, err := remotecommand.NewSPDYExecutor(streamConfig, http.MethodPost, u)
			if err != nil {
				return err
			}
			return executor.StreamWithContext(ctx, options)
		}
	}
	a.Debug = d
	return nil
}

func ownerFingerprint(r *http.Request) string {
	s, ok := r.Context().Value(accessContextKey{}).(loginSession)
	if !ok || s.UserID == "" || (s.Provider != "local" && s.Provider != "openshift") {
		return ""
	}
	b, _ := json.Marshal([]string{s.Provider, s.UserID})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (d *DebugService) installation() string {
	sum := sha256.Sum256([]byte(d.config.Installation))
	return hex.EncodeToString(sum[:])[:40]
}
func (d *DebugService) selector() string {
	return debugKind + "=debug," + debugInstallation + "=" + d.installation()
}
func (d *DebugService) owned(r *http.Request, j *batch.Job) bool {
	owner := ownerFingerprint(r)
	return owner != "" && j.Labels[debugKind] == "debug" && j.Labels[debugInstallation] == d.installation() && j.Annotations[debugOwner] == owner
}
func (d *DebugService) job(r *http.Request, id, namespace string, im DebugImage) *batch.Job {
	shell, _ := json.Marshal(im.Shell)
	labels := map[string]string{debugKind: "debug", debugInstallation: d.installation()}
	annotations := map[string]string{debugOwner: ownerFingerprint(r), debugImageID: im.ID, debugShell: string(shell)}
	return &batch.Job{ObjectMeta: metav1.ObjectMeta{Name: "kk-debug-" + id, Namespace: namespace, Labels: labels, Annotations: annotations}, Spec: batch.JobSpec{
		Parallelism: ptr(int32(1)), Completions: ptr(int32(1)), BackoffLimit: ptr(int32(0)), ActiveDeadlineSeconds: ptr(d.config.MaxLifetimeSeconds), TTLSecondsAfterFinished: ptr(d.config.CleanupAfterSeconds),
		Template: core.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: annotations}, Spec: core.PodSpec{
			RestartPolicy: core.RestartPolicyNever, AutomountServiceAccountToken: ptr(false), ImagePullSecrets: d.config.ImagePullSecrets,
			SecurityContext: &core.PodSecurityContext{RunAsNonRoot: ptr(true), SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault}},
			Volumes:         []core.Volume{{Name: "tmp", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{SizeLimit: ptr(resourceQuantity("64Mi"))}}}},
			Containers: []core.Container{{Name: "debug", Image: im.Image, ImagePullPolicy: core.PullIfNotPresent, Command: im.Command, Args: im.Args, Env: []core.EnvVar{{Name: "HOME", Value: "/tmp"}}, WorkingDir: "/tmp",
				VolumeMounts:    []core.VolumeMount{{Name: "tmp", MountPath: "/tmp"}},
				SecurityContext: &core.SecurityContext{AllowPrivilegeEscalation: ptr(false), ReadOnlyRootFilesystem: ptr(true), Capabilities: &core.Capabilities{Drop: []core.Capability{"ALL"}}},
				Resources:       core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resourceQuantity("10m"), core.ResourceMemory: resourceQuantity("32Mi")}, Limits: core.ResourceList{core.ResourceCPU: resourceQuantity("250m"), core.ResourceMemory: resourceQuantity("128Mi")}},
			}},
		}},
	}}
}

func (a *App) debugRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/debug-pods/config", func(w http.ResponseWriter, r *http.Request) {
		if a.Debug == nil || !a.Debug.config.Enabled {
			respond(w, 200, map[string]bool{"enabled": false})
			return
		}
		respond(w, 200, a.Debug.config)
	})
	wrap := func(next func(*DebugService, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if a.Debug == nil || !a.Debug.config.Enabled {
				fail(w, 404, "debug pods are disabled")
				return
			}
			if ownerFingerprint(r) == "" {
				fail(w, 401, "authentication required")
				return
			}
			next(a.Debug, w, r)
		}
	}
	mux.HandleFunc("GET /api/debug-pods", wrap((*DebugService).inventory))
	mux.HandleFunc("POST /api/debug-pods", wrap((*DebugService).create))
	mux.HandleFunc("DELETE /api/debug-pods/{namespace}/{id}", wrap((*DebugService).delete))
	mux.HandleFunc("GET /api/debug-pods/{namespace}/{id}/terminal", wrap((*DebugService).terminal))
}
func (d *DebugService) create(w http.ResponseWriter, r *http.Request) {
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		fail(w, 415, "application/json required")
		return
	}
	var input struct {
		ImageID   string `json:"imageId"`
		Namespace string `json:"namespace"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF {
		fail(w, 400, "invalid debug launch request")
		return
	}
	// A debug pod is only useful through exec, so launching requires both.
	if !d.app.authorize(w, r, input.Namespace, permCreateJobs, permExecPods) {
		return
	}
	for _, im := range d.config.Images {
		if im.ID == input.ImageID {
			id, err := randomToken()
			if err != nil {
				fail(w, 500, "cannot generate workload ID")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			j, err := d.app.Client.BatchV1().Jobs(input.Namespace).Create(ctx, d.job(r, id[:24], input.Namespace, im), metav1.CreateOptions{})
			if err != nil {
				fail(w, 502, "debug workload could not be created; check namespace quota and admission rules")
				return
			}
			respond(w, 201, debugView(j, nil))
			return
		}
	}
	fail(w, 400, "unknown debug image ID")
}

func debugView(j *batch.Job, pods []core.Pod) DebugPod {
	v := DebugPod{ID: j.Name, Namespace: j.Namespace, ImageID: j.Annotations[debugImageID], Created: j.CreationTimestamp, Started: j.Status.StartTime, State: "waiting"}
	for _, c := range j.Spec.Template.Spec.Containers {
		if c.Name == "debug" {
			v.Image = c.Image
		}
	}
	if j.Status.StartTime != nil && j.Spec.ActiveDeadlineSeconds != nil {
		expiry := j.Status.StartTime.Add(time.Duration(*j.Spec.ActiveDeadlineSeconds) * time.Second)
		v.ExpiresAt = &expiry
	}
	// Admission/controller transitions can briefly leave multiple Pod objects.
	// Describe and exec into only the newest Pod belonging to this exact Job.
	var latest *core.Pod
	for i := range pods {
		p := &pods[i]
		if debugPodBelongs(j, p) && (latest == nil || p.CreationTimestamp.After(latest.CreationTimestamp.Time)) {
			latest = p
		}
	}
	if latest != nil {
		p := latest
		v.Pod = p.Name
		v.Message = p.Status.Reason
		if p.DeletionTimestamp != nil {
			v.State = "terminating"
		} else {
			for _, s := range p.Status.ContainerStatuses {
				if s.Name == "debug" {
					if s.State.Running != nil {
						v.State = "running"
						v.Terminal = true
					}
					if s.State.Waiting != nil {
						v.Message = s.State.Waiting.Reason
					}
					if s.State.Terminated != nil {
						v.State = "completed"
						if s.State.Terminated.ExitCode != 0 {
							v.State = "failed"
						}
						v.Message = s.State.Terminated.Reason
					}
				}
			}
		}
	}
	for _, c := range j.Status.Conditions {
		if c.Status == core.ConditionTrue {
			switch c.Type {
			case batch.JobComplete:
				v.State = "completed"
				v.Terminal = false
			case batch.JobFailed, batch.JobFailureTarget:
				v.State = "failed"
				v.Terminal = false
				v.Message = c.Reason
				if c.Reason == "DeadlineExceeded" {
					v.State = "expired"
				}
			}
		}
	}
	if j.DeletionTimestamp != nil {
		v.State = "terminating"
		v.Terminal = false
	}
	if v.ExpiresAt != nil && !time.Now().Before(*v.ExpiresAt) {
		v.Terminal = false
	}
	return v
}
func debugPodBelongs(j *batch.Job, p *core.Pod) bool {
	if j.UID == "" || p.Labels[debugKind] != "debug" || p.Labels[debugInstallation] != j.Labels[debugInstallation] || p.Annotations[debugOwner] != j.Annotations[debugOwner] {
		return false
	}
	for _, ref := range p.OwnerReferences {
		if ref.UID == j.UID && ref.Kind == "Job" && ref.APIVersion == "batch/v1" && ref.Name == j.Name && ref.Controller != nil && *ref.Controller {
			return true
		}
	}
	return false
}

// Each index belongs to one worker. Both phases share capacity across requests.
func (d *DebugService) parallelNamespaces(ctx context.Context, names []string, work func(int, string)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(len(names), debugInventoryConcurrency) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(names) {
					return
				}
				select {
				case d.inventorySlots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				if ctx.Err() == nil {
					work(i, names[i])
				}
				<-d.inventorySlots
			}
		}()
	}
	wg.Wait()
}

func (d *DebugService) inventoryNamespaces(r *http.Request) ([]string, error) {
	names := d.app.requestNamespaces(r)
	s, _ := r.Context().Value(accessContextKey{}).(loginSession)
	if s.Provider != "openshift" {
		return names, nil
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	r = r.WithContext(ctx)
	allowed := make([]bool, len(names))
	review := subjectAccessReview(d.inventoryClient.AuthorizationV1().SubjectAccessReviews())
	d.parallelNamespaces(ctx, names, func(i int, ns string) {
		_, ok, err := d.app.reviewAccessWith(r, review, ns, permListJobs)
		if err != nil {
			cancel()
			return
		}
		allowed[i] = ok
	})
	// No resource reads until every permission decision has succeeded.
	if ctx.Err() != nil {
		return nil, errAccessUnavailable
	}
	result := names[:0]
	for i, ns := range names {
		if allowed[i] {
			result = append(result, ns)
		}
	}
	return result, nil
}

func (d *DebugService) inventory(w http.ResponseWriter, r *http.Request) {
	namespaces, err := d.inventoryNamespaces(r)
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	type namespaceResult struct {
		items   []DebugPod
		failure string
	}
	results := make([]namespaceResult, len(namespaces))
	for i := range results {
		results[i].failure = "Debug-Jobs konnten nicht geladen werden."
	}
	d.parallelNamespaces(ctx, namespaces, func(i int, ns string) {
		result := &results[i]
		result.failure = ""
		jobs, err := d.inventoryClient.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{LabelSelector: d.selector()})
		if err != nil {
			result.failure = "Debug-Jobs konnten nicht geladen werden."
			return
		}
		owned := []batch.Job{}
		for _, j := range jobs.Items {
			if d.owned(r, &j) {
				owned = append(owned, j)
			}
		}
		if len(owned) == 0 {
			return
		}
		pods, err := d.inventoryClient.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: d.selector()})
		var ps []core.Pod
		if err != nil {
			result.failure = "Pod-Status konnte nicht geladen werden."
		} else {
			ps = pods.Items
		}
		for i := range owned {
			result.items = append(result.items, debugView(&owned[i], ps))
		}
	})
	items := []DebugPod{}
	failures := map[string]string{}
	for i, result := range results {
		items = append(items, result.items...)
		if result.failure != "" {
			failures[namespaces[i]] = result.failure
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Created.After(items[j].Created.Time) })
	respond(w, 200, map[string]any{"items": items, "errors": failures})
}

var errDebugMissing = errors.New("debug workload not found")

// lookup returns the caller's own workload. Missing permissions look like a
// missing workload so that other users' resources are not disclosed.
func (d *DebugService) lookup(r *http.Request, permissions ...accessPermission) (*batch.Job, error) {
	ns, id := r.PathValue("namespace"), r.PathValue("id")
	if !strings.HasPrefix(id, "kk-debug-") {
		return nil, errDebugMissing
	}
	if allowed, err := d.app.permitted(r, ns, permissions...); err != nil {
		return nil, err
	} else if !allowed {
		return nil, errDebugMissing
	}
	j, err := d.app.Client.BatchV1().Jobs(ns).Get(r.Context(), id, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, errDebugMissing
	}
	if err != nil {
		return nil, err
	}
	if !d.owned(r, j) {
		return nil, errDebugMissing
	}
	return j, nil
}
func debugLookupError(w http.ResponseWriter, err error) {
	if errors.Is(err, errDebugMissing) {
		fail(w, 404, "debug workload not found")
	} else if errors.Is(err, errAccessUnavailable) {
		fail(w, 503, errAccessUnavailable.Error())
	} else {
		fail(w, 502, "debug workload could not be read")
	}
}
func (d *DebugService) delete(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	j, err := d.lookup(r, permDeleteJobs)
	if err != nil {
		// Return the same missing-resource response for unknown and inaccessible IDs.
		debugLookupError(w, err)
		return
	}
	policy := metav1.DeletePropagationForeground
	err = d.app.Client.BatchV1().Jobs(j.Namespace).Delete(ctx, j.Name, metav1.DeleteOptions{PropagationPolicy: &policy, Preconditions: &metav1.Preconditions{UID: &j.UID}})
	if err != nil && !apierrors.IsNotFound(err) {
		fail(w, 502, "debug workload could not be deleted")
		return
	}
	d.cancelStreams(j.UID)
	w.WriteHeader(http.StatusAccepted)
}

func (d *DebugService) runningPod(r *http.Request, j *batch.Job) (*core.Pod, error) {
	if j.DeletionTimestamp != nil {
		return nil, fmt.Errorf("debug container is terminating")
	}
	pods, err := d.app.Client.CoreV1().Pods(j.Namespace).List(r.Context(), metav1.ListOptions{LabelSelector: d.selector()})
	if err != nil {
		return nil, err
	}
	view := debugView(j, pods.Items)
	if !view.Terminal {
		return nil, errors.New("debug container is not running")
	}
	for i := range pods.Items {
		p := &pods.Items[i]
		if p.Name == view.Pod && debugPodBelongs(j, p) && p.DeletionTimestamp == nil {
			for _, s := range p.Status.ContainerStatuses {
				if s.Name == "debug" && s.State.Running != nil {
					return p, nil
				}
			}
		}
	}
	return nil, errors.New("debug container is not running")
}
