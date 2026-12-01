# Validation evidence

Date: 2026-11-13.

## Automated and local runtime checks

- `go test -race ./...`: passed, including ownership/namespace checks, strict launch validation, resource security/lifecycle, real HTTP/WebSocket handshake and streaming tests, session revocation, expired sessions, failed OpenShift verification, namespace loss, malformed frames, and cancellation cleanup. Opt-in cluster acceptance is skipped in the normal suite.
- `go vet ./...`: passed.
- `npm run build` in `web`: passed. Vite still reports the existing large SealedSecrets chunk; the debug page is loaded as a separate chunk.
- `node --import tsx --test src/authFetch.test.ts` in `web`: passed.
- `node tests/helm-debug-pods.mjs`: passed enabled/disabled rendering, conditional namespace-only permissions, serialized configuration, duplicate/malformed catalogs, and lifecycle validation.
- `node tests/helm-openshift.mjs`: passed existing authentication chart regression checks.
- `helm lint charts/connection-master --set auth.existingSecret=kubekit-auth --set 'allowedNamespaces={team-a,team-b}' --set debugPods.enabled=true`: passed.
- `openspec validate add-personal-debug-pods --strict`: passed.

## Image

`docker build -f Containerfile.debug-curl -t kubekit-debug-curl:acceptance .` succeeded for linux/arm64. The upstream version is the fixed `curlimages/curl:8.16.0` already used by the probe. No registry publication was performed.

A local Docker invocation with `--read-only --cap-drop=ALL --user 100123:100123 --tmpfs /tmp:rw,nosuid,nodev,mode=1777` confirmed `/bin/sh`, curl 8.16.0, installed CA certificates, and writable `/tmp`. A request to `https://example.org` returned HTTP 200; `https://self-signed.badssl.com` failed with expected curl exit code 60 without disabling certificate validation. Repeated exec shells and signal-based workload termination were exercised in Kubernetes.

## Browser and real Kubernetes

Used the already configured local `kind-ai-ops-poc` context (Kubernetes v1.32.2, linux/arm64), with the locally built image loaded into that cluster. Each run created a generated `kubekit-debug-acceptance-*` namespace enforcing the Kubernetes `restricted` Pod Security Standard; cleanup deleted that namespace. Existing application deployments were not upgraded.

The opt-in test `TestDebugClusterAcceptance` passed with a real client-go Kubernetes client, Go HTTP backend, and native Job/TTL controllers. With `KUBEKIT_PLAYWRIGHT_MODULE` supplied, it also ran the production web build in headless Google Chrome through Playwright:

- Real image selection, namespace selection, Job creation, Pod readiness, and personal inventory.
- Browser WebSocket to backend and real POST/SPDY exec to the Kubernetes API.
- Interactive `curl --version` and an HTTP request to the cluster's Kubernetes service HTTPS port, which deliberately returns an HTTP error response to plaintext HTTP. This gives a cluster-internal target independent of public internet access. HTTPS certificate behavior was tested separately in Docker.
- Resize, Ctrl+C interrupt, shell exit, and a fresh shell in the same container.
- All generated xterm styles carry the frontend's per-document nonce; no CSP violations or JavaScript runtime errors. Initial/expired-session HTTP 401 responses are expected authentication behavior.
- Explicitly injected inventory HTTP failures, partial namespace errors, and ImagePullBackOff verify stale/incomplete/error presentation and disabled terminal actions. An injected filtered namespace snapshot verifies terminal UI disposal. These UI failure injections do not claim a real image pull failure or OpenShift namespace revocation in the cluster.
- Manual deletion and removal of the terminal panel, and server-side logout revocation from another browser tab.
- Separate simulated personal OpenShift session identities in a shared real namespace only see their own Jobs; foreign terminal/deletion requests return 404.
- A fresh backend/auth instance using the same stable identity reconnects to an existing workload through real SPDY exec.
- Native active deadline and TTL remove an eight-second Job and its Pods with the HTTP backend stopped. A second cluster run without the browser explicitly observed `DeadlineExceeded`, verified no replacement Pods, confirmed cascading manual deletion, and checked that reconnect preserves the original Job start time and deadline.

The browser check discovered and corrected off-screen terminal initialization and xterm 6's viewport stylesheet bypassing its document override. The fix scopes nonce handling to terminal-created DOM nodes; the global CSP remains strict. Test input waits for BusyBox's prompt/cursor-position handshake before issuing the next command.

## Outstanding target-environment acceptance

Task 6.2 remains open for validation against the intended OpenShift installation: real OAuth users/groups, the configured SCC assigning an arbitrary UID, and the actual HTTPS Route/Ingress/proxy with long-lived WebSocket/SPDY transport. The local cluster is Kubernetes, not OpenShift; Docker arbitrary-UID tests and local simulated identities do not establish SCC or OAuth compatibility. The real deployment proxy was not exercised. Follow `tests/debug-pods-smoke.md` before enabling the feature there.

No production deployment, external image publication, or OpenShift configuration change was made.
