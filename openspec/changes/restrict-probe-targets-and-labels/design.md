# Design

## Context

See proposal.md for motivation. `validate` checks URL syntax and label syntax and rejects only tracking and Job-controller labels. The probe runs `curl` without `-L`, so redirects are not followed. DNS is resolved by the probe Pod in the source namespace, so the backend cannot know which IP a hostname will reach.

## Goals / Non-Goals

**Goals:**
- Deterministic target checks that do not change what a test measures.
- Keep emulating real Pods for NetworkPolicy tests, plus explicitly approved label keys.

**Non-Goals:**
- Protection against hostnames that resolve to blocked addresses (for example `169.254.169.254.nip.io`) or DNS rebinding. Doing that would require resolving and pinning in the backend, which would change the test's meaning. This is a deliberate choice.
- Blocking API server endpoint IPs other than the Service IP, or internal Services in general.
- UI support for listing allowlist patterns; the backend error explains rejections.

## Decisions

**Static target blocklist in `validate`.** The URL host is lowercased and stripped of a trailing dot. IP literals are parsed with `netip` (zones are supported) and unmapped, and IPv4 addresses embedded in IPv4-compatible (`::/96`) or NAT64 (`64:ff9b::/96`) forms are checked as IPv4. A host that is not a valid IP but whose last label is purely numeric or starts with `0x` is rejected as non-canonical, because curl and libc accept such forms as IPv4 and no valid DNS name ends in a numeric label. The Kubernetes API Service IP comes from `KUBERNETES_SERVICE_HOST`. Blocking the Kubernetes API removes plain API reachability tests; the probe has no token, so the gain is small, but it avoids anonymous API access by proxy.

**Label sources.** The static checks (syntax, reserved, mesh) stay in `validate`. A separate check runs after authorization: labels whose key matches an allowlist pattern are accepted directly; all others must appear with the same value on a Pod listed in the source namespace with the ServiceAccount. Pods carrying any `connection-master/*` label are ignored, so a running probe cannot vouch for its own invented labels. Glob matching uses `path.Match`; `*` therefore does not cross `/`, which keeps `example.com/*` from matching other prefixes.

**Mesh labels override existing Pods.** Copying `sidecar.istio.io/inject=false` from an exempt Pod would still opt the probe out of mesh controls, so mesh keys need an explicit pattern.

**Readiness gate.** `connection-master/probe-never-ready` is never set by any controller, so the Pod stays NotReady. Readiness does not affect NetworkPolicy enforcement or Job completion. Adoption by other controllers is already impossible because the Job is the controlling owner.

**Permission for label checks.** The Pod list reveals which labels exist, so OpenShift sessions need `list pods` when labels are present, consistent with the pod-label endpoint.

## Risks / Trade-offs

- [Probe Pods that match a PodDisruptionBudget count as unhealthy for up to one minute] → Short-lived; acceptable.
- [Hostname-based bypass of the IP blocklist] → Documented non-goal; protection against metadata access belongs at the node or network level.
- [Existing workflows with invented labels break] → Administrators add patterns to `probeLabels.allowedKeyPatterns`.

## Migration Plan

Upgrade the chart and set `probeLabels.allowedKeyPatterns` for label keys that are used in NetworkPolicies but carried by no Pod. Roll back by installing the previous chart version.
