package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
)

const gatewayGroup = "isovalent.com"
const gatewayVersion = "v1"
const gatewayResource = "isovalentegressgatewaypolicies"
const gatewayKind = "IsovalentEgressGatewayPolicy"

var gatewayPermission = accessPermission{Group: gatewayGroup, Resource: gatewayResource, Verb: "list"}

type gatewaySource struct {
	Namespace *metav1.LabelSelector `json:"namespaceSelector"`
	Pod       *metav1.LabelSelector `json:"podSelector"`
}

type gatewaySettings struct {
	EgressIP        string `json:"egressIP,omitempty"`
	Interface       string `json:"interface,omitempty"`
	MaxGatewayNodes *int   `json:"maxGatewayNodes,omitempty"`
}

type gatewayPolicySpec struct {
	Selectors    []gatewaySource `json:"selectors"`
	Destinations []string        `json:"destinationCIDRs"`
	Exclusions   []string        `json:"excludedCIDRs"`
	EgressCIDRs  []string        `json:"egressCIDRs"`
	AZAffinity   string          `json:"azAffinity"`
	Groups       []struct {
		gatewaySettings
		NodeSelector *metav1.LabelSelector `json:"nodeSelector"`
	} `json:"egressGroups"`
}

type gatewayRoute struct {
	Destination string            `json:"destination"`
	Exclusions  []string          `json:"excludedCIDRs"`
	EgressCIDRs []string          `json:"egressCIDRs,omitempty"`
	AZAffinity  string            `json:"azAffinity,omitempty"`
	Gateways    []gatewaySettings `json:"gateways"`
	PodCount    int               `json:"podCount"`
	Ambiguous   bool              `json:"ambiguous"`
}

type gatewayTopology struct {
	State  string         `json:"state"`
	Routes []gatewayRoute `json:"routes"`
}

func gatewayGet(ctx context.Context, client rest.Interface, path string, target any) error {
	data, err := client.Get().AbsPath(path).Do(ctx).Raw()
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func discoverGateway(ctx context.Context, client rest.Interface) string {
	var group metav1.APIGroup
	base := "/apis/" + gatewayGroup
	if err := gatewayGet(ctx, client, base, &group); err != nil {
		if apierrors.IsNotFound(err) {
			return "absent"
		}
		return "unavailable"
	}
	state := "absent"
	// Prefer the known version even if discovery lists other versions first.
	slices.SortStableFunc(group.Versions, func(a, b metav1.GroupVersionForDiscovery) int {
		if a.Version == gatewayVersion {
			if b.Version != gatewayVersion {
				return -1
			}
		} else if b.Version == gatewayVersion {
			return 1
		}
		return 0
	})
	for _, version := range group.Versions {
		var resources metav1.APIResourceList
		if err := gatewayGet(ctx, client, base+"/"+version.Version, &resources); err != nil {
			state = "unavailable"
			continue
		}
		for _, resource := range resources.APIResources {
			if resource.Name != gatewayResource {
				continue
			}
			if version.Version != gatewayVersion || resource.Kind != gatewayKind || resource.Namespaced || !slices.Contains(resource.Verbs, "list") {
				return "unavailable"
			}
			return "available"
		}
	}
	return state
}

func (a *App) topologyGatewayHandler(w http.ResponseWriter, r *http.Request) {
	namespace := r.URL.Query().Get("namespace")
	if !a.requestAllowed(r, namespace) {
		fail(w, 404, "namespace not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), topologyRequestTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	result := gatewayTopology{State: "unavailable", Routes: []gatewayRoute{}}
	_, allowed, err := a.reviewAccess(r, namespace, topologyPermissions...)
	if err != nil {
		respond(w, 200, result)
		return
	}
	if !allowed {
		fail(w, 404, "namespace not found")
		return
	}
	client := a.Client.Discovery().RESTClient()
	if client == nil {
		respond(w, 200, result)
		return
	}
	result.State = discoverGateway(ctx, client)
	if result.State != "available" {
		respond(w, 200, result)
		return
	}
	_, allowed, err = a.reviewAccess(r, "", gatewayPermission)
	if err != nil || !allowed {
		result.State = "unavailable"
		respond(w, 200, result)
		return
	}

	core := a.Client.CoreV1()
	ns, err := core.Namespaces().Get(ctx, namespace, metav1.GetOptions{})
	if err != nil {
		result.State = "unavailable"
		respond(w, 200, result)
		return
	}
	pods, err := core.Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		result.State = "unavailable"
		respond(w, 200, result)
		return
	}
	snapshot := namespaceSnapshot{name: namespace, labels: ns.Labels}
	for _, pod := range pods.Items {
		if topologyPodActive(pod) {
			snapshot.pods = append(snapshot.pods, pod)
		}
	}

	policies, err := listGatewayPolicies(ctx, client)
	if err != nil {
		result.State = "unavailable"
	} else {
		result = evaluateGatewayPolicies(snapshot, policies)
	}
	respond(w, 200, result)
}

func listGatewayPolicies(ctx context.Context, client rest.Interface) ([]json.RawMessage, error) {
	var policies []json.RawMessage
	var cursor string
	for {
		var page struct {
			Metadata metav1.ListMeta   `json:"metadata"`
			Items    []json.RawMessage `json:"items"`
		}
		path := "/apis/" + gatewayGroup + "/" + gatewayVersion + "/" + gatewayResource
		req := client.Get().AbsPath(path).Param("limit", "250")
		if cursor != "" {
			req.Param("continue", cursor)
		}
		data, err := req.Do(ctx).Raw()
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &page); err != nil || page.Items == nil {
			return nil, errors.New("invalid gateway policy list")
		}
		policies = append(policies, page.Items...)
		if page.Metadata.Continue == "" {
			return policies, nil
		}
		if page.Metadata.Continue == cursor {
			return nil, errors.New("invalid gateway policy continuation")
		}
		cursor = page.Metadata.Continue
	}
}

func decodeGatewayPolicy(raw json.RawMessage) (gatewayPolicySpec, error) {
	var object struct {
		metav1.TypeMeta
		Spec json.RawMessage `json:"spec"`
	}
	var spec gatewayPolicySpec
	if err := json.Unmarshal(raw, &object); err != nil {
		return spec, err
	}
	if object.Kind != gatewayKind || object.APIVersion != gatewayGroup+"/"+gatewayVersion {
		return spec, errors.New("unexpected gateway policy type")
	}
	decoder := json.NewDecoder(bytes.NewReader(object.Spec))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return spec, err
	}
	if len(spec.Selectors) == 0 || len(spec.Destinations) == 0 || len(spec.Groups) == 0 {
		return spec, errors.New("incomplete gateway policy")
	}
	switch spec.AZAffinity {
	case "", "disabled", "localOnly", "localOnlyFirst", "localPriority":
	default:
		return spec, errors.New("unknown gateway AZ affinity")
	}
	for _, src := range spec.Selectors {
		if compileTopologySelector(src.Namespace) == nil || compileTopologySelector(src.Pod) == nil {
			return spec, errors.New("invalid gateway source selector")
		}
	}
	for _, group := range spec.Groups {
		if compileTopologySelector(group.NodeSelector) == nil {
			return spec, errors.New("invalid gateway node selector")
		}
		if group.EgressIP != "" {
			ip, err := netip.ParseAddr(group.EgressIP)
			if err != nil || !ip.Is4() {
				return spec, errors.New("invalid gateway IP")
			}
		}
	}
	return spec, nil
}

type gatewayIPRange struct{ start, end uint64 }

func gatewayRange(cidr string) (gatewayIPRange, string, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || !prefix.Addr().Is4() {
		return gatewayIPRange{}, "", errors.New("invalid gateway IPv4 CIDR")
	}
	prefix = prefix.Masked()
	addr := prefix.Addr().As4()
	start := uint64(binary.BigEndian.Uint32(addr[:]))
	return gatewayIPRange{start, start + (1 << (32 - prefix.Bits()))}, prefix.String(), nil
}

func subtractGatewayRange(ranges []gatewayIPRange, excluded gatewayIPRange) []gatewayIPRange {
	out := make([]gatewayIPRange, 0, len(ranges))
	for _, r := range ranges {
		if r.end <= excluded.start || excluded.end <= r.start {
			out = append(out, r)
			continue
		}
		if r.start < excluded.start {
			out = append(out, gatewayIPRange{r.start, excluded.start})
		}
		if excluded.end < r.end {
			out = append(out, gatewayIPRange{excluded.end, r.end})
		}
	}
	return out
}

type gatewayMatch struct {
	route  gatewayRoute
	pods   []int
	ranges []gatewayIPRange
	policy int
}

func gatewayPolicyMatches(snapshot namespaceSnapshot, spec gatewayPolicySpec, policy int) ([]gatewayMatch, error) {
	var pods []int
	for _, source := range spec.Selectors {
		nsSelector := compileTopologySelector(source.Namespace)
		if selectorMatch(nsSelector, snapshot.labels) != yes {
			continue
		}
		podSelector := compileTopologySelector(source.Pod)
		for i, pod := range snapshot.pods {
			if selectorMatch(podSelector, pod.Labels) == yes {
				pods = append(pods, i)
			}
		}
	}
	if len(pods) == 0 {
		return nil, nil
	}
	slices.Sort(pods)
	pods = slices.Compact(pods)
	settings := make([]gatewaySettings, 0, len(spec.Groups))
	for _, group := range spec.Groups {
		settings = append(settings, group.gatewaySettings)
	}
	egressCIDRs := make([]string, 0, len(spec.EgressCIDRs))
	for _, cidr := range spec.EgressCIDRs {
		_, canonical, err := gatewayRange(cidr)
		if err != nil {
			return nil, err
		}
		egressCIDRs = append(egressCIDRs, canonical)
	}

	var matches []gatewayMatch
	seen := map[string]bool{}
	for _, cidr := range spec.Destinations {
		destination, canonical, err := gatewayRange(cidr)
		if err != nil {
			return nil, err
		}
		if seen[canonical] {
			continue
		}
		seen[canonical] = true
		ranges := []gatewayIPRange{destination}
		exclusions := []string{}
		for _, excluded := range spec.Exclusions {
			r, name, err := gatewayRange(excluded)
			if err != nil {
				return nil, err
			}
			if r.start < destination.end && destination.start < r.end {
				exclusions = append(exclusions, name)
				ranges = subtractGatewayRange(ranges, r)
			}
		}
		if len(ranges) > 0 {
			matches = append(matches, gatewayMatch{gatewayRoute{
				Destination: canonical, Exclusions: exclusions, EgressCIDRs: egressCIDRs,
				AZAffinity: spec.AZAffinity, Gateways: settings, PodCount: len(pods),
			}, pods, ranges, policy})
		}
	}
	return matches, nil
}

func gatewayMatchesOverlap(left, right gatewayMatch) bool {
	if left.policy == right.policy {
		return false
	}
	for _, a := range left.ranges {
		for _, b := range right.ranges {
			if a.start < b.end && b.start < a.end {
				return slices.ContainsFunc(left.pods, func(pod int) bool { return slices.Contains(right.pods, pod) })
			}
		}
	}
	return false
}

func evaluateGatewayPolicies(snapshot namespaceSnapshot, policies []json.RawMessage) gatewayTopology {
	result := gatewayTopology{State: "available", Routes: []gatewayRoute{}}
	var matches []gatewayMatch
	for i, raw := range policies {
		spec, err := decodeGatewayPolicy(raw)
		if err == nil {
			var routes []gatewayMatch
			routes, err = gatewayPolicyMatches(snapshot, spec, i)
			matches = append(matches, routes...)
		}
		if err != nil {
			result.State = "partial"
		}
	}
	slices.SortStableFunc(matches, func(a, b gatewayMatch) int { return strings.Compare(a.route.Destination, b.route.Destination) })
	for i := range matches {
		for j := i + 1; j < len(matches); j++ {
			if gatewayMatchesOverlap(matches[i], matches[j]) {
				matches[i].route.Ambiguous = true
				matches[j].route.Ambiguous = true
			}
		}
		result.Routes = append(result.Routes, matches[i].route)
	}
	return result
}
