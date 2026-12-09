# connection-probes Specification

## Purpose

Defines which targets connection tests may contact and which labels and readiness the probe Pods that run them may have.

## Requirements

### Requirement: Blocked connection-test targets
The backend SHALL reject a test with 400 before creating a Job when its URL host is a blocked hostname, a blocked IP address, or an IP address in non-canonical notation. The check SHALL use a fixed list and SHALL NOT resolve DNS names. Redirects SHALL NOT be followed.

#### Scenario: Cloud metadata and link-local
- **WHEN** a test targets `169.254.169.254`, any other `169.254.0.0/16` or `fe80::/10` address, `fd00:ec2::254`, `100.100.100.200`, `metadata`, `metadata.google.internal`, `metadata.goog`, `instance-data`, or `instance-data.ec2.internal`
- **THEN** the backend returns 400 naming the blocked target and creates no Job

#### Scenario: Loopback and unspecified addresses
- **WHEN** a test targets `localhost`, a `*.localhost` name, `127.0.0.0/8`, `::1`, `0.0.0.0/8`, or `::`
- **THEN** the backend returns 400 and creates no Job

#### Scenario: Kubernetes API
- **WHEN** a test targets `kubernetes`, `kubernetes.default`, `kubernetes.default.svc`, the same names under the cluster domain, the `openshift` equivalents, or the Kubernetes API Service IP
- **THEN** the backend returns 400 and creates no Job

#### Scenario: Embedded and non-canonical IP notation
- **WHEN** a host is an IPv4-mapped, IPv4-compatible, or NAT64 IPv6 form of a blocked IPv4 address, or a numeric form such as `2852039166`, `0xa9fea9fe`, or `0169.254.169.254`
- **THEN** the backend rejects it like the blocked address or as non-canonical

#### Scenario: Ordinary targets
- **WHEN** a test targets a public hostname, a Service name, or a routable IP address outside the blocked ranges
- **THEN** validation succeeds as before

### Requirement: Probe labels from existing Pods or an allowlist
The backend SHALL accept a probe label only if its key and value are set on a Pod in the source namespace that KubeKit did not create, or if its key matches a pattern in the Helm value `probeLabels.allowedKeyPatterns`. Patterns SHALL use glob syntax in which `*` matches any characters except `/`. Invalid patterns SHALL prevent startup.

#### Scenario: Label copied from an existing Pod
- **WHEN** a test uses `app=payments` and a Pod in the source namespace has `app=payments`
- **THEN** the test is accepted

#### Scenario: Invented label
- **WHEN** a test uses `role=db-client`, no Pod in the source namespace has it, and no pattern matches `role`
- **THEN** the backend returns 400 naming the label and creates no Job

#### Scenario: Allowlisted key
- **WHEN** `probeLabels.allowedKeyPatterns` contains `policy.liwest.at/*` and a test uses `policy.liwest.at/egressip=proxy`
- **THEN** the label is accepted regardless of existing Pods

#### Scenario: Labels of KubeKit Pods do not count
- **WHEN** a label exists only on KubeKit probe or debug Pods
- **THEN** it is treated as not existing

#### Scenario: Pod lookup fails
- **WHEN** the Pods of the source namespace cannot be listed
- **THEN** the backend returns a sanitized 502 and creates no Job

### Requirement: Reserved and mesh-controlling probe labels
The backend SHALL always reject tracking labels (`connection-master/*`) and Job-controller labels. It SHALL reject labels with the prefixes `sidecar.istio.io/`, `istio.io/`, `linkerd.io/`, `kuma.io/`, or `consul.hashicorp.com/` and the key `istio-injection`, even if they exist on a Pod, unless an allowlist pattern matches the key.

#### Scenario: Mesh opt-out
- **WHEN** a test uses `sidecar.istio.io/inject=false` without a matching allowlist pattern
- **THEN** the backend returns 400 and creates no Job

#### Scenario: Explicitly allowed mesh label
- **WHEN** an allowlist pattern matches `istio.io/rev`
- **THEN** the backend accepts that label

### Requirement: Probe Pods never become Ready
Probe Pods SHALL carry a readiness gate that KubeKit never satisfies, so they are never Ready endpoints of Services whose selectors match their labels.

#### Scenario: Labels matching a Service selector
- **WHEN** a probe Pod's labels match a Service selector in the source namespace
- **THEN** the Pod is not Ready and receives no Service traffic

### Requirement: Label use needs Pod list permission for OpenShift sessions
For OpenShift sessions, a test with at least one label SHALL additionally require `list pods` in the source namespace, because label checks reveal which labels exist there.

#### Scenario: User without Pod list permission
- **WHEN** an OpenShift user who may create Jobs and read Pod logs but not list Pods submits a test with labels
- **THEN** the backend returns 403 naming `list pods` and creates no Job
