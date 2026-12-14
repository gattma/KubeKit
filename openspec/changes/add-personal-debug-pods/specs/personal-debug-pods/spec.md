## ADDED Requirements

### Requirement: Helm-controlled approved image catalog
The system SHALL provide `debugPods.enabled` defaulting to false, `maxLifetimeSeconds` defaulting to 7200, `cleanupAfterSeconds` defaulting to 300, `imagePullSecrets`, and an image catalog through Helm. Each catalog entry SHALL have a unique ID, display name, image reference, optional description, shell argv defaulting to `/bin/sh`, and optional startup command/args arrays. Helm and the backend SHALL reject duplicate IDs, malformed entries, nonpositive or nonintegral maximum lifetimes, and negative or nonintegral cleanup retention. An empty catalog SHALL be valid and SHALL prevent new launches.

#### Scenario: Configured catalog
- **WHEN** an authenticated user opens the enabled debug page with multiple configured entries
- **THEN** the dropdown lists every configured image by display name and shows the selected image reference and optional description below the form

#### Scenario: Invalid configuration
- **WHEN** Helm rendering or backend startup receives duplicate IDs, missing image references, empty shell argv, or invalid lifecycle durations
- **THEN** configuration is rejected with an actionable error

#### Scenario: Feature disabled
- **WHEN** debug pods are disabled
- **THEN** the config endpoint returns disabled state, the page explains that the feature is disabled, no launch or terminal is offered, other debug endpoints reject operations without accessing Kubernetes, and the chart adds no debug-specific exec grants

### Requirement: Dedicated debug page and launch flow
The UI SHALL provide a **Debug-Pods** tab at `/#/debug-pods`, an image selection, a namespace selection limited to the current user's authorized namespaces, and a start action. The creation API SHALL accept only a configured image ID and authorized namespace, SHALL reject client-supplied image overrides, shell commands, ownership metadata, or PodSpecs, and SHALL execute accepted requests using the backend ServiceAccount. An accepted launch SHALL create one managed Job intended to run one debug Pod and return its identity.

#### Scenario: Start an approved image
- **WHEN** a user selects a configured image and an authorized namespace and starts a debug pod
- **THEN** one Job is created with the configured image/startup settings and the new workload appears in that user's inventory

#### Scenario: Forged launch request
- **WHEN** a client submits an unknown image ID or overrides an image, shell command, or ownership field
- **THEN** the request is rejected without creating a workload

#### Scenario: Inaccessible namespace
- **WHEN** a user submits a debug launch in a namespace outside the request's current authorized namespace set
- **THEN** the API returns 403 without accessing or creating resources in that namespace

#### Scenario: Empty available choices
- **WHEN** there are no configured images or the user has no accessible configured namespace
- **THEN** the UI explains the missing choice and disables starting

### Requirement: Stable personal ownership
The backend SHALL derive debug ownership from authenticated provider and stable user ID, independently of display names and session identifiers, and SHALL persist it with installation identity on managed Kubernetes resources. Listing, individual access, deletion, and terminal opening SHALL expose only resources owned by the current identity in currently authorized namespaces. Inaccessible individual resources SHALL return 404 without disclosing whether another user's resource exists. A shared local login SHALL represent one owner.

#### Scenario: Two users in the same namespace
- **WHEN** two OpenShift users have access to the same namespace and each launches a debug workload
- **THEN** each sees only their own workload and neither can open or delete the other's workload through direct API calls

#### Scenario: Provider separation
- **WHEN** a local login and OpenShift login have the same display name
- **THEN** their debug ownership remains distinct

#### Scenario: Re-login after backend restart
- **WHEN** a user signs in again after logout or backend restart while their Job still exists
- **THEN** their workload is discoverable with the same ownership and original expiration

#### Scenario: Namespace access revoked
- **WHEN** refreshed authorization removes a namespace containing the user's debug workload
- **THEN** inventory omits it and individual access is denied while controller-driven expiration and cleanup continue

#### Scenario: Different installation
- **WHEN** the same identity uses another KubeKit Helm installation sharing a namespace
- **THEN** that installation does not manage or expose the first installation's debug workloads

### Requirement: Kubernetes-backed personal inventory
KubeKit SHALL list owned Kubernetes Jobs from creation through cleanup, including those awaiting a Pod. It SHALL return namespace, Job and available Pod identity, image, creation/start times, state, deadline and available diagnostics. Hidden namespaces and other owners SHALL contribute no entries, counts or errors. The UI SHALL flag stale or incomplete results and follow the refresh rules in `debug-pods-page`.

#### Scenario: Return to the inventory
- **WHEN** the user revisits the page within the same authenticated tab and access context
- **THEN** the last snapshot remains visible until manual refresh or a successful launch or deletion triggers a single refresh

#### Scenario: Image pull failure
- **WHEN** an owned debug container is waiting with `ImagePullBackOff`
- **THEN** the inventory displays its namespace, configured image, and waiting reason, and disables terminal access

#### Scenario: Job before Pod creation
- **WHEN** an owned Job exists but has no corresponding Pod yet
- **THEN** inventory shows a waiting workload rather than omitting it

#### Scenario: Partial Kubernetes failure
- **WHEN** one authorized namespace cannot be listed while another can
- **THEN** available owned entries remain visible with an explicit namespace error and the UI does not claim the inventory is complete

### Requirement: Mandatory runtime and automatic cleanup
Every debug Job SHALL use the configured maximum lifetime as `activeDeadlineSeconds`, `backoffLimit: 0`, Pod `restartPolicy: Never`, and configured `ttlSecondsAfterFinished`. Runtime SHALL include scheduling and startup from Job start, SHALL NOT be renewed by terminal activity, and SHALL remain enforced through Kubernetes when the backend stops. Completed or expired Jobs and owned Pods SHALL be removed by Kubernetes after retention subject to controller processing. The UI SHALL show remaining time once Job start is known and identify deadline expiration.

#### Scenario: Expiration without backend
- **WHEN** a running debug Job reaches its configured active deadline while KubeKit is stopped
- **THEN** Kubernetes terminates its workload without replacement and subsequently removes the Job and Pods through TTL cleanup

#### Scenario: Terminal reconnection
- **WHEN** a user disconnects and reconnects a terminal or signs in again
- **THEN** the existing Job retains its original active deadline

#### Scenario: Configuration changed after launch
- **WHEN** Helm changes maximum lifetime or removes an image entry after a Job was created
- **THEN** the existing Job keeps its original deadline and launch/shell settings and remains manageable by its authorized owner while the feature remains enabled

### Requirement: Explicit workload deletion
The UI SHALL provide **Beenden / Löschen** for each owned workload, including failed workloads. The backend SHALL verify installation and owner before deleting the Job with UID preconditions and cascading Pod deletion, SHALL close associated terminal connections, and SHALL report termination until resources disappear. Retrying deletion after the workload is absent SHALL be harmless. Workloads of other users, installations, and connection tests SHALL NOT be affected.

#### Scenario: Delete a running debug pod
- **WHEN** its owner selects **Beenden / Löschen**
- **THEN** deletion is initiated for that Job and its Pods, open terminals are closed, and no replacement debug workload is started

#### Scenario: Deletion race
- **WHEN** a resolved Job was replaced with another UID before deletion
- **THEN** the request does not delete the replacement resource

### Requirement: Restricted workload and namespace-scoped permissions
Debug Pods SHALL run non-root without a forced Pod UID, privilege escalation, Linux capabilities, host access, or an automounted ServiceAccount token, using RuntimeDefault seccomp and a read-only root filesystem with bounded writable `/tmp`. They SHALL have CPU/memory requests and limits. Debug-specific backend permissions SHALL be granted only when enabled and only in configured namespaces; exec targets SHALL be limited by application ownership checks to the managed debug container. Pull-secret references SHALL resolve in the target namespace.

#### Scenario: Restricted launch
- **WHEN** a debug Job is created
- **THEN** its Pod template uses the restricted profile, configured pull-secret names, and resource limits without copying the backend's credentials

#### Scenario: Default chart
- **WHEN** the chart is rendered with debug pods disabled
- **THEN** it grants no additional debug exec permissions and existing application permissions retain their behavior
