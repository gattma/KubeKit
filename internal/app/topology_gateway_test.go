package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func gatewayFixtures(t *testing.T) []json.RawMessage {
	t.Helper()
	data, err := os.ReadFile("testdata/isovalent-v1/policies.json")
	if err != nil {
		t.Fatal(err)
	}
	var policies []json.RawMessage
	if err := json.Unmarshal(data, &policies); err != nil {
		t.Fatal(err)
	}
	return policies
}

func TestGatewayRouteEvaluation(t *testing.T) {
	fixtures := gatewayFixtures(t)
	snapshot := namespaceSnapshot{labels: map[string]string{"team": "visible"}, pods: []core.Pod{
		pod("first", map[string]string{"app": "client"}), pod("second", map[string]string{"app": "server"}),
	}}
	got := evaluateGatewayPolicies(snapshot, fixtures)
	if got.State != "available" || len(got.Routes) != 2 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if a, b := got.Routes[0], got.Routes[1]; a.Destination != "198.51.100.0/24" || b.Destination != "198.51.100.64/26" ||
		!reflect.DeepEqual(a.Exclusions, []string{"198.51.100.0/26"}) || a.PodCount != 1 || b.PodCount != 1 ||
		!a.Ambiguous || !b.Ambiguous || a.Gateways[0].EgressIP != "192.0.2.1" || a.AZAffinity != "localPriority" ||
		b.Gateways[0].Interface != "eth0" || !reflect.DeepEqual(b.EgressCIDRs, []string{"192.0.2.16/28"}) {
		t.Fatalf("wrong routes: %+v", got.Routes)
	}
	disjoint := slices.Clone(fixtures)
	disjoint[0] = json.RawMessage(strings.Replace(string(disjoint[0]), `"excludedCIDRs": ["198.51.100.0/26"]`, `"excludedCIDRs": ["198.51.100.64/26"]`, 1))
	got = evaluateGatewayPolicies(snapshot, disjoint)
	if len(got.Routes) != 2 || got.Routes[0].Ambiguous || got.Routes[1].Ambiguous {
		t.Fatalf("excluded overlap is not ambiguous: %+v", got)
	}

	// Both halves are excluded and their union takes the route out of the graph.
	fixtures[1] = json.RawMessage(strings.Replace(string(fixtures[1]), `"198.51.100.96/27"`, `"198.51.100.64/27","198.51.100.96/27"`, 1))
	got = evaluateGatewayPolicies(snapshot, fixtures)
	if len(got.Routes) != 1 || got.Routes[0].Ambiguous {
		t.Fatalf("excluded route still contributes: %+v", got)
	}
	snapshot.pods = snapshot.pods[1:]
	if got := evaluateGatewayPolicies(snapshot, fixtures); len(got.Routes) != 0 {
		t.Fatalf("unmatched pod contributes: %+v", got)
	}
	snapshot.pods = []core.Pod{pod("first", map[string]string{"app": "client"})}
	snapshot.labels["team"] = "other"
	if got := evaluateGatewayPolicies(snapshot, fixtures); len(got.Routes) != 0 {
		t.Fatalf("unmatched namespace contributes: %+v", got)
	}
	fixtures[1] = json.RawMessage(strings.Replace(string(fixtures[1]), "isovalent.com/v1", "isovalent.com/v2", 1))
	if got := evaluateGatewayPolicies(snapshot, fixtures); got.State != "partial" || len(got.Routes) != 0 {
		t.Fatalf("unsupported policy produced a route: %+v", got)
	}
}

func TestGatewayTopologyAPI(t *testing.T) {
	fixtures := gatewayFixtures(t)
	for _, tc := range []struct {
		name, namespace, provider, version string
		review                             string
		status                             int
		state                              string
		pages                              int32
		forbid                             bool
	}{
		{"absent", "team-a", "local", "", "", 200, "absent", 0, false},
		{"unsupported", "team-a", "local", "v2", "", 200, "unavailable", 0, false},
		{"backend forbidden", "team-a", "local", "v1", "", 200, "unavailable", 1, true},
		{"local", "team-a", "local", "v1", "", 200, "available", 2, false},
		{"openshift allowed", "team-a", "openshift", "v1", "allow", 200, "available", 2, false},
		{"openshift denied", "team-a", "openshift", "v1", "deny", 200, "unavailable", 0, false},
		{"openshift review failed", "team-a", "openshift", "v1", "fail", 200, "unavailable", 0, false},
		{"openshift base denied", "team-a", "openshift", "v1", "base-deny", 404, "", 0, false},
		{"hidden namespace", "team-b", "openshift", "v1", "allow", 404, "", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads, lists, reviews atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads.Add(1)
				switch r.URL.Path {
				case "/apis/isovalent.com":
					if tc.version == "" {
						w.WriteHeader(404)
						return
					}
					respond(w, 200, metav1.APIGroup{Versions: []metav1.GroupVersionForDiscovery{{GroupVersion: gatewayGroup + "/" + tc.version, Version: tc.version}}})
				case "/apis/isovalent.com/" + tc.version:
					respond(w, 200, metav1.APIResourceList{APIResources: []metav1.APIResource{{Name: gatewayResource, Kind: gatewayKind, Verbs: metav1.Verbs{"list"}}}})
				case "/apis/isovalent.com/v1/isovalentegressgatewaypolicies":
					if tc.forbid {
						lists.Add(1)
						w.WriteHeader(403)
						return
					}
					if tc.provider == "openshift" && reviews.Load() != 1 {
						t.Error("policy list preceded personal permission check")
					}
					page := lists.Add(1)
					switch page {
					case 1:
						respond(w, 200, map[string]any{"metadata": map[string]string{"continue": "second"}, "items": fixtures[:1]})
					case 2:
						if r.URL.Query().Get("continue") != "second" {
							t.Error("missing continuation")
						}
						respond(w, 200, map[string]any{"items": fixtures[1:]})
					default:
						t.Error("unexpected page", page)
						w.WriteHeader(500)
					}
				case "/api/v1/namespaces/team-a":
					respond(w, 200, core.Namespace{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Namespace"}, ObjectMeta: metav1.ObjectMeta{Name: "team-a", Labels: map[string]string{"team": "visible"}}})
				case "/api/v1/namespaces/team-a/pods":
					respond(w, 200, core.PodList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []core.Pod{pod("private-pod", map[string]string{"app": "client"})}})
				default:
					t.Error("unexpected Kubernetes request", r.URL.Path)
					w.WriteHeader(500)
				}
			}))
			defer server.Close()
			client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL, QPS: -1})
			if err != nil {
				t.Fatal(err)
			}
			a := testApp(t)
			a.Client = client
			a.review = func(_ context.Context, _ loginSession, ns string, p accessPermission) (bool, error) {
				if tc.provider == "local" {
					t.Error("local session called the reviewer")
				}
				if p == gatewayPermission {
					reviews.Add(1)
					if ns != "" {
						t.Error("expected cluster-scoped review", ns)
					}
					if tc.review == "fail" {
						return false, errors.New("private review details")
					}
					return tc.review == "allow", nil
				}
				if ns != "team-a" || !slices.Contains(topologyPermissions, p) {
					t.Error("unexpected namespace review", ns, p)
				}
				return tc.review != "base-deny", nil
			}
			req := httptest.NewRequest("GET", "/api/network-policy-topology/gateways?namespace="+tc.namespace, nil)
			session := loginSession{Provider: tc.provider, Username: "fixture", projects: []string{"team-a"}}
			req = req.WithContext(context.WithValue(req.Context(), accessContextKey{}, session))
			w := httptest.NewRecorder()
			a.Handler(t.TempDir()).ServeHTTP(w, req)
			if w.Code != tc.status || lists.Load() != tc.pages {
				t.Fatalf("status %d, %d lists: %s", w.Code, lists.Load(), w.Body)
			}
			if w.Code == 404 {
				if reads.Load() != 0 {
					t.Fatal("requested cluster data for unauthorized namespace")
				}
				return
			}
			var result gatewayTopology
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.State != tc.state || (len(result.Routes) > 0) != (tc.state == "available") {
				t.Fatalf("state %s: %s", tc.state, w.Body)
			}
			for _, secret := range []string{"hidden-example", "example.org/gateway", "private-pod", "private review", "example-route"} {
				if strings.Contains(w.Body.String(), secret) {
					t.Fatalf("unexpected data %s in response", secret)
				}
			}
		})
	}
}
