# Design

## Context

See proposal.md for motivation. Today `requestNamespaces` intersects `allowedNamespaces` with the OpenShift projects visible to the user's token, and every handler checks only that intersection. The user's OAuth token is scoped to `user:info` and `user:list-projects`, and all Kubernetes operations use the backend ServiceAccount. The session already stores the user's name and UID, which `users/~` returns together with the user's groups.

## Goals / Non-Goals

**Goals:**
- One central check that maps each KubeKit action to the Kubernetes permissions a user would need to perform it natively.
- Fail closed: a missing, denied, or failed review never falls back to ServiceAccount permissions.
- Bounded extra load on the API server.

**Non-Goals:**
- User impersonation or running operations with the user's token. The ServiceAccount stays the executing identity.
- Per-namespace capability flags in `/api/namespaces` or UI changes that hide individual actions. The UI shows the backend's 403 message instead.
- Reviews for local sessions, cluster-scoped reads (namespace labels), or public SealedSecrets certificates.

## Decisions

**Use `SubjectAccessReview` from the ServiceAccount instead of `SelfSubjectAccessReview` with the user's token.** The user's token is scoped (`user:info`, `user:list-projects`). On OpenShift, a review made with a scoped token is evaluated within the scope and would deny every real action. Requesting `user:check-access` or `user:full` would widen what the stored token can do. A SubjectAccessReview with explicit `user`, `uid`, and `groups` evaluates the user's full RBAC without changing the token. Cost: the ServiceAccount needs cluster-wide `create subjectaccessreviews`, which lets it ask about any user's permissions. The chart grants that only when OpenShift login is enabled.

**Groups.** Use the groups from `users/~` and add `system:authenticated` and `system:authenticated:oauth`, which the API server adds for every OAuth-token user and which RBAC bindings commonly target. Groups are refreshed with the existing 60-second identity refresh and included in the access version.

**Action-to-permission mapping.** Each action requires the native permission whose effect it reproduces (see the spec). Starting a test also requires `get pods/log`, and a debug launch also requires `create pods/exec`, so users cannot start work whose results they could not read. Showing test results requires `get pods/log`, because results are the probe Pod's log output.

**Caching.** An in-process cache keyed by user name, UID, sorted groups, namespace, and permission keeps allowed and denied results for 60 seconds. Failed reviews are not cached. The cache is bounded: when it is full, expired entries are pruned, and if it is still full it is cleared. Aggregate views and terminal checks therefore cost at most one review per namespace and permission per minute.

**Response semantics.** Direct namespace operations return 403 with the missing permission (for example `permission denied: create jobs.batch in namespace team-a`). Individual resources that would otherwise be 404 (test IDs, debug workloads) stay 404 to avoid disclosure. Aggregates silently omit denied namespaces. Any review failure returns 503 `authorization verification unavailable`, like an identity refresh outage.

**Injection point.** `App` holds a review function, which defaults to the ServiceAccount client's `AuthorizationV1().SubjectAccessReviews()`. Tests replace it, so fake clientsets keep reporting zero Kubernetes actions for denied requests.

## Risks / Trade-offs

- [Existing OpenShift users lose access they had before] → Marked **BREAKING**. README and chart README list the required permissions so administrators can grant, for example, `edit` in the target namespaces.
- [Up to 60 seconds of stale allow after a RoleBinding is removed] → Same window as the existing project-visibility refresh; terminals re-check at their stream interval.
- [Groups not represented by OpenShift Group objects (for example, provider groups not synced) are missing from the review] → Same group source that admission already uses; documented.
- [Extra API load] → Cache plus at most two permissions per action.
- [The ServiceAccount can query any user's permissions] → Read-only, granted only with OpenShift login enabled, and documented.

## Migration Plan

Upgrade the chart; with OpenShift login enabled it adds the ClusterRole and ClusterRoleBinding for SubjectAccessReviews. Before upgrading, grant OpenShift users the native permissions listed in the README. Roll back by installing the previous chart version.
