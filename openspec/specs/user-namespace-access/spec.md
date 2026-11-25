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
The backend SHALL enforce the request's authorized namespaces for service lists, pod-label lists, and new test source namespaces, including direct API calls. Unauthorized namespace operations SHALL return 403 without starting jobs. Authorized operations SHALL continue to use the backend ServiceAccount and existing functional validation.

#### Scenario: Forged namespace request
- **WHEN** an OpenShift session directly requests services or pod labels or submits a test in a configured but personally inaccessible namespace
- **THEN** the backend returns 403 and performs no namespace operation

#### Scenario: Visible project with limited native permissions
- **WHEN** an admitted user submits a valid test in an authorized namespace but lacks personal Kubernetes Job creation permission
- **THEN** the backend executes the test using its existing ServiceAccount permissions

#### Scenario: Revocation after submission
- **WHEN** access is revoked after a test was accepted
- **THEN** the accepted job can complete and be cleaned up while subsequent result access follows refreshed namespace authorization

### Requirement: Namespace-filtered history and topology
The backend SHALL filter test collections and individual results by source namespace. Individual inaccessible test IDs SHALL return 404. Topology SHALL be collected and computed only from authorized namespaces and SHALL NOT expose inaccessible namespace names, labels, counts, errors, or edges. Users authorized for the same namespace SHALL retain shared visibility of its test results.

#### Scenario: Hidden test ID
- **WHEN** a user requests the test collection or a known test ID belonging to an inaccessible namespace
- **THEN** the collection omits that result and individual access returns 404

#### Scenario: Mixed-visibility topology
- **WHEN** topology includes configured namespaces with differing user visibility and policies reference hidden peers
- **THEN** the response contains only visible namespace nodes and their computed connections and does not disclose hidden namespace details

### Requirement: SealedSecrets access respects privilege boundaries
SealedSecrets inventory SHALL be collected only from authorized namespaces. Public certificates SHALL remain accessible to authenticated users when the feature is enabled. Private controller-key delivery SHALL require a local-provider session, regardless of an OpenShift user's groups or project visibility. The UI SHALL expose decryption actions only when the session has that capability.

#### Scenario: Restricted inventory
- **WHEN** an OpenShift user requests SealedSecrets inventory
- **THEN** only authorized namespaces contribute objects and errors

#### Scenario: OpenShift private-key request
- **WHEN** any OpenShift session directly requests controller private keys
- **THEN** the backend returns 403 without reading or returning private keys and the UI offers no decryption action

#### Scenario: Local key access retained
- **WHEN** a local administrator requests controller keys with SealedSecrets enabled
- **THEN** the existing controller-key retrieval behavior remains available
