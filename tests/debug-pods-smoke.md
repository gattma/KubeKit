# Debug-Pods: Abnahme

## Automatisierte Prüfungen

```sh
go test -race ./...
go vet ./...
cd web
npm ci
npm run build
node --import tsx --test src/authFetch.test.ts
cd ..
node tests/helm-debug-pods.mjs
node tests/helm-openshift.mjs
helm lint charts/connection-master --set auth.existingSecret=kubekit-auth \
  --set 'allowedNamespaces={team-a,team-b}' --set debugPods.enabled=true
docker build -f Dockerfile.debug-curl -t kubekit-debug-curl:acceptance .
```

Die normalen Go-Tests verwenden Fake-Kubernetes-Clients und tatsächliche lokale HTTP-/WebSocket-Verbindungen. Geprüft werden unter anderem Besitzer-/Provider-Trennung, Namespace-Grenzen, unveränderliche Job-Konfiguration, Lösch-UID, manipulierte Pod-Zuordnung, Eingabe/Ausgabe/Resize, ungültige Frames, Logout, Sitzungsablauf und Berechtigungsfehler bei offenen Streams.

`TestDebugClusterAcceptance` ist ausdrücklich opt-in und erstellt und löscht einen eigenen Namespace `kubekit-debug-acceptance-*` im aktuell ausgewählten kubeconfig-Kontext. Dafür sind Namespace-Verwaltungsrechte nötig. **Vor Ausführung den Kontext prüfen.** Das Debug-Image muss in diesem Cluster verfügbar sein; für kind beispielsweise:

```sh
kubectl config current-context
kind load docker-image kubekit-debug-curl:acceptance --name <lokaler-kind-cluster>
KUBEKIT_DEBUG_CLUSTER=1 go test ./internal/app \
  -run TestDebugClusterAcceptance -count=1 -v -timeout=5m
```

Optional startet derselbe Test zusätzlich die Browser-Abnahme mit Playwright gegen den echten Go-Handler, den Produktions-Web-Build und Kubernetes-Exec. Playwright separat als Testwerkzeug installieren; `KUBEKIT_PLAYWRIGHT_MODULE` muss auf dessen `index.mjs` zeigen. `KUBEKIT_CHROME` überschreibt den Standardpfad zu Google Chrome unter macOS. Beispiel:

```sh
KUBEKIT_DEBUG_CLUSTER=1 \
KUBEKIT_PLAYWRIGHT_MODULE=/absolute/path/node_modules/playwright/index.mjs \
go test ./internal/app -run TestDebugClusterAcceptance -count=1 -v -timeout=5m
```

`KUBEKIT_DEBUG_IMAGE` überschreibt das Testimage. Der lokale Test simuliert persönliche Login-Identitäten; er ersetzt keine OAuth-/Gruppen-/SCC-Prüfung in OpenShift. Eine vorhandene produktive KubeKit-Installation wird durch diesen Test nicht verändert.

## Zielcluster und veröffentlichte Installation

1. Eigenes Debug-Image bauen/publizieren und Katalog, Laufzeit und gegebenenfalls Pull-Secrets konfigurieren. Mit deaktivierter Funktion müssen Seite und APIs einen deaktivierten Zustand anzeigen und die gerenderten Roles keine neuen Exec-Rechte enthalten.
2. Mit zwei persönlichen OpenShift-Accounts anmelden, die denselben freigegebenen Namespace sehen. Jeder startet einen Debug-Pod und sieht nur seinen eigenen. Fremde IDs direkt mit DELETE und am Terminal-Endpunkt anfragen: 404 und kein Exec/Löschen. Auch identische lokale und OpenShift-Anzeigenamen müssen getrennte Besitzer behalten. Andere KubeKit-Installationen dürfen sich nicht gegenseitig verwalten.
3. Katalogeintrag auswählen, Namespace wählen und starten. Warten auf `Läuft`; im Terminal `curl --version` und `curl -v https://example.org` ausführen. Ctrl+C bei `sleep 60`, Fenstergrößenänderung, `exit` und neue Shell prüfen. Die Laufzeit darf nicht neu beginnen.
4. Die echte HTTPS-Route beziehungsweise den Ingress verwenden: WebSocket-Upgrade, POST/SPDY zum API-Server, Heartbeats und eine länger als 70 Sekunden offene Shell prüfen. Keine CSP-Verstöße oder JavaScript-Fehler im Browser. Keine Tokens in URLs oder Logs und keine Terminal-Aufzeichnung.
5. Terminal offen lassen und in einem zweiten Tab abmelden: Stream muss serverseitig schließen. Sitzung ablaufen lassen; Namespace-/Gruppenzugriff entziehen und OpenShift-Prüfung unterbrechen: nach Ablauf der dokumentierten Fristen kein Zugriff mit veralteten Rechten.
6. Einen Pod mit absichtlich nicht pullbarem Image starten: `ImagePullBackOff` und deaktivierte Terminal-Aktion. Ressourcenquote/Admission-Ablehnung und unterbrochenes Namespace-Listing prüfen. Die Seite muss Fehler beziehungsweise unvollständige/veraltete Daten sichtbar machen.
7. Mit der im Zielcluster verwendeten eingeschränkten OpenShift-SCC starten. Tatsächliche UID, Token-Automount, Seccomp, Capabilities, Dateisystem und `/tmp` prüfen. curl und Shell müssen mit der zugewiesenen UID funktionieren.
8. **Beenden / Löschen** während einer Shell ausführen: Stream endet, Job und alle zugehörigen Pods verschwinden, keine Ersatz-Pods. Wiederholtes DELETE ist gefahrlos und liefert bei nicht mehr vorhandenem Job 404.
9. Für einen eigenen Test Helm-Laufzeit auf beispielsweise 15 Sekunden und Retention auf 5 Sekunden setzen. Job starten, Backend stoppen und anschließend über Kubernetes prüfen: `DeadlineExceeded`, Pod beendet, Job und Pods nach TTL weg. Controller-Verzögerungen berücksichtigen. Keine in-process Timer dürfen dafür nötig sein.
10. Einen länger laufenden Job starten, Backend neu starten, mit derselben Identität anmelden und wieder verbinden. Besitzer und ursprüngliche Deadline bleiben erhalten. Katalogeintrag entfernen: eigener bestehender Job muss bei aktivierter Funktion weiterhin verwaltbar sein. Deaktivieren schließt Zugriffe, bestehende Jobs laufen höchstens bis zu ihrer gespeicherten Deadline.

## Image isoliert prüfen

Als beliebige UID, ohne Capabilities und mit schreibgeschütztem Root-Dateisystem starten; `/tmp` beschreibbar mounten. Shell öffnen, Dateien unter `/tmp` anlegen und curl ausführen. Ein vertrauenswürdiges HTTPS-Ziel muss mit Standard-Zertifikatsprüfung funktionieren; ein selbstsigniertes Zertifikat muss mit curl-Code 60 scheitern. Keine Verwendung von `-k` für diese Prüfung. Hauptprozess mit SIGTERM stoppen und wiederholte Exec-Shells prüfen.
