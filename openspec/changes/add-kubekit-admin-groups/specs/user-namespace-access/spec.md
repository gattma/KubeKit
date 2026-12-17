# Spec Delta

## MODIFIED Requirements

### Requirement: Personal namespace intersection
Ordinary OpenShift sessions SHALL receive the intersection of `allowedNamespaces` and all projects visible using the user's token, completing pagination before publishing the snapshot. Local and OpenShift admins SHALL receive exactly `allowedNamespaces` without a Projects API lookup.

#### Scenario: Different users
- **WHEN** configured namespaces are `team-a` and `team-b`, and an ordinary user sees only `team-b` and `team-c` in OpenShift
- **THEN** the application's namespace list contains only `team-b`

#### Scenario: No matching projects
- **WHEN** an ordinary user's projects do not intersect configured namespaces
- **THEN** the list is empty and the application explains that no configured namespaces are accessible

#### Scenario: Local administrator
- **WHEN** a local session requests namespaces
- **THEN** it receives all configured namespaces without an OpenShift API request

#### Scenario: Admin without projects
- **WHEN** an OpenShift admin has no visible projects
- **THEN** all and only configured namespaces are available

### Requirement: Authorization freshness and failure handling
At 60 seconds of snapshot age the backend SHALL revalidate OpenShift identity, admission, admin membership and, for resulting ordinary users, project visibility before serving protected requests. It SHALL NOT use stale grants or resurrect logged-out sessions. Token rejection or loss of all qualifying groups SHALL invalidate the session with 401; upstream verification failures SHALL return sanitized 503.

#### Scenario: Project access revoked
- **WHEN** an ordinary user's project visibility is revoked and a protected request occurs after 60 seconds
- **THEN** refreshed access excludes that project and its protected data

#### Scenario: Verification outage
- **WHEN** an expired snapshot requires identity or project verification that cannot complete
- **THEN** the request returns 503 without protected data or fallback to configured namespaces

#### Scenario: Group removal or token rejection
- **WHEN** neither list matches on refresh or the token is rejected
- **THEN** the session is invalidated and the request returns 401

#### Scenario: Demotion
- **WHEN** only an allowed group remains on refresh
- **THEN** the triggering request requires ordinary project and action permissions and the session loses admin capabilities even if namespace names are unchanged

#### Scenario: Promotion
- **WHEN** an ordinary user gains verified admin membership on refresh
- **THEN** the current request and refreshed UI capabilities reflect admin rights

### Requirement: Namespace checks on direct operations
The backend SHALL enforce authorized namespaces for service lists, pod-label lists and new test sources even for direct API calls. Unauthorized operations SHALL return 403 without starting jobs. Ordinary OpenShift users SHALL additionally pass per-action authorization. All operations SHALL retain ServiceAccount execution and functional validation.

#### Scenario: Forged namespace request
- **WHEN** an ordinary user targets a personally inaccessible namespace or an admin targets an unconfigured namespace for services, labels or test submission
- **THEN** the backend returns 403 and performs no namespace operation

#### Scenario: Visible project with limited native permissions
- **WHEN** an ordinary user submits a valid test without personal Job creation permission
- **THEN** the backend returns 403 without creating a Job

#### Scenario: Revocation after submission
- **WHEN** access is revoked after a test was accepted
- **THEN** the job can complete and be cleaned up while result access follows refreshed authorization

### Requirement: Namespace-filtered history and topology
The backend SHALL filter collections and individual results by source namespace and return 404 for inaccessible IDs. Topology SHALL use only authorized namespaces without leaking hidden names, labels, counts, errors or edges. Only ordinary OpenShift sessions SHALL require personal action permissions. Users authorized for the same namespace SHALL share its results.

#### Scenario: Hidden test ID
- **WHEN** a user requests a collection or known ID from an inaccessible namespace
- **THEN** the collection omits it and individual access returns 404

#### Scenario: Mixed-visibility topology
- **WHEN** visible policies reference hidden peers
- **THEN** only visible nodes and connections appear without hidden details

#### Scenario: Visible namespace without native read permission
- **WHEN** an ordinary user lacks NetworkPolicy list or Pod log read permission respectively
- **THEN** the corresponding topology or results are hidden

### Requirement: SealedSecrets access respects privilege boundaries
Inventory SHALL use authorized namespaces and require personal `list sealedsecrets.bitnami.com` for ordinary OpenShift users only. When enabled, public certificates SHALL remain available to authenticated users and private controller-key access SHALL require local or verified OpenShift admin privileges. The UI SHALL offer decryption only for supported objects with confirmed access.

#### Scenario: Restricted inventory
- **WHEN** an ordinary OpenShift user requests inventory
- **THEN** only authorized namespaces with list permission contribute objects and errors

#### Scenario: OpenShift private-key request
- **WHEN** an ordinary OpenShift session requests private keys
- **THEN** the backend returns 403 without reading or returning keys

#### Scenario: Local key access retained
- **WHEN** a local administrator requests controller keys with SealedSecrets enabled
- **THEN** existing controller-key retrieval remains available

#### Scenario: OpenShift admin capability
- **WHEN** SealedSecrets is enabled and the verified session has admin rights
- **THEN** the same controller-key capability is available as for local login, without changing provider

### Requirement: Per-action Kubernetes authorization for OpenShift sessions
For ordinary OpenShift sessions the backend SHALL require every applicable permission through Kubernetes SubjectAccessReview using name, UID and groups including `system:authenticated` and `system:authenticated:oauth`. Local and verified OpenShift admins SHALL use all enabled operations without personal reviews, subject to configured namespaces, feature restrictions, ownership and backend permissions.

#### Scenario: Required permissions per action
- **WHEN** an ordinary OpenShift user performs a KubeKit action in an authorized namespace
- **THEN** the backend requires these permissions in that namespace: service list `list services`; pod labels `list pods`; start test `create jobs.batch` and `get pods/log`; view test results `get pods/log`; topology `list pods` and `list networkpolicies.networking.k8s.io`; SealedSecrets inventory and detail `list sealedsecrets.bitnami.com`, decryption additionally `get secrets` for the same namespace and name; debug inventory `list jobs.batch`; debug launch `create jobs.batch` and `create pods/exec`; debug deletion `delete jobs.batch`; debug terminal `create pods/exec`

#### Scenario: Viewer cannot start work
- **WHEN** an ordinary viewer of `team-a` without Job creation submits a test or debug launch there
- **THEN** the backend returns 403 naming the missing permission and creates no resource

#### Scenario: Permitted user
- **WHEN** every required review permits the action
- **THEN** the backend performs it using its ServiceAccount

#### Scenario: Local administrator
- **WHEN** a local session performs any action in a configured namespace
- **THEN** no SubjectAccessReview is made and existing behavior is retained

#### Scenario: Personal debug ownership
- **WHEN** an OpenShift admin without personal RBAC uses debug features in an allowed namespace
- **THEN** launch, listing, deletion and terminal access work without personal reviews for their own workloads only; foreign workloads are omitted and individual requests return 404

### Requirement: Access review freshness and failure handling
Required review results SHALL be reused for the same user, groups, namespace and permission for at most 60 seconds. Review failure SHALL return sanitized 503 without protected data or ServiceAccount fallback. Open terminals SHALL recheck current role, namespace access and any required exec permission, closing on denial or unverifiable access.

#### Scenario: Permission revoked
- **WHEN** an ordinary user's RoleBinding is removed and the review reaches 60 seconds
- **THEN** a new review denies the action

#### Scenario: Review API unavailable
- **WHEN** a required SubjectAccessReview fails
- **THEN** the request returns 503 without namespace operations

#### Scenario: Exec permission revoked during terminal session
- **WHEN** an ordinary user loses `create pods/exec` while a terminal is open
- **THEN** it closes at the next stream check after review expiry

#### Scenario: Admin demoted during terminal session
- **WHEN** the next stream refresh finds only ordinary membership without exec permission
- **THEN** the terminal closes

### Requirement: Authorization of optional egress gateway topology
KubeKit SHALL derive gateway routes only from pods in namespaces authorized for topology. Reading cluster-scoped Isovalent policies SHALL require the backend's resource-specific list permission and, only for ordinary OpenShift sessions, personal cluster-scoped list permission. Without a verified required grant KubeKit SHALL omit optional gateway data.

#### Scenario: Source selection spans visible and hidden namespaces
- **WHEN** a policy selects both authorized and inaccessible pods
- **THEN** topology and details include only authorized matches without revealing hidden selectors or identifiers

#### Scenario: No verified OpenShift grant for the optional resource
- **WHEN** an ordinary user's gateway review is denied or cannot complete
- **THEN** policies are not listed and the authorized NetworkPolicy graph stays available

#### Scenario: Access changes after a summary loads
- **WHEN** a user loses namespace access before requesting details
- **THEN** details disclose no inaccessible data from the earlier snapshot

### Requirement: Decryption follows SealedSecret detail access
When enabled, KubeKit SHALL allow local and OpenShift admins and ordinary viewers with detail access and permission to get the same-named Secret in the same namespace to explicitly decrypt supported SealedSecrets. Server requests SHALL enforce detail authorization and return values only for the selected cluster object and version. Inventory and details SHALL remain encrypted.

#### Scenario: OpenShift viewer with both permissions
- **WHEN** an ordinary viewer has namespace visibility, list permission and matching Secret read permission
- **THEN** the editor receives all values initially masked and supports editing, re-encryption and export without private keys

#### Scenario: List access only
- **WHEN** an ordinary user can list but only get another Secret
- **THEN** encrypted details remain available, the UI hides decryption and direct decryption returns 404 without reading keys

#### Scenario: Access denied or object missing
- **WHEN** the namespace is hidden, required list permission is lost or the object is deleted
- **THEN** the backend returns 404 without plaintext or controller-key lookup

#### Scenario: Authorization unavailable
- **WHEN** a required review cannot complete
- **THEN** the backend returns 503 without protected data or controller-key lookup

#### Scenario: Stale selection
- **WHEN** the resource version differs from the displayed version
- **THEN** the backend returns 409 without plaintext and the UI prompts a reload

#### Scenario: Unsupported input or unreadable field
- **WHEN** the caller supplies ciphertext, the stored manifest is unsupported or a field cannot be decrypted
- **THEN** server decryption fails without returning decrypted fields or key material
