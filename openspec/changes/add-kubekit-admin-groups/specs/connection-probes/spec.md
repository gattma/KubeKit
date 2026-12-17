# Spec Delta

## MODIFIED Requirements

### Requirement: Label use needs Pod list permission for OpenShift sessions
For ordinary OpenShift sessions, a test with at least one label SHALL additionally require `list pods` in the source namespace, because label checks reveal which labels exist there. KubeKit admins SHALL remain subject to label validation without personal permission checks.

#### Scenario: User without Pod list permission
- **WHEN** an ordinary OpenShift user who may create Jobs and read Pod logs but not list Pods submits a test with labels
- **THEN** the backend returns 403 naming `list pods` and creates no Job

#### Scenario: Admin submits a reserved label
- **WHEN** a verified admin without personal Pod list permission submits a tracking label in an allowed namespace
- **THEN** validation returns 400 without creating a Job
