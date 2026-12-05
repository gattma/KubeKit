# Tasks

## 1. Target blocklist

- [x] 1.1 Add the static target blocklist (hostnames, IP ranges, embedded and non-canonical notation, Kubernetes API Service IP) to request validation; verify with table tests for every blocked form and for ordinary targets

## 2. Probe labels

- [x] 2.1 Reject mesh-controlling labels unless an allowlist pattern matches, and load and validate `PROBE_LABEL_ALLOWED_KEY_PATTERNS` at startup; verify with validation and configuration tests
- [x] 2.2 Accept non-allowlisted labels only if they exist on a non-KubeKit Pod in the source namespace, and require `list pods` for OpenShift sessions with labels; verify with handler tests for copied, invented, allowlisted, KubeKit-only, lookup-failure, and missing-permission cases without Job creation
- [x] 2.3 Add the never-satisfied readiness gate to probe Pods; verify with the Job template test

## 3. Deployment and documentation

- [x] 3.1 Add `probeLabels.allowedKeyPatterns` to values, schema, and the Deployment environment; verify with `helm template` and `helm lint`
- [x] 3.2 Update the label hint in the UI and document target and label rules in README.md and charts/kubekit/README.md; verify with `npm run build`
- [x] 3.3 Run `go vet ./...` and `go test -race ./...` and verify that they pass

## Workflow follow-up

- Archive the change after review to create `openspec/specs/connection-probes/spec.md`.
