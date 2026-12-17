# Spec Delta

## MODIFIED Requirements

### Requirement: Validated Helm configuration
With OpenShift enabled, chart and backend SHALL require an HTTPS public origin, trusted OAuth endpoint, registered client ID, existing client-secret reference and at least one group across `allowedGroups` and `adminGroups`. Both lists SHALL contain only nonblank strings; `adminGroups` defaults to empty. The callback SHALL use `/api/auth/openshift/callback` on that origin. HTTP mode is forbidden. Mount OAuth credentials only when enabled. Always require the local Secret.

#### Scenario: Missing enabled configuration
- **WHEN** required values are missing, both lists are empty, a list is malformed or URLs are insecure or malformed
- **THEN** rendering and backend startup reject invalid configuration with actionable errors without disclosing credentials

#### Scenario: Plain Kubernetes installation
- **WHEN** the default chart is rendered without OpenShift configuration
- **THEN** it requires no OpenShift API resources or OAuth credentials

#### Scenario: Admin-only installation
- **WHEN** only `auth.openshift.adminGroups` contains groups and other required settings are valid
- **THEN** rendering and startup succeed

### Requirement: Authoritative group admission
The backend SHALL obtain identity and authoritative groups from OpenShift using the user's OAuth token. An exact, case-sensitive `adminGroups` match SHALL grant a KubeKit admin session, otherwise an `allowedGroups` match SHALL grant an ordinary session. Client-supplied claims SHALL NOT authorize access.

#### Scenario: Allowed user
- **WHEN** OpenShift returns membership only in an allowed group and adminGroups is absent or does not match
- **THEN** the user receives an ordinary OpenShift session with their own identity

#### Scenario: Admin precedence
- **WHEN** a verified admin group matches with or without an allowed group match
- **THEN** the user receives admin privileges while retaining the OpenShift provider and individual identity

#### Scenario: Rejected or unverifiable membership
- **WHEN** neither list matches or identity or groups cannot be verified
- **THEN** no application session is created for that OAuth login
