## Why

KubeKit currently supports only a shared local administrator account backed by a Kubernetes Secret. Optional OpenShift authentication should provide personal identities while limiting each user's namespace access to projects visible to that user in OpenShift.

## What Changes

- Add an optional OpenShift OAuth login alongside the existing local login, disabled by default through Helm.
- Admit OpenShift users only through explicitly configured group membership.
- Restrict OpenShift sessions to the intersection of chart `allowedNamespaces` and the user's visible OpenShift projects, including direct API access, test history, topology, and SealedSecrets inventory.
- Retain backend ServiceAccount execution privileges within that intersection; local sessions retain existing namespace access.
- Refresh user authorization during sessions and deny access when it cannot be verified.
- Prevent OpenShift sessions from retrieving private SealedSecrets controller keys; retain that capability for local administrator sessions.
- Document OAuth registration, TLS exposure, configuration, and operational behavior.

## Capabilities

### New Capabilities

- `openshift-login`: Optional OAuth login, group admission, identity-aware sessions, Helm configuration, and local-login compatibility.
- `user-namespace-access`: Server-side namespace authorization based on personal OpenShift project visibility and protection of all affected resources.

### Modified Capabilities

None. There are no existing main capability specifications.

## Impact

Go authentication middleware, server configuration, namespace/resource handlers, shared test results, topology collection, SealedSecrets endpoints, React login UI, Helm templates/values, and README. Requires OpenShift OAuth and Projects/User APIs plus trusted HTTPS exposure. OAuth tokens remain server-side; Kubernetes actions continue using the existing backend ServiceAccount. No user impersonation or per-action Kubernetes RBAC delegation is introduced.
