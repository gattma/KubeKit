package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"
)

func pod(name string, ls map[string]string) core.Pod {
	return core.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: ls}, Spec: core.PodSpec{Containers: []core.Container{{Name: "web", Ports: []core.ContainerPort{{Name: "https", ContainerPort: 443, Protocol: core.ProtocolTCP}}}}}}
}
func snapshot(name string) namespaceSnapshot {
	return namespaceSnapshot{name: name, labels: map[string]string{"kubernetes.io/metadata.name": name, "team": name}, pods: []core.Pod{pod(name+"-pod", map[string]string{"app": "web"})}}
}
func ingress(name string, peers []networking.NetworkPolicyPeer, ports []networking.NetworkPolicyPort) networking.NetworkPolicy {
	return networking.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: name}, Spec: networking.NetworkPolicySpec{PodSelector: metav1.LabelSelector{}, PolicyTypes: []networking.PolicyType{networking.PolicyTypeIngress}, Ingress: []networking.NetworkPolicyIngressRule{{From: peers, Ports: ports}}}}
}
func egress(name string, peers []networking.NetworkPolicyPeer, ports []networking.NetworkPolicyPort) networking.NetworkPolicy {
	p := ingress(name, nil, nil)
	p.Spec.PolicyTypes = []networking.PolicyType{networking.PolicyTypeEgress}
	p.Spec.Ingress = nil
	p.Spec.Egress = []networking.NetworkPolicyEgressRule{{To: peers, Ports: ports}}
	return p
}
func selector(key, value string) *metav1.LabelSelector {
	return &metav1.LabelSelector{MatchLabels: map[string]string{key: value}}
}
func TestTopologySemantics(t *testing.T) {
	numeric := intstr.FromInt32(443)
	named := intstr.FromString("https")
	wrongNamed := intstr.FromString("missing")
	udp := core.ProtocolUDP
	sourcePeer := []networking.NetworkPolicyPeer{{NamespaceSelector: selector("team", "a")}}
	targetPeer := []networking.NetworkPolicyPeer{{NamespaceSelector: selector("team", "b")}}
	denyIn := ingress("deny-in", nil, nil)
	denyIn.Spec.Ingress = nil
	denyOut := egress("deny-out", nil, nil)
	denyOut.Spec.Egress = nil
	rangeStart := intstr.FromInt32(440)
	cases := []struct {
		name     string
		setup    func(*namespaceSnapshot, *namespaceSnapshot)
		protocol core.Protocol
		port     int32
		want     string
	}{
		{"no policies", nil, core.ProtocolTCP, 443, "allowed"},
		{"default deny ingress", func(a, b *namespaceSnapshot) { b.policies = []networking.NetworkPolicy{denyIn} }, core.ProtocolTCP, 443, "blocked"},
		{"default deny egress", func(a, b *namespaceSnapshot) { a.policies = []networking.NetworkPolicy{denyOut} }, core.ProtocolTCP, 443, "blocked"},
		{"both directions", func(a, b *namespaceSnapshot) {
			a.policies = []networking.NetworkPolicy{egress("out", targetPeer, nil)}
			b.policies = []networking.NetworkPolicy{ingress("in", sourcePeer, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
		{"ingress alone cannot override egress", func(a, b *namespaceSnapshot) {
			a.policies = []networking.NetworkPolicy{denyOut}
			b.policies = []networking.NetworkPolicy{ingress("in", sourcePeer, nil)}
		}, core.ProtocolTCP, 443, "blocked"},
		{"additive policies", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{denyIn, ingress("allow", nil, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
		{"nonselecting policy", func(a, b *namespaceSnapshot) {
			p := denyIn
			p.Spec.PodSelector = *selector("app", "other")
			b.policies = []networking.NetworkPolicy{p}
		}, core.ProtocolTCP, 443, "allowed"},
		{"AND namespace and pod selector", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", []networking.NetworkPolicyPeer{{NamespaceSelector: selector("team", "a"), PodSelector: selector("app", "other")}}, nil)}
		}, core.ProtocolTCP, 443, "blocked"},
		{"OR peers", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", []networking.NetworkPolicyPeer{{NamespaceSelector: selector("team", "wrong")}, {NamespaceSelector: selector("team", "a"), PodSelector: selector("app", "web")}}, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
		{"pod selector alone stays local", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", []networking.NetworkPolicyPeer{{PodSelector: selector("app", "web")}}, nil)}
		}, core.ProtocolTCP, 443, "blocked"},
		{"empty namespace selector spans namespaces", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", []networking.NetworkPolicyPeer{{NamespaceSelector: &metav1.LabelSelector{}, PodSelector: selector("app", "web")}}, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
		{"empty peer spans namespaces", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", []networking.NetworkPolicyPeer{{}}, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
		{"numeric port", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &numeric}})}
		}, core.ProtocolTCP, 443, "allowed"},
		{"wrong port", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &numeric}})}
		}, core.ProtocolTCP, 80, "blocked"},
		{"default TCP", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &numeric}})}
		}, core.ProtocolUDP, 443, "blocked"},
		{"explicit UDP", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Protocol: &udp}})}
		}, core.ProtocolUDP, 53, "allowed"},
		{"named ingress port", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &named}})}
		}, core.ProtocolTCP, 443, "allowed"},
		{"named egress port resolves destination", func(a, b *namespaceSnapshot) {
			a.pods[0].Spec.Containers[0].Ports = nil
			a.policies = []networking.NetworkPolicy{egress("out", nil, []networking.NetworkPolicyPort{{Port: &named}})}
		}, core.ProtocolTCP, 443, "allowed"},
		{"undefined named port", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &wrongNamed}})}
		}, core.ProtocolTCP, 443, "blocked"},
		{"port range", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &rangeStart, EndPort: ptr(int32(450))}})}
		}, core.ProtocolTCP, 443, "allowed"},
		{"outside port range", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("in", nil, []networking.NetworkPolicyPort{{Port: &rangeStart, EndPort: ptr(int32(450))}})}
		}, core.ProtocolTCP, 451, "blocked"},
		{"ipblock unknown", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("ip", []networking.NetworkPolicyPeer{{IPBlock: &networking.IPBlock{CIDR: "0.0.0.0/0"}}}, nil)}
		}, core.ProtocolTCP, 443, "unknown"},
		{"irrelevant ipblock port", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("ip", []networking.NetworkPolicyPeer{{IPBlock: &networking.IPBlock{CIDR: "0.0.0.0/0"}}}, []networking.NetworkPolicyPort{{Port: &numeric}})}
		}, core.ProtocolTCP, 80, "blocked"},
		{"definite allow overrides uncertain alternative", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("ip", []networking.NetworkPolicyPeer{{IPBlock: &networking.IPBlock{CIDR: "0.0.0.0/0"}}}, nil), ingress("allow", nil, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
		{"definite deny gates uncertain direction", func(a, b *namespaceSnapshot) {
			a.policies = []networking.NetworkPolicy{denyOut}
			b.policies = []networking.NetworkPolicy{ingress("ip", []networking.NetworkPolicyPeer{{IPBlock: &networking.IPBlock{CIDR: "0.0.0.0/0"}}}, nil)}
		}, core.ProtocolTCP, 443, "blocked"},
		{"host network", func(a, b *namespaceSnapshot) { a.pods[0].Spec.HostNetwork = true }, core.ProtocolTCP, 443, "unknown"},
		{"missing read permission", func(a, b *namespaceSnapshot) { b.errors = []string{"Forbidden"} }, core.ProtocolTCP, 443, "unknown"},
		{"empty namespace", func(a, b *namespaceSnapshot) { b.pods = nil }, core.ProtocolTCP, 443, "empty"},
		{"partial pod population", func(a, b *namespaceSnapshot) {
			b.pods = append(b.pods, pod("database", map[string]string{"app": "db"}))
			p := denyIn
			p.Spec.PodSelector = *selector("app", "db")
			b.policies = []networking.NetworkPolicy{p}
		}, core.ProtocolTCP, 443, "partial"},
		{"unknown pod population", func(a, b *namespaceSnapshot) {
			b.pods = append(b.pods, pod("host", nil))
			b.pods[1].Spec.HostNetwork = true
		}, core.ProtocolTCP, 443, "unknown"},
		{"match expressions", func(a, b *namespaceSnapshot) {
			b.policies = []networking.NetworkPolicy{ingress("expr", []networking.NetworkPolicyPeer{{NamespaceSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{{Key: "team", Operator: metav1.LabelSelectorOpIn, Values: []string{"a"}}}}}}, nil)}
		}, core.ProtocolTCP, 443, "allowed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, b := snapshot("a"), snapshot("b")
			if tc.setup != nil {
				tc.setup(&a, &b)
			}
			got := evaluateConnection(a, b, tc.protocol, tc.port)
			if got.Status != tc.want {
				t.Fatalf("want %s got %+v", tc.want, got)
			}
			if len(got.Pairs) > 0 && len(got.Pairs[0].Ingress.Reasons) == 0 {
				t.Fatal("missing explanation")
			}
			compareTopologySummary(t, a, b, tc.protocol, tc.port)
		})
	}
}

func compareTopologySummary(t *testing.T, a, b namespaceSnapshot, protocol core.Protocol, port int32) {
	t.Helper()
	for _, direction := range [][2]namespaceSnapshot{{a, b}, {b, a}} {
		src, dst := direction[0], direction[1]
		full := evaluateConnection(src, dst, protocol, port)
		summary := evaluatePreparedConnection(context.Background(),
			prepareTopologyNamespace(src, protocol, port, false),
			prepareTopologyNamespace(dst, protocol, port, false), protocol, port, false)
		if summary.connectionSummary != full.connectionSummary || summary.Pairs != nil {
			t.Fatalf("unexpected summary %+v, full counts %+v", summary, full.connectionSummary)
		}
	}
}

func evaluateConnection(src, dst namespaceSnapshot, protocol core.Protocol, port int32) namespaceConnection {
	return evaluatePreparedConnection(context.Background(),
		prepareTopologyNamespace(src, protocol, port, true),
		prepareTopologyNamespace(dst, protocol, port, true),
		protocol, port, true)
}

func TestTopologySummaryGroupsNamedPortsAndHostNetwork(t *testing.T) {
	a, b := snapshot("a"), snapshot("b")
	a.pods = append(a.pods, pod("replica", a.pods[0].Labels))
	b.pods = append(b.pods, pod("replica", b.pods[0].Labels), pod("other-port", b.pods[0].Labels))
	b.pods[2].Spec.Containers[0].Ports[0].ContainerPort = 445
	b.policies = []networking.NetworkPolicy{ingress("named", nil, []networking.NetworkPolicyPort{{Port: ptr(intstr.FromString("https"))}})}
	prepared := prepareTopologyNamespace(b, core.ProtocolTCP, 443, false)
	if len(prepared.groups) != 2 || prepared.groups[0].weight != 2 {
		t.Fatalf("unexpected groups %+v", prepared.groups)
	}
	full := evaluateConnection(a, b, core.ProtocolTCP, 443)
	if full.Status != "partial" || full.Allowed != 4 || full.Blocked != 2 {
		t.Fatalf("unexpected pod-pair counts %+v", full.connectionSummary)
	}
	compareTopologySummary(t, a, b, core.ProtocolTCP, 443)
	b.pods[2].Spec.HostNetwork = true
	full = evaluateConnection(a, b, core.ProtocolTCP, 443)
	if full.Status != "unknown" || full.Allowed != 4 || full.Unknown != 2 {
		t.Fatalf("unexpected host network verdict %+v", full.connectionSummary)
	}
	compareTopologySummary(t, a, b, core.ProtocolTCP, 443)
}
func TestPolicyTypeDefaults(t *testing.T) {
	p := networking.NetworkPolicy{}
	if !policyApplies(p, false) || policyApplies(p, true) {
		t.Fatal("default ingress-only isolation")
	}
	p.Spec.Egress = []networking.NetworkPolicyEgressRule{{}}
	if !policyApplies(p, false) || !policyApplies(p, true) {
		t.Fatal("default ingress plus egress isolation")
	}
	p.Spec.PolicyTypes = []networking.PolicyType{networking.PolicyTypeEgress}
	if policyApplies(p, false) || !policyApplies(p, true) {
		t.Fatal("explicit egress only")
	}
}
func TestTopologyAPI(t *testing.T) {
	a := testApp(t)
	objects := []runtime.Object{}
	for _, name := range a.Namespaces {
		objects = append(objects, &core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: map[string]string{"team": name}}})
		running := pod("web", nil)
		running.Namespace = name
		objects = append(objects, &running)
		finished := pod("done", nil)
		finished.Namespace = name
		finished.Status.Phase = core.PodSucceeded
		objects = append(objects, &finished)
		deleting := pod("deleting", nil)
		deleting.Namespace = name
		deleting.DeletionTimestamp = ptr(metav1.Now())
		objects = append(objects, &deleting)
	}
	client := fake.NewSimpleClientset(objects...)
	a.Client = client
	result := a.loadTopology(context.Background(), a.Namespaces, core.ProtocolTCP, 443)
	if len(result.Connections) != 2 || result.Namespaces[0].PodCount != 1 || result.Connections[0].Status != "allowed" {
		t.Fatalf("%+v", result)
	}
	for _, action := range client.Actions() {
		if action.GetResource().Resource == "namespaces" && action.GetVerb() != "get" {
			t.Fatal("cluster-wide namespace list")
		}
		if action.GetNamespace() != "" && !a.allowed(action.GetNamespace()) {
			t.Fatal("outside allowlist", action)
		}
	}
	h := a.Handler(t.TempDir())
	for _, tc := range []struct {
		query  string
		status int
	}{{"", 200}, {"?port=0", 400}, {"?port=65536", 400}, {"?port=no", 400}, {"?protocol=ICMP", 400}, {"?protocol=SCTP&port=80", 200}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/network-policy-topology"+tc.query, nil))
		if w.Code != tc.status {
			t.Fatal(tc.query, w.Code, w.Body.String())
		}
	}
	client.PrependReactor("list", "networkpolicies", func(action clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "networking.k8s.io", Resource: "networkpolicies"}, "", fmt.Errorf("denied"))
	})
	result = a.loadTopology(context.Background(), a.Namespaces, core.ProtocolTCP, 443)
	if result.Connections[0].Status != "unknown" || len(result.Namespaces[0].Errors) != 1 {
		t.Fatal(result)
	}
}
func TestTopologyDirectionAndCounts(t *testing.T) {
	a, b := snapshot("a"), snapshot("b")
	p := ingress("deny", nil, nil)
	p.Spec.Ingress = nil
	b.policies = []networking.NetworkPolicy{p}
	forward := evaluateConnection(a, b, core.ProtocolTCP, 443)
	reverse := evaluateConnection(b, a, core.ProtocolTCP, 443)
	if forward.Blocked != 1 || reverse.Allowed != 1 || reflect.DeepEqual(forward, reverse) {
		t.Fatal(forward, reverse)
	}
}

func TestTopologySummaryAPI(t *testing.T) {
	a := testApp(t)
	client := fake.NewSimpleClientset(
		&core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-a"}},
		&core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "team-b"}},
	)
	a.Client = client
	h := a.Handler(t.TempDir())
	for _, tc := range []struct {
		query, namespace, direction string
		code                        int
	}{
		{"", "team-a", "outgoing", 200},
		{"&namespace=team-b&direction=incoming&protocol=udp&port=53", "team-b", "incoming", 200},
		{"&namespace=outsider", "", "", 404},
		{"&direction=sideways", "", "", 400},
		{"&protocol=icmp", "", "", 400},
		{"&port=99999", "", "", 400},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/network-policy-topology?view=summary"+tc.query, nil))
		if w.Code != tc.code {
			t.Fatal(tc.query, w.Code, w.Body.String())
		}
		if w.Code != 200 {
			continue
		}
		var summary topologySummary
		if err := json.Unmarshal(w.Body.Bytes(), &summary); err != nil {
			t.Fatal(err)
		}
		if summary.Namespace != tc.namespace || summary.Direction != tc.direction || len(summary.Connections) != 1 ||
			summary.Connections[0].Source != "team-a" || summary.Connections[0].Target != "team-b" ||
			strings.Contains(w.Body.String(), `"pairs"`) {
			t.Fatal(w.Body.String())
		}
		if tc.direction == "incoming" && (summary.Protocol != core.ProtocolUDP || summary.Port != 53) {
			t.Fatal("wrong protocol or port", summary)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/network-policy-topology", nil))
	if strings.Count(w.Body.String(), `"pairs":[]`) != 2 {
		t.Fatal("legacy response changed", w.Body.String())
	}
}

func TestTopologySummaryOmitsUnauthorizedNamespaces(t *testing.T) {
	a := testApp(t)
	a.Namespaces = append(a.Namespaces, "hidden")
	a.review = func(_ context.Context, _ loginSession, namespace string, _ accessPermission) (bool, error) {
		return namespace == "team-b", nil
	}
	req := httptest.NewRequest("GET", "/api/network-policy-topology?view=summary", nil)
	session := loginSession{Username: "user", Provider: "openshift", projects: []string{"team-a", "team-b"}}
	req = req.WithContext(context.WithValue(req.Context(), accessContextKey{}, session))
	h := a.Handler(t.TempDir())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"namespace":"team-b"`) ||
		strings.Contains(w.Body.String(), "team-a") || strings.Contains(w.Body.String(), "hidden") {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, action := range a.Client.(*fake.Clientset).Actions() {
		if action.GetNamespace() != "" && action.GetNamespace() != "team-b" {
			t.Fatal("accessed hidden namespace", action)
		}
		if get, ok := action.(clienttesting.GetAction); ok && get.GetName() != "team-b" {
			t.Fatal("read hidden labels", action)
		}
	}
	a.accessCache = newAccessCache()
	a.review = func(context.Context, loginSession, string, accessPermission) (bool, error) {
		return false, errors.New("private review error")
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 503 || !strings.Contains(w.Body.String(), errAccessUnavailable.Error()) ||
		strings.Contains(w.Body.String(), "team-") || strings.Contains(w.Body.String(), "private review") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestTopologySummaryBoundsClusterWork(t *testing.T) {
	a := testApp(t)
	for i := range topologyConcurrency * 2 {
		a.Namespaces = append(a.Namespaces, fmt.Sprintf("ns-%02d", i))
	}
	started := make(chan struct{}, len(a.Namespaces)*2)
	stopped := make(chan struct{}, len(a.Namespaces)*2)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		stopped <- struct{}{}
	}))
	defer server.Close()
	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL, QPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	a.Client = client
	h := a.Handler(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	completed := make(chan struct{}, 2)
	for range 2 {
		go func() {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/network-policy-topology?view=summary", nil).WithContext(ctx))
			completed <- struct{}{}
		}()
	}
	deadline := time.After(3 * time.Second)
	for range topologyConcurrency {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("expected concurrent namespace requests")
		}
	}
	select {
	case <-started:
		t.Fatal("concurrent graph requests exceeded the shared limit")
	case <-time.After(30 * time.Millisecond):
	}
	cancel()
	for range 2 {
		select {
		case <-completed:
		case <-deadline:
			t.Fatal("request did not return on cancellation")
		}
	}
	for range topologyConcurrency {
		select {
		case <-stopped:
		case <-deadline:
			t.Fatal("cluster request did not cancel")
		}
	}
	if len(started) != 0 {
		t.Fatal("queued namespace requests ran after cancellation")
	}
}

func TestTopologyDetailRechecksAccess(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	a.accessCache.now = func() time.Time { return now }
	objects := []runtime.Object{}
	for _, ns := range a.Namespaces {
		p := pod(ns+"-web", nil)
		p.Namespace = ns
		objects = append(objects, &core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, &p)
	}
	client := fake.NewSimpleClientset(objects...)
	a.Client = client
	a.review = allowAllAccess
	h := a.Handler(t.TempDir())
	session := loginSession{Username: "user", Provider: "openshift", projects: []string{"team-a", "team-b"}}
	request := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/network-policy-topology"+query, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), accessContextKey{}, session)))
		return w
	}
	if w := request("?view=summary"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	const detail = "/details?source=team-a&target=team-b"
	w := request(detail)
	var result topologyDetail
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || result.ObservedAt.IsZero() || len(result.Pairs) != 1 ||
		result.Pairs[0].Source != "team-a-web" || len(result.Pairs[0].Ingress.Reasons) == 0 || len(result.Pairs[0].Egress.Reasons) == 0 {
		t.Fatal(w.Code, w.Body.String())
	}
	client.ClearActions()
	now = now.Add(authorizationLifetime)
	a.review = func(_ context.Context, _ loginSession, namespace string, _ accessPermission) (bool, error) {
		return namespace != "team-b", nil
	}
	for _, path := range []string{detail, "/details?source=team-a&target=outside"} {
		w = request(path)
		if w.Code != 404 || strings.Contains(w.Body.String(), "-web") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	now = now.Add(authorizationLifetime)
	a.review = func(context.Context, loginSession, string, accessPermission) (bool, error) {
		return false, errors.New("private error")
	}
	w = request(detail)
	if w.Code != 503 || strings.Contains(w.Body.String(), "private error") || len(client.Actions()) != 0 {
		t.Fatal(w.Code, w.Body.String(), client.Actions())
	}
}
