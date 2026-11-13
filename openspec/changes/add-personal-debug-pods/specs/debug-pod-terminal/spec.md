## ADDED Requirements

### Requirement: Interactive browser terminal
The debug page SHALL offer an embedded terminal for an owned running debug container. It SHALL support streamed text output, keyboard input, terminal resizing, and Ctrl+C through a Kubernetes TTY exec session. The shell argv SHALL come from the workload's administrator-defined creation-time configuration; clients SHALL NOT choose another command, container, or Pod. The backend SHALL verify the Pod's Job ownerReference UID and workload identity before exec and SHALL never exec into admission-injected containers.

#### Scenario: Run curl interactively
- **WHEN** an authorized owner opens a terminal and enters `curl -v https://example.org`
- **THEN** the configured shell executes curl in their debug container and streams output to the browser

#### Scenario: Resize and interrupt
- **WHEN** a user resizes the terminal or presses Ctrl+C while a command runs
- **THEN** the TTY receives the new dimensions or interrupt respectively and the surrounding browser page remains usable

#### Scenario: Container unavailable
- **WHEN** a terminal is requested for a pending, failed, terminating, or completed debug container
- **THEN** no exec stream starts and the UI explains that the container is unavailable

#### Scenario: Resource substitution
- **WHEN** the resolved Pod belongs to another Job UID or a request attempts to target a different container
- **THEN** the backend rejects exec without opening a stream to that target

### Requirement: Authenticated same-origin terminal transport
The backend SHALL authenticate the WebSocket handshake with the existing session cookie, validate the exact trusted Origin even though the upgrade uses GET, and enforce current namespace access and stable personal ownership before upgrading. Tokens SHALL NOT appear in terminal URLs, browser storage, or application logs. Terminal input/output SHALL NOT be recorded by the application. Unknown or oversized protocol frames and invalid resize dimensions SHALL be rejected, and transport queues SHALL be bounded.

#### Scenario: Cross-origin handshake
- **WHEN** an external website attempts a terminal WebSocket handshake with a session cookie or the Origin is missing
- **THEN** the backend rejects the upgrade without opening Kubernetes exec

#### Scenario: Another user's workload
- **WHEN** an authenticated user guesses a different owner's workload ID in an accessible namespace
- **THEN** the endpoint returns 404 and no terminal is opened

#### Scenario: Malformed transport message
- **WHEN** a connected client sends an unknown message type, oversized input frame, or invalid resize values
- **THEN** the backend rejects the message or closes the connection without unbounded buffering or executing it as a backend command

### Requirement: Authorization remains valid during a terminal session
Open terminals SHALL remain bound to the exact authenticated session that opened them. The backend SHALL check session and namespace authorization at least every 30 seconds, retaining the existing maximum 60-second OpenShift authorization freshness window, and SHALL stop forwarding and close on verification failure, session expiry, namespace loss, or workload termination. Successful logout SHALL revoke attached streams immediately on the server. Client-side checks alone SHALL NOT authorize an open stream.

#### Scenario: Logout with terminal open
- **WHEN** the user logs out while a terminal is connected, including from another tab
- **THEN** the backend closes that session's terminal streams without waiting for the terminal browser to cooperate

#### Scenario: Namespace revoked during exec
- **WHEN** namespace visibility is revoked while a terminal is open
- **THEN** the next required authorization refresh detects the loss and closes the stream within the existing freshness window plus the stream check interval

#### Scenario: Authorization service unavailable
- **WHEN** a connected OpenShift session's authorization snapshot expires and cannot be verified
- **THEN** the backend closes the terminal without continuing with stale permissions

#### Scenario: Session expires
- **WHEN** the original login session expires during terminal use
- **THEN** terminal activity does not extend the session and the backend closes the connection no later than its next session check

### Requirement: Terminal and workload lifecycles are separate
Closing the terminal, leaving the page, or exiting its exec shell SHALL NOT delete the workload or extend its deadline. Reopening SHALL create a fresh shell in the existing running container. The system SHALL release WebSocket, exec, and goroutine resources on disconnect, server shutdown, workload deletion, or transport failure; the UI SHALL show disconnected/ended state and allow reconnection only while authorized and running. It SHALL NOT promise shell-process resumption.

#### Scenario: Exit and reopen
- **WHEN** a user enters `exit` in the terminal and subsequently opens it again before the deadline
- **THEN** the Pod's idle main process remains running and a fresh exec shell is created

#### Scenario: Delete or expire workload
- **WHEN** a connected workload is deleted or reaches its runtime deadline
- **THEN** the terminal becomes ended/disconnected, resources are released, and reconnect does not recreate the workload

#### Scenario: Backend restart
- **WHEN** the backend restarts during a terminal session
- **THEN** the terminal disconnects, the Job retains its deadline, and the same owner can reconnect after signing in again if the workload remains running
