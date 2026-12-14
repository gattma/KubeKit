# user-namespace-access Specification

## Purpose
TBD - created by archiving change optional-openshift-login. Update Purpose after archive.

## Requirements

### Requirement: Personal namespace intersection
For OpenShift sessions the backend SHALL derive authorized namespaces as the intersection of chart `allowedNamespaces` and all projects visible through the OpenShift Projects API using that user's token. Local sessions SHALL retain the full configured namespace list. Paginated project lists SHALL be completed before publishing an authorization snapshot.

#### Scenario: Different users
- **WHEN** configured namespaces are `team-a` and `team-b`, and an admitted user sees only `team-b` and `team-c` in OpenShift
- **THEN** the application's namespace list contains only `team-b`

#### Scenario: No matching projects
- **WHEN** an admitted user's visible projects do not intersect configured namespaces
- **THEN** the application returns an empty namespace list and explains that no configured namespaces are accessible

#### Scenario: Local administrator
- **WHEN** a local session requests namespaces
- **THEN** it receives all configured namespaces without an OpenShift API request

### Requirement: Authorization freshness and failure handling
The backend SHALL revalidate OpenShift identity, group admission, and project visibility before serving protected API requests once the last successful snapshot reaches 60 seconds of age. It SHALL NOT serve protected data using an expired snapshot when verification fails. Token rejection or loss of allowed groups SHALL invalidate the session with 401; upstream verification failures SHALL return a sanitized 503. Successful refresh SHALL NOT resurrect a logged-out session.

#### Scenario: Project access revoked
- **WHEN** a project's visibility is revoked and a protected request occurs after the snapshot reaches 60 seconds of age
- **THEN** authorization is refreshed and the project and its protected data are inaccessible

#### Scenario: Verification outage
- **WHEN** a snapshot is expired and the Projects or identity API cannot be verified
- **THEN** the request returns 503 without protected data or fallback to globally configured namespaces

#### Scenario: Group removal or token rejection
- **WHEN** revalidation finds no allowed group or OpenShift rejects the token
- **THEN** the application session is invalidated and the request returns 401

### Requirement: Namespace checks on direct operations
The backend SHALL enforce the request's authorized namespaces for service lists, pod-label lists, and new test source namespaces, including direct API calls. Unauthorized namespace operations SHALL return 403 without starting jobs. For OpenShift sessions, authorized namespaces SHALL additionally pass the per-action Kubernetes authorization before any operation. Authorized operations SHALL continue to use the backend ServiceAccount and existing functional validation.

#### Scenario: Forged namespace request
- **WHEN** an OpenShift session directly requests services or pod labels or submits a test in a configured but personally inaccessible namespace
- **THEN** the backend returns 403 and performs no namespace operation

#### Scenario: Visible project with limited native permissions
- **WHEN** an admitted user submits a valid test in an authorized namespace but lacks personal Kubernetes Job creation permission
- **THEN** the backend returns 403 and does not create a Job

#### Scenario: Revocation after submission
- **WHEN** access is revoked after a test was accepted
- **THEN** the accepted job can complete and be cleaned up while subsequent result access follows refreshed namespace authorization

### Requirement: Namespace-filtered history and topology
The backend SHALL filter test collections and individual results by source namespace. Individual inaccessible test IDs SHALL return 404. Topology SHALL be collected and computed only from authorized namespaces and SHALL NOT expose inaccessible namespace names, labels, counts, errors, or edges. OpenShift sessions SHALL also pass per-action authorization. Users authorized for the same namespace SHALL retain shared visibility of its test results.

#### Scenario: Hidden test ID
- **WHEN** a user requests the test collection or a known test ID belonging to an inaccessible namespace
- **THEN** the collection omits that result and individual access returns 404

#### Scenario: Mixed-visibility topology
- **WHEN** topology includes configured namespaces with differing user visibility and policies reference hidden peers
- **THEN** the response contains only visible namespace nodes and their computed connections and does not disclose hidden namespace details

#### Scenario: Visible namespace without native read permission
- **WHEN** an OpenShift user can see a namespace but is not allowed to list its NetworkPolicies or read its Pod logs
- **THEN** topology omits that namespace and test results from it are hidden as if the namespace were inaccessible

### Requirement: SealedSecrets access respects privilege boundaries
SealedSecrets inventory SHALL be collected only from authorized namespaces; for OpenShift sessions only from those where the user may list `sealedsecrets.bitnami.com`. Public certificates SHALL remain accessible to authenticated users when the feature is enabled. Private controller-key delivery SHALL require a local-provider session, regardless of an OpenShift user's groups or project visibility. The UI SHALL offer decryption only for supported objects with confirmed decryption access.

#### Scenario: Restricted inventory
- **WHEN** an OpenShift user requests SealedSecrets inventory
- **THEN** only authorized namespaces in which the user may list SealedSecrets contribute objects and errors

#### Scenario: OpenShift private-key request
- **WHEN** any OpenShift session directly requests controller private keys
- **THEN** the backend returns 403 without reading or returning private keys

#### Scenario: Local key access retained
- **WHEN** a local administrator requests controller keys with SealedSecrets enabled
- **THEN** the existing controller-key retrieval behavior remains available

### Requirement: Per-action Kubernetes authorization for OpenShift sessions
For OpenShift sessions the backend SHALL authorize each namespace-scoped action with a Kubernetes SubjectAccessReview for the user's name, UID, and groups (including `system:authenticated` and `system:authenticated:oauth`), and SHALL perform the action only when every required permission is allowed. Local sessions SHALL NOT be reviewed.

#### Scenario: Required permissions per action
- **WHEN** an OpenShift user performs a KubeKit action in an authorized namespace
- **THEN** the backend requires these permissions in that namespace: service list `list services`; pod labels `list pods`; start test `create jobs.batch` and `get pods/log`; view test results `get pods/log`; topology `list pods` and `list networkpolicies.networking.k8s.io`; SealedSecrets inventory and detail `list sealedsecrets.bitnami.com`, decryption additionally `get secrets` for the same namespace and name; debug inventory `list jobs.batch`; debug launch `create jobs.batch` and `create pods/exec`; debug deletion `delete jobs.batch`; debug terminal `create pods/exec`

#### Scenario: Viewer cannot start work
- **WHEN** an OpenShift user who can see `team-a` but is not allowed to create Jobs there submits a connection test or debug launch for `team-a`
- **THEN** the backend returns 403 naming the missing permission and creates no Kubernetes resource

#### Scenario: Permitted user
- **WHEN** the review allows every permission the action requires
- **THEN** the backend performs the action with its ServiceAccount as before

#### Scenario: Local administrator
- **WHEN** a local session performs any action in a configured namespace
- **THEN** no SubjectAccessReview is made and existing behavior is retained

### Requirement: Access review freshness and failure handling
The backend SHALL reuse a review result for the same user, groups, namespace, and permission for at most 60 seconds. If a review cannot be completed, the request SHALL fail with a sanitized 503 without protected data and without falling back to ServiceAccount permissions. Open debug terminals SHALL re-check their review and close when it is denied or cannot be verified.

#### Scenario: Permission revoked
- **WHEN** a user's RoleBinding is removed and the user acts after the cached review reaches 60 seconds of age
- **THEN** a new review denies the action

#### Scenario: Review API unavailable
- **WHEN** the SubjectAccessReview request fails
- **THEN** the request returns 503 and performs no namespace operation

#### Scenario: Exec permission revoked during terminal session
- **WHEN** a user's `create pods/exec` permission is revoked while their debug terminal is open
- **THEN** the terminal is closed once the cached review expires and the next stream check runs

### Requirement: Authorization of optional egress gateway topology

KubeKit SHALL derive gateway routes only from pods in namespaces authorized for topology. Reading cluster-scoped Isovalent policies SHALL require the backend's resource-specific list permission and, for OpenShift sessions, the user's own cluster-scoped list permission. Without a verified grant KubeKit SHALL omit the optional gateway data.

#### Scenario: Source selection spans visible and hidden namespaces

- **WHEN** a readable gateway policy selects pods in both authorized and inaccessible namespaces
- **THEN** the topology and its details include only authorized source matches and omit raw selectors and identifiers that would reveal inaccessible namespace details

#### Scenario: No verified OpenShift grant for the optional resource

- **WHEN** the user can view the namespace topology but the cluster-scoped gateway review is denied or cannot be completed
- **THEN** KubeKit does not list the gateway policies on the user's behalf and the authorized NetworkPolicy graph stays available

#### Scenario: Access changes after a summary loads

- **WHEN** the user loses access to a namespace after loading the summary and then requests connection details
- **THEN** the detail request discloses no data about the inaccessible namespace from the earlier snapshot

### Requirement: Decryption follows SealedSecret detail access
KubeKit SHALL allow local administrators and viewers with both detail access and permission to get the same-named Secret in the same namespace to explicitly decrypt a supported SealedSecret when the feature is enabled. Each server decryption request SHALL enforce the same authorization as detail access and return values only for the selected cluster object and version. Inventory and detail responses SHALL remain encrypted.

#### Scenario: OpenShift viewer with both permissions
- **WHEN** an OpenShift viewer with namespace visibility and SealedSecret list permission requests decryption with read permission for the matching Kubernetes Secret
- **THEN** the editor receives all values for that object, initially masked, and supports editing, re-encryption and export without receiving private keys

#### Scenario: List access only
- **WHEN** an OpenShift user may list SealedSecrets but may only get another Secret
- **THEN** encrypted details remain accessible, the UI hides decryption and a direct decryption request returns 404 without reading keys

#### Scenario: Access denied or object missing
- **WHEN** a direct request targets a hidden namespace, lacks list permission after authorization refresh, or references a deleted object
- **THEN** the backend returns 404 without plaintext or controller-key lookup

#### Scenario: Authorization unavailable
- **WHEN** a required access review cannot be completed
- **THEN** the backend returns 503 without protected data or controller-key lookup

#### Scenario: Stale selection
- **WHEN** the stored resource version differs from the displayed version
- **THEN** the backend returns 409 without plaintext and the UI prompts the viewer to reload

#### Scenario: Unsupported input or unreadable field
- **WHEN** the caller supplies ciphertext, the stored manifest is unsupported or a field cannot be decrypted
- **THEN** the operation fails without returning any decrypted fields or key material
