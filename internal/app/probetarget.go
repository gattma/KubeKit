package app

import (
	"fmt"
	"net/netip"
	"strings"
)

// Fixed SSRF blocklist for connection-test targets. DNS names are not
// resolved: the probe resolves them in the source namespace, so a backend
// lookup could not bind the result anyway.
var blockedTargetHosts = map[string]bool{
	"localhost":                  true,
	"metadata":                   true,
	"metadata.google.internal":   true,
	"metadata.goog":              true,
	"instance-data":              true,
	"instance-data.ec2.internal": true,
}

var blockedTargetPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),          // "this network"; 0.0.0.0 reaches the local host
	netip.MustParsePrefix("127.0.0.0/8"),        // loopback, e.g. sidecar admin ports
	netip.MustParsePrefix("169.254.0.0/16"),     // link-local and most cloud metadata services
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	netip.MustParsePrefix("::/128"),             // unspecified
	netip.MustParsePrefix("::1/128"),            // loopback
	netip.MustParsePrefix("fe80::/10"),          // link-local
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 metadata
}

// IPv6 ranges that embed an IPv4 address in their last 32 bits.
var embeddedIPv4Prefixes = []netip.Prefix{
	netip.MustParsePrefix("::/96"),        // IPv4-compatible (deprecated)
	netip.MustParsePrefix("64:ff9b::/96"), // NAT64
}

func kubernetesAPIHosts(clusterDomain string) map[string]bool {
	hosts := map[string]bool{}
	for _, svc := range []string{"kubernetes", "openshift"} {
		hosts[svc] = true
		hosts[svc+".default"] = true
		hosts[svc+".default.svc"] = true
		if clusterDomain != "" {
			hosts[svc+".default.svc."+clusterDomain] = true
		}
	}
	return hosts
}

func blockedAddress(addr netip.Addr, apiServiceIP netip.Addr) bool {
	addr = addr.WithZone("").Unmap()
	if addr.Is6() {
		for _, p := range embeddedIPv4Prefixes {
			// ::/96 contains :: and ::1, which the blocklist covers directly.
			if p.Contains(addr) && addr != netip.IPv6Unspecified() && addr != netip.IPv6Loopback() {
				b := addr.As16()
				addr = netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]})
				break
			}
		}
	}
	if apiServiceIP.IsValid() && addr == apiServiceIP.Unmap() {
		return true
	}
	for _, p := range blockedTargetPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// checkTarget rejects cloud metadata, link-local, loopback, unspecified and
// Kubernetes API targets, and IP literals in notations other than canonical.
func (a *App) checkTarget(hostname string) error {
	host := strings.TrimSuffix(strings.ToLower(hostname), ".")
	reject := func() error {
		return fmt.Errorf("target %q is blocked: cloud metadata, link-local, loopback and Kubernetes API addresses are not allowed", hostname)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if blockedAddress(addr, a.apiServiceIP()) {
			return reject()
		}
		return nil
	}
	labels := strings.Split(host, ".")
	last := labels[len(labels)-1]
	if strings.HasPrefix(last, "0x") || strings.Trim(last, "0123456789") == "" {
		// curl and libc accept forms like 2852039166, 0xa9fea9fe or 0169.254.169.254.
		return fmt.Errorf("target %q must use a hostname or a canonical IP address", hostname)
	}
	if blockedTargetHosts[host] || strings.HasSuffix(host, ".localhost") || kubernetesAPIHosts(a.ClusterDomain)[host] {
		return reject()
	}
	return nil
}

func (a *App) apiServiceIP() netip.Addr {
	addr, err := netip.ParseAddr(a.APIServiceHost)
	if err != nil {
		return netip.Addr{}
	}
	return addr
}
