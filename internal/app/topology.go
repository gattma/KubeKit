package app

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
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
type namespaceConnection struct {
	Source  string          `json:"source"`
	Target  string          `json:"target"`
	Status  string          `json:"status"`
	Allowed int             `json:"allowed"`
	Blocked int             `json:"blocked"`
	Unknown int             `json:"unknown"`
	Pairs   []podConnection `json:"pairs"`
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

// truth implements a conservative three-valued evaluation: an explicit match
// wins over an unresolved alternative, while a definite rejection gates a rule.
type truth int

const (
	no truth = iota
	yes
	unsure
)

func either(a, b truth) truth {
	if a == yes || b == yes {
		return yes
	}
	if a == unsure || b == unsure {
		return unsure
	}
	return no
}
func both(a, b truth) truth {
	if a == no || b == no {
		return no
	}
	if a == unsure || b == unsure {
		return unsure
	}
	return yes
}
func matches(sel *metav1.LabelSelector, values map[string]string) truth {
	s, err := metav1.LabelSelectorAsSelector(sel)
	if err != nil {
		return unsure
	}
	if s.Matches(labels.Set(values)) {
		return yes
	}
	return no
}
func portMatch(ports []networking.NetworkPolicyPort, destination core.Pod, protocol core.Protocol, port int32) truth {
	if len(ports) == 0 {
		return yes
	}
	result := no
	for _, p := range ports {
		proto := core.ProtocolTCP
		if p.Protocol != nil {
			proto = *p.Protocol
		}
		if proto != protocol {
			continue
		}
		if p.Port == nil {
			return yes
		}
		if p.Port.Type == intstr.Int {
			end := p.Port.IntVal
			if p.EndPort != nil {
				end = *p.EndPort
			}
			if port >= p.Port.IntVal && port <= end {
				return yes
			}
			continue
		}
		for _, c := range destination.Spec.Containers {
			for _, cp := range c.Ports {
				cpProto := cp.Protocol
				if cpProto == "" {
					cpProto = core.ProtocolTCP
				}
				if cp.Name == p.Port.StrVal && cpProto == protocol && cp.ContainerPort == port {
					result = yes
				}
			}
		}
	}
	return result
}
func peerMatch(peers []networking.NetworkPolicyPeer, policyNS string, remoteNS namespaceSnapshot, remote core.Pod) truth {
	if len(peers) == 0 {
		return yes
	}
	result := no
	for _, p := range peers {
		// Pod addresses can be translated before/after policy enforcement, depending
		// on the CNI and Service routing. IP blocks cannot prove a pod-pair verdict.
		if p.IPBlock != nil {
			result = either(result, unsure)
			continue
		}
		nsMatch := yes
		if p.NamespaceSelector != nil {
			nsMatch = matches(p.NamespaceSelector, remoteNS.labels)
		} else if p.PodSelector != nil && policyNS != remoteNS.name {
			nsMatch = no
		}
		podMatch := yes
		if p.PodSelector != nil {
			podMatch = matches(p.PodSelector, remote.Labels)
		}
		result = either(result, both(nsMatch, podMatch))
	}
	return result
}
func policyApplies(p networking.NetworkPolicy, egress bool) bool {
	types := p.Spec.PolicyTypes
	if len(types) == 0 {
		if !egress {
			return true
		}
		return len(p.Spec.Egress) > 0
	}
	for _, t := range types {
		if egress && t == networking.PolicyTypeEgress || !egress && t == networking.PolicyTypeIngress {
			return true
		}
	}
	return false
}
func evaluateDirection(localNS, remoteNS namespaceSnapshot, local, remote, destination core.Pod, egress bool, protocol core.Protocol, port int32) policyDecision {
	if local.Spec.HostNetwork || remote.Spec.HostNetwork {
		return policyDecision{"unknown", []string{"hostNetwork-Verkehr ist vom Netzwerkprovider abhängig."}}
	}
	isolated := false
	allowed := no
	reasons := []string{}
	for _, p := range localNS.policies {
		if !policyApplies(p, egress) {
			continue
		}
		selected := matches(&p.Spec.PodSelector, local.Labels)
		if selected == no {
			continue
		}
		if selected == unsure {
			return policyDecision{"unknown", []string{"Ungültiger Pod-Selektor in " + localNS.name + "/" + p.Name}}
		}
		isolated = true
		policyResult := no
		if egress {
			for _, rule := range p.Spec.Egress {
				policyResult = either(policyResult, both(portMatch(rule.Ports, destination, protocol, port), peerMatch(rule.To, localNS.name, remoteNS, remote)))
			}
		} else {
			for _, rule := range p.Spec.Ingress {
				policyResult = either(policyResult, both(portMatch(rule.Ports, destination, protocol, port), peerMatch(rule.From, localNS.name, remoteNS, remote)))
			}
		}
		allowed = either(allowed, policyResult)
		description := "keine passende Freigabe"
		if policyResult == yes {
			description = "passende Freigabe"
		}
		if policyResult == unsure {
			description = "Freigabe nicht eindeutig bewertbar (z. B. ipBlock/NAT)"
		}
		reasons = append(reasons, localNS.name+"/"+p.Name+": "+description)
	}
	if !isolated {
		return policyDecision{"allowed", []string{"Keine isolierende NetworkPolicy selektiert diesen Pod in dieser Richtung."}}
	}
	status := "blocked"
	if allowed == yes {
		status = "allowed"
	}
	if allowed == unsure {
		status = "unknown"
	}
	return policyDecision{status, reasons}
}
func evaluateConnection(src, dst namespaceSnapshot, protocol core.Protocol, port int32) namespaceConnection {
	c := namespaceConnection{Source: src.name, Target: dst.name, Pairs: []podConnection{}}
	if len(src.errors) > 0 || len(dst.errors) > 0 {
		c.Status = "unknown"
		return c
	}
	if len(src.pods) == 0 || len(dst.pods) == 0 {
		c.Status = "empty"
		return c
	}
	for _, s := range src.pods {
		for _, d := range dst.pods {
			e := evaluateDirection(src, dst, s, d, d, true, protocol, port)
			i := evaluateDirection(dst, src, d, s, d, false, protocol, port)
			status := "allowed"
			if e.Status == "blocked" || i.Status == "blocked" {
				status = "blocked"
			} else if e.Status == "unknown" || i.Status == "unknown" {
				status = "unknown"
			}
			switch status {
			case "allowed":
				c.Allowed++
			case "blocked":
				c.Blocked++
			case "unknown":
				c.Unknown++
			}
			c.Pairs = append(c.Pairs, podConnection{s.Name, d.Name, status, e, i})
		}
	}
	c.Status = "allowed"
	if c.Unknown > 0 {
		c.Status = "unknown"
	} else if c.Allowed > 0 && c.Blocked > 0 {
		c.Status = "partial"
	} else if c.Blocked > 0 {
		c.Status = "blocked"
	}
	return c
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
			s := namespaceSnapshot{name: name, errors: []string{}}
			n, err := a.Client.CoreV1().Namespaces().Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				s.errors = append(s.errors, "Namespace-Labels: "+err.Error())
			} else {
				s.labels = n.Labels
			}
			pods, err := a.Client.CoreV1().Pods(name).List(ctx, metav1.ListOptions{})
			if err != nil {
				s.errors = append(s.errors, "Pods: "+err.Error())
			} else {
				for _, p := range pods.Items {
					if p.DeletionTimestamp == nil && p.Status.Phase != core.PodSucceeded && p.Status.Phase != core.PodFailed {
						s.pods = append(s.pods, p)
					}
				}
			}
			policies, err := a.Client.NetworkingV1().NetworkPolicies(name).List(ctx, metav1.ListOptions{})
			if err != nil {
				s.errors = append(s.errors, "NetworkPolicies: "+err.Error())
			} else {
				s.policies = policies.Items
			}
			sort.Slice(s.pods, func(i, j int) bool { return s.pods[i].Name < s.pods[j].Name })
			sort.Slice(s.policies, func(i, j int) bool { return s.policies[i].Name < s.policies[j].Name })
			snapshots[index] = s
		}(index, name)
	}
	wg.Wait()
	result := topology{ObservedAt: time.Now().UTC(), Protocol: protocol, Port: port, Namespaces: []topologyNamespace{}, Connections: []namespaceConnection{}}
	for _, s := range snapshots {
		result.Namespaces = append(result.Namespaces, topologyNamespace{s.name, len(s.pods), s.errors})
		for _, d := range snapshots {
			if s.name != d.name {
				result.Connections = append(result.Connections, evaluateConnection(s, d, protocol, port))
			}
		}
	}
	return result
}
func (a *App) topologyHandler(w http.ResponseWriter, r *http.Request) {
	protocol := core.Protocol(strings.ToUpper(r.URL.Query().Get("protocol")))
	if protocol == "" {
		protocol = core.ProtocolTCP
	}
	if protocol != core.ProtocolTCP && protocol != core.ProtocolUDP && protocol != core.ProtocolSCTP {
		fail(w, 400, "protocol must be TCP, UDP or SCTP")
		return
	}
	port := int64(443)
	if value := r.URL.Query().Get("port"); value != "" {
		var err error
		port, err = strconv.ParseInt(value, 10, 32)
		if err != nil || port < 1 || port > 65535 {
			fail(w, 400, "port must be between 1 and 65535")
			return
		}
	}
	namespaces, err := a.authorizedNamespaces(r, permListPods, permListNetworkPolicies)
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result := a.loadTopology(ctx, namespaces, protocol, int32(port))
	if r.Context().Err() != nil {
		return
	}
	if ctx.Err() != nil {
		fail(w, http.StatusGatewayTimeout, fmt.Sprintf("topology snapshot: %v", ctx.Err()))
		return
	}
	respond(w, 200, result)
}
