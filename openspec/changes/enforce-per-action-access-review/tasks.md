# Tasks

## 1. Access review core

- [x] 1.1 Store OpenShift user groups in the identity and session, refresh them with the identity, and include them in the access version; verify with OpenShift identity and refresh tests
- [x] 1.2 Add the permission definitions, the SubjectAccessReview-based review function with the bounded 60-second cache, and the request helpers for direct and aggregate checks; verify with unit tests for allow, deny, cache expiry, failure (no caching), local bypass, and the review payload (user, UID, groups, attributes)

## 2. Enforce on every action

- [x] 2.1 Apply the checks to service lists, pod labels, test start, test history, and individual results; verify that tests cover 403 for missing Job creation, 404 or omission for results without `get pods/log`, and 503 on review failure without Kubernetes actions
- [x] 2.2 Apply the checks to topology and SealedSecrets inventory; verify that tests show denied namespaces are neither fetched nor returned
- [x] 2.3 Apply the checks to debug inventory, launch, deletion, terminal handshake, and periodic terminal checks; verify that tests cover a denied launch, 404 for denied deletion and terminal, and terminal closure after exec permission loss

## 3. Deployment and documentation

- [x] 3.1 Add the conditional ClusterRole and ClusterRoleBinding for `subjectaccessreviews` when OpenShift login is enabled; verify with `helm template` that it is rendered only in that case
- [x] 3.2 Document the required permissions per action and the breaking change in README.md and charts/kubekit/README.md; verify that the documented permissions match the spec
- [x] 3.3 Run `go vet ./...` and `go test -race ./...` and verify that they pass

## Workflow follow-up

- Archive the change after review to merge the delta into `openspec/specs/user-namespace-access/spec.md`.
