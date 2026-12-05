## Why

Connection tests accept any HTTP(S) URL and any pod labels. Users can therefore read cloud instance metadata or loopback-only endpoints from a namespace's network position (SSRF). With invented or copied labels, they can also take over NetworkPolicy allowances, opt the probe out of a service mesh, or put the probe Pod into foreign Services as an endpoint.

## What Changes

- **BREAKING**: Connection-test URLs targeting cloud metadata addresses and hostnames, link-local, loopback, or unspecified addresses, the Kubernetes API Service, or IP addresses in non-canonical notation (decimal, hex, octal, leading zeros) are rejected with 400. The check uses a fixed blocklist and does not resolve DNS names.
- **BREAKING**: A probe label is accepted only if the same key and value exists on a Pod in the source namespace that KubeKit did not create, or if its key matches a Helm-configured allowlist pattern (`probeLabels.allowedKeyPatterns`, e.g. `policy.liwest.at/egressip` or `policy.liwest.at/*`).
- Labels that control service-mesh behavior (Istio, Linkerd, Kuma, Consul) are rejected unless an allowlist pattern explicitly permits them. Tracking and Job-controller labels stay reserved.
- Probe Pods get a readiness gate that is never satisfied, so they never become Ready Service endpoints.
- For OpenShift sessions, a test with labels additionally requires `list pods` in the source namespace.
- The UI hint, the README, and the chart README describe the rules.

## Capabilities

### New Capabilities

- `connection-probes`: Allowed connection-test targets and the labels and readiness of probe Pods.

### Modified Capabilities

None. The per-action permission is defined in `connection-probes`; the existing `user-namespace-access` rules remain unchanged.

## Impact

- Go backend: request validation and probe Job template (`app.go`, `podlabels.go`), test submission handler, new configuration from the environment (`cmd/server/main.go`).
- Helm: new value `probeLabels.allowedKeyPatterns` with schema and environment variable.
- UI: hint text in the probe-label section.
- Users: tests against the blocked targets and tests with labels that exist on no Pod and match no pattern stop working.
