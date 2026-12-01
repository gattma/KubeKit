## ADDED Requirements

### Requirement: Dedicated curl debug image definition
The repository SHALL provide `Containerfile.debug-curl` independently of the connection-test probe Containerfile. It SHALL use a fixed curl-capable base version, include curl, trusted CA certificates, and `/bin/sh`, specify a numeric non-root default image user, and override the curl-only entrypoint with an idle main process that handles termination. It SHALL require no runtime package installation and SHALL permit repeated interactive exec shells while its main process remains alive.

#### Scenario: Launch default image command
- **WHEN** the image is started without a command override
- **THEN** the container stays running for terminal access instead of printing curl usage and exiting

#### Scenario: Repeated exec sessions
- **WHEN** a user opens a shell, exits it, and opens another shell
- **THEN** curl remains available and the main container has not exited because of the earlier shell exit

#### Scenario: Container termination
- **WHEN** Kubernetes terminates the debug container
- **THEN** the idle main process handles the termination signal and exits without relying on an infinite uninterruptible wait

### Requirement: Restricted Kubernetes and OpenShift compatibility
The image SHALL operate with a read-only root filesystem, a writable `/tmp`, no additional capabilities, no ServiceAccount token, and either its numeric image user or an arbitrary non-root UID assigned by OpenShift. Shell HOME and temporary files SHALL use writable paths. HTTPS certificate verification SHALL remain enabled by default.

#### Scenario: Arbitrary non-root UID
- **WHEN** the image runs under the debug Pod security profile with an arbitrary non-root UID and writable `/tmp`
- **THEN** a terminal shell starts and can execute curl without writes to protected root filesystem paths

#### Scenario: TLS verification
- **WHEN** curl accesses a trusted HTTPS endpoint and an endpoint with an untrusted certificate using default verification
- **THEN** the trusted endpoint can succeed and the untrusted endpoint fails certificate verification

### Requirement: Build and installation guidance
Documentation SHALL describe building and tagging the debug image, publishing it to the installation's chosen registry, configuring its Helm catalog entry with `/bin/sh`, and providing pull secrets in target namespaces when needed. It SHALL provide an interactive curl example and explain that Kubernetes Job configuration enforces maximum lifetime. Implementation validation SHALL record image build and target-cluster results or explicitly identify unavailable checks.

#### Scenario: Configure first curl image
- **WHEN** an administrator follows the documented build and Helm configuration steps
- **THEN** the resulting image reference can be selected in the debug page and its shell can run the documented curl command
