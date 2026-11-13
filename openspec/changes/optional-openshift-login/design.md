## Context

The Go backend currently loads one username and bcrypt hash from a Secret and issues process-local, eight-hour sessions. React obtains the current session from `/api/auth/session`. The single backend Kubernetes client uses the pod ServiceAccount. Namespace checks currently use only the global `App.Namespaces` list, and test results are shared globally.

The proposal adds personal OpenShift authentication while preserving the existing local administrator and backend execution model. Project visibility limits access to application functions; it does not delegate individual Kubernetes action permissions.

## Goals / Non-Goals

**Goals:**
- Offer local and OpenShift login on the same page when enabled.
- Admit only members of configured OpenShift groups.
- Enforce `allowedNamespaces ∩ visible OpenShift projects` throughout the API.
- Refresh authorization during sessions and protect controller private keys separately.
- Keep default installations independent of OpenShift APIs.

**Non-Goals:**
- Per-action user RBAC, impersonation, or job execution using user tokens.
- Automatic access to projects outside chart `allowedNamespaces`.
- Automatic Route/Ingress creation, an identity broker, or global OpenShift logout.
- Per-user ownership isolation for test results within an authorized namespace.

## Decisions

### OAuth in the backend with an explicitly registered client

Use the authorization-code flow directly against OpenShift OAuth. Add public login-start and callback endpoints under `/api/auth/openshift/` and a public provider-discovery endpoint for the UI. Keep the existing local login endpoint. Exchange authorization codes server-side and read authenticated identity/group data from the OpenShift User API. Request the minimal scopes required for identity and project listing (`user:info` and `user:list-projects`); verify their behavior against the target OpenShift version before rollout.

Use an externally registered confidential `OAuthClient` with an exact callback URL and a client secret supplied through an existing Kubernetes Secret. This avoids granting the application cluster-wide OAuthClient administration and separates cluster administrator registration from namespaced Helm installation. A ServiceAccount OAuth client is an alternative, but its redirect registration and credential lifecycle introduce another deployment-specific path; it is outside this initial change. A mandatory authenticating proxy would interfere with independent local login, and Dex adds an unnecessary service for one provider.

Configure the trusted OAuth base URL and use the in-cluster API endpoint for User/Projects calls. Validate endpoint URLs at startup, use bounded HTTP timeouts, validate TLS certificates, and support a mounted CA bundle for the OAuth endpoint. Never accept callback URLs or endpoints from request headers. OAuth must remain unusable if explicitly enabled configuration is invalid.

### Helm contract and external exposure

Add `auth.openshift.enabled` (default `false`), `publicURL`, `oauthURL`, `clientID`, `existingSecret`, `clientSecretKey` (default `clientSecret`), `allowedGroups`, `pkce` (default `false`, enabled after target-server verification), and optional CA Secret/key settings. Require a nonempty group allowlist, valid HTTPS URLs without userinfo/query/fragment, and a public URL at the origin root. Derive the sole callback URL as `<publicURL>/api/auth/openshift/callback`. Require secure cookies when enabled; reject combining OpenShift login with `auth.allowInsecureHttp=true`.

Keep `auth.existingSecret` required. Mount OAuth credentials only when enabled; do not put secret values in Helm values or environment output. Route/Ingress provisioning remains external, with a documented HTTPS example and original-host preservation. Disabled rendering creates no OpenShift resources and requires no OAuth configuration. No additional backend Kubernetes permissions are needed for user-token identity/project calls.

### Browser transaction and session lifecycle

Create a cryptographically random, single-use state transaction, bound to a separate `HttpOnly`, `Secure`, `SameSite=Lax` browser cookie, expiring after five minutes. Bound pending transactions and remove them after use or expiry. Validate state, browser binding, and expiry before exchanging a code; handle denial and malformed callbacks without creating sessions. Redirect only to a fixed local destination and show sanitized errors on the login page. Keep the ordinary session cookie `SameSite=Strict`; the separate transaction cookie permits the external top-level callback. Use PKCE S256 if supported by the target OAuth server, without weakening state/browser binding if it is unavailable.

Extend server-side sessions with an immutable provider (`local` or `openshift`), stable user identifier, display name, OAuth token for OpenShift sessions, and authorization snapshot/timestamp. Never infer provider or privileges from username equality. Cap session lifetime at eight hours and at known token expiry. Keep raw tokens out of cookies, frontend responses, URLs, and logs. Preserve restart revocation and bounded session storage. Logout deletes the local session and its token reference; it does not terminate the OpenShift SSO session. A later OpenShift login can therefore reuse SSO.

### Admission and namespace authorization

After token exchange, obtain authoritative identity/groups and all visible projects with the user's token. Follow pagination to completion before accepting a snapshot. Admit a session only if its group set intersects configured `allowedGroups`. An admitted user with no matching configured projects gets an empty namespace view, not expanded access.

For every authenticated API request, build an immutable request access context. Local sessions receive all configured namespaces. OpenShift sessions receive the intersection of chart configuration and their latest visible projects. Cache successful identity/group/project snapshots per session for at most 60 seconds; coalesce concurrent refreshes. Once expired, revalidate before serving protected data, without extending freshness on errors. Token rejection or loss of allowed groups invalidates the session with 401. Upstream verification failures return a generic 503 and expose no protected data. Namespace denials return 403; inaccessible individual test IDs return 404. Reject any refresh completing after session logout/invalidation.

This gives a documented maximum 60-second authorization staleness window. Already accepted jobs may finish and be cleaned up using the backend ServiceAccount; later requests must use current authorization. Full user-token Kubernetes execution would change required user privileges and asynchronous cleanup behavior and is deliberately excluded.

### Enforce access on every resource surface

Replace global-only handler checks with request-specific namespace checks while retaining global configuration as the upper bound. Apply checks to namespace lists, services, pod labels, and test creation. Filter both test collections and individual-ID lookups by the result's source namespace; results remain shared among users who can access that namespace.

Pass the authorized namespace set into topology collection and SealedSecrets inventory before fetching data. Do not fetch hidden namespaces and then leak their names through errors, counts, graph edges, or metadata. Construct topology only from visible snapshots; explicitly named peers in policy data must not expose hidden namespaces in the response. Arbitrary external test target URLs retain existing semantics: authorization constrains the source namespace, not network reachability of the destination.

Private controller keys cross namespace boundaries, so `/api/sealed-secrets/keys` must require an explicit local-provider session, regardless of OpenShift groups or project visibility. Public certificates remain available to authenticated users when the feature is enabled. Expose a derived capability to the UI so OpenShift users see inventory/certificate actions without a decryption action; direct key requests still return 403. This does not claim cryptographic isolation for users who obtain controller keys outside KubeKit.

## Risks / Trade-offs

- [Project visibility is broader than permission to create Jobs] → Document that visible, chart-approved projects grant application functions using backend privileges.
- [Authorization changes take up to 60 seconds to propagate] → Bound cache age, refresh groups and projects together, and fail closed after expiry.
- [OAuth bearer tokens are held in memory] → Bound lifetime/storage, never serialize them to browsers/logs, and discard them with sessions.
- [Group/scopes behavior varies with target OpenShift configuration] → Verify authenticated User API group data and Projects API filtering in a real-cluster acceptance test; missing authoritative group information denies admission.
- [Topology can indirectly reveal hidden namespaces] → Filter inputs and response details, and test mixed-visibility graphs.
- [External TLS exposure also exposes the local administrator login] → Document HTTPS requirements and the existing local-login rate limit.
- [Process-local state permits only the current single-replica model] → Retain one replica/Recreate and restart revocation; distributed sessions are out of scope.

## Migration Plan

1. Ship with OpenShift disabled; existing Secret-backed installations retain behavior.
2. Register the OAuthClient externally, provision its secret, configure trusted HTTPS exposure and CA trust, then enable Helm values with explicit groups.
3. Validate two users with differing project visibility, a rejected group, revoked project access, and local administrator recovery in a target OpenShift cluster.
4. Roll back by disabling the feature and restarting the deployment. Existing in-memory sessions disappear; local login remains available. Remove external OAuth registration/credentials separately when no longer used.

## Open Questions

No product decisions remain open. Target-cluster validation must confirm the chosen scopes return authoritative group membership and filtered projects, and record PKCE support before release. If verification fails, resolve the integration design before enabling the feature; do not substitute a broader namespace view or bypass group admission.
