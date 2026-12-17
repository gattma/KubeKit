# Design

## Context

Helm and `internal/app/openshift.go` require `allowedGroups`. The backend currently uses the provider both for authentication lifecycle and for authorization, including separate checks in topology, debug and SealedSecrets handlers.

## Goals / Non-Goals

**Goals:** Share one effective role across request checks, stream checks and UI capabilities while preserving stable identity.

**Non-Goals:** No new provider, role editor, cluster bindings, cross-owner debug access or changes to feature flags.

## Decisions

1. Pass `adminGroups` as `AUTH_OPENSHIFT_ADMIN_GROUPS` JSON alongside the existing list. Treat absence as empty for upgrades; reject malformed lists instead of silently ignoring them. Match authoritative membership exactly, before adding any implicit review groups.
2. Store the effective role in the server-side identity snapshot instead of impersonating the local account. Recompute on login and every existing 60-second refresh. Publish role, groups and projects atomically after verification; fetch projects only for ordinary users. Failed demotion-time project discovery must not retain elevated access.
3. Centralize admin and personal-review decisions rather than duplicating provider comparisons. Keep provider checks for authentication, refresh and ownership. Always enforce the configured namespace boundary before operations. Keep administrative decisions out of personal review caches. Reevaluate open terminals against refreshed sessions.
4. Derive `canDecrypt` and `accessVersion` from effective privileges. Refresh UI state on role changes even with identical namespace sets. Enforce permissions independently on the server; UI controls are not authorization.

## Risks / Trade-offs

- Group changes take up to the snapshot lifetime to affect requests → revalidate before serving expired snapshots and on stream checks.
- Controller keys can affect resources beyond configured namespaces → explicitly warn operators to restrict admin groups to trusted key custodians. Removing membership cannot recall previously disclosed keys.
- Provider-specific checks may diverge → exercise ordinary, admin and local sessions on direct APIs as well as UI paths.

## Migration Plan

Deploy with an empty admin list, then opt in reviewed groups. To roll back, restore a nonempty ordinary list if OpenShift login stays enabled, remove admin groups and roll out all replicas before reverting to an older chart.
