package app

import (
	"context"
	"encoding/json"
	"sort"

	core "k8s.io/api/core/v1"
	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
)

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

func compileTopologySelector(selector *metav1.LabelSelector) labels.Selector {
	if selector == nil {
		return labels.Everything()
	}
	compiled, err := metav1.LabelSelectorAsSelector(selector)
	if err != nil {
		return nil
	}
	return compiled
}

func selectorMatch(selector labels.Selector, values map[string]string) truth {
	if selector == nil {
		return unsure
	}
	if selector.Matches(labels.Set(values)) {
		return yes
	}
	return no
}

type topologyPeer struct {
	namespace, pod labels.Selector
	sameNamespace  bool
	ipBlock        bool
}

type topologyRule struct {
	peers []topologyPeer
	ports []networking.NetworkPolicyPort
}

type topologyPolicy struct {
	name  string
	pods  labels.Selector
	rules []topologyRule
}

type topologyPod struct {
	name        string
	labels      map[string]string
	hostNetwork bool
	namedPorts  []string
}

type topologyPodGroup struct {
	pod    topologyPod
	weight int
}

type preparedTopologyNamespace struct {
	namespaceSnapshot
	ingress, egress []topologyPolicy
	groups          []topologyPodGroup
}

func prepareTopologyNamespace(snapshot namespaceSnapshot, protocol core.Protocol, port int32, details bool) preparedTopologyNamespace {
	result := preparedTopologyNamespace{namespaceSnapshot: snapshot}
	for _, p := range snapshot.policies {
		selector := compileTopologySelector(&p.Spec.PodSelector)
		if policyApplies(p, false) {
			policy := topologyPolicy{name: p.Name, pods: selector}
			for _, rule := range p.Spec.Ingress {
				policy.rules = append(policy.rules, prepareTopologyRule(rule.From, rule.Ports))
			}
			result.ingress = append(result.ingress, policy)
		}
		if policyApplies(p, true) {
			policy := topologyPolicy{name: p.Name, pods: selector}
			for _, rule := range p.Spec.Egress {
				policy.rules = append(policy.rules, prepareTopologyRule(rule.To, rule.Ports))
			}
			result.egress = append(result.egress, policy)
		}
	}
	groupIndex := map[string]int{}
	for _, pod := range snapshot.pods {
		profile := topologyPod{name: pod.Name, labels: pod.Labels, hostNetwork: pod.Spec.HostNetwork}
		named := map[string]struct{}{}
		for _, c := range pod.Spec.Containers {
			for _, p := range c.Ports {
				podProtocol := p.Protocol
				if podProtocol == "" {
					podProtocol = core.ProtocolTCP
				}
				if podProtocol == protocol && p.ContainerPort == port {
					named[p.Name] = struct{}{}
				}
			}
		}
		for name := range named {
			profile.namedPorts = append(profile.namedPorts, name)
		}
		sort.Strings(profile.namedPorts)
		if !details {
			signature, _ := json.Marshal(struct {
				Labels map[string]string
				Host   bool
				Ports  []string
			}{profile.labels, profile.hostNetwork, profile.namedPorts})
			key := string(signature)
			if i, exists := groupIndex[key]; exists {
				result.groups[i].weight++
				continue
			}
			groupIndex[key] = len(result.groups)
		}
		result.groups = append(result.groups, topologyPodGroup{profile, 1})
	}
	return result
}

func prepareTopologyRule(peers []networking.NetworkPolicyPeer, ports []networking.NetworkPolicyPort) topologyRule {
	rule := topologyRule{ports: ports}
	for _, peer := range peers {
		rule.peers = append(rule.peers, topologyPeer{
			namespace:     compileTopologySelector(peer.NamespaceSelector),
			pod:           compileTopologySelector(peer.PodSelector),
			sameNamespace: peer.NamespaceSelector == nil && peer.PodSelector != nil,
			ipBlock:       peer.IPBlock != nil,
		})
	}
	return rule
}

func (rule topologyRule) portMatch(destination topologyPod, protocol core.Protocol, port int32) truth {
	if len(rule.ports) == 0 {
		return yes
	}
	for _, p := range rule.ports {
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
		i := sort.SearchStrings(destination.namedPorts, p.Port.StrVal)
		if i < len(destination.namedPorts) && destination.namedPorts[i] == p.Port.StrVal {
			return yes
		}
	}
	return no
}

func (rule topologyRule) peerMatch(policyNS string, remoteNS preparedTopologyNamespace, remote topologyPod) truth {
	if len(rule.peers) == 0 {
		return yes
	}
	result := no
	for _, peer := range rule.peers {
		// Source and destination addresses can change before policy enforcement.
		if peer.ipBlock {
			result = either(result, unsure)
			continue
		}
		if peer.sameNamespace && policyNS != remoteNS.name {
			continue
		}
		result = either(result, both(selectorMatch(peer.namespace, remoteNS.labels), selectorMatch(peer.pod, remote.labels)))
	}
	return result
}

func policyApplies(p networking.NetworkPolicy, egress bool) bool {
	if len(p.Spec.PolicyTypes) == 0 {
		return !egress || len(p.Spec.Egress) > 0
	}
	for _, t := range p.Spec.PolicyTypes {
		if egress && t == networking.PolicyTypeEgress || !egress && t == networking.PolicyTypeIngress {
			return true
		}
	}
	return false
}

func topologyDecision(status, explanation string, details bool) policyDecision {
	decision := policyDecision{Status: status}
	if details {
		decision.Reasons = []string{explanation}
	}
	return decision
}

func evaluateTopologyDirection(policies []topologyPolicy, localNS string, remoteNS preparedTopologyNamespace, local, remote, destination topologyPod, protocol core.Protocol, port int32, details bool) policyDecision {
	if local.hostNetwork || remote.hostNetwork {
		return topologyDecision("unknown", "hostNetwork-Verkehr ist vom Netzwerkprovider abhängig.", details)
	}
	isolated := false
	allowed := no
	var reasons []string
	for _, policy := range policies {
		switch selectorMatch(policy.pods, local.labels) {
		case no:
			continue
		case unsure:
			return topologyDecision("unknown", "Ungültiger Pod-Selektor in "+localNS+"/"+policy.name, details)
		}
		isolated = true
		policyResult := no
		for _, rule := range policy.rules {
			if rule.portMatch(destination, protocol, port) == yes {
				policyResult = either(policyResult, rule.peerMatch(localNS, remoteNS, remote))
			}
		}
		allowed = either(allowed, policyResult)
		if details {
			description := "keine passende Freigabe"
			switch policyResult {
			case yes:
				description = "passende Freigabe"
			case unsure:
				description = "Freigabe nicht eindeutig bewertbar (z. B. ipBlock/NAT)"
			}
			reasons = append(reasons, localNS+"/"+policy.name+": "+description)
		}
	}
	if !isolated {
		return topologyDecision("allowed", "Keine isolierende NetworkPolicy selektiert diesen Pod in dieser Richtung.", details)
	}
	status := "blocked"
	switch allowed {
	case yes:
		status = "allowed"
	case unsure:
		status = "unknown"
	}
	return policyDecision{status, reasons}
}

func evaluatePreparedConnection(ctx context.Context, src, dst preparedTopologyNamespace, protocol core.Protocol, port int32, details bool) namespaceConnection {
	result := namespaceConnection{connectionSummary: connectionSummary{Source: src.name, Target: dst.name}}
	if details {
		result.Pairs = []podConnection{}
	}
	if len(src.errors) > 0 || len(dst.errors) > 0 {
		result.Status = "unknown"
		return result
	}
	if len(src.groups) == 0 || len(dst.groups) == 0 {
		result.Status = "empty"
		return result
	}
	for _, s := range src.groups {
		for _, d := range dst.groups {
			if ctx.Err() != nil {
				return result
			}
			egress := evaluateTopologyDirection(src.egress, src.name, dst, s.pod, d.pod, d.pod, protocol, port, details)
			ingress := evaluateTopologyDirection(dst.ingress, dst.name, src, d.pod, s.pod, d.pod, protocol, port, details)
			weight := s.weight * d.weight
			status := "allowed"
			switch {
			case egress.Status == "blocked" || ingress.Status == "blocked":
				status = "blocked"
				result.Blocked += weight
			case egress.Status == "unknown" || ingress.Status == "unknown":
				status = "unknown"
				result.Unknown += weight
			default:
				result.Allowed += weight
			}
			if details {
				result.Pairs = append(result.Pairs, podConnection{s.pod.name, d.pod.name, status, egress, ingress})
			}
		}
	}
	switch {
	case result.Unknown > 0:
		result.Status = "unknown"
	case result.Allowed > 0 && result.Blocked > 0:
		result.Status = "partial"
	case result.Blocked > 0:
		result.Status = "blocked"
	default:
		result.Status = "allowed"
	}
	return result
}
