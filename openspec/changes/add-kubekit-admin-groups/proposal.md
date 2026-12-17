# Proposal

## Why

OpenShift groups currently grant login but not administrative access to KubeKit. Operators need to delegate the existing local administrator's capabilities to named groups without sharing a local account or changing users' cluster roles.

## What Changes

- Add optional `auth.openshift.adminGroups: []`. Membership alone permits login and takes precedence over `allowedGroups`.
- Give verified admins all enabled KubeKit operations within `allowedNamespaces` without personal project or RBAC restrictions. Preserve individual identity and personal debug ownership.
- Explicitly extend the existing local-only SealedSecrets controller-key privilege to these admins. Key material is not namespace-scoped; distributing it can affect confidentiality beyond `allowedNamespaces`.
- Refresh privileges with group membership. Preserve ordinary and local access by default.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `openshift-login`: validate both lists and determine admission and role.
- `user-namespace-access`: apply and refresh admin privileges across APIs and UI.
- `connection-probes`: exempt admins from personal label authorization, not label validation.
- `sealed-secrets-inventory`: align inventory and detail access with the admin role.

## Impact

Helm configuration, Go authentication and authorization, session capabilities, web controls, tests and operator documentation change. No new cluster grants or dependencies.
