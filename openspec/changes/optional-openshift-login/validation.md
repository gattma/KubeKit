# Validation — 2026-11-11

## Automated checks

- `go test -race ./...`: passed, including existing application tests and the new OAuth/authorization suite.
- `go vet ./...`: passed.
- `npm run build --prefix web`: passed (TypeScript and Vite). Vite reports a large SealedSecrets chunk; this does not fail the build.
- `node --import ./web/node_modules/tsx/dist/loader.mjs --test web/src/authFetch.test.ts`: passed.
- `node tests/helm-openshift.mjs`: passed for disabled/enabled rendering, custom Secret key, CA mount, group serialization, and invalid settings.
- `helm lint charts/connection-master --set 'allowedNamespaces={team-a,team-b}' --set auth.existingSecret=local-auth`: passed.
- `openspec validate optional-openshift-login --strict`: passed.

Go checks used the installed Go 1.24.9 binary with `GOTOOLCHAIN=local` and `GOCACHE=/tmp/connection-master-go-cache`. Local HTTP/TLS test listeners required execution outside the sandbox. At the implementation-validation stage no deployment or OAuth registration was changed; the subsequently authorized setup is recorded below.

## Coverage

OAuth callback success/denial, browser binding, state expiry/replay, server-only tokens, identical local/OpenShift usernames, logout, group rejection, TLS validation, actual OAuth code exchange and PKCE parameters, personal bearer-token transport, project pagination and partial failure, two namespace views, empty intersections, direct denied operations, filtered history/ID access, restricted aggregate collection, private-key denial, cache expiry/revocation, verification outages, concurrent refreshes, and logout during refresh.

## Read-only cluster observations

The configured cluster API was reachable and reported Kubernetes `v1.34.9`. Its User API returned a UID and groups for the existing CLI context. This verifies endpoint availability only; that CLI token does not establish behavior of the application's scoped OAuth token.

## Acceptance status

Task 5.6 is complete for its recorded target-cluster acceptance scope. HTTPS exposure, test-user configuration, OAuthClient registration, and the two real OpenShift browser sessions are verified. The submitted browser reports confirm namespace restrictions, private-key denial, cross-profile access restrictions for an existing test result, successful real job execution, live login-admission revocation within 60 seconds, renewed login after restoration, and live namespace narrowing and re-expansion while retaining admission. Local administrator recovery/key access and local login after disabled-feature rollback are confirmed; the enabled configuration was subsequently restored. Successful SSO with PKCE enabled confirms the normal code exchange; explicit provider rejection of a wrong PKCE verifier has not been exercised live.

## Authorized cluster setup

- OpenShift `4.21.42`, namespace `liwest-debugging`, existing Deployment/Service `kubekit`.
- Built and, following explicit user approval, pushed `ghcr.io/gattma/connection-master:openshift-login-20261111`. Updated the Deployment to digest `sha256:80ad3aa10d6219c84b1dae796e648506ef938782ca23348f69b58c352e371c76`; rollout succeeded.
- Created random client credentials only in Secret `kubekit-openshift`; no credential value printed or written to local artifacts.
- Enabled secure cookies and created the admitted HTTPS Route `kubekit-liwest-debugging.apps.c-liwest-test1.ocp.liwest.at` with edge TLS and HTTP redirect policy. HTTPS certificate validation passed. External port 80 timed out, so the HTTP redirect policy has not been exercised end to end.
- Configured the user-confirmed groups `ocp-dev-administration` and `liwest-openshiftroot` and enabled OpenShift login/PKCE. Existing application namespace allowlist, local credentials, resource RBAC, and SealedSecrets settings were retained.
- HTTPS `/healthz`: 200; `/api/auth/providers`: 200 with both methods enabled; anonymous `/api/namespaces`: 401.
- OAuth-start: 302 to the expected provider, correct client ID/callback, `user:info user:list-projects`, S256 challenge, HttpOnly/Secure/SameSite=Lax transaction cookie. No state/cookie values recorded.
- OAuth TLS also validated using the CA bundle extracted from the built runtime image; no additional OAuth CA required.
- The normal user cannot create/read OAuthClients and the existing admin context is expired. Following the user's explicit instruction, `--as=system:admin` was verified and used to create `kubekit-liwest-debugging`. A second registration-script run confirmed the existing client's Secret/callback/grant configuration matches. The guarded admin registration script now supports explicit `--as`; manifests are under `deploy/openshift/liwest-test1/`.
- Following registration, the real OpenShift authorization endpoint accepted the application's OAuth-start URL and returned the login page (HTTP 200). HTTPS health and both configured login providers still return 200. No user login, token exchange, or two-user acceptance is claimed by this check.
- Confirmed intended test users: `marko.gattringer@gepardec.com` and `gepa-mgattringer1`. Their browser sessions and personal namespace intersection still require acceptance.

## Initial namespace reference (before group change)

- The user reports successful login with both intended identities. Browser API responses have been requested for direct verification; no browser cookies or tokens were requested.
- Independent Projects API queries using each user's stored OpenShift groups and explicit impersonation return the same 223 projects for both users. Both can see every configured namespace: `hsm-connector-vprod-100`, `merkurbooster-vprod-100`, `workitem-routing-vprod-100`, `ktpweb-vprod-100`, `ems-acs-vprod-100`.
- This pair cannot demonstrate personal namespace isolation. Identical application namespace lists would match the reference. A genuinely restricted identity is required for a configured namespace denial and cross-namespace history isolation test; no user permissions or installation allowlist were changed to manufacture a difference.
- Anonymous requests to session, namespaces, tests, topology, SealedSecrets inventory, certificates, and private keys each return 401.
- `deploy/openshift/liwest-test1/browser-acceptance.js` was prepared and syntax-checked for the two real browser profiles. It reports namespace/reference comparison, visible/denied service and pod-label access, denied submissions without creating Jobs, private-key denial, certificate access, and filtered history/topology/inventory. Browser execution/results remain pending; preparation does not establish a passing acceptance result.
- Task 5.6 remains unchecked, including restricted-identity and revocation tests.

## Reference after user-managed group change

- The user changed Marko's group membership. The fresh stored group list contains `ocp-dev-net_team_editor` rather than the previous admission group; the independent Projects API reference now contains only `cc-ki-kundenservice-vprod-100`, `fieldservice-techweb-vprod-100`, and `ki-kundenservice-vprod-100`.
- None intersects the unchanged five configured namespaces. Expected KubeKit view: Marko gets an empty list and 403 on direct access to every configured namespace; `gepa-mgattringer1` still sees all five (223 visible OpenShift projects).
- The new group initially did not match login admission. The user explicitly approved adding `ocp-dev-net_team_editor` to the two existing login groups. The configuration patch was applied, requiring a rollout and fresh application logins. No user memberships, resource RBAC, or namespace allowlist were modified by the application setup.
- Browser acceptance script updated to expect Marko's empty intersection. The previous all-project reference remains historical, not the current expectation.
- The rollout revokes in-memory sessions; this does not establish that the 60-second refresh of an old session passed. Actual browser reports and further acceptance tests remain pending.

## Submitted browser reports after fresh login

Source: the user supplied the complete reports from the two actual browser profiles. Both reports contain only PASS checks.

| Check | marko.gattringer@gepardec.com | gepa-mgattringer1 |
| --- | --- | --- |
| Session provider | OpenShift | OpenShift |
| Namespace list vs independent reference | Empty, as expected | All five configured namespaces, as expected |
| Services and pod-label reads in the five configured namespaces | 403 for every request | 200 for every request |
| Test submission in personally inaccessible configured namespaces | 403 for each of the five; invalid URL prevents Job creation | Not applicable: all configured namespaces visible |
| kube-system services/pod labels/test submission | 403 | 403 |
| Controller private keys | 403 | 403 |
| Public certificates | 200 | 200 |
| History / topology / SealedSecrets inventory | Accessible, namespace-filter checks pass | Accessible, namespace-filter checks pass |

Both histories contain no test IDs. Consequently, the history namespace predicate passed over an empty collection; existing cross-user result filtering and direct foreign-ID 404 are not yet established by this browser run. Topology and inventory checks establish that returned objects stay within each session's visible set; the report does not record nonempty inventory fixtures.

The console's `net::ERR_ABORTED 403` lines are consistent with the check script cancelling response bodies after inspecting status. Every affected assertion received the expected HTTP 403 and passed; this is not evidence of a failed authorization check.

No application changes, rollout, group changes, or permission changes were made to process these reports. Task 5.6 remains open for its remaining cases.

## Existing test fixture for cross-profile checks

The user executed a test submission in the `gepa-mgattringer1` browser profile with source `hsm-connector-vprod-100`, target `http://kubekit.liwest-debugging.svc.cluster.local:8080/healthz`, connect timeout 2 seconds and total timeout 5 seconds. The supplied response is HTTP 202 with ID `382fe901d17f41d0d746ddcc`.

This confirms accepted test creation, not successful Job execution or HTTP connectivity. The user subsequently supplied both direct-ID and history check results for this existing ID:

- `gepa-mgattringer1`: status 200, `inHistory: true`.
- `marko.gattringer@gepardec.com`: status 404, `inHistory: false`.

Existing foreign-result filtering is therefore verified in both the collection and direct-ID endpoints. Execution outcome and live-session revocation remain separate checks.

A read-only cluster lookup for Jobs/Pods in `hsm-connector-vprod-100` with label `connection-master/test-id=382fe901d17f41d0d746ddcc` returned no resources. Cleanup is observed; this delayed check does not distinguish application cleanup from TTL-controller cleanup. The browser's stored result must still establish execution outcome.

The user subsequently reported `state: "completed"`, `httpCode: 200`, and `exitCode: 0` for that result. Real Job execution and target connectivity are confirmed in addition to the prior acceptance/access checks.

## Live admission revocation precondition

Before any revocation mutation, the user supplied current `/api/auth/session` responses from both browser profiles: both returned 200, provider `openshift`, and their correct personal usernames with expiry on 2026-11-12. This establishes live preexisting sessions for the temporary group-membership revocation test; it does not yet establish its outcome. No deployment restart is part of that test.

## Temporary live admission revocation started

The fresh preflight found that Marko's current membership had changed externally again: only `ocp-dev-administration` was present, not `ocp-dev-net_team_editor`. No mutation was made on that failed preflight. The user then explicitly authorized removing the current `ocp-dev-administration` membership for at most three minutes and automatically restoring it.

The guarded test process removed only that user's membership at `2026-11-11T20:27:14.961372+00:00`. It keeps the original group UID, uses resource-version/index guards, preserves other members, and has automatic restoration in a `finally` block after 180 seconds (also on interruption). The helper is `deploy/openshift/liwest-test1/temporary-group-revocation.py`. No Deployment configuration or resource RBAC was changed. The user was asked to sample the existing Marko session and confirm that the other user's session remains 200. Restoration and browser outcome are not yet confirmed at this point in the record.

During revocation, the independent group lookup confirmed no current OpenShift groups for Marko and no matching allowed login group. The pod remained `kubekit-68569b5b7b-pjkxw`, started at `2026-11-11T20:13:52Z`, with restart count 0 and Ready=true.

The user supplied the Marko browser observation `{at: '2026-11-11T20:28:04.558Z', status: 401}`. This is approximately 49.6 seconds after confirmed removal, within the 60-second authorization window, and follows a verified preexisting 200 session. The user separately confirmed status 200 for `gepa-mgattringer1` during the test. Live admission revocation is therefore observed without a deployment restart and without invalidating the other user's session.

Automatic restoration completed and was verified at `2026-11-11T20:30:16.163384+00:00`. A separate lookup confirms the original `ocp-dev-administration` membership is present again. The Projects API reference is back to 223 projects, including all five configured namespaces. The Pod is still `kubekit-68569b5b7b-pjkxw`, started at `2026-11-11T20:13:52Z`, restart count 0, Ready=true. No membership remains intentionally revoked by this test. The browser check script now reflects this restored admin-group reference for a fresh Marko login.

The user subsequently confirmed a fresh Marko login returns 200 and all five configured namespaces. Recovery after restoration is verified. This test proves live admission revocation (200 → 401), not a 200 session narrowing its namespace set while remaining admitted. That latter case remains a separate test.

## Live namespace narrowing while retaining admission

The starting browser state is user-confirmed: Marko is freshly authenticated, returns 200, and sees all five configured namespaces. The helper's dry-run verified the current primary membership and that both primary/fallback groups are already allowed for login. No Deployment changes are needed.

The guarded helper temporarily added Marko to `ocp-dev-net_team_editor` at `2026-11-11T20:34:17.675073Z`, then removed his `ocp-dev-administration` membership at `2026-11-11T20:34:23.245300Z`. The fallback preserves login admission. Automatic restoration is armed after 180 seconds: restore primary membership before removing the temporary fallback, preserving all other members and the original group identities.

An independent lookup during the window confirms only the net-team membership, three visible projects (`cc-ki-kundenservice-vprod-100`, `fieldservice-techweb-vprod-100`, `ki-kundenservice-vprod-100`), and an empty intersection with the five installation namespaces. Deployment generation remains 5; pod `kubekit-68569b5b7b-pjkxw` is Ready with restart count 0.

The user confirmed that the browser polling worked (existing session remains 200, namespace list becomes empty), that the direct checks worked (session 200, configured-namespace services/pods 403, existing result ID 404), and that the unchanged second user's session remains 200 with all five namespaces. These are user-confirmed outcomes; no timestamped polling report or expiry comparison was supplied, so no exact refresh duration is claimed for this narrowing test.

The helper verified restoration of `ocp-dev-administration` at `2026-11-11T20:37:24.232995Z` and removal of the temporary `ocp-dev-net_team_editor` membership at `20:37:25.043976Z`, exiting successfully. A separate read verified both original group UIDs, the exact original membership state, 223 visible projects including all five configured namespaces, Deployment generation 5, and the same Ready pod with restart count 0. No temporary membership changes remain.

At `2026-11-11T20:37:56.456Z`, the user supplied a browser observation with session status 200, the correct Marko username, namespace endpoint status 200, and expiry `2026-11-12T04:31:39.091910916Z`. The initial console object elided its namespace field; the requested follow-up explicitly returned `{status: 200, namespaces: Array(5)}`. Re-expansion to five namespaces in the existing browser session is therefore confirmed. No earlier expiry value was supplied for this fresh session, so expiry equality cannot be independently compared from the recorded reports. This acceptance required no logout, fresh login, or Deployment restart during the narrowing/restoration cycle.


## Local administrator and disabled-feature rollback — 2026-11-12

The user supplied the real local browser report while OpenShift was enabled: session status 200, provider `local`, `canDecrypt: true`, namespace status 200 with all five configured namespaces, and private-key endpoint status 200 with 30 keys and zero errors. No key material or credentials were included in the report. Local administrator access alongside OpenShift is confirmed.

Following the requested rollback test, `AUTH_OPENSHIFT_ENABLED=false` was applied to the existing Deployment; rollout completed successfully. At the subsequent check (2026-11-12 05:19 UTC), Deployment generation 6 has one ready replica, and `AUTH_ALLOW_INSECURE_HTTP` remains false. HTTPS checks returned health 200, provider discovery 200 with `local:true, openshift:false`, OpenShift start/callback 404, and anonymous session/namespaces 401. Only the feature switch changed; OAuthClient, Secret references, Route, local credentials, and namespace configuration were retained for re-enablement.

The user supplied the requested disabled-mode browser report after local reauthentication: providers `local:true, openshift:false`, local session 200, `canDecrypt:true`, all five namespaces at 200, and private-key access 200 with 30 keys and zero errors. Local login and administrator access after rollback are confirmed. Both rollouts discard in-memory sessions.


OpenShift was subsequently re-enabled with the same image and configuration. Rollout succeeded; the final check at 2026-11-12 05:20 UTC confirms generation 7, one ready replica, secure cookies, and the original three admission groups. HTTPS health returns 200, discovery reports both providers enabled, OAuth start returns 302, and anonymous session/namespaces return 401. The final state is OpenShift enabled; users must log in again after these restarts. No credentials, namespace permissions, or OAuth registration were changed by the rollback test.

Task 5.6 is now checked for the explicitly listed real-cluster checks. The record does not claim that every optional/adversarial case in the broader smoke guide was exercised live: upstream API outage injection, wrong-verifier PKCE rejection, all malformed/replayed/cross-browser callback variants, and a fresh OAuth login after the final restoration were not run in this acceptance cycle. Relevant automated negative-path coverage is recorded above; final provider discovery/OAuth-start checks do not substitute for another full browser login.
