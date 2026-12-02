## Why

OpenShift sessions are currently authorized only by project visibility. Any admitted user who can see a project, for example with the `view` role, can make KubeKit's ServiceAccount create Jobs, start debug pods, open `pods/exec` terminals, and list Pods, Services, NetworkPolicies, and SealedSecrets on their behalf. That makes KubeKit a confused deputy that grants more than the user's own RBAC allows.

## What Changes

- **BREAKING**: For OpenShift sessions, every namespace-scoped KubeKit action requires a Kubernetes `SubjectAccessReview` for the user's identity and groups. The action runs only if the user is allowed to perform the equivalent Kubernetes operation in that namespace. The backend ServiceAccount still executes the action.
- Direct operations (connection tests, service lists, pod labels, debug launch, deletion, and terminal) return 403 or, for individual hidden resources, 404 when the review denies access. They return a sanitized 503 when the review cannot be completed.
- Aggregate views (test history, topology, SealedSecrets inventory, debug inventory) include only namespaces whose reviews allow the required permissions.
- Review results are reused for at most 60 seconds, matching the existing OpenShift authorization freshness window. Open terminals re-check their review during the session.
- Local administrator sessions keep their current behavior; they have no Kubernetes identity to review.
- The Helm chart grants the application ServiceAccount `create` on `subjectaccessreviews` only when OpenShift login is enabled.
- The README and chart README document the required user permissions per action.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `user-namespace-access`: Namespace checks on direct operations, history and topology filtering, and SealedSecrets inventory now additionally require per-action Kubernetes authorization for OpenShift sessions. A new requirement defines the action-to-permission mapping, review freshness, and failure handling.

## Impact

- Go backend: request authorization helpers, all namespace-scoped handlers (`app.go`, `podlabels.go`, `topology.go`, `sealedsecrets.go`, `debugpods.go`, `debugterminal.go`), and OpenShift identity/session data (user groups).
- Kubernetes API: new `authorization.k8s.io/v1` `SubjectAccessReview` calls from the backend ServiceAccount; new cluster-scoped RBAC rule when OpenShift login is enabled.
- Users: OpenShift users without the required native permissions lose access to the affected actions. This replaces the earlier `optional-openshift-login` decision that KubeKit acts with ServiceAccount permissions regardless of the user's own RBAC.
- The open change `add-personal-debug-pods` keeps its ownership rules; debug actions additionally need the permissions defined here.
