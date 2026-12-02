# KubeKit Helm chart

KubeKit runs HTTP and HTTPS connection tests from selected Kubernetes or OpenShift namespaces. The chart deploys the web application and grants its service account access to those namespaces. Each connection test runs as a short-lived Job in the selected namespace. The application also provides NetworkPolicy analysis, with optional debug pods and a SealedSecrets editor.

## Prerequisites

- Helm 3 and `kubectl` with access to a Kubernetes or OpenShift cluster. Finished probe and debug Jobs rely on the Kubernetes Job TTL controller for cleanup.
- An existing release namespace and at least one existing target namespace. The Helm installer needs permission to create workload resources in the release namespace, Roles and RoleBindings in the target namespaces, and a ClusterRole and ClusterRoleBinding for reading the named namespaces.
- KubeKit application and probe images that the cluster can pull.
- An existing Secret in the release namespace containing `username` and a bcrypt `passwordHash`. The local administrator login is required for every installation.

## Install and verify

Run the commands from the repository root. This example uses release namespace `diagnostics` and target namespaces `team-a` and `team-b`. Replace the target namespaces and image references with your own.

If you need to publish the images, set `registry` to a registry and repository prefix you can push to.

```sh
registry=registry.example.org/tools
docker build -f container/Containerfile -t "$registry/kubekit:0.1.0" .
docker build -f container/Containerfile.probe -t "$registry/kubekit-probe:0.1.0" .
docker push "$registry/kubekit:0.1.0"
docker push "$registry/kubekit-probe:0.1.0"
```

Create the release namespace and login Secret. The `htpasswd` command prompts for the password interactively.

```sh
kubectl create namespace diagnostics --dry-run=client -o yaml | kubectl apply -f -

(
  set -eu
  auth_dir=$(mktemp -d)
  trap 'rm -rf "$auth_dir"' EXIT
  record=$(htpasswd -nBC 12 admin)
  printf '%s' admin > "$auth_dir/username"
  printf '%s' "${record#*:}" > "$auth_dir/passwordHash"
  kubectl -n diagnostics create secret generic kubekit-auth \
    --from-file=username="$auth_dir/username" \
    --from-file=passwordHash="$auth_dir/passwordHash" \
    --dry-run=client -o yaml | kubectl apply -f -
)
```

Save these settings as `kubekit-values.yaml`. This example enables HTTP login for a local port-forward. The chart also renders an NGINX Ingress with the hostname set to `localhost` in this example.

```yaml
allowedNamespaces:
  - team-a
  - team-b
image:
  repository: registry.example.org/tools/kubekit
  tag: "0.1.0"
curlImage: registry.example.org/tools/kubekit-probe:0.1.0
ingress:
  publicURL: localhost
auth:
  existingSecret: kubekit-auth
  allowInsecureHttp: true
```

```sh
helm lint ./charts/kubekit -f kubekit-values.yaml
helm upgrade --install kubekit ./charts/kubekit \
  --namespace diagnostics --values kubekit-values.yaml --wait
kubectl -n diagnostics port-forward svc/kubekit 8080:8080
```

Open <http://localhost:8080> and sign in as `admin`. In a second terminal, run `curl -fsS http://localhost:8080/healthz` to check the application. Run a connection test from one of the configured namespaces to verify that the probe image pulls and the Job runs.

For HTTPS on Kubernetes, set `auth.allowInsecureHttp: false` and set `ingress.publicURL` to a bare DNS hostname, such as `kubekit.example.org`. The chart creates an NGINX Ingress without a `spec.tls` entry. Configure TLS termination in your ingress infrastructure and preserve the original request host.

## Values

The full set of defaults is in [values.yaml](values.yaml).

| Value | Default | Purpose |
| --- | --- | --- |
| `allowedNamespaces` | `[]` | Required list of existing namespaces for connection tests and namespace-scoped features. |
| `image.repository`, `image.tag`, `image.pullPolicy` | `kubekit`, `0.1.0`, `IfNotPresent` | Application container image and pull policy. |
| `imagePullSecrets` | `[]` | Application pull secrets, as `[{name: registry-credentials}]`. Create them in the release namespace. |
| `curlImage` | `kubekit-probe:0.1.0` | Image used by probe Jobs. For private registries, configure pull credentials on the default service account in each target namespace. |
| `clusterDomain` | `cluster.local` | DNS suffix used for in-cluster service names. |
| `resources` | Requests `50m` CPU and `64Mi` RAM, limits `500m` CPU and `256Mi` RAM | CPU and memory settings for the application container. |
| `ingress.publicURL` | `""` | Bare Ingress hostname on Kubernetes, or public HTTPS origin when OpenShift login is enabled. |
| `auth.existingSecret` | `""` | Required existing local login Secret in the release namespace. |
| `auth.allowInsecureHttp` | `false` | Enables HTTP login for local port-forwarding. OpenShift login requires `false`. |
| `auth.openshift.*` | Disabled | OpenShift OAuth, including the OAuth server origin, allowed groups, optional CA trust, and opt-in PKCE. |
| `debugPods.*` | Disabled | Approved image catalog, lifetime, cleanup retention, and debug image pull secrets. |
| `sealedSecrets.*` | Disabled | SealedSecrets editor and the namespace where the controller stores its keys. |

## Optional features

### OpenShift login

OpenShift login supplements the local administrator login. Add these settings to your installation values and replace the example origins and group with your own. Use HTTPS origins with no path, query, or fragment. A trailing slash is accepted.

```yaml
ingress:
  publicURL: https://kubekit.apps.example.org
auth:
  allowInsecureHttp: false
  openshift:
    enabled: true
    oauthURL: https://oauth-openshift.apps.example.org
    allowedGroups:
      - kubekit-users
```

With these values the chart creates an edge-terminated Route for `kubekit.apps.example.org` and registers `https://kubekit.apps.example.org/api/auth/openshift/callback` on the OAuth service account. Users need membership in an allowed group and can access the intersection of their visible OpenShift projects and `allowedNamespaces`.

The default client ID identifies the `kubekit-oauth` service account in the release namespace. The chart renders that service account and its token Secret `kubekit-oauth-token` even when OpenShift login is disabled. When login is enabled, the deployment mounts the Secret's `token` key as its OAuth client secret. For a private OAuth CA, set `auth.openshift.caSecret` to a Secret in the release namespace and `auth.openshift.caKey` to the certificate key, which defaults to `ca.crt`. Enable `auth.openshift.pkce` only after confirming S256 support on the target cluster.

### Debug pods

Enable the feature and supply at least one approved image to launch debug pods:

```yaml
debugPods:
  enabled: true
  maxLifetimeSeconds: 7200
  cleanupAfterSeconds: 300
  images:
    - id: curl-debug
      displayName: Curl debug
      image: registry.example.org/tools/kubekit-debug-curl:0.1.0
      shell: ["/bin/sh"]
```

Each image entry needs a unique DNS-label ID, a display name, and an image reference. The image must stay running and provide the configured shell, which defaults to `/bin/sh`. Optional `command` and `args` lists override the image startup settings. Secrets listed in `debugPods.imagePullSecrets` must exist in every target namespace where the image is used.

The lifetime must be positive. Cleanup retention can be zero for immediate cleanup eligibility once a Job finishes. The browser terminal needs WebSocket upgrades and long-lived connections through any ingress or proxy. Enabling debug pods adds Job listing, Pod reads, and `pods/exec` creation to the application service account in the allowed namespaces.

### SealedSecrets

Set `sealedSecrets.enabled: true` and `sealedSecrets.operatorNamespace` to the namespace where an existing Sealed Secrets controller stores its key Secrets. The feature requires the SealedSecret CRD. Enabling it lets the application list SealedSecrets in the allowed namespaces and list Secrets in the controller namespace. Private controller keys and decryption are available to local administrator sessions. These keys can decrypt SealedSecrets managed by that controller.

## Upgrade, rotate credentials, and uninstall

- To upgrade, rerun the `helm upgrade --install` command with your maintained values file and the desired image tags.
- To rotate credentials, update the existing login Secret and run `kubectl -n diagnostics rollout restart deployment/kubekit`. The application loads credentials at startup, and restarting it ends existing sessions.
- To remove the release, run `helm uninstall kubekit --namespace diagnostics`. The pre-existing namespaces and login Secret remain. Existing debug Jobs retain their configured deadlines and cleanup TTL.
