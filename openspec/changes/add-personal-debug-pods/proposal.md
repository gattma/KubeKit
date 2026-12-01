## Why

KubeKit currently runs predefined, short-lived connection tests but cannot provide an interactive diagnostic shell. Users need to start approved debug images in authorized namespaces, work in a browser terminal, and manage their own debug pods without leaving long-lived resources behind.

## What Changes

- Add a dedicated **Debug-Pods** tab at `/#/debug-pods`, with an image catalog, namespace selector, personal inventory, status, remaining lifetime, browser terminal, and **Beenden / Löschen** action.
- Define approved debug images, descriptions, shell commands, optional startup commands, maximum lifetime, and cleanup retention through Helm. Disable the feature by default.
- Start one non-retrying Kubernetes Job with one debug pod per request; enforce runtime limits and eventual cleanup through Kubernetes controllers independently of backend availability.
- Persist ownership using the authenticated provider and stable user identity; expose only personally owned resources in currently authorized namespaces, including direct terminal and deletion requests.
- Provide an authenticated browser terminal with interactive input, output, resize, and interruption, and revoke terminal access when the session or namespace authorization is lost.
- Add `Containerfile.debug-curl` for a non-root curl image with a shell and a persistent idle process, plus build and deployment documentation.

## Capabilities

### New Capabilities

- `personal-debug-pods`: Helm-controlled image catalog, dedicated UI, personal ownership, namespace authorization, creation, inventory, deletion, deadlines, and cleanup.
- `debug-pod-terminal`: Browser terminal transport, Kubernetes exec, terminal behavior, authorization, and connection lifecycle.
- `curl-debug-image`: Reproducible curl debug image definition, shell/idle behavior, and compatibility with the debug pod security profile.

### Modified Capabilities

None. There are no main capability specifications in `openspec/specs/`. The namespace and authentication rules from the completed `optional-openshift-login` change remain applicable; debug resources add stricter personal ownership checks.

## Impact

Go backend configuration, Kubernetes resource handlers, authentication/session lifecycle integration, React navigation and terminal UI, Helm configuration and namespace-scoped RBAC, image build documentation, and acceptance tests. Add a browser terminal library such as `@xterm/xterm` with its fit addon and a Go WebSocket transport; reuse client-go exec streaming. The backend ServiceAccount gains Job listing, Pod reads, and Pod exec access only in configured namespaces. Existing connection-test behavior and shared test history remain unchanged.
