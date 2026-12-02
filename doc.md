---
layout: docs
title: KubeKit-Dokumentation
permalink: /
---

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
- Administratorrechte zum Installieren der chartverwalteten Roles/RoleBindings und der eingeschränkten ClusterRole für Namespace-Labels

Die freigegebenen Namespaces müssen bereits existieren. Das Helm Chart erzeugt darin Roles und RoleBindings, aber keine Namespaces. Es legt außerdem weder Route noch Ingress an.

> **Helm-Chart im Hauptbranch.** Die Angaben zu Ingress, Route und OpenShift-Anmeldung auf dieser Seite beziehen sich auf einen anderen Chart-Stand. Die Konfiguration für eine Installation aus `main` steht im [Helm-Chart-README](https://github.com/gattma/KubeKit/tree/main/charts/kubekit).

### Zugangsdaten vorbereiten

Vor der Installation muss ein vorhandenes Secret mit den Schlüsseln `username` und `passwordHash` angelegt werden. `passwordHash` enthält einen bcrypt-Hash. Mit `htpasswd` aus Apache HTTP Tools wird das Passwort interaktiv abgefragt; es steht weder im Shell-Befehl noch in Helm-Werten:

```sh
kubectl create namespace diagnostics --dry-run=client -o yaml | kubectl apply -f -
auth_tmp=$(mktemp -d)
chmod 700 "$auth_tmp"
printf '%s' admin > "$auth_tmp/username"
htpasswd -nBC 12 admin | cut -d: -f2 > "$auth_tmp/passwordHash"
chmod 600 "$auth_tmp/username" "$auth_tmp/passwordHash"
kubectl -n diagnostics create secret generic kubekit-auth \
  --from-file=username="$auth_tmp/username" \
  --from-file=passwordHash="$auth_tmp/passwordHash" \
  --dry-run=client -o yaml | kubectl apply -f -
rm -rf "$auth_tmp"
```

Es gibt keine Standardzugangsdaten. Passwörter dürfen höchstens 72 UTF-8-Bytes umfassen (bcrypt-Grenze). Ohne gültige Secret-Dateien startet der Server nicht; ohne `auth.existingSecret` bricht das Helm-Rendering ab.

### Installieren und starten

```sh
docker build -t registry.example.org/tools/kubekit:0.1.0 .
docker build -f container/Containerfile.probe -t registry.example.org/tools/kubekit-probe:0.1.0 .
docker push registry.example.org/tools/kubekit:0.1.0
docker push registry.example.org/tools/kubekit-probe:0.1.0

helm upgrade --install kubekit ./charts/kubekit \
  --namespace diagnostics --create-namespace \
  --set auth.existingSecret=kubekit-auth \
  --set auth.allowInsecureHttp=true \
  --set image.repository=registry.example.org/tools/kubekit \
  --set image.tag=0.1.0 \
  --set curlImage=registry.example.org/tools/kubekit-probe:0.1.0 \
  --set 'allowedNamespaces={team-a,team-b}'

kubectl -n diagnostics port-forward svc/kubekit 8080:8080
```

Öffne http://localhost:8080 und melde dich mit den vorbereiteten Zugangsdaten an. Unter OpenShift kann `oc` anstelle von `kubectl` verwendet werden. `auth.allowInsecureHttp=true` ist hier ausdrücklich für den lokalen HTTP-Port-Forward gesetzt. Bei HTTPS über Ingress oder Route bleibt der Standard `false`; TLS kann vorgeschaltet beendet werden, der ursprüngliche Host muss dabei erhalten bleiben.

Das Probe-Image basiert auf einer festen curl-Version und setzt einen numerischen Non-Root-Imagebenutzer. Das unveränderte curl-Upstream-Image verwendet einen Benutzernamen, den Kubernetes bei `runAsNonRoot` ohne UID nicht verifizieren kann. Das Probe-Image muss für die Default-ServiceAccounts der Quell-Namespaces pullbar sein; Registry-Mirrors können über `curlImage` eingestellt werden. Private Registries für das Backend werden über `imagePullSecrets` im Chart unterstützt.

## Anmeldung und Zugriff

KubeKit benötigt immer einen lokalen Administrator-Zugang. Registrierung und Rollenverwaltung sind nicht vorgesehen. Alle Fach-APIs sind ohne Sitzung gesperrt; `/healthz` und statische Dateien bleiben erreichbar. Der Login lässt sich nicht deaktivieren. Schreibende API-Anfragen einschließlich Login und Logout benötigen einen `Origin`-Header passend zu Schema und Host des Aufrufs. Cookies sind HttpOnly und SameSite=Strict; Passwörter und Sitzungstokens werden weder protokolliert noch in Local-/SessionStorage gespeichert.

HTTPS ist Standard: `auth.allowInsecureHttp=false` setzt ein Secure-Cookie. Für lokale HTTP-Port-Forwards muss die Option ausdrücklich auf `true` gesetzt werden.

### Sitzungen und lokale Anmeldung

Sitzungen gelten acht Stunden ab Anmeldung und werden nicht automatisch verlängert. Sie liegen ausschließlich im Server-Arbeitsspeicher; ein Neustart meldet alle Benutzer ab. „Abmelden“ widerruft die jeweilige Sitzung. Ablauf, HTTP 401 oder Abmelden verwerfen auch entschlüsselte Secrets und lokale Bearbeitungsstände. Es werden maximal 128 Sitzungen gehalten; bei Überschreitung wird die älteste widerrufen. Insgesamt sind fünf Anmeldeversuche pro Minute erlaubt; weitere Versuche erhalten HTTP 429 mit `Retry-After`.

Zum Passwortwechsel das Secret mit einem neuen bcrypt-Hash aktualisieren und anschließend das Deployment neu starten. Zugangsdaten werden beim Start gelesen; der Neustart beendet alle Sitzungen:

```sh
kubectl -n diagnostics rollout restart deployment/kubekit
```

Direkte Backend-Konfiguration: `AUTH_CREDENTIALS_DIR` (Standard `/etc/kubekit/auth`) enthält `username` und `passwordHash`; `AUTH_ALLOW_INSECURE_HTTP` ist standardmäßig `false`. Das Secret wird als schreibgeschütztes Volume gemountet; zusätzliche Kubernetes-Leserechte sind dafür nicht nötig.

### Optionaler OpenShift-Login

Mit `auth.openshift.enabled=true` erscheint zusätzlich **Mit OpenShift anmelden**. Das lokale Formular und sein Secret bleiben erforderlich und funktionieren auch bei einer OpenShift-Störung.

Mit `auth.openshift.createOAuthClient=true` verwaltet Helm zusätzlich einen clusterweiten OpenShift-OAuthClient. Der Client heißt wie `auth.openshift.clientID` und registriert `/api/auth/openshift/callback` unter der öffentlichen HTTPS-Adresse `auth.openshift.publicURL`. Wähle für einen neuen Client eine clusterweit eindeutige ID. Für einen separat registrierten Client bleibt `createOAuthClient` auf `false` (Standard).

Lege vor der Installation ein Secret mit einem zufällig erzeugten OAuth-Client-Secret im Release-Namespace an. Die Anwendung und Helm verwenden denselben Schlüssel aus diesem Secret. Für den Namespace `diagnostics` beispielsweise:

```sh
oc -n diagnostics create secret generic kubekit-oauth \
  --from-file=clientSecret=/secure/path/clientSecret
```

Ergänze die Helm-Werte für die Installation:

```yaml
auth:
  allowInsecureHttp: false
  openshift:
    enabled: true
    createOAuthClient: true
    publicURL: https://kubekit.apps.example.com
    oauthURL: https://oauth-openshift.apps.example.com
    clientID: kubekit-diagnostics
    existingSecret: kubekit-oauth
    clientSecretKey: clientSecret
    allowedGroups:
      - kubekit-users
```

Die HTTPS-Route oder der Ingress muss unter `publicURL` erreichbar sein. Die Helm-Identität benötigt Leserechte für das angegebene Secret und Verwaltungsrechte für `oauthclients.oauth.openshift.io`. Verwende eine clusterverbundene Helm-Installation oder für einen Probelauf `--dry-run=server`. Der Client-Secret-Wert steht im gerenderten OAuthClient und in den Helm-Release-Daten. Behandle diese Daten und die Ausgabe eines Probelaufs als vertraulich.

Nach einer Änderung des Client-Secrets führe ein Helm-Upgrade aus und starte das Deployment neu, damit die Anwendung den neuen Wert einliest. Helm entfernt den chartverwalteten OAuthClient bei der Deinstallation des Releases oder wenn `createOAuthClient` per Upgrade auf `false` gesetzt wird.

OpenShift-Benutzer benötigen mindestens eine Gruppe aus `auth.openshift.allowedGroups`. Ihre Namespace-Sicht ist die Schnittmenge aus `allowedNamespaces` und den mit ihrem eigenen OAuth-Token sichtbaren OpenShift-Projekten. Diese Einschränkung gilt auch für direkte API-Aufrufe, Testhistorie, Topologie und SealedSecrets-Inventar. Ergebnisse innerhalb eines sichtbaren Namespace sind gemeinsam sichtbar. Aktionen führt weiterhin der Backend-ServiceAccount aus; Projektsichtbarkeit erlaubt damit Anwendungsfunktionen auch dann, wenn der Benutzer selbst keine Jobs erstellen darf. Die Ziel-URL eines Verbindungstests bleibt frei; eingeschränkt wird dessen Quell-Namespace.

Identität, Gruppen und Projektsicht werden spätestens beim ersten API-Aufruf nach 60 Sekunden erneut geprüft. Bei nicht prüfbaren Rechten liefert die API 503 ohne geschützte Daten, bei abgelehntem Token oder fehlender zugelassener Gruppe 401. Die UI verwirft geschützte Ansichten bei erkannten Änderungen oder Prüfungsfehlern und prüft OpenShift-Sitzungen zusätzlich alle 30 Sekunden sowie beim Zurückkehren zum Browserfenster. Bereits gestartete Jobs dürfen fertiglaufen und werden weiterhin aufgeräumt. OpenShift-Tokens bleiben ausschließlich im Backend-Speicher; Sitzungen enden spätestens nach acht Stunden oder bei bekanntem Tokenablauf. Neustart und Abmelden verwerfen die lokale Sitzung; OpenShift-SSO bleibt beim Abmelden bestehen.

Private SealedSecrets-Controller-Schlüssel und **Entschlüsseln** sind ausschließlich lokalen Administrator-Sitzungen zugänglich – auch wenn ein OpenShift-Benutzer dieselben Gruppen, Namespaces oder denselben Anzeigenamen besitzt. Öffentliche Zertifikate bleiben bei aktivierter Funktion zugänglich.

## Verbindungstests

Die Oberfläche ist unter `/#/tests` erreichbar. Als Quelle wird ein freigegebener Namespace gewählt; als Ziel dienen externe HTTP-/HTTPS-URLs oder Service-DNS-Namen. Eine Serviceauswahl erzeugt eine editierbare URL. Protokoll, Port und Pfad müssen zum Service passen. Die Cluster-DNS-Domain ist über `clusterDomain` konfigurierbar und standardmäßig `cluster.local`.

Ein Test verwendet GET oder HEAD, folgt keinen Weiterleitungen und sendet weder Zugangsdaten noch individuelle Header. curl verwendet keine Proxy-Umgebungsvariablen; TLS-Prüfung ist standardmäßig aktiv.

- Standardmäßig gelten 5 Sekunden Verbindungs-Timeout und 20 Sekunden Gesamtdauer; maximal sind 60 Sekunden erlaubt.
- Ein Job erhält zusätzlich 30 Sekunden für Scheduling und Containerstart. Das Backend wartet höchstens weitere 20 Sekunden.
- HTTP 4xx/5xx bedeuten, dass eine Gegenstelle erreicht wurde, aber einen HTTP-Fehler lieferte. curl-Fehler zeigen unter anderem DNS-, TCP- oder Zertifikatsprobleme. Ein Netzwerk-Timeout allein beweist keine NetworkPolicy-Sperre.
- DNS-, TCP- und TLS-Zeiten sind kumulative curl-Zeitpunkte seit Testbeginn, keine getrennten Phasendauern. TLS-Zeit ist für HTTP null.
- Response-Bodies sind auf 64 KiB begrenzt; größere Antworten führen zu curl-Exitcode 63. Logs sind auf 256 KiB begrenzt; sehr große Header können die frühere Ausgabe abschneiden. Ausgabe ist Text und wird niemals als HTML ausgeführt.
- Höchstens fünf Tests laufen gleichzeitig; die letzten 100 Ergebnisse werden im Backend-RAM gehalten. Jobs werden nach Erfassung gelöscht, die Job-TTL beträgt 120 Sekunden nach Abschluss. Bei fehlgeschlagener Bereinigung erscheint eine Meldung im Ergebnis.
- Ein Backend-Neustart verliert Verlauf und laufende Tests. Job-Laufzeitlimit und TTL bleiben im Cluster wirksam. Es ist nur eine Backend-Replik vorgesehen.

Freigegebene Quell- und Ziel-Namespaces sind dieselbe explizite Liste. Services werden direkt im jeweiligen Namespace gelesen; clusterweites Auflisten von Namespaces ist nicht nötig.

### Pod-Labels übernehmen

Im optionalen Bereich **Pod-Labels** können eigene Schlüssel/Wert-Paare gesetzt oder alle beziehungsweise ausgewählte übernehmbare Labels eines Pods im Quell-Namespace kopiert werden. Übernommene Labels lassen sich bearbeiten oder entfernen; bei gleichen Schlüsseln überschreibt eine erneute Übernahme den bisherigen Wert. Auch `app.kubernetes.io/name` darf überschrieben werden. Beim Wechsel des Quell-Namespace werden eigene Labels zurückgesetzt.

Labels werden nur auf dem Test-Pod gesetzt, nicht auf dem Job-Objekt. Der Test-Pod hat standardmäßig `app.kubernetes.io/name=kubekit-probe` und die unveränderliche interne Kennzeichnung `kubekit/test-id=<id>`. Identität, ServiceAccount, Annotationen und Sidecars einer Anwendung werden nicht übernommen. Namespacegleichheit bedeutet deshalb nicht dieselben NetworkPolicy-/Service-Mesh-Regeln. Automatische Sidecar-Injektion und ServiceAccount-Admission des Clusters können das Ergebnis beeinflussen; für vorhersehbare Tests sind Namespace-Einstellungen entsprechend zu prüfen.

`POST /api/tests` akzeptiert optional `labels` als Schlüssel/Wert-Objekt:

```json
{"namespace":"team-a","url":"https://example.org","labels":{"app":"backend","app.kubernetes.io/name":"my-app","team":"platform"}}
```

Ohne dieses Feld bleibt das bisherige Verhalten erhalten. Schlüssel und Werte werden nach Kubernetes-Label-Regeln geprüft; leere Werte sind zulässig. Die Schlüsselbereiche `kubekit/` und `batch.kubernetes.io/` sowie die alten Job-Labels `controller-uid` und `job-name` sind reserviert und können weder manuell gesetzt noch übernommen werden. Kubernetes ergänzt die Job-Labels selbst. Die interne Test-ID bleibt unabhängig von den übernommenen Anwendungslabels erhalten.

Die Pod-Auswahl verwendet nur vorhandene `list`-Rechte im freigegebenen Quell-Namespace; zusätzliche RBAC-Rechte sind nicht erforderlich. Der Pod-Endpunkt liefert `{name, labels, excludedLabels}` pro Pod, keine Pod-Spezifikation. Die Übernahme ist ein Snapshot zum Zeitpunkt des Abrufs; spätere Änderungen am Quell-Pod verändern den Test nicht. Verwendete eigene Labels werden mit dem Testergebnis gespeichert und angezeigt. Gleiche Labels können sowohl NetworkPolicy- als auch Service-Selektoren treffen; sie bilden weiterhin nicht sämtliche Eigenschaften einer Anwendung nach.

### Pod-Sicherheit

Backend und Probe verwenden Non-Root, ein schreibgeschütztes Root-Dateisystem, RuntimeDefault-seccomp und keine Linux-Capabilities. Im Probe-Pod wird keine feste UID erzwungen, damit OpenShift eine zulässige UID vergeben kann; der Pod mountet keinen ServiceAccount-Token. Die Kompatibilität mit den konkreten SCCs und Admission-Regeln muss im Zielcluster geprüft werden.

## NetworkPolicy-Analyse

Die zweite Seite ist über **NetworkPolicies** oder direkt unter `/#/policies` erreichbar. Sie zeigt gerichtete Verbindungen zwischen den konfigurierten Namespaces. Ein Pfeil öffnet die Begründungen für jedes Pod-Paar einschließlich Egress-/Ingress-Entscheidung und Policy-Namen. Die Zielauswahl bietet dieselben Details auch per Tastatur.

Protokoll (TCP/UDP/SCTP) und Zielport sind filterbar; Standard ist TCP 443. **Anwenden / aktualisieren** liest Namespace-Labels, nicht abgeschlossene und nicht zur Löschung markierte Pods sowie Standard-NetworkPolicies neu ein. Pending-Pods werden anhand ihrer aktuellen Labels und deklarierten Ports mitbewertet. Der Snapshot entsteht aus mehreren API-Abfragen und ist keine atomare Clusteraufnahme. Es werden keine Debug-Pods gestartet. Graph und Zeitpunkt ändern sich erst nach erfolgreichem Laden; bei Fehlern bleibt ein früherer Snapshot ausdrücklich als solcher sichtbar.

### Bedeutung der Statuswerte

| Status | Bedeutung |
| --- | --- |
| Erlaubt | Egress und Ingress erlauben alle betrachteten Pod-Paare für den gewählten Port und das Protokoll. |
| Teilweise erlaubt | Einige Pod-Paare sind erlaubt, andere blockiert. |
| Blockiert | Alle betrachteten Pod-Paare sind durch mindestens eine Richtung blockiert. |
| Unbekannt | Fehlende Leserechte/-daten oder nicht eindeutig bewertbare Pod-Paare verhindern eine vollständige Aussage. Bekannte Teilergebnisse bleiben sichtbar. |
| Keine Pods | Mindestens ein Namespace enthält keine auswertbaren Pods. |

Die Analyse berücksichtigt additive Freigaben, Policy-Isolation und `policyTypes`-Standardwerte, Namespace-/Pod-Selektoren samt MatchExpressions, numerische oder benannte Zielports und Portbereiche. Benannte Ports werden anhand der Zielcontainer aufgelöst. Eine einzelne eindeutig blockierende Richtung reicht aus, um ein Pod-Paar als blockiert zu bewerten; eine eindeutige Freigabe in derselben Richtung überstimmt unklare alternative Freigaben.

`hostNetwork`-Pod-Paare sowie entscheidungsrelevante `ipBlock`-Regeln bleiben unbekannt, weil Behandlung und NAT-Reihenfolge vom Netzwerkprovider abhängen können. Die Auswertung behandelt die Richtung einer neuen Verbindung; zustandsabhängiger Antwortverkehr wird nicht als zusätzliche umgekehrte Verbindung dargestellt.

> **Hinweis:** Die Anzeige beschreibt Freigaben laut Standard-Kubernetes-NetworkPolicies, nicht tatsächlich getestete Erreichbarkeit. CNI-Durchsetzung, DNS-Zugriff, Service-/NAT-Routing, Anwendungen, Service Mesh, AdminNetworkPolicies, OpenShift-EgressFirewall und weitere Regelsysteme werden nicht ausgewertet. Ohne Policy-Isolation bedeutet „erlaubt“ lediglich, dass Standard-NetworkPolicies die Verbindung nicht einschränken. Externe Hosts und Selbstverbindungen erscheinen nicht im Graph.

Beim Upgrade muss das Helm Chart mit aktualisiert werden, damit die zusätzlichen Leserechte und die ClusterRoleBinding vorhanden sind. Frühere Abnahme: [tests/topology-smoke.md](https://github.com/gattma/KubeKit/blob/260dc60ecf08a85a228bd7cd32d379f4cb64d494/tests/topology-smoke.md).

## SealedSecrets bearbeiten

### Aktivieren

Die Seite `/#/sealed-secrets` ist standardmäßig deaktiviert. Sie benötigt die Sealed-Secrets-CRD und den Namespace, in dem der Controller seine Schlüssel-Secrets verwaltet:

```sh
helm upgrade --install kubekit ./charts/kubekit \
  --namespace diagnostics \
  --reuse-values \
  --set auth.existingSecret=kubekit-auth \
  --set sealedSecrets.enabled=true \
  --set sealedSecrets.operatorNamespace=sealed-secrets
```

Bei einer Erstinstallation zusätzlich Image, Probe-Image und `allowedNamespaces` wie im [Schnellstart](#installieren-und-starten) konfigurieren. Der Operator-Namespace muss bereits existieren; er muss nicht in `allowedNamespaces` stehen.

Das Backend listet SealedSecrets ausschließlich in den freigegebenen Anwendungs-Namespaces und erhält dort nur `list/get` auf `bitnami.com/sealedsecrets`. Es liest nicht deren generierte Kubernetes-Secrets. Im Operator-Namespace benötigt der ServiceAccount `list` auf Secrets. Die Anwendung filtert auf `sealedsecrets.bitnami.com/sealed-secrets-key=active` und verwendet `tls.key`/`tls.crt`. Kubernetes-RBAC kann `list` nicht auf dieses Label einschränken: Die Berechtigung umfasst sämtliche Secrets dieses Namespace. Sie wird nur bei aktivierter Funktion vergeben; zusätzliche Schreibrechte gibt es nicht.

Die privaten Controller-Schlüssel werden erst nach einem Klick auf **Entschlüsseln** an den Browser übertragen. Sie können grundsätzlich SealedSecrets des gesamten Controllers entschlüsseln – auch außerhalb der Anwendungs-Freigabeliste. Die Funktion ist deshalb ausschließlich für vertrauenswürdige Administratoren vorgesehen. Öffentliche Zertifikate bleiben bei aktivierter Funktion zugänglich.

### Entschlüsseln, bearbeiten und exportieren

Der Browser probiert alle verfügbaren Schlüssel, einschließlich älterer Schlüssel. Entschlüsselung, Bearbeitung und Neuverschlüsselung erfolgen lokal mit Web Crypto; Klartexte und bearbeitete Werte werden nicht zurückgesendet. Unterstützt sind Strict-, Namespace-wide- und Cluster-wide-Scope sowie das aktuelle `spec.encryptedData`-Format. Legacy-`spec.data` bleibt nur lesbar. Kryptografie benötigt HTTPS oder localhost; ein lokaler Port-Forward genügt.

Nach erfolgreicher vollständiger Entschlüsselung wird das Secret als YAML bearbeitet: lesbare UTF-8-Werte unter `stringData`, Binärdaten als Base64 unter `data`. Name und Namespace können für den Export geändert werden, auch auf einen gültigen Namespace außerhalb der Freigabeliste. Das neue SealedSecret und dessen Template übernehmen beide Werte; die Neuverschlüsselung bindet die Daten entsprechend dem bisherigen Scope an das Exportziel. Der Dateiname verwendet den neuen Namespace und Namen. Das Original im Cluster bleibt unverändert; es wird nichts angewendet oder verschoben. Das gewählte Zertifikat muss zum Controller passen, der den Export später verarbeitet. Vorhandene `spec.template`-Ausdrücke werden weder ausgeführt noch angepasst; Abhängigkeiten beim Entfernen oder Umbenennen von Datenfeldern sind selbst zu berücksichtigen.

Für die Neuverschlüsselung wird das aktuell gültige RSA-Zertifikat mit dem neuesten `NotBefore` vorausgewählt. Andere geladene Zertifikate können gewählt werden; abgelaufene oder noch nicht gültige Zertifikate werden für den Export abgewiesen. Pro Datenfeld entsteht ein neuer zufälliger AES-Schlüssel im offiziellen Sealed-Secrets-Hybridformat. Der Export entfernt Cluster-Laufzeitmetadaten, OwnerReferences, Finalizer, `status` und veraltete Last-Applied-Annotationen; deklarative Spezifikation und relevante Labels/Annotationen bleiben erhalten.

Das Ergebnis lässt sich ausschließlich als verschlüsseltes YAML kopieren oder herunterladen. Es gibt keine Apply-/Save-Funktion. Zurücksetzen, Ressourcenwechsel und Verlassen der Seite verwerfen den lokalen Bearbeitungsstand. Weder Browser-Speicher noch Backend-Caches werden für Schlüssel oder Klartexte verwendet; HTTP-Antworten sind `no-store`. Physische Speicherlöschung ist nicht garantiert: JavaScript-Garbage-Collection und gegebenenfalls geöffnete Browser-Entwicklertools liegen außerhalb der Anwendungskontrolle.

### API und Kompatibilitätsprüfung

| Pfad | Inhalt |
| --- | --- |
| `/api/sealed-secrets` | Aktivierungsstatus, SealedSecrets und Fehler pro Namespace |
| `/api/sealed-secrets/certificates` | Öffentliche Controller-Zertifikate |
| `/api/sealed-secrets/keys` | Private Controller-Schlüssel und zugehörige Zertifikate, nur für explizite Entschlüsselungsanfragen |

Die Formatkompatibilität mit der offiziellen Go-Bibliothek lässt sich im [separaten Testmodul aus dem früheren Repository-Stand](https://github.com/gattma/KubeKit/tree/260dc60ecf08a85a228bd7cd32d379f4cb64d494/tests/sealed-compat) prüfen (nicht im Produktimage):

```sh
cd tests/sealed-compat
go mod download
cd ../../web
npm ci
npm run test:crypto
```

Die Tests erzeugen temporäre synthetische Schlüssel, entschlüsseln offiziell erzeugte Fixtures im Browser-Code und prüfen den umgekehrten Weg mit der offiziellen Bibliothek. Keine echten privaten Schlüssel als Testdateien ablegen. Frühere Abnahme: [tests/sealed-secrets-smoke.md](https://github.com/gattma/KubeKit/blob/260dc60ecf08a85a228bd7cd32d379f4cb64d494/tests/sealed-secrets-smoke.md).

## Persönliche Debug-Pods

### Aktivieren und Images konfigurieren

Die Funktion ist standardmäßig deaktiviert und benötigt ein Helm-Upgrade für die zusätzlichen Berechtigungen. Unter **Debug-Pods** (`/#/debug-pods`) können angemeldete Benutzer ein freigegebenes Debug-Image und einen zugänglichen Namespace auswählen. Image-Katalog, maximale Laufzeit und automatische Bereinigung werden im Helm Chart konfiguriert.

Das optionale curl-Debug-Image enthält `/bin/sh`, curl und CA-Zertifikate. Sein Hauptprozess hält den Container für Terminalzugriffe am Leben. Bauen und bei Bedarf in die eigene Registry übertragen:

```sh
docker build -f container/Containerfile.debug-curl \
  -t registry.example.org/tools/kubekit-debug-curl:0.1.0 .
docker push registry.example.org/tools/kubekit-debug-curl:0.1.0
```

Beispiel für eine zusätzliche Helm-Wertedatei:

```yaml
debugPods:
  enabled: true
  maxLifetimeSeconds: 7200
  cleanupAfterSeconds: 300
  imagePullSecrets: []
  images:
    - id: curl-debug
      displayName: curl Debug
      description: Shell mit curl für HTTP-/HTTPS-Diagnosen
      image: registry.example.org/tools/kubekit-debug-curl:0.1.0
      shell: ["/bin/sh"]
```

Diese Werte ergänzen die regulären Installationswerte einschließlich `auth.existingSecret` und `allowedNamespaces`. `maxLifetimeSeconds` muss positiv sein; der Standard beträgt zwei Stunden. `cleanupAfterSeconds` ist die Aufbewahrung nach Abschluss, standardmäßig fünf Minuten; null erlaubt sofortige Bereinigung. Ein aktivierter leerer Image-Katalog zeigt eine Erklärung und erlaubt keine Starts. Image-Einträge können optional `command` und `args` als Argumentlisten setzen; ohne diese Felder gelten die Image-Standardwerte. Jedes Image muss mit dem eingeschränkten Pod-Profil starten, dauerhaft laufen und die konfigurierte Shell bereitstellen. Die UI erlaubt ausschließlich Katalogeinträge, keine freien Images oder Pod-Spezifikationen.

Private Registry-Zugangsdaten werden über `debugPods.imagePullSecrets: [{name: registry-credentials}]` referenziert. Diese Secrets müssen in jedem verwendeten Ziel-Namespace existieren. Sie sind unabhängig von `imagePullSecrets` für das Backend; das Backend erhält keine zusätzlichen Secret-Leserechte.

### Pods verwalten und das Terminal verwenden

**Meine Debug-Pods** listet ausschließlich selbst gestartete Ressourcen in aktuell zugänglichen Namespaces, mit Status, Startproblemen und Restlaufzeit. Besitz hängt an Login-Provider und stabiler Benutzer-ID und bleibt nach erneuter Anmeldung und Backend-Neustart erhalten. Alle Personen mit demselben lokalen Administrator-Login gelten als ein Besitzer; getrennte persönliche Zuordnung benötigt individuelle OpenShift-Anmeldungen. Der lokale Administrator sieht keine zusätzlichen Debug-Pods anderer Identitäten. OpenShift-Nutzer bleiben auf `allowedNamespaces ∩ sichtbare Projekte` eingeschränkt. Aktionen erfolgen wie bei Verbindungstests mit dem Backend-ServiceAccount.

**Terminal** öffnet eine interaktive Shell im eigenen laufenden Container, beispielsweise für `curl -v https://example.org`. Größenänderung und Ctrl+C werden übertragen. `exit`, Schließen und Seitenwechsel beenden die Terminalverbindung; der Pod läuft weiter. Erneut verbinden startet eine neue Shell, setzt aber weder Sitzung noch Pod-Laufzeit zurück. Terminalausgaben und Eingaben werden von KubeKit nicht aufgezeichnet. Abmelden widerruft offene Terminals serverseitig, auch in anderen Tabs. Sitzungsablauf und Rechteverlust schließen Verbindungen bei der nächsten Prüfung (alle fünf Sekunden; OpenShift-Rechteprüfung mit dem bestehenden Cache von höchstens 60 Sekunden).

**Beenden / Löschen** löscht den zugehörigen Job und seine Pods. Jeder Start verwendet einen Job mit `backoffLimit: 0`, `restartPolicy: Never`, `activeDeadlineSeconds` und Job-TTL. Kubernetes beendet die Ausführung nach der maximalen Laufzeit und räumt danach selbst auf, auch bei ausgefallenem Backend. Die Laufzeit beginnt mit dem Job-Start und umfasst Scheduling und Image-Pull; Controller-Verarbeitung und Pod-Terminierung können das sichtbare Ende verzögern. Abgeschlossene Ressourcen bleiben bis zur TTL-Bereinigung sichtbar. Deaktivieren der Funktion oder Deinstallieren von KubeKit beendet bestehende Debug-Jobs nicht sofort; gespeicherte Laufzeitgrenzen und TTL gelten weiter.

Debug-Pods verwenden Non-Root ohne feste Pod-UID, RuntimeDefault-seccomp, keine Linux-Capabilities, keinen ServiceAccount-Token und ein schreibgeschütztes Root-Dateisystem. `/tmp` ist ein auf 64 MiB begrenztes `emptyDir`; Requests sind 10m CPU / 32 MiB RAM, Limits 250m CPU / 128 MiB RAM. Zusätzliche Privilegien für Paketmitschnitte oder Host-Zugriff sind nicht vorgesehen. Bei aktivierter Funktion erhält das Backend zusätzlich Jobs `list`, Pods `get` und `pods/exec` `create` ausschließlich in den konfigurierten Namespaces. Kubernetes-RBAC kann Exec nicht nach Besitz filtern; das Backend prüft Besitzer und Job-/Pod-Zuordnung.

### Proxy und API

Browser und Backend benötigen eine Same-Origin-WebSocket-Verbindung; vorgeschaltete Proxies müssen WebSocket-Upgrades und lange Verbindungen unterstützen. Kubernetes-Exec verwendet POST/SPDY zum API-Server. Es wird kein zusätzlicher Terminal-Service im Debug-Pod geöffnet. Der Browser verwendet das bestehende HttpOnly-Sitzungscookie; Tokens gehören nicht in Terminal-URLs. Bei Backend-Neustart ist eine erneute Anmeldung erforderlich.

Debug-Pod-API: `GET /api/debug-pods/config`, `GET/POST /api/debug-pods`, `DELETE /api/debug-pods/{namespace}/{id}` und der WebSocket-Endpunkt `GET /api/debug-pods/{namespace}/{id}/terminal`. POST akzeptiert ausschließlich `{ "imageId": "curl-debug", "namespace": "team-a" }`. Fremde, nicht sichtbare und nicht vorhandene individuelle Ressourcen liefern 404. Wiederholtes Löschen einer bereits entfernten Ressource ist damit gefahrlos. Direkte Backend-Konfiguration: `DEBUG_PODS_CONFIG` enthält dasselbe JSON-Objekt wie der Helm-Abschnitt und `DEBUG_PODS_INSTALLATION` eine stabile Installationskennung, beispielsweise `diagnostics/kubekit`.

Frühere Abnahme und ausführliche Kubernetes-/OpenShift-Validierung: [tests/debug-pods-smoke.md](https://github.com/gattma/KubeKit/blob/260dc60ecf08a85a228bd7cd32d379f4cb64d494/tests/debug-pods-smoke.md).

## Berechtigungen des Backend-ServiceAccounts

Das Backend nutzt In-Cluster-Konfiguration. Sein ServiceAccount erhält ausschließlich in freigegebenen Namespaces: Jobs `create/get/delete`, Pods `list`, Pod-Logs `get`, Services und NetworkPolicies `list`. Eine zusätzliche ClusterRole erlaubt ausschließlich `get` auf Namespace-Objekte aus `allowedNamespaces` über `resourceNames`, damit Namespace-Selektoren anhand ihrer Labels ausgewertet werden können. Es gibt kein clusterweites Namespace-Listing.

Kubernetes RBAC kann das Erstellen und Löschen nicht nach dynamischen Job-Labels einschränken; die Anwendung selbst operiert nur auf ihren Test-Jobs. Es gibt keinen clusterweiten Schreibzugriff. Bestehende Cluster-/Namespace-NetworkPolicies bestimmen erlaubte Verbindungen. curl und Backend müssen die Kubernetes API beziehungsweise DNS und Ziele erreichen können.

## API

| Methode | Pfad | Ergebnis |
| --- | --- | --- |
| GET | `/healthz` | Prozessstatus |
| POST | `/api/auth/login` | Anmeldung; liefert `username` und `expiresAt` |
| GET | `/api/auth/session` | Aktuelle Sitzung |
| POST | `/api/auth/logout` | Sitzung widerrufen, HTTP 204 |
| GET | `/api/namespaces` | `{namespaces, clusterDomain}` |
| GET | `/api/namespaces/{namespace}/services` | Services mit TCP-Ports |
| GET | `/api/namespaces/{namespace}/pods` | Pod-Namen mit übernehmbaren Labels und ausgenommenen Label-Schlüsseln |
| POST | `/api/tests` | Neuer Test, HTTP 202 |
| GET | `/api/tests` | Neueste Tests zuerst |
| GET | `/api/tests/{id}` | Einzelner Test |
| GET | `/api/network-policy-topology?protocol=TCP&port=443` | Policy-Snapshot mit Namespaces, gerichteten Verbindungen und Pod-Paar-Begründungen |

Die Authentifizierungs-API verwendet `POST /api/auth/login` mit JSON `{ "username": "…", "password": "…" }`. Login und Sitzungsabfrage liefern `username` und `expiresAt`; Logout liefert HTTP 204.

Beispiel für einen Verbindungstest:

```sh
curl -H 'Content-Type: application/json' http://localhost:8080/api/tests \
  -d '{"namespace":"team-a","url":"https://example.org","method":"GET","connectTimeout":5,"timeout":20,"insecure":false}'
```

Teststatus sind `waiting`, `running`, `completed` und `failed`. Ergebnisse enthalten `request`, `created`, `finished`, `output`, `error` sowie curl-`metrics` (unter anderem `http_code`, `exitcode`, `remote_ip`, `time_namelookup`, `time_connect`, `time_appconnect`, `time_total`). POST akzeptiert nur JSON, liefert 400 bei ungültigen Eingaben und 429 bei ausgelastetem Backend. Es gibt keine CORS-Freigabe.

## Entwicklung und Prüfung

```sh
go test -race ./...
go vet ./...
go build -o bin/kubekit ./cmd/server
cd web
npm ci
npm run build
cd ..
helm lint charts/kubekit \
  --set auth.existingSecret=kubekit-auth \
  --set 'allowedNamespaces={team-a,team-b}'
helm template kubekit charts/kubekit \
  --namespace diagnostics \
  --set auth.existingSecret=kubekit-auth \
  --set 'allowedNamespaces={team-a,team-b}'
```

Das Backend startet bewusst nur im Cluster. Für lokale UI-Änderungen den Build erzeugen und das Containerimage neu bereitstellen. Backend-Tests verwenden Fake-Kubernetes-Clients und einen lokalen HTTP-Kubernetes-Server für tatsächliches client-go-Logstreaming.
