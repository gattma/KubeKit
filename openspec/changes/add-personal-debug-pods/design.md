## Context

KubeKit serves a React/TypeScript UI and Go API from one backend replica. The existing client-go client uses the backend ServiceAccount and currently creates short-lived curl Jobs. Authentication supplies provider, stable user ID, and a request-specific namespace intersection. Existing test history is shared within a visible namespace; debug resources need independent personal ownership.

There is no terminal UI or WebSocket endpoint yet. Authentication currently checks Origin only for mutating HTTP methods, so a WebSocket GET requires its own Origin check. Existing request-time authorization also needs explicit extension to long-lived connections. Helm already grants Job create/get/delete, Pod list, and Pod log access in configured namespaces. `Containerfile.probe` uses `curlimages/curl:8.16.0` and a numeric non-root user but retains curl's entrypoint.

## Goals / Non-Goals

**Goals:**
- A dedicated debug page listing approved images and personally owned debug workloads in currently authorized namespaces.
- Interactive browser shells with resize and Ctrl+C, and explicit termination of debug workloads.
- Stable ownership across sessions and backend restarts, bounded runtime, and controller-driven cleanup.
- Helm-controlled enablement, image catalog, runtime, cleanup, and pull-secret configuration.
- An initial curl debug Containerfile and documented Kubernetes/OpenShift acceptance steps.

**Non-Goals:**
- Ephemeral containers injected into application pods, privileged debugging, host access, or arbitrary PodSpec submission.
- Shared debug sessions across different identities, an administrator view of other owners, or persistent shell history.
- Resuming an existing shell after transport loss, terminal recording, file transfer UI, or persistent volumes.
- Changes to shared connection-test ownership or execution with personal OpenShift tokens.

## Decisions

### 1. Dedicated page and Helm-managed catalog

Add `/#/debug-pods` and a **Debug-Pods** navigation entry. Keep the route available with an explanatory disabled state when disabled, following the existing optional-page approach. When enabled, show all configured image entries with name, description, and image reference, then an image selection, namespace selection, start action, personal inventory, and terminal panel. Only running containers enable the terminal action. Poll inventory every five seconds while the page is active, cancel outstanding requests on unmount or access changes, and show stale/error states without claiming data is current. No accessible namespaces or no configured images produces a specific empty state with starting disabled.

Proposed Helm contract:

```yaml
debugPods:
  enabled: false
  maxLifetimeSeconds: 7200
  cleanupAfterSeconds: 300
  imagePullSecrets: []
  images: []
  # Example entry, enabled after building/publishing the debug image:
  # - id: curl-debug
  #   displayName: curl Debug
  #   description: Shell with curl for HTTP/HTTPS diagnostics
  #   image: registry.example.org/tools/kubekit-debug-curl:0.1.0
  #   shell: ["/bin/sh"]
  #   command: []
  #   args: []
```

Image IDs are unique DNS-label-compatible identifiers. Image references, display names, and shell arrays must be nonempty; optional command/args arrays override image startup without shell interpolation. Omission preserves image defaults. Administrators must choose images that stay running and provide the specified shell. Default the optional shell field to `["/bin/sh"]`. Require a positive integral maximum lifetime and nonnegative integral cleanup retention, reject malformed or duplicate entries in both Helm validation and backend startup. An enabled empty catalog is valid but cannot launch workloads. Transfer structured configuration as JSON using the existing Helm-to-backend environment pattern. Pull-secret names refer to existing Secrets in each target namespace; backend image pull credentials are separate.

Use the chosen immutable image entry at creation time. Store its shell configuration and image ID on managed Job metadata so existing debug pods remain usable if an image is renamed or removed from the current catalog. Configuration edits affect future Jobs; existing Jobs retain their original runtime and startup/shell settings. Disabling the feature closes terminals and prevents creation/access through its APIs; existing resources still expire through Kubernetes.

Alternative: accept arbitrary images and shell commands from the browser. Rejected because the Helm catalog should define the allowed launch profiles.

### 2. One bounded Job per debug workload

Create a Job with parallelism/completions one, `backoffLimit: 0`, `restartPolicy: Never`, `activeDeadlineSeconds: maxLifetimeSeconds`, and `ttlSecondsAfterFinished: cleanupAfterSeconds`. The pod has one application container named `debug`; admission-injected containers are never selectable terminal targets. A Job keeps cleanup and deadline enforcement independent of backend uptime, unlike standalone Pods with an in-process deletion timer. Its role is lifecycle management; the UI continues to call the workload a debug pod.

The configured maximum is a wall-clock budget from Job start, including scheduling and image pulling, and is never reset by terminal reconnects. Expose creation time, Job start time when available, expected expiry, status, and container waiting/termination reasons. Derive remaining lifetime from Job start time plus the configured deadline; until the Job controller records a start, display that the deadline is pending. Kubernetes scheduling and controller processing can delay observed termination and deletion; this is not a hard real-time guarantee.

Statuses cover waiting, running, completed, failed, and terminating, with `DeadlineExceeded` shown as expired. Query Kubernetes for inventory rather than retaining ownership/state only in RAM. Include Jobs that have no Pod yet and failures such as admission rejection in Job status, as well as `ImagePullBackOff` in Pod status. If necessary, inspect Job failure conditions; do not grant broad Events access just for diagnostics. Keep completed entries until TTL cleanup and indicate per-namespace list failures rather than silently presenting a complete inventory.

**Beenden / Löschen** deletes the selected managed Job using foreground propagation and UID preconditions; Kubernetes removes its owned Pods. Keep it visible as terminating until gone, close terminal streams immediately, and return the same 404 for previously deleted and inaccessible resources; retries do not affect unrelated resources. A process exiting or a user issuing `exit` in an exec shell does not restart the debug container. Deleting the workload or reaching its deadline ends all exec sessions.

### 3. Ownership and namespace enforcement

Build an owner fingerprint as SHA-256 over an unambiguous encoding of `(provider, stable user ID)`. Use provider-qualified identity, not display name or session token. Persist it as an annotation; select workloads using reserved labels for managed debug type and Helm installation identity. Namespace/release identity isolates installations sharing target namespaces. Apply managed metadata to both Job and Pod template; do not accept ownership metadata from clients.

For every list, lookup, delete, and terminal operation, enforce enabled state, authenticated identity, current `requestNamespaces`/`requestAllowed`, installation marker, and owner fingerprint. List only currently authorized namespaces and return only owned resources. Use 403 for a forbidden source namespace on creation and 404 for inaccessible individual resources. Terminal and deletion resolve the Job first; exec additionally verifies Pod ownerReference UID matches that Job, expected Pod metadata, non-terminating state, and the fixed `debug` container. Use Kubernetes UID preconditions for deletion and bind streams to the resolved Job/Pod identity to avoid name-reuse races.

The fingerprint is an ownership selector, not a credential or defense against Kubernetes administrators modifying resources. The threat boundary is application users without out-of-band resource mutation privileges. A shared local login represents one owner; independent ownership requires personal OpenShift logins. Document this explicitly.

Alternative: ownership per browser session. Rejected because logout, expiry, and restart would make still-running pods inaccessible to their original user.

### 4. API and security profile

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/debug-pods/config` | Enabled state, approved image metadata, maximum lifetime |
| GET | `/api/debug-pods` | Personal inventory with namespace-scoped errors |
| POST | `/api/debug-pods` | Create from `{imageId, namespace}`, returning 201 and workload identity |
| DELETE | `/api/debug-pods/{namespace}/{id}` | Delete an owned workload, returning 202; absent or inaccessible resources return 404 |
| GET | `/api/debug-pods/{namespace}/{id}/terminal` | Authenticated WebSocket upgrade for an owned running workload |

Use generated opaque workload IDs and bounded same-origin JSON creation requests; reject extra configuration fields such as image, owner, container, or arbitrary PodSpec. Disabled config returns `{enabled:false}` without catalog data; other debug APIs return a feature-disabled error and perform no Kubernetes operations. Return sanitized errors without session or OAuth tokens. Terminal output is transported but not recorded or logged by the application.

Use the current restricted security baseline: non-root, RuntimeDefault seccomp, no privilege escalation, drop all capabilities, no host namespaces/volumes, and `automountServiceAccountToken: false`. Mount a bounded writable `emptyDir` at `/tmp` with `HOME=/tmp` and use a read-only root filesystem. Set resource requests/limits (initially 10m/32Mi requests and 250m/128Mi limits, `/tmp` size limit 64Mi). Do not set a Pod UID, allowing OpenShift SCC admission to assign one. Privileged tools are outside the initial catalog contract.

When enabled, extend existing namespace Roles with Jobs `list`, Pods `get`, and `pods/exec` `create`; retain existing verbs. Use client-go's POST/SPDY exec upstream initially, so upstream WebSocket GET permissions are unnecessary. If target-cluster validation requires another upstream transport, document and test any additional verb before adding it. Do not grant direct Pod create/delete, secrets access, or new cluster-wide write permissions. RBAC cannot limit exec by owner labels, so ownership is enforced by the application before each exec operation.

### 5. Browser terminal transport and live authorization

Use `@xterm/xterm` and `@xterm/addon-fit` for terminal rendering, keyboard input, and resize observation. Connect an authenticated same-origin WebSocket with the existing HttpOnly session cookie; do not put credentials in the URL or browser storage. Validate exact trusted Origin before upgrading, including GET requests. Allow one active terminal per UI panel; reconnect creates a fresh exec shell, not a resumed process.

Use bounded JSON frames: browser `input` with a string or `resize` with positive bounded rows/columns; server `output`, `error`, and `exit`. Output data is Base64-encoded to preserve arbitrary terminal bytes and UTF-8 sequences split across writes; the browser decodes it incrementally. Limit message size and resize values, reject unknown frame types, and bound queues/backpressure. Never interpret browser input in the backend shell: feed it to the authorized container's TTY through client-go `remotecommand` with stdin/stdout enabled, TTY true, and stderr multiplexed into stdout. Shell argv comes only from the Job's creation-time configuration. Ping/pong deadlines and cancellation release sockets, exec streams, goroutines, and subscriptions on either-side disconnect, server shutdown, or resource deletion. Clear HTTP request deadlines for an accepted upgraded connection without removing normal HTTP request limits globally; document proxy WebSocket and idle-timeout requirements.

Extend the authentication layer with a stream authorization guard bound to the exact original session. Check at least every 30 seconds; retain existing OpenShift freshness rules so expired authorization snapshots are revalidated before further access. Stop forwarding and close on logout, session expiry, failed authorization verification, namespace loss, owner mismatch, or workload termination. Deliver local logout revocation to open streams immediately rather than relying solely on browser behavior. Backend restart drops transport and login sessions; after re-login the same owner can discover and reconnect to still-running resources.

Alternative: a terminal server in every debug image. Rejected because it adds exposed services and per-image authentication; Kubernetes exec reuses the backend trust boundary.

### 6. Initial curl image

Implement `Containerfile.debug-curl` independently of `Containerfile.probe`, initially using the same fixed curl base version already present in the repository. Override the upstream curl entrypoint and keep the container idle while individual exec shells run:

```Containerfile
FROM curlimages/curl:8.16.0

USER 100:101
ENV HOME=/tmp
WORKDIR /tmp

ENTRYPOINT []
CMD ["/bin/sh", "-c", "trap 'exit 0' TERM INT; while :; do sleep 3600 & wait $!; done"]
```

The numeric image user supports Kubernetes non-root verification. The Pod does not force that UID; shell/curl must also work with an arbitrary OpenShift-assigned UID and writable `/tmp`. Do not install packages at runtime. Verify CA certificates, HTTPS verification, shell availability, repeated exec sessions, signal handling, and compatibility with a read-only root filesystem. Shell exit leaves the idle process running. The Job controller controls maximum runtime; the image does not implement its own competing timeout.

Document local build/tag, explicit registry publication, Helm catalog configuration, target-namespace pull secrets, and a sample `curl -v https://example.org`. Image build validation belongs to implementation; the Containerfile above is a proposed definition, not an already tested artifact. Review base-version security updates during implementation and keep the selected production version pinned.

## Risks / Trade-offs

- [Interactive shell is more powerful than fixed curl requests] → Limit to administrator-approved images and authorized namespaces, use restricted Pods, and enforce ownership at every endpoint; document backend-ServiceAccount execution.
- [Shared local credentials cannot identify individual humans] → Treat the local account as one owner and document personal OpenShift login for individual isolation.
- [Exec authorization would otherwise outlive an HTTP request] → Add server-side stream revocation and periodic session/project verification with fail-closed behavior.
- [Jobs and TTL controllers are eventually consistent] → Display waiting/terminating states, require functioning controllers, and validate deadlines with the backend stopped.
- [Proxy/SPDY compatibility or restrictive SCCs can prevent terminals] → Test a real target cluster, preserve strict TLS, and document required proxy upgrades and image constraints.
- [A disconnected exec shell can leave processes behind] → Do not promise session resumption or cleanup of every child process; workload deletion and the mandatory deadline bound their lifetime.
- [User-selected labels could imitate management metadata] → Reserve all internal metadata, offer no custom debug-Pod metadata in this change, and check Job UID ownership before exec/deletion.
- [Resource multiplication by repeated launches] → Apply CPU/memory/tmp limits to every debug workload and retain cluster ResourceQuota enforcement; per-user configurable concurrency quotas are deferred.

## Migration Plan

1. Ship the new page, backend, and chart with `debugPods.enabled=false`; existing installs get no new exec grants by default.
2. Build and validate the curl debug image, then publish it through the installation's normal image delivery process.
3. Configure the image catalog, target-namespace pull secrets, and deadlines; enable the feature through a Helm upgrade that also installs the additional namespaced RBAC.
4. Validate two personal identities, terminal behavior, revoked access, manual deletion, and expiration with the backend unavailable on Kubernetes/OpenShift.
5. To roll back, disable the feature and restart/upgrade the backend to close streams. Existing debug Jobs retain deadlines and TTL and eventually disappear; manually delete labeled Jobs if immediate removal is desired. Removing the chart does not synchronously remove independently created debug workloads.

## Open Questions

No product decisions block implementation. Real-cluster acceptance must verify the selected image under target SCCs, POST/SPDY exec support, WebSocket proxy behavior, and functioning Job/TTL controllers. Resolve compatibility problems without weakening ownership, authorization, TLS verification, or the mandatory runtime bound.
