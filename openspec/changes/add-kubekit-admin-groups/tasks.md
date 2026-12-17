# Tasks

## 1. Configuration and admission

- [x] 1.1 Add `adminGroups` to chart values, `templates/app.yaml` and OpenShift config parsing. Verify chart rendering and Go startup tests for disabled, legacy, admin-only, mixed, empty and malformed inputs.
- [x] 1.2 Resolve the role from verified groups in `openshift.go`. Extend `openshift_test.go` for exact matches, overlap, no match, missing identity and no Projects lookup for admins.
- [x] 1.3 Document both lists, precedence, key custody risk and rollback in README and values comments. Render the documented example and verify both group lists.

## 2. Session and request authorization

- [x] 2.1 Refresh role and visibility together in `openshift.go` and `auth.go`. Test 60-second promotion, demotion, logout races, 401 on lost admission and 503 on unavailable verification.
- [x] 2.2 Centralize role checks in namespace and review helpers. Extend `accessreview_test.go` to verify ordinary reviews, admin scope, unchanged local access and no elevated cache reuse after demotion.
- [x] 2.3 Apply the policy to services, labels, probes, history and topology including gateways. Test valid admin requests without personal grants, invalid labels, outside-scope 403/404, hidden graph data and backend permission failures.
- [x] 2.4 Apply refreshed permissions to personal debug operations and terminal checks. Test own workloads, foreign-owner 404 and stream closure after loss of access.
- [x] 2.5 Align inventory, detail, decryption and controller-key authorization. Test local, ordinary, admin and demoted sessions with fixtures, including feature-disabled and out-of-scope cases.

## 3. Session capabilities and UI

- [x] 3.1 Update `canDecrypt` and `accessVersion` in `auth.go`. Verify session responses preserve provider and change capabilities on role transitions with identical namespaces.
- [x] 3.2 Align web controls and cached selection with refreshed capabilities. Test that demotion removes privileged controls and stale protected data, while ordinary per-object decryption remains available when authorized.
