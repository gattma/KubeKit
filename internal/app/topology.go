package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/util/flowcontrol"
)

type topologyNamespace struct {
	Name     string   `json:"name"`
	PodCount int      `json:"podCount"`
	Errors   []string `json:"errors"`
}
type policyDecision struct {
	Status  string   `json:"status"`
	Reasons []string `json:"reasons"`
}
type podConnection struct {
	Source  string         `json:"source"`
	Target  string         `json:"target"`
	Status  string         `json:"status"`
	Egress  policyDecision `json:"egress"`
	Ingress policyDecision `json:"ingress"`
}
type connectionSummary struct {
	Source  string `json:"source"`
	Target  string `json:"target"`
	Status  string `json:"status"`
	Allowed int    `json:"allowed"`
	Blocked int    `json:"blocked"`
	Unknown int    `json:"unknown"`
}
type namespaceConnection struct {
	connectionSummary
	Pairs []podConnection `json:"pairs"`
}
type topology struct {
	ObservedAt  time.Time             `json:"observedAt"`
	Protocol    core.Protocol         `json:"protocol"`
	Port        int32                 `json:"port"`
	Namespaces  []topologyNamespace   `json:"namespaces"`
	Connections []namespaceConnection `json:"connections"`
}
type namespaceSnapshot struct {
	name     string
	labels   map[string]string
	pods     []core.Pod
	policies []networking.NetworkPolicy
	errors   []string
}

// loadTopology collects only the given, already authorized namespaces.
func (a *App) loadTopology(ctx context.Context, namespaces []string, protocol core.Protocol, port int32) topology {
	snapshots := make([]namespaceSnapshot, len(namespaces))
	var wg sync.WaitGroup
	// Bound concurrent API work even with a long namespace allowlist.
	slots := make(chan struct{}, 4)
	for index, name := range namespaces {
		wg.Add(1)
		go func(index int, name string) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			snapshots[index] = readTopologyNamespace(ctx, a.Client, name)
		}(index, name)
	}
	wg.Wait()
	result := topology{ObservedAt: time.Now().UTC(), Protocol: protocol, Port: port, Namespaces: []topologyNamespace{}, Connections: []namespaceConnection{}}
	prepared := make([]preparedTopologyNamespace, len(snapshots))
	for i, s := range snapshots {
		result.Namespaces = append(result.Namespaces, topologyNamespace{s.name, len(s.pods), s.errors})
		prepared[i] = prepareTopologyNamespace(s, protocol, port, true)
	}
	for _, s := range prepared {
		for _, d := range prepared {
			if ctx.Err() != nil {
				return result
			}
			if s.name != d.name {
				result.Connections = append(result.Connections, evaluatePreparedConnection(ctx, s, d, protocol, port, true))
			}
		}
	}
	return result
}
func topologyPodActive(p core.Pod) bool {
	return p.DeletionTimestamp == nil && p.Status.Phase != core.PodSucceeded && p.Status.Phase != core.PodFailed
}

func readTopologyNamespace(ctx context.Context, client kubernetes.Interface, name string) namespaceSnapshot {
	s := namespaceSnapshot{name: name, errors: []string{}}
	n, err := client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		s.errors = append(s.errors, "Namespace-Labels: "+err.Error())
	} else {
		s.labels = n.Labels
	}
	if ctx.Err() != nil {
		return s
	}
	pods, err := client.CoreV1().Pods(name).List(ctx, metav1.ListOptions{})
	if err != nil {
		s.errors = append(s.errors, "Pods: "+err.Error())
	} else {
		for _, p := range pods.Items {
			if topologyPodActive(p) {
				s.pods = append(s.pods, p)
			}
		}
	}
	if ctx.Err() != nil {
		return s
	}
	policies, err := client.NetworkingV1().NetworkPolicies(name).List(ctx, metav1.ListOptions{})
	if err != nil {
		s.errors = append(s.errors, "NetworkPolicies: "+err.Error())
	} else {
		s.policies = policies.Items
	}
	sort.Slice(s.pods, func(i, j int) bool { return s.pods[i].Name < s.pods[j].Name })
	sort.Slice(s.policies, func(i, j int) bool { return s.policies[i].Name < s.policies[j].Name })
	return s
}

func topologyQuery(r *http.Request) (core.Protocol, int32, error) {
	protocol := core.Protocol(strings.ToUpper(r.URL.Query().Get("protocol")))
	if protocol == "" {
		protocol = core.ProtocolTCP
	}
	if protocol != core.ProtocolTCP && protocol != core.ProtocolUDP && protocol != core.ProtocolSCTP {
		return "", 0, errors.New("protocol must be TCP, UDP or SCTP")
	}
	port := int64(443)
	if value := r.URL.Query().Get("port"); value != "" {
		var err error
		port, err = strconv.ParseInt(value, 10, 32)
		if err != nil || port < 1 || port > 65535 {
			return "", 0, errors.New("port must be between 1 and 65535")
		}
	}
	return protocol, int32(port), nil
}

func (a *App) topologyHandler(w http.ResponseWriter, r *http.Request) {
	protocol, port, err := topologyQuery(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if r.URL.Query().Get("view") == "summary" {
		a.topologySummaryHandler(w, r, protocol, port)
		return
	}
	namespaces, err := a.authorizedNamespaces(r, permListPods, permListNetworkPolicies)
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result := a.loadTopology(ctx, namespaces, protocol, port)
	if r.Context().Err() != nil {
		return
	}
	if ctx.Err() != nil {
		fail(w, http.StatusGatewayTimeout, fmt.Sprintf("topology snapshot: %v", ctx.Err()))
		return
	}
	respond(w, 200, result)
}

const topologyConcurrency = 8
const topologyRequestTimeout = 20 * time.Second

var topologyPermissions = []accessPermission{permListPods, permListNetworkPolicies}

type topologySummary struct {
	ObservedAt  time.Time           `json:"observedAt"`
	Protocol    core.Protocol       `json:"protocol"`
	Port        int32               `json:"port"`
	Namespace   string              `json:"namespace"`
	Direction   string              `json:"direction"`
	Namespaces  []topologyNamespace `json:"namespaces"`
	Connections []connectionSummary `json:"connections"`
}

func (a *App) ConfigureTopology(cfg *rest.Config) error {
	cfg = rest.CopyConfig(cfg)
	// Share a bounded rate across reads and reviews for overlapping graph requests.
	cfg.RateLimiter = flowcontrol.NewTokenBucketRateLimiter(40, topologyConcurrency)
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	a.topologyClient = client
	a.topologyReview = subjectAccessReview(client.AuthorizationV1().SubjectAccessReviews())
	return nil
}

func (a *App) topologyReader() kubernetes.Interface {
	if a.topologyClient != nil {
		return a.topologyClient
	}
	return a.Client
}

func (a *App) topologySummaryHandler(w http.ResponseWriter, r *http.Request, protocol core.Protocol, port int32) {
	direction := r.URL.Query().Get("direction")
	if direction == "" {
		direction = "outgoing"
	}
	if direction != "outgoing" && direction != "incoming" {
		fail(w, 400, "direction must be outgoing or incoming")
		return
	}
	focus := r.URL.Query().Get("namespace")
	namespaces := a.requestNamespaces(r)
	if focus != "" && !slices.Contains(namespaces, focus) {
		fail(w, 404, "namespace not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), topologyRequestTimeout)
	defer cancel()
	snapshots, err := a.topologySnapshots(r.WithContext(ctx), namespaces, true)
	if topologyFailed(w, r, err) {
		return
	}

	result := topologySummary{
		ObservedAt: time.Now().UTC(), Protocol: protocol, Port: port, Direction: direction,
		Namespaces: []topologyNamespace{}, Connections: []connectionSummary{},
	}
	for _, snapshot := range snapshots {
		result.Namespaces = append(result.Namespaces, topologyNamespace{snapshot.name, len(snapshot.pods), snapshot.errors})
	}
	if len(snapshots) > 0 && focus == "" {
		focus = snapshots[0].name
	}
	result.Namespace = focus
	if focus != "" {
		focalIndex := slices.IndexFunc(snapshots, func(s namespaceSnapshot) bool { return s.name == focus })
		if focalIndex == -1 {
			fail(w, 404, "namespace not found")
			return
		}
		focal := prepareTopologyNamespace(snapshots[focalIndex], protocol, port, false)
		for i, snapshot := range snapshots {
			if ctx.Err() != nil {
				break
			}
			if i == focalIndex {
				continue
			}
			peer := prepareTopologyNamespace(snapshot, protocol, port, false)
			source, target := focal, peer
			if direction == "incoming" {
				source, target = peer, focal
			}
			edge := evaluatePreparedConnection(ctx, source, target, protocol, port, false)
			result.Connections = append(result.Connections, edge.connectionSummary)
		}
	}
	if !topologyFailed(w, r, ctx.Err()) {
		respond(w, 200, result)
	}
}

func topologyFailed(w http.ResponseWriter, r *http.Request, err error) bool {
	if r.Context().Err() != nil {
		return true
	}
	if err == nil {
		return false
	}
	if errors.Is(err, errAccessUnavailable) {
		fail(w, 503, errAccessUnavailable.Error())
	} else {
		fail(w, http.StatusGatewayTimeout, "topology snapshot timed out")
	}
	return true
}

type topologyDetail struct {
	ObservedAt time.Time `json:"observedAt"`
	namespaceConnection
}

func (a *App) topologyDetailHandler(w http.ResponseWriter, r *http.Request) {
	protocol, port, err := topologyQuery(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	source, target := r.URL.Query().Get("source"), r.URL.Query().Get("target")
	if source == "" || target == "" || source == target {
		fail(w, 400, "source and target must be distinct namespaces")
		return
	}
	visible := a.requestNamespaces(r)
	if !slices.Contains(visible, source) || !slices.Contains(visible, target) {
		fail(w, 404, "connection not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), topologyRequestTimeout)
	defer cancel()
	names := []string{source, target}
	for _, name := range names {
		_, allowed, err := a.reviewAccessWith(r.WithContext(ctx), a.topologyReview, name, topologyPermissions...)
		if topologyFailed(w, r, err) {
			return
		}
		if !allowed {
			fail(w, 404, "connection not found")
			return
		}
	}
	snapshots, err := a.topologySnapshots(r.WithContext(ctx), names, false)
	if topologyFailed(w, r, err) {
		return
	}
	connection := evaluatePreparedConnection(ctx,
		prepareTopologyNamespace(snapshots[0], protocol, port, true),
		prepareTopologyNamespace(snapshots[1], protocol, port, true),
		protocol, port, true)
	if !topologyFailed(w, r, ctx.Err()) {
		respond(w, 200, topologyDetail{time.Now().UTC(), connection})
	}
}

// topologySnapshots bounds both active work across requests and workers per request.
func (a *App) topologySnapshots(r *http.Request, names []string, review bool) ([]namespaceSnapshot, error) {
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	r = r.WithContext(ctx)
	session, _ := ctx.Value(accessContextKey{}).(loginSession)
	review = review && session.Provider == "openshift"
	type snapshotResult struct {
		reviewed bool
		snapshot namespaceSnapshot
	}
	results := make([]snapshotResult, len(names))
	var index atomic.Int64
	var workers sync.WaitGroup
	for range min(len(names), topologyConcurrency) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for ctx.Err() == nil {
				i := int(index.Add(1)) - 1
				if i >= len(names) {
					return
				}
				select {
				case a.topologySlots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				func() {
					defer func() { <-a.topologySlots }()
					if ctx.Err() != nil {
						return
					}
					if review {
						_, allowed, err := a.reviewAccessWith(r, a.topologyReview, names[i], topologyPermissions...)
						if err != nil {
							cancel(errAccessUnavailable)
							return
						}
						results[i].reviewed = true
						if !allowed {
							return
						}
					}
					results[i].snapshot = readTopologyNamespace(ctx, a.topologyReader(), names[i])
				}()
			}
		}()
	}
	workers.Wait()
	snapshots := make([]namespaceSnapshot, 0, len(results))
	for _, result := range results {
		if review && !result.reviewed {
			return nil, errAccessUnavailable
		}
		if result.snapshot.name != "" {
			snapshots = append(snapshots, result.snapshot)
		}
	}
	return snapshots, context.Cause(ctx)
}
