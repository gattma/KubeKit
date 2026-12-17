# KubeKit

KubeKit führt HTTP-/HTTPS-Verbindungstests aus Kubernetes- und OpenShift-Namespaces aus. Das Go-Backend und die React/TypeScript-Oberfläche laufen gemeinsam in einem Container. Jeder Verbindungstest startet einen eigenen kurzlebigen Kubernetes-Job im gewählten Quell-Namespace.

Neben den Verbindungstests bietet KubeKit eine NetworkPolicy-Analyse, einen Browser-Editor für SealedSecrets und – optional – persönliche Debug-Pods mit interaktivem Browser-Terminal.

> **Sicherheit:** KubeKit verwendet die Berechtigungen seines Backend-ServiceAccounts. Verbindungstests können aus freigegebenen Namespaces beliebige HTTP-Ziele erreichen; nur Metadaten-, Link-Local-, Loopback- und Kubernetes-API-Adressen sind gesperrt (siehe [Ziele und Pod-Labels von Verbindungstests](#ziele-und-pod-labels-von-verbindungstests)). SealedSecrets-Schlüssel können Daten des gesamten Controllers entschlüsseln. Die Anwendung ist für vertrauenswürdige Administratoren vorgesehen und sollte nicht ohne zusätzliche Zugriffskontrolle öffentlich erreichbar sein.

## Persönliche Debug-Pods

Wähle unter **Debug-Pods** ein Image im Dropdown und einen Namespace aus. Unter dem Formular stehen die Image-Referenz und, falls vorhanden, die Beschreibung.

KubeKit lädt Konfiguration, Namespaces und deine Pod-Liste beim ersten Aufruf und hält sie im Arbeitsspeicher des angemeldeten Browser-Tabs. Beim Zurückkehren siehst du sofort den letzten Stand samt Abrufzeit. Eine neue Sitzung, geänderte Zugriffsrechte oder das Neuladen des Tabs setzen diesen Speicher zurück.

**Aktualisieren** lädt die Daten neu. Nach Start und Löschen geschieht das jeweils einmal. Die Restzeit läuft lokal weiter. Wenn ein Pod noch „Startet“ oder „Wird gelöscht“ zeigt, wähle später erneut **Aktualisieren**, um den aktuellen Status zu sehen. Beim Seitenwechsel schließt sich das Terminal. Der Pod bleibt bis zum Löschen oder Laufzeitende bestehen.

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

OpenShift-Benutzer benötigen mindestens eine Gruppe aus `auth.openshift.allowedGroups` oder `auth.openshift.adminGroups`. Mitglieder von `adminGroups` (müssen nicht zusätzlich in `allowedGroups` stehen und haben Vorrang) dürfen wie der lokale Administrator alle aktivierten Funktionen in allen `allowedNamespaces` ohne persönliche Projektsicht und RBAC-Prüfung nutzen, auch die privaten SealedSecrets-Controller-Schlüssel (nicht auf `allowedNamespaces` begrenzt; nur vertrauenswürdige Personen eintragen, ausgegebene Schlüssel lassen sich nicht zurückrufen). Debug-Pods bleiben persönlich: Admins sehen nur ihre eigenen. Rollenänderungen gelten spätestens nach 60 Sekunden. Rollback: `adminGroups` entfernen und alle Replikate ausrollen, bevor ein älteres Chart eingesetzt wird. Für alle übrigen Benutzer gilt: Ihre Namespace-Sicht ist die Schnittmenge aus `allowedNamespaces` und den mit ihrem eigenen OAuth-Token sichtbaren OpenShift-Projekten. Diese Einschränkung gilt auch für direkte API-Aufrufe, Testhistorie, Topologie und SealedSecrets-Inventar. Ergebnisse innerhalb eines sichtbaren Namespace sind für alle Benutzer mit Leserecht auf Pod-Logs gemeinsam sichtbar.

Zusätzlich prüft das Backend jede Aktion mit einem Kubernetes-`SubjectAccessReview` für den angemeldeten Benutzer (Name, UID, Gruppen sowie `system:authenticated` und `system:authenticated:oauth`). Ausgeführt wird die Aktion weiterhin vom Backend-ServiceAccount, aber nur, wenn der Benutzer die entsprechende Kubernetes-Berechtigung im Namespace selbst besitzt:

| Aktion | Benötigte Berechtigung im Namespace |
| --- | --- |
| Services auflisten | `list services` |
| Pod-Labels übernehmen | `list pods` |
| Verbindungstest starten | `create jobs.batch` und `get pods/log`, mit Pod-Labels zusätzlich `list pods` |
| Testergebnisse und Verlauf sehen | `get pods/log` |
| NetworkPolicy-Topologie | `list pods` und `list networkpolicies.networking.k8s.io` |
| SealedSecrets-Inventar und verschlüsselte Details | `list sealedsecrets.bitnami.com` |
| SealedSecret entschlüsseln | zusätzlich `get secrets` für das gleichnamige Secret im selben Namespace |
| Debug-Pods auflisten | `list jobs.batch` |
| Debug-Pod starten | `create jobs.batch` und `create pods/exec` |
| Debug-Pod löschen | `delete jobs.batch` |
| Debug-Terminal öffnen | `create pods/exec` |

Die Rolle `edit` deckt alle Aktionen ab (das SealedSecrets-Inventar nur, wenn die Rolle das CRD-Leserecht aggregiert). Mit der Rolle `view` sind nur die lesenden Aktionen erlaubt, sofern sie die genannten Ressourcen enthält. Fehlt eine Berechtigung, antwortet die API bei direkten Aktionen mit 403 und nennt die fehlende Berechtigung. Einzelne Ressourcen wie Test-IDs oder Debug-Pods erscheinen als 404, und Übersichten lassen den Namespace aus. Kann die Prüfung nicht durchgeführt werden, antwortet die API mit 503. Entscheidungen werden höchstens 60 Sekunden zwischengespeichert. Für die Prüfung erhält der ServiceAccount bei aktiviertem OpenShift-Login cluster-weit `create subjectaccessreviews`. Lokale Administrator-Sitzungen werden nicht geprüft.

Nur lokale Administratoren können private Controller-Schlüssel abrufen. Öffentliche Zertifikate bleiben bei aktivierter Funktion für angemeldete Benutzer zugänglich.

**Vor dem Upgrade** die OpenShift-Rollen in freigegebenen Projekten prüfen. Bestehende Leserechte auf Secrets erlauben zusammen mit dem Listenrecht auf SealedSecrets jetzt auch das Entschlüsseln in KubeKit. Über `resourceNames` eingeschränkte Rechte gelten nur für den jeweiligen Namen. KubeKit prüft die Berechtigung auch dann, wenn der Controller das Ziel-Secret noch nicht angelegt hat. Die Entschlüsselung betrifft die gespeicherten Felder aus `spec.encryptedData` vor der Verarbeitung durch Templates. Der ServiceAccount benötigt keine zusätzlichen Rechte in den Ziel-Namespaces.

KubeKit über TLS bereitstellen und Antwortinhalte von der Protokollierung ausschließen. Bei OpenShift gelangen entschlüsselte Werte vom Backend zum Browser. Der Endpunkt `POST /api/sealed-secrets/{namespace}/{name}/decrypt` akzeptiert ausschließlich die angezeigte `resourceVersion` als JSON-Feld. Fehlende Objektberechtigungen oder gelöschte Ressourcen führen zu 404, eine geänderte Version zu 409 und eine nicht durchführbare Berechtigungsprüfung zu 503.

## Ziele und Pod-Labels von Verbindungstests

**Gesperrte Ziele:** Das Backend lehnt URLs mit 400 ab, deren Host auf einer festen Sperrliste steht:
- Cloud-Metadaten: `169.254.0.0/16` (u. a. `169.254.169.254`), `fd00:ec2::254`, `100.100.100.200`, `metadata`, `metadata.google.internal`, `metadata.goog`, `instance-data`, `instance-data.ec2.internal`
- Link-Local `fe80::/10`, Loopback (`localhost`, `*.localhost`, `127.0.0.0/8`, `::1`) und `0.0.0.0/8`, `::`
- die Kubernetes-API (`kubernetes`, `kubernetes.default`, `kubernetes.default.svc[.<clusterDomain>]`, dieselben Namen für `openshift` sowie die Service-IP aus `KUBERNETES_SERVICE_HOST`)
- IP-Adressen in ungewöhnlicher Schreibweise (z. B. `2852039166`, `0xa9fea9fe`, `0169.254.169.254`) und in IPv6 eingebettete IPv4-Adressen der Sperrliste

Hostnamen werden dabei nicht aufgelöst, weil der Probe-Pod DNS im Quell-Namespace auflöst. Ein Name, der auf eine gesperrte Adresse zeigt (z. B. `169.254.169.254.nip.io`), wird deshalb nicht erkannt. Den Zugriff auf Cloud-Metadaten sollte zusätzlich die Node- oder Netzwerkebene verhindern. Redirects folgt der Probe nicht.

**Pod-Labels:** Ein Label ist nur erlaubt, wenn es mit demselben Schlüssel und Wert an einem Pod im Quell-Namespace gesetzt ist, den nicht KubeKit erzeugt hat, oder wenn sein Schlüssel einem Muster aus `probeLabels.allowedKeyPatterns` entspricht. Muster sind Globs, `*` passt auf beliebige Zeichen außer `/`:

```yaml
probeLabels:
  allowedKeyPatterns:
    - policy.liwest.at/egressip
    - policy.liwest.at/*
```

Labels, die das Service-Mesh steuern (`sidecar.istio.io/*`, `istio.io/*`, `istio-injection`, `linkerd.io/*`, `kuma.io/*`, `consul.hashicorp.com/*`), sind auch dann gesperrt, wenn ein Pod sie trägt, außer ein Muster gibt sie frei. Tracking- und Job-Labels (`connection-master/*`, `batch.kubernetes.io/*`, `job-name`, `controller-uid`) sind immer gesperrt. Probe-Pods haben ein Readiness-Gate, das nie erfüllt wird. Sie werden deshalb nie Ready und erhalten keinen Traffic von Services, deren Selektor ihre Labels trifft.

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

1. **Liste aktualisieren** wählen und das gewünschte SealedSecret öffnen. Die Detailansicht zeigt zunächst das verschlüsselte Manifest.
2. **Entschlüsseln** wählen. Bei OpenShift erscheint die Aktion nur mit bestätigtem Leserecht auf das gleichnamige Secret. Das Backend entschlüsselt die angezeigte Version. Mit **Klartext anzeigen** öffnet sich der YAML-Editor. Hat sich die Version geändert, die Ressource erneut auswählen. Lokale Administratoren entschlüsseln wie bisher im Browser und sehen den Editor direkt.
3. Das Secret bearbeiten, ein gültiges Zertifikat auswählen und **Neu verschlüsseln** anklicken. **YAML herunterladen** exportiert das verschlüsselte Manifest. Der Cluster bleibt unverändert.
4. **Zurücksetzen** verwirft den Entwurf und den Export.
