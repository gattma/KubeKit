# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
