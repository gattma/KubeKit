## 1. Configuration and OAuth integration contract

- [x] 1.1 Add validated backend OpenShift settings for enablement, HTTPS public/OAuth URLs, client credentials, allowed groups, and CA trust; preserve disabled-mode startup and local credentials requirements.
- [x] 1.2 Add a bounded OAuth/User/Projects HTTP client abstraction with TLS verification, timeouts, minimal scopes, complete project pagination, and test fixtures for authoritative identity/groups.
- [x] 1.3 Define an executable target-cluster verification procedure for OAuthClient registration, exact redirect matching, User API groups, filtered Projects API results, and PKCE support; resolve incompatibilities before enabling production use.

## 2. Authentication and session lifecycle

- [x] 2.1 Extend sessions with provider, stable user identity, display name, server-only token/expiry, and derived capabilities; retain local login, eight-hour maximum lifetime, bounded storage, and restart revocation.
- [x] 2.2 Implement public provider discovery and OAuth start/callback endpoints with five-minute browser-bound, single-use state transactions, bounded transaction storage, appropriate cookie attributes, and fixed redirects.
- [x] 2.3 Implement server-side code exchange, authoritative group admission, initial project snapshot, sanitized login errors, and token-expiry limits; use PKCE when verified as supported.
- [x] 2.4 Ensure logout removes token/session state and refresh completion cannot recreate it; keep local application logout independent of OpenShift SSO logout.

## 3. Request-specific namespace authorization

- [x] 3.1 Introduce an immutable request access context for local configured namespaces or the OpenShift project/configuration intersection; coalesce snapshot refreshes with a maximum age of 60 seconds.
- [x] 3.2 Implement fail-closed refresh behavior: 401 and session invalidation for token rejection/group loss, sanitized 503 for unverifiable upstream state, and no global-namespace fallback.
- [x] 3.3 Apply request-specific authorization to namespace lists, service lists, pod-label lists, and test source validation; return 403 for denied namespaces before resource operations.
- [x] 3.4 Filter test collection and ID lookup by source namespace, returning 404 for inaccessible IDs while retaining shared history within visible namespaces and existing asynchronous job cleanup.
- [x] 3.5 Restrict topology collection and graph construction to authorized namespaces, preventing hidden namespace details in edges, errors, counts, and policy-derived metadata.
- [x] 3.6 Restrict SealedSecrets inventory collection to authorized namespaces and private-key retrieval to explicit local-provider sessions; retain authenticated public-certificate access.

## 4. Frontend and Helm integration

- [x] 4.1 Add the optional OpenShift login action from backend provider discovery, sanitized callback-error display, personal identity/provider handling, and an empty authorized-namespace state.
- [x] 4.2 Handle authorization refresh failures and revoked access without retaining protected views; hide SealedSecrets decryption actions using the server-derived local-session capability.
- [x] 4.3 Add default-disabled Helm values, enabled-only credential/CA mounts, required-value validation, and deployment settings; retain the local Secret requirement and single-replica model without adding automatic Route/OAuthClient creation.
- [x] 4.4 Document external OAuthClient registration, Secret provisioning, HTTPS Route/Ingress example, CA trust, group admission, namespace intersection, ServiceAccount execution semantics, 60-second revocation window, local-only keys, logout, and rollback.

## 5. Verification

- [x] 5.1 Add authentication tests for local/disabled compatibility, successful OAuth login, denied groups, unverifiable membership, malformed/expired/replayed/browser-mismatched state, provider failures, token expiry, logout, and identical local/OpenShift display names.
- [x] 5.2 Add authorization tests for two users with distinct namespace visibility, complete pagination, empty intersections, direct denied operations, same-namespace shared history, hidden result IDs, mixed-visibility topology, and restricted SealedSecrets inventory/key delivery.
- [x] 5.3 Add clock-controlled refresh tests for project revocation, group removal, token rejection, upstream outage after cache expiry, concurrent refreshes, and logout during refresh.
- [x] 5.4 Verify Helm rendering for disabled defaults, complete enabled settings, invalid/missing enabled values, HTTPS/insecure-mode conflict, and credential/CA mounts without exposing secret contents.
- [x] 5.5 Run relevant Go tests, frontend type/build checks, and Helm lint/render checks; record results and resolve failures.
- [x] 5.6 Execute the target OpenShift acceptance procedure with two differently authorized users and the local administrator; verify SSO callback, group/project API behavior, revocation, key denial, and disabled-feature rollback, recording cluster version and results.
