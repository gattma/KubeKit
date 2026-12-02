# KubeKit

KubeKit führt HTTP-/HTTPS-Verbindungstests aus Kubernetes- und OpenShift-Namespaces aus. Das Go-Backend und die React/TypeScript-Oberfläche laufen gemeinsam in einem Container. Jeder Verbindungstest startet einen eigenen kurzlebigen Kubernetes-Job im gewählten Quell-Namespace.

Neben den Verbindungstests bietet KubeKit eine NetworkPolicy-Analyse, einen Browser-Editor für SealedSecrets und – optional – persönliche Debug-Pods mit interaktivem Browser-Terminal.

> **Sicherheit:** KubeKit verwendet die Berechtigungen seines Backend-ServiceAccounts. Verbindungstests können aus freigegebenen Namespaces beliebige HTTP-Ziele erreichen. SealedSecrets-Schlüssel können Daten des gesamten Controllers entschlüsseln. Die Anwendung ist für vertrauenswürdige Administratoren vorgesehen und sollte nicht ohne zusätzliche Zugriffskontrolle öffentlich erreichbar sein.

## Schnellstart

### Voraussetzungen

- Go 1.24+
- Node.js 22.12+
- Docker oder Podman
- Helm 3
- Kubernetes-Cluster mit Job-TTL-Controller
- Administratorrechte zum Installieren der Roles/RoleBindings und der eingeschränkten ClusterRole für Namespace-Labels

Die freigegebenen Namespaces müssen bereits existieren. Das Helm Chart erzeugt darin Roles und RoleBindings, aber keine Namespaces. 

### Zugangsdaten vorbereiten

Vor der Installation muss ein vorhandenes Secret mit den Schlüsseln `username` und `passwordHash` angelegt werden. `passwordHash` enthält einen bcrypt-Hash. Mit `htpasswd` aus Apache HTTP Tools wird das Passwort interaktiv abgefragt; es steht weder im Shell-Befehl noch in Helm-Werten:

```sh
NAMESPACE=diagnostics
kubectl create namespace $NAMESPACE --dry-run=client -o yaml | kubectl apply -f -
auth_tmp=$(mktemp -d)
chmod 700 "$auth_tmp"
printf '%s' admin > "$auth_tmp/username"
htpasswd -nBC 12 admin | cut -d: -f2 > "$auth_tmp/passwordHash"
chmod 600 "$auth_tmp/username" "$auth_tmp/passwordHash"
kubectl -n $NAMESPACE create secret generic kubekit-auth \
  --from-file=username="$auth_tmp/username" \
  --from-file=passwordHash="$auth_tmp/passwordHash" \
  --dry-run=client -o yaml | kubectl apply -f -
rm -rf "$auth_tmp"
```

Es gibt keine Standardzugangsdaten. Passwörter dürfen höchstens 72 UTF-8-Bytes umfassen (bcrypt-Grenze). Ohne gültige Secret-Dateien startet der Server nicht; ohne `auth.existingSecret` bricht das Helm-Rendering ab.

### Installieren und starten

```sh
REGISTRY=<TODO REGISTRY>
docker build -t $REGISTRY/kubekit:0.1.0 .
docker build -f container/Containerfile.probe -t $REGISTRY/kubekit-probe:0.1.0 .
docker push $REGISTRY/kubekit:0.1.0
docker push $REGISTRY/kubekit-probe:0.1.0

helm upgrade --install kubekit ./charts/kubekit \
  --namespace $NAMESPACE --create-namespace \
  --set auth.existingSecret=kubekit-auth \
  --set auth.allowInsecureHttp=true \
  --set image.repository=$REGISTRY/kubekit \
  --set image.tag=0.1.0 \
  --set curlImage=$REGISTRY/kubekit-probe:0.1.0 \
  --set 'allowedNamespaces={team-a,team-b}'

kubectl -n $NAMESPACE port-forward svc/kubekit 8080:8080
```

Öffne http://localhost:8080 und melde dich mit den vorbereiteten Zugangsdaten an. 
`auth.allowInsecureHttp=true` ist hier ausdrücklich für den lokalen HTTP-Port-Forward gesetzt. Bei HTTPS über Ingress oder Route bleibt der Standard `false`; 

### Optionaler OpenShift-Login

Mit `auth.openshift.enabled=true` erscheint zusätzlich **Mit OpenShift anmelden**. Das lokale Formular und sein Secret bleiben erforderlich und funktionieren auch bei einer OpenShift-Störung.

OpenShift-Benutzer benötigen mindestens eine Gruppe aus `auth.openshift.allowedGroups`. Ihre Namespace-Sicht ist die Schnittmenge aus `allowedNamespaces` und den mit ihrem eigenen OAuth-Token sichtbaren OpenShift-Projekten. Diese Einschränkung gilt auch für direkte API-Aufrufe, Testhistorie, Topologie und SealedSecrets-Inventar. Ergebnisse innerhalb eines sichtbaren Namespace sind gemeinsam sichtbar. Aktionen führt weiterhin der Backend-ServiceAccount aus; 

Private SealedSecrets-Controller-Schlüssel und **Entschlüsseln** sind ausschließlich lokalen Administrator-Sitzungen zugänglich – auch wenn ein OpenShift-Benutzer dieselben Gruppen, Namespaces oder denselben Anzeigenamen besitzt. Öffentliche Zertifikate bleiben bei aktivierter Funktion zugänglich.

## SealedSecrets bearbeiten

Die Seite `/#/sealed-secrets` ist standardmäßig deaktiviert. Sie benötigt die Sealed-Secrets-CRD und den Namespace, in dem der Controller seine Schlüssel-Secrets verwaltet:

```sh
helm upgrade --install kubekit ./charts/kubekit \
  --namespace diagnostics \
  --reuse-values \
  --set auth.existingSecret=kubekit-auth \
  --set sealedSecrets.enabled=true \
  --set sealedSecrets.operatorNamespace=sealed-secrets
```
