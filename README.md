# KubeKit

HTTP-/HTTPS-Verbindungstests aus Kubernetes- und OpenShift-Namespaces. Go-Backend und React/TypeScript-UI laufen zusammen in einem Container. Jeder Test startet einen eigenen kurzlebigen Job im gewählten Quell-Namespace.

## Persönliche Debug-Pods mit Browser-Terminal

Unter **Debug-Pods** (`/#/debug-pods`) können angemeldete Benutzer ein freigegebenes Debug-Image und einen zugänglichen Namespace auswählen. Der Image-Katalog, die maximale Laufzeit und die automatische Bereinigung werden im Helm Chart konfiguriert. Die Funktion ist standardmäßig deaktiviert und benötigt ein Helm-Upgrade für die zusätzlichen Berechtigungen.

Das separate curl-Debug-Image enthält `/bin/sh`, curl und CA-Zertifikate. Sein Hauptprozess hält den Container für Terminalzugriffe am Leben. Bauen und bei Bedarf in die eigene Registry übertragen:

```sh
docker build -f Dockerfile.debug-curl \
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

Diese Werte ergänzen die regulären Installationswerte einschließlich `auth.existingSecret` und `allowedNamespaces`. `maxLifetimeSeconds` muss positiv sein; der Standard beträgt zwei Stunden. `cleanupAfterSeconds` ist die Aufbewahrung nach Abschluss, standardmäßig fünf Minuten; null erlaubt sofortige Bereinigung. Ein aktivierter leerer Image-Katalog zeigt eine Erklärung und erlaubt keine Starts. Optional setzen Image-Einträge `command` und `args` als Argumentlisten; ohne diese Felder gelten die Image-Standardwerte. Jedes Image muss mit dem eingeschränkten Pod-Profil starten, dauerhaft laufen und die konfigurierte Shell bereitstellen. Die UI erlaubt ausschließlich Katalogeinträge, keine freien Images oder Pod-Spezifikationen.

Private Registry-Zugangsdaten über `debugPods.imagePullSecrets: [{name: registry-credentials}]` referenzieren. Diese Secrets müssen in jedem verwendeten Ziel-Namespace existieren. Sie sind unabhängig von `imagePullSecrets` für das Backend; das Backend erhält keine zusätzlichen Secret-Leserechte.

**Meine Debug-Pods** listet ausschließlich selbst gestartete Ressourcen in aktuell zugänglichen Namespaces, mit Status, Startproblemen und Restlaufzeit. Besitz hängt an Login-Provider und stabiler Benutzer-ID und bleibt nach erneuter Anmeldung und Backend-Neustart erhalten. Alle Personen mit demselben lokalen Administrator-Login gelten als ein Besitzer; getrennte persönliche Zuordnung benötigt individuelle OpenShift-Anmeldungen. Der lokale Administrator sieht keine zusätzlichen Debug-Pods anderer Identitäten. OpenShift-Nutzer bleiben auf `allowedNamespaces ∩ sichtbare Projekte` eingeschränkt. Aktionen erfolgen wie bei Verbindungstests mit dem Backend-ServiceAccount.

**Terminal** öffnet eine interaktive Shell im eigenen laufenden Container, beispielsweise für `curl -v https://example.org`. Größenänderung und Ctrl+C werden übertragen. `exit`, Schließen und Seitenwechsel beenden die Terminalverbindung; der Pod läuft weiter. Erneut verbinden startet eine neue Shell, setzt aber weder Sitzung noch Pod-Laufzeit zurück. Terminalausgaben und Eingaben werden von KubeKit nicht aufgezeichnet. Abmelden widerruft offene Terminals serverseitig, auch in anderen Tabs. Sitzungsablauf und Rechteverlust schließen Verbindungen bei der nächsten Prüfung (alle fünf Sekunden, OpenShift-Rechteprüfung mit dem bestehenden Cache von höchstens 60 Sekunden).

**Beenden / Löschen** löscht den zugehörigen Job und seine Pods. Jeder Start verwendet einen Job mit `backoffLimit: 0`, `restartPolicy: Never`, `activeDeadlineSeconds` und Job-TTL. Kubernetes beendet die Ausführung nach der maximalen Laufzeit und räumt danach selbst auf, auch bei ausgefallenem Backend. Die Laufzeit beginnt mit dem Job-Start und umfasst Scheduling und Image-Pull; Controller-Verarbeitung und Pod-Terminierung können das sichtbare Ende verzögern. Abgeschlossene Ressourcen bleiben bis zur TTL-Bereinigung sichtbar. Deaktivieren der Funktion oder Deinstallieren von KubeKit beendet bestehende Debug-Jobs nicht sofort; ihre gespeicherten Laufzeitgrenzen und TTL gelten weiter.

Debug-Pods verwenden Non-Root ohne feste Pod-UID, RuntimeDefault-seccomp, keine Linux-Capabilities, keinen ServiceAccount-Token und ein schreibgeschütztes Root-Dateisystem. `/tmp` ist ein auf 64 MiB begrenztes `emptyDir`; Requests sind 10m CPU / 32 MiB RAM, Limits 250m CPU / 128 MiB RAM. Zusätzliche Privilegien für Paketmitschnitte oder Host-Zugriff sind nicht vorgesehen. Bei aktivierter Funktion erhält das Backend zusätzlich Jobs `list`, Pods `get` und `pods/exec` `create` ausschließlich in den konfigurierten Namespaces. Kubernetes-RBAC kann Exec nicht nach Besitz filtern; das Backend prüft Besitzer und Job-/Pod-Zuordnung.

Browser und Backend benötigen eine Same-Origin-WebSocket-Verbindung, vorgeschaltete Proxies müssen WebSocket-Upgrades und lange Verbindungen unterstützen. Kubernetes-Exec verwendet POST/SPDY zum API-Server. Es wird kein zusätzlicher Terminal-Service im Debug-Pod geöffnet. Der Browser verwendet das bestehende HttpOnly-Sitzungscookie; Tokens gehören nicht in Terminal-URLs. Bei Backend-Neustart ist eine erneute Anmeldung erforderlich.

Neue APIs: `GET /api/debug-pods/config`, `GET/POST /api/debug-pods`, `DELETE /api/debug-pods/{namespace}/{id}` und der WebSocket-Endpunkt `GET /api/debug-pods/{namespace}/{id}/terminal`. POST akzeptiert ausschließlich `{ "imageId": "curl-debug", "namespace": "team-a" }`. Fremde, nicht sichtbare und nicht vorhandene individuelle Ressourcen liefern 404. Wiederholtes Löschen einer bereits entfernten Ressource ist damit gefahrlos. Direkte Backend-Konfiguration: `DEBUG_PODS_CONFIG` enthält dasselbe JSON-Objekt wie der Helm-Abschnitt und `DEBUG_PODS_INSTALLATION` eine stabile Installationskennung, beispielsweise `diagnostics/connection-master`.

Validierung und ausführliche Kubernetes-/OpenShift-Abnahme: [tests/debug-pods-smoke.md](tests/debug-pods-smoke.md).

## Anmeldung

KubeKit benötigt einen gemeinsamen Administrator-Zugang. Nach der Anmeldung sind alle Funktionen innerhalb der konfigurierten Freigaben verfügbar. Registrierung und Rollenverwaltung sind nicht vorgesehen. Alle Fach-APIs sind ohne Sitzung gesperrt; `/healthz` und die statischen Dateien bleiben erreichbar.

Vor der Installation ein vorhandenes Kubernetes-Secret mit `username` und einem bcrypt-`passwordHash` vorbereiten. Mit `htpasswd` aus Apache HTTP Tools wird das Passwort interaktiv abgefragt; es steht weder im Shell-Befehl noch in Helm-Werten:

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

Passwörter dürfen höchstens 72 UTF-8-Bytes umfassen (bcrypt-Grenze). Es gibt keine Standardzugangsdaten. Ohne gültige Dateien startet der Server nicht; ohne `auth.existingSecret` bricht das Helm-Rendering ab.

HTTPS ist Standard: `auth.allowInsecureHttp=false` setzt ein Secure-Cookie. TLS kann durch einen vorgeschalteten Ingress oder eine Route beendet werden; der ursprüngliche Host muss erhalten bleiben. Für den lokalen HTTP-Port-Forward ist ausdrücklich `auth.allowInsecureHttp=true` zu setzen, wie im Installationsbeispiel. Der Login lässt sich nicht deaktivieren.

Optional bietet `auth.openshift.enabled=true` zusätzlich **Mit OpenShift anmelden** an. Das lokale Formular und sein Secret bleiben erforderlich und funktionieren auch bei einer OpenShift-Störung. Die Einrichtung ist in [OpenShift-Login](tests/openshift-login-smoke.md) mit OAuthClient, Secret, HTTPS-Route und Abnahme beschrieben.

OpenShift-Benutzer benötigen mindestens eine Gruppe aus `auth.openshift.allowedGroups`. Ihre Namespace-Sicht ist die Schnittmenge aus `allowedNamespaces` und den mit ihrem eigenen OAuth-Token sichtbaren OpenShift-Projekten. Diese Einschränkung gilt auch für direkte API-Aufrufe, Testhistorie, Topologie und SealedSecrets-Inventar. Ergebnisse bleiben innerhalb eines sichtbaren Namespace gemeinsam sichtbar. Die Anwendung führt Aktionen weiterhin mit ihrem Backend-ServiceAccount aus: Projektsichtbarkeit erlaubt damit die Anwendungsfunktionen auch dann, wenn der Benutzer selbst keine Jobs erstellen darf. Die Ziel-URL eines Verbindungstests bleibt frei; eingeschränkt wird dessen Quell-Namespace.

Identität, Gruppen und Projektsicht werden spätestens beim ersten API-Aufruf nach 60 Sekunden erneut geprüft. Bei nicht prüfbaren Rechten liefert die API 503 ohne geschützte Daten, bei abgelehntem Token oder fehlender zugelassener Gruppe 401. Die UI verwirft geschützte Ansichten bei erkannten Änderungen oder Prüfungsfehlern und prüft OpenShift-Sitzungen zusätzlich alle 30 Sekunden sowie beim Zurückkehren zum Browserfenster. Bereits gestartete Jobs dürfen fertiglaufen und werden weiterhin aufgeräumt. OpenShift-Tokens bleiben ausschließlich im Backend-Speicher; Sitzungen enden spätestens nach acht Stunden oder bei bekanntem Tokenablauf. Neustart und Abmelden verwerfen die lokale Sitzung; OpenShift-SSO bleibt beim Abmelden bestehen.

Private SealedSecrets-Controller-Schlüssel und **Entschlüsseln** sind ausschließlich lokalen Administrator-Sitzungen zugänglich, auch wenn ein OpenShift-Benutzer dieselben Gruppen, Namespaces oder denselben Anzeigenamen besitzt. Öffentliche Zertifikate bleiben bei aktivierter Funktion zugänglich.

Sitzungen gelten acht Stunden ab Anmeldung und werden nicht automatisch verlängert. Sie liegen ausschließlich im Server-Arbeitsspeicher; ein Neustart meldet alle Benutzer ab. „Abmelden“ widerruft die jeweilige Sitzung. Ablauf, HTTP 401 oder Abmelden verwerfen auch entschlüsselte Secrets und lokale Bearbeitungsstände. Es werden maximal 128 Sitzungen gehalten, bei Überschreitung wird die älteste widerrufen. Insgesamt sind fünf Anmeldeversuche pro Minute erlaubt; weitere Versuche erhalten HTTP 429 mit `Retry-After`.

**Upgrade bestehender Installationen:** Vor dem Upgrade das Secret erstellen und `--set auth.existingSecret=kubekit-auth` hinzufügen. Für vorhandene HTTP-Port-Forwards zusätzlich `--set auth.allowInsecureHttp=true` setzen. Zum Passwortwechsel das Secret mit einem neuen bcrypt-Hash aktualisieren und anschließend `kubectl -n diagnostics rollout restart deployment/connection-master` ausführen. Zugangsdaten werden beim Start gelesen; der Neustart beendet alle Sitzungen.

Direkte Backend-Konfiguration: `AUTH_CREDENTIALS_DIR` (Standard `/etc/kubekit/auth`) enthält `username` und `passwordHash`; `AUTH_ALLOW_INSECURE_HTTP` ist standardmäßig `false`. Das Secret wird als schreibgeschütztes Volume gemountet; zusätzliche Kubernetes-Leserechte sind dafür nicht nötig.

Die Auth-API verwendet `POST /api/auth/login` mit JSON `{ "username": "…", "password": "…" }`, `GET /api/auth/session` und `POST /api/auth/logout`. Login und Sitzungsabfrage liefern `username` und `expiresAt`, Logout HTTP 204. Schreibende API-Anfragen einschließlich Login und Logout benötigen einen `Origin`-Header passend zu Schema und Host des Aufrufs. Cookies sind HttpOnly und SameSite=Strict; Passwörter und Sitzungstokens werden nicht protokolliert oder in Local-/SessionStorage gespeichert.

## Bauen und installieren

Voraussetzungen: Go 1.24+, Node.js 22.12+, Docker/Podman, Helm 3 und ein Kubernetes-Cluster mit Job-TTL-Controller. Für die Installation der Roles/RoleBindings sowie der eingeschränkten ClusterRole für Namespace-Labels sind entsprechende Administratorrechte nötig.

```sh
cd web
npm ci
npm run build
cd ..
go test -race ./...
go build -o bin/connection-master ./cmd/server

docker build -t registry.example.org/tools/connection-master:0.1.0 .
docker build -f Dockerfile.probe -t registry.example.org/tools/connection-master-probe:0.1.0 .
docker push registry.example.org/tools/connection-master:0.1.0
docker push registry.example.org/tools/connection-master-probe:0.1.0

# Zuvor das Login-Secret erstellen (siehe „Anmeldung“).
helm upgrade --install connection-master ./charts/connection-master \
  --namespace diagnostics --create-namespace \
  --set auth.existingSecret=kubekit-auth \
  --set auth.allowInsecureHttp=true \
  --set image.repository=registry.example.org/tools/connection-master \
  --set image.tag=0.1.0 \
  --set curlImage=registry.example.org/tools/connection-master-probe:0.1.0 \
  --set 'allowedNamespaces={team-a,team-b}'

kubectl -n diagnostics port-forward svc/connection-master 8080:8080
```

Öffne http://localhost:8080. Unter OpenShift kann `oc` anstelle von `kubectl` verwendet werden. Die freigegebenen Namespaces müssen bereits existieren. Das Chart erzeugt darin Roles und RoleBindings, aber keine Namespaces. Keine Route und kein Ingress werden angelegt.

Private Registries für das Backend werden über `imagePullSecrets` im Chart unterstützt. Das Probe-Image (`Dockerfile.probe`) basiert auf einer festen curl-Version und setzt einen numerischen Non-Root-Imagebenutzer. Das unveränderte curl-Upstream-Image verwendet einen Benutzernamen, den Kubernetes bei `runAsNonRoot` ohne UID nicht verifizieren kann. Das Probe-Image muss für die Default-ServiceAccounts der Quell-Namespaces pullbar sein; eigene Registry-Mirrors können über `curlImage` eingestellt werden.

## Verhalten

- Freigegebene Quell- und Ziel-Namespaces sind dieselbe explizite Liste. Services werden direkt im jeweiligen Namespace gelesen; clusterweites Auflisten von Namespaces ist nicht nötig.
- Externe HTTP-/HTTPS-URLs oder Service-DNS-Namen sind Ziele. Serviceauswahl erzeugt eine editierbare URL; Protokoll, Port und Pfad müssen zum Service passen. Cluster-DNS-Domain: `clusterDomain`, Standard `cluster.local`.
- GET oder HEAD, keine Weiterleitungen, keine Zugangsdaten oder individuellen Header. curl verwendet keine Proxy-Umgebungsvariablen. TLS-Prüfung ist standardmäßig aktiv.
- Standard: 5 Sekunden Verbindungs-Timeout, 20 Sekunden Gesamtdauer; maximal 60 Sekunden. Ein Job erhält zusätzlich 30 Sekunden für Scheduling/Containerstart. Das Backend wartet höchstens weitere 20 Sekunden.
- HTTP 4xx/5xx bedeuten eine erreichte Gegenstelle mit HTTP-Fehler. curl-Fehler zeigen unter anderem DNS-, TCP- oder Zertifikatsprobleme. Ein Netzwerk-Timeout allein beweist keine NetworkPolicy-Sperre.
- DNS-, TCP- und TLS-Zeiten sind kumulative curl-Zeitpunkte seit Testbeginn, keine getrennten Phasendauern. TLS-Zeit ist für HTTP null.
- Response-Body maximal 64 KiB; größere Antworten führen zu curl-Exitcode 63. Logs werden auf 256 KiB begrenzt; sehr große Header können die frühere Ausgabe abschneiden. Ausgabe ist Text und wird niemals als HTML ausgeführt.
- Höchstens fünf aktive Tests und die letzten 100 Ergebnisse im RAM. Job-Löschung erfolgt nach Erfassung; Job-TTL ist 120 Sekunden nach Abschluss. Bei fehlgeschlagener Bereinigung erscheint eine Meldung im Ergebnis.
- Ein Backend-Neustart verliert Verlauf und laufende Tests. Job-Laufzeitlimit und TTL bleiben im Cluster wirksam. Nur eine Backend-Replik ist vorgesehen.

Der Debug-Pod hat standardmäßig `app.kubernetes.io/name=connection-master-probe` und die unveränderliche interne Kennzeichnung `connection-master/test-id=<id>`. Im optionalen Bereich **Pod-Labels** können eigene Schlüssel/Wert-Paare gesetzt oder alle beziehungsweise ausgewählte übernehmbare Labels eines Pods im Quell-Namespace kopiert werden. Übernommene Labels lassen sich anschließend bearbeiten oder entfernen; bei gleichen Schlüsseln überschreibt eine erneute Übernahme den bisherigen Wert. Auch `app.kubernetes.io/name` darf überschrieben werden. Beim Wechsel des Quell-Namespace werden eigene Labels zurückgesetzt. Labels werden nur auf dem Test-Pod gesetzt, nicht auf dem Job-Objekt. Identität, ServiceAccount, Annotationen und Sidecars einer Anwendung werden nicht übernommen. Namespacegleichheit bedeutet deshalb nicht dieselben NetworkPolicy-/Service-Mesh-Regeln. Automatische Sidecar-Injektion und ServiceAccount-Admission des Clusters können das Ergebnis beeinflussen; für vorhersehbare Tests sind Namespace-Einstellungen entsprechend zu prüfen.

Backend und Probe verwenden Non-Root, schreibgeschütztes Root-Dateisystem, RuntimeDefault-seccomp und keine Linux-Capabilities. Im Pod wird keine feste UID erzwungen, damit OpenShift eine zulässige UID vergeben kann. Der Probe-Pod mountet keinen ServiceAccount-Token. Die Kompatibilität mit den konkreten SCCs/Admission-Regeln muss im Zielcluster geprüft werden.

## Berechtigungen und Zugriff

Das Backend nutzt In-Cluster-Konfiguration. Sein ServiceAccount erhält ausschließlich in freigegebenen Namespaces: Jobs `create/get/delete`, Pods `list`, Pod-Logs `get`, Services und NetworkPolicies `list`. Eine zusätzliche ClusterRole erlaubt ausschließlich `get` auf Namespace-Objekte aus `allowedNamespaces` über `resourceNames`, damit Namespace-Selektoren anhand ihrer Labels ausgewertet werden können. Es gibt kein clusterweites Namespace-Listing. Kubernetes RBAC kann das Erstellen und Löschen nicht nach dynamischen Job-Labels einschränken; die Anwendung selbst operiert nur auf ihren Test-Jobs. Kein clusterweiter Schreibzugriff.

Das Werkzeug ist für vertrauenswürdige Administratoren per lokalem Port-Forward gedacht. Es hat keine Anmeldung und kann freigegebene Namespaces zu beliebigen HTTP-Zielen verbinden. Nicht ohne zusätzliche Zugriffskontrolle veröffentlichen. Bestehende Cluster-/Namespace-NetworkPolicies bestimmen erlaubte Verbindungen. curl und Backend müssen die Kubernetes API beziehungsweise DNS/Ziele erreichen können.

## API

| Methode | Pfad | Ergebnis |
| --- | --- | --- |
| GET | `/healthz` | Prozessstatus |
| GET | `/api/namespaces` | `{namespaces, clusterDomain}` |
| GET | `/api/namespaces/{namespace}/services` | Services mit TCP-Ports |
| GET | `/api/namespaces/{namespace}/pods` | Pod-Namen mit übernehmbaren Labels und ausgenommenen Label-Schlüsseln |
| POST | `/api/tests` | Neuer Test, HTTP 202 |
| GET | `/api/tests` | Neueste Tests zuerst |
| GET | `/api/tests/{id}` | Einzelner Test |
| GET | `/api/network-policy-topology?protocol=TCP&port=443` | Policy-Snapshot mit Namespaces, gerichteten Verbindungen und Pod-Paar-Begründungen |

```sh
curl -H 'Content-Type: application/json' http://localhost:8080/api/tests \
  -d '{"namespace":"team-a","url":"https://example.org","method":"GET","connectTimeout":5,"timeout":20,"insecure":false}'
```

Status: `waiting`, `running`, `completed`, `failed`. Ergebnisse enthalten `request`, `created`, `finished`, `output`, `error` sowie curl-`metrics` (unter anderem `http_code`, `exitcode`, `remote_ip`, `time_namelookup`, `time_connect`, `time_appconnect`, `time_total`). POST akzeptiert nur JSON, 400 bei ungültigen Eingaben und 429 bei ausgelastetem Backend. Keine CORS-Freigabe.

## Entwicklung und Prüfung

```sh
go test -race ./...
go vet ./...
cd web
npm ci
npm run build
cd ..
helm lint charts/connection-master --set auth.existingSecret=kubekit-auth --set 'allowedNamespaces={team-a,team-b}'
helm template connection-master charts/connection-master \
  --namespace diagnostics --set auth.existingSecret=kubekit-auth --set 'allowedNamespaces={team-a,team-b}'
```

Das Backend startet bewusst nur im Cluster. Für lokale UI-Änderungen den Build erzeugen und das Containerimage neu bereitstellen. Backend-Tests verwenden Fake-Kubernetes-Clients und einen lokalen HTTP-Kubernetes-Server für tatsächliches client-go-Logstreaming.

Für die Abnahme im Cluster siehe [tests/cluster-smoke.md](tests/cluster-smoke.md).


## NetworkPolicy-Graph

Die zweite Seite ist über **NetworkPolicies** oder direkt unter `/#/policies` erreichbar. `/#/tests` öffnet die Verbindungstests. Namespace anklicken oder im Quell-Auswahlfeld wählen: Der Graph zeigt gerichtete Verbindungen zu allen anderen konfigurierten Namespaces. Ein Pfeil öffnet die Begründungen für jedes Pod-Paar einschließlich Egress-/Ingress-Entscheidung und Policy-Namen. Die Zielauswahl bietet dieselben Details auch per Tastatur.

Protokoll (TCP/UDP/SCTP) und Zielport sind filterbar; Standard ist TCP 443. **Anwenden / aktualisieren** liest Namespace-Labels, nicht abgeschlossene und nicht zur Löschung markierte Pods sowie Standard-NetworkPolicies neu ein. Pending-Pods werden anhand ihrer aktuellen Labels und deklarierten Ports mitbewertet. Der Snapshot entsteht aus mehreren API-Abfragen und ist keine atomare Clusteraufnahme. Es werden keine Debug-Pods gestartet. Graph und Zeitpunkt ändern sich erst nach erfolgreichem Laden; bei Fehlern bleibt ein früherer Snapshot ausdrücklich als solcher sichtbar.

| Status | Bedeutung |
| --- | --- |
| Erlaubt | Egress und Ingress erlauben alle betrachteten Pod-Paare für den gewählten Port und das Protokoll. |
| Teilweise erlaubt | Einige Pod-Paare sind erlaubt, andere blockiert. |
| Blockiert | Alle betrachteten Pod-Paare sind durch mindestens eine Richtung blockiert. |
| Unbekannt | Fehlende Leserechte/-daten oder nicht eindeutig bewertbare Pod-Paare verhindern eine vollständige Aussage. Bekannte Teilergebnisse bleiben sichtbar. |
| Keine Pods | Mindestens ein Namespace enthält keine auswertbaren Pods. |

Die Analyse berücksichtigt additive Freigaben, Policy-Isolation und `policyTypes`-Standardwerte, Namespace-/Pod-Selektoren samt MatchExpressions, numerische oder benannte Zielports und Portbereiche. Benannte Ports werden anhand der Zielcontainer aufgelöst. Eine einzelne eindeutig blockierende Richtung reicht aus, um ein Pod-Paar als blockiert zu bewerten; eine eindeutige Freigabe in derselben Richtung überstimmt unklare alternative Freigaben.

`hostNetwork`-Pod-Paare sowie entscheidungsrelevante `ipBlock`-Regeln bleiben unbekannt, weil Behandlung und NAT-Reihenfolge vom Netzwerkprovider abhängen können. Die Auswertung behandelt die Richtung einer neuen Verbindung; zustandsabhängiger Antwortverkehr wird nicht als zusätzliche umgekehrte Verbindung dargestellt.

**Die Anzeige beschreibt Freigaben laut Standard-Kubernetes-NetworkPolicies, nicht tatsächlich getestete Erreichbarkeit.** CNI-Durchsetzung, DNS-Zugriff, Service-/NAT-Routing, Anwendungen, Service Mesh, AdminNetworkPolicies, OpenShift-EgressFirewall und andere zusätzliche Regelsysteme werden nicht ausgewertet. Ohne Policy-Isolation bedeutet „erlaubt“ lediglich, dass Standard-NetworkPolicies die Verbindung nicht einschränken. Externe Hosts und Selbstverbindungen erscheinen nicht im Graph.

Beim Upgrade muss das Helm Chart mit aktualisiert werden, damit die zusätzlichen Leserechte und die ClusterRoleBinding vorhanden sind. Details zur Abnahme: [tests/topology-smoke.md](tests/topology-smoke.md).

## SealedSecrets im Browser bearbeiten

Die dritte Seite `/#/sealed-secrets` ist standardmäßig deaktiviert. Sie benötigt die Sealed-Secrets-CRD und den Namespace, in dem der Controller seine Schlüssel-Secrets verwaltet:

```sh
helm upgrade --install connection-master ./charts/connection-master \
  --namespace diagnostics \
  --reuse-values \
  --set auth.existingSecret=kubekit-auth \
  --set sealedSecrets.enabled=true \
  --set sealedSecrets.operatorNamespace=sealed-secrets
```

Bei einer Erstinstallation zusätzlich Image, Probe-Image und `allowedNamespaces` wie oben konfigurieren. Der Operator-Namespace muss bereits existieren; er muss nicht in `allowedNamespaces` stehen. Das Backend listet SealedSecrets ausschließlich in den freigegebenen Anwendungs-Namespaces und erhält dort nur `list/get` auf `bitnami.com/sealedsecrets`. Es liest nicht deren generierte Kubernetes-Secrets.

Im Operator-Namespace benötigt der ServiceAccount `list` auf Secrets. Die Anwendung filtert auf `sealedsecrets.bitnami.com/sealed-secrets-key=active` und verwendet `tls.key`/`tls.crt`. Kubernetes-RBAC kann `list` nicht auf dieses Label einschränken: Die Berechtigung umfasst sämtliche Secrets dieses Namespace. Sie wird nur bei aktivierter Funktion vergeben. Es gibt keine zusätzlichen Schreibrechte.

Die privaten Controller-Schlüssel werden erst nach einem Klick auf **Entschlüsseln** an den Browser übertragen. Diese Schlüssel können grundsätzlich SealedSecrets des gesamten Controllers entschlüsseln, auch außerhalb der Anwendungs-Freigabeliste. Die Funktion ist deshalb ausschließlich für vertrauenswürdige Administratoren über den lokalen Port-Forward vorgesehen. Keine öffentliche Route ohne gesonderte Zugriffskontrolle bereitstellen.

Der Browser probiert alle verfügbaren Schlüssel, einschließlich älterer Schlüssel. Entschlüsselung, Bearbeitung und Neuverschlüsselung erfolgen lokal mit Web Crypto; Klartexte und bearbeitete Werte werden nicht zurückgesendet. Unterstützt sind Strict-, Namespace-wide- und Cluster-wide-Scope sowie das aktuelle `spec.encryptedData`-Format. Legacy-`spec.data` bleibt nur lesbar. Kryptografie benötigt HTTPS oder localhost; der lokale Port-Forward genügt.

Nach erfolgreicher vollständiger Entschlüsselung wird das Secret als YAML bearbeitet: lesbare UTF-8-Werte unter `stringData`, Binärdaten als Base64 unter `data`. Name und Namespace können für den Export geändert werden, auch auf einen gültigen Namespace außerhalb der Freigabeliste. Das neue SealedSecret und dessen Template übernehmen beide Werte; die Neuverschlüsselung bindet die Daten entsprechend dem bisherigen Scope an das Exportziel. Der Dateiname verwendet den neuen Namespace und Namen. Das Original im Cluster bleibt unverändert, es wird nichts angewendet oder verschoben. Das gewählte Zertifikat muss zum Controller passen, der den Export später verarbeitet. Vorhandene `spec.template`-Ausdrücke werden weder ausgeführt noch angepasst; Abhängigkeiten beim Entfernen oder Umbenennen von Datenfeldern selbst berücksichtigen.

Für die Neuverschlüsselung wird das aktuell gültige RSA-Zertifikat mit dem neuesten `NotBefore` vorausgewählt. Andere geladene Zertifikate können gewählt werden; abgelaufene oder noch nicht gültige Zertifikate werden für den Export abgewiesen. Pro Datenfeld entsteht ein neuer zufälliger AES-Schlüssel im offiziellen Sealed-Secrets-Hybridformat. Der Export entfernt Cluster-Laufzeitmetadaten, OwnerReferences, Finalizer, `status` und veraltete Last-Applied-Annotationen; deklarative Spezifikation und relevante Labels/Annotationen bleiben erhalten.

Das Ergebnis lässt sich ausschließlich als verschlüsseltes YAML kopieren oder herunterladen. Es gibt keine Apply-/Save-Funktion. Zurücksetzen, Ressourcenwechsel und Verlassen der Seite verwerfen den lokalen Bearbeitungsstand. Weder Browser-Speicher noch Backend-Caches werden für Schlüssel oder Klartexte verwendet; HTTP-Antworten sind `no-store`. Das ist keine Garantie für physische Speicherlöschung: JavaScript-Garbage-Collection und gegebenenfalls geöffnete Browser-Entwicklertools liegen außerhalb der Anwendungskontrolle.

Zusätzliche GET-Endpunkte:

| Pfad | Inhalt |
| --- | --- |
| `/api/sealed-secrets` | Aktivierungsstatus, SealedSecrets und Fehler pro Namespace |
| `/api/sealed-secrets/certificates` | Öffentliche Controller-Zertifikate |
| `/api/sealed-secrets/keys` | Private Controller-Schlüssel und zugehörige Zertifikate, nur für explizite Entschlüsselungsanfragen |

Prüfung der Formatkompatibilität mit der offiziellen Go-Bibliothek (separates Testmodul, nicht im Produktimage):

```sh
cd tests/sealed-compat
go mod download
cd ../../web
npm ci
npm run test:crypto
```

Die Tests erzeugen temporäre synthetische Schlüssel, entschlüsseln offiziell erzeugte Fixtures im Browser-Code und prüfen den umgekehrten Weg mit der offiziellen Bibliothek. Keine echten privaten Schlüssel als Testdateien ablegen. Weitere Abnahmeschritte: [tests/sealed-secrets-smoke.md](tests/sealed-secrets-smoke.md).


### Labels bei Verbindungstests

`POST /api/tests` akzeptiert optional `labels` als Schlüssel/Wert-Objekt:

```json
{"namespace":"team-a","url":"https://example.org","labels":{"app":"backend","app.kubernetes.io/name":"my-app","team":"platform"}}
```

Ohne dieses Feld bleibt das bisherige Verhalten erhalten. Schlüssel und Werte werden nach Kubernetes-Label-Regeln geprüft; leere Werte sind zulässig. Die Schlüsselbereiche `connection-master/` und `batch.kubernetes.io/` sowie die alten Job-Labels `controller-uid` und `job-name` sind reserviert. Diese Labels können nicht manuell gesetzt werden und werden bei der Übernahme ausgefiltert. Kubernetes ergänzt die Job-Labels selbst. Die interne Test-ID bleibt unabhängig von den übernommenen Anwendungslabels erhalten.

Die Pod-Auswahl verwendet nur vorhandene `list`-Rechte im freigegebenen Quell-Namespace; zusätzliche RBAC-Rechte sind nicht erforderlich. Der neue GET-Endpunkt liefert `{name, labels, excludedLabels}` pro Pod, keine Pod-Spezifikation. Die Übernahme ist ein Snapshot zum Zeitpunkt des Abrufs; spätere Änderungen am Quell-Pod verändern den Test nicht. Verwendete eigene Labels werden mit dem Testergebnis gespeichert und angezeigt. Gleiche Labels können sowohl NetworkPolicy- als auch Service-Selektoren treffen; sie bilden weiterhin nicht sämtliche Eigenschaften einer Anwendung nach.
