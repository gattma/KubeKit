# openshift-login Specification

## Purpose
TBD - created by archiving change optional-openshift-login. Update Purpose after archive.

## Requirements

### Requirement: Optional login preserves local authentication
The system SHALL disable OpenShift authentication by default. When enabled it SHALL offer both local Secret-backed login and an explicit OpenShift login action. Provider availability SHALL be obtained from the backend without authentication or disclosure of secrets.

#### Scenario: Default installation
- **WHEN** OpenShift authentication is disabled
- **THEN** local login works without OpenShift configuration or API availability and OpenShift login endpoints cannot initiate authentication

#### Scenario: Both methods enabled
- **WHEN** OpenShift authentication is configured and enabled
- **THEN** the login page offers both login methods and local login remains usable during an OpenShift outage

### Requirement: Validated Helm configuration
The chart and backend SHALL require an HTTPS public origin, trusted OAuth endpoint, registered client ID, existing client-secret reference, and nonempty allowed-groups list when OpenShift login is enabled. The callback SHALL be fixed at `/api/auth/openshift/callback` on that public origin. Insecure HTTP mode SHALL be incompatible with enabled OpenShift login. OAuth credentials SHALL be mounted only when enabled. The local credentials Secret SHALL remain required.

#### Scenario: Missing enabled configuration
- **WHEN** OpenShift login is enabled with missing required values or malformed or insecure URLs
- **THEN** chart validation or backend startup rejects the configuration with an actionable error without disclosing credentials

#### Scenario: Plain Kubernetes installation
- **WHEN** the default chart is rendered without OpenShift configuration
- **THEN** it requires no OpenShift API resources or OAuth credentials

### Requirement: Browser-bound OAuth login
The backend SHALL exchange authorization codes server-side and accept only callbacks bound to an unexpired, single-use, browser-specific state transaction. The transaction SHALL expire after five minutes. TLS verification SHALL remain enabled. The system SHALL use fixed local destinations after completion and SHALL sanitize authentication errors.

#### Scenario: Successful callback
- **WHEN** a browser returns a valid code and matching state for its active transaction and identity verification succeeds
- **THEN** the transaction is consumed and the backend issues an application session before redirecting to the application

#### Scenario: Invalid transaction
- **WHEN** a callback has missing, mismatched, expired, replayed, or differently browser-bound state
- **THEN** authentication fails without creating a session

#### Scenario: Provider denial or transport failure
- **WHEN** OpenShift denies authorization or code exchange or TLS verification fails
- **THEN** no OpenShift session is issued and the login page offers a sanitized error and both configured login methods

### Requirement: Authoritative group admission
The backend SHALL obtain the user's identity and authoritative groups from OpenShift using the user's OAuth token. It SHALL admit the user only when at least one group matches configured `allowedGroups`. Client-supplied identity or group claims SHALL NOT authorize access.

#### Scenario: Allowed user
- **WHEN** OpenShift returns membership in a configured group
- **THEN** the user can receive an OpenShift session with their own identity

#### Scenario: Rejected or unverifiable membership
- **WHEN** no allowed group matches or authoritative identity/group information cannot be obtained
- **THEN** no application session is created for that OAuth login

### Requirement: Provider-aware secure session lifecycle
Sessions SHALL record provider and individual identity independently of display names. Tokens SHALL remain server-side and SHALL NOT appear in application responses, browser storage, URLs, or logs. Sessions SHALL expire within eight hours and no later than known OAuth token expiry. Logout and restart SHALL discard session state. Local logout SHALL NOT require terminating the OpenShift SSO session.

#### Scenario: Current identity
- **WHEN** an OpenShift user requests the current session
- **THEN** it reports that user's display name, provider, expiry, and derived UI capabilities without the OAuth token

#### Scenario: Logout
- **WHEN** a user logs out successfully
- **THEN** the application session and its token reference are discarded and the cookie is cleared

#### Scenario: Identical usernames
- **WHEN** an OpenShift user has the same display name as the configured local administrator
- **THEN** the session retains OpenShift restrictions and receives no local-provider privileges
