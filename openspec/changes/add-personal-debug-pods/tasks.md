## 1. Configuration and Helm integration

- [x] 1.1 Add typed debug configuration and startup validation for enabled state, unique catalog IDs, image references, shell/startup argv, lifecycle durations, pull-secret names, and installation identity.
- [x] 1.2 Extend Helm values and templates with disabled-by-default debug configuration, structured JSON delivery, validation, and conditional namespace-scoped Jobs list, Pods get, and pods/exec create permissions.
- [x] 1.3 Add configuration and chart checks for defaults, enabled/disabled rendering, empty catalog, malformed entries, duplicate IDs, invalid durations, and absence of new cluster-wide write or unnecessary Pod/Secret permissions.

## 2. Owned Kubernetes workloads and API

- [x] 2.1 Implement provider-qualified stable owner fingerprints, installation-scoped managed metadata, opaque workload IDs, and reusable current-namespace/owner checks without changing shared connection-test behavior.
- [x] 2.2 Build one-Pod non-retrying debug Jobs with active deadlines, TTL cleanup, immutable launch/shell metadata, restricted security settings, resource limits, writable bounded /tmp, and target-namespace pull secrets.
- [x] 2.3 Implement config and strict JSON create endpoints accepting only image ID and authorized namespace, with enabled-state checks and sanitized validation/Kubernetes errors.
- [x] 2.4 Implement Kubernetes-backed personal inventory including Jobs without Pods, container diagnostics, Job start/expiry, terminal eligibility, completed/terminating states, and explicit namespace-scoped errors.
- [x] 2.5 Implement authorized cascading Job deletion with UID preconditions, harmless absent-resource retries, and a hook to cancel attached terminal streams.
- [x] 2.6 Add backend tests for two owners in one namespace, equal names across providers, local-account semantics, cross-installation isolation, denied source namespaces, hidden IDs, metadata/request forgery, restart/re-login discovery, creation-time configuration retention, and deletion races.

## 3. Terminal streaming and live authorization

- [x] 3.1 Add a maintained Go WebSocket transport and an authenticated terminal endpoint with exact Origin checking, cookie-only authentication, feature/owner/namespace checks, Pod-to-Job UID verification, and a fixed debug-container target.
- [x] 3.2 Implement client-go POST/SPDY exec with configured shell argv, TTY input/output, bounded input/resize/output/error/exit frames, dimension validation, backpressure, and normal HTTP versus upgraded-stream deadline handling.
- [x] 3.3 Add session-bound stream registration, immediate logout cancellation, checks at least every 30 seconds with existing OpenShift freshness rules, and fail-closed cancellation on expiry, authorization failure, namespace loss, or workload identity/termination changes.
- [x] 3.4 Implement heartbeat/disconnect detection and cancellation that releases exec streams, WebSockets, and goroutines on client disconnect, shutdown, deletion, or deadline completion.
- [x] 3.5 Add meaningful transport/auth tests for missing/cross Origin, unauthenticated/foreign-owner handshakes, substituted Pod/container targets, resize/Ctrl+C forwarding, malformed frames, open-stream logout/expiry/revocation/outage, workload deletion, and disconnect cleanup.

## 4. Debug page and browser terminal

- [x] 4.1 Add the Debug-Pods navigation tab and /#/debug-pods page with configured image catalog, image/namespace selection, launch action, and disabled/empty/loading/error states.
- [x] 4.2 Add personal workload inventory with five-second active-page refresh, namespace/image/status/remaining lifetime, startup diagnostics, terminal eligibility, and Beenden / Löschen actions.
- [x] 4.3 Integrate @xterm/xterm and its fit addon with interactive WebSocket input/output, resize, Ctrl+C, exit/disconnect indicators, and explicit fresh-shell reconnection.
- [x] 4.4 Dispose terminal objects, subscriptions, timers, sockets, and pending requests on page/resource/session/access changes; handle feature disablement and ensure terminal rendering works under the application's CSP without a blanket policy relaxation.
- [x] 4.5 Verify the browser flow for launch, terminal command, resize/interrupt, shell exit/reopen, stale/partial inventory, failed image pull, deletion, logout in another tab, and revoked namespace access.

## 5. curl debug image and operator documentation

- [x] 5.1 Add Containerfile.debug-curl based on a reviewed fixed curl-image version, numeric non-root default user, HOME/workdir under /tmp, reset entrypoint, and signal-aware idle main process as outlined in design.md.
- [x] 5.2 Build and verify shell/curl availability, HTTPS CA validation, repeated exec sessions, signal termination, read-only root filesystem, and arbitrary non-root UID operation with writable /tmp; record any unavailable image-runtime checks.
- [x] 5.3 Document image build/tag/publication commands, example Helm catalog and deadlines, namespace-local pull secrets, terminal/proxy prerequisites, curl usage, ownership semantics for shared local versus personal OpenShift logins, and deletion/expiration/rollback behavior.

## 6. Integration validation and acceptance evidence

- [x] 6.1 Run go test -race ./... and go vet ./..., the web production build, and the relevant authentication/namespace and Helm rendering regression checks; correct failures introduced by the feature.
- [ ] 6.2 Add and execute target-cluster acceptance steps for catalog selection, two users sharing a namespace, foreign direct API/terminal/delete attempts, restricted OpenShift UID/SCC behavior, and WebSocket-to-SPDY exec through the deployment proxy.
- [x] 6.3 Validate manual deletion and automatic deadline/TTL cleanup with a shortened configured lifetime, including backend downtime and reconnection after restart; verify no debug Pod replacement and no deadline extension.
- [x] 6.4 Record validation evidence and material environment limitations without marking unavailable real-cluster checks as passed.
