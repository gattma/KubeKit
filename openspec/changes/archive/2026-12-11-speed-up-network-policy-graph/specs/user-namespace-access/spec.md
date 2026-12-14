# Spec Delta

## ADDED Requirements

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
