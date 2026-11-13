# Durchgeführte Validierung

Stand: 2026-10-23.

Erfolgreich:

- `go test -race ./...`: Validierung, Pod-Sicherheitskonfiguration, sichere Argumentübergabe, API-Fehler, Parallelitätsgrenze, Verlaufslimit, Serviceauswahl und Lifecycle mit client-go-Logstreaming.
- `go vet ./...` und nativer Go-Build.
- TypeScript-Prüfung und Vite-Produktionsbuild.
- Helm-Lint und Rendering mit zwei freigegebenen Namespaces.
- Docker-Multi-Stage-Build des Backends/UI sowie Build von `Dockerfile.probe`.
- Installation des Charts auf dem lokalen Kind-Cluster, Kubernetes v1.37.0, linux/arm64.
- Live-Tests: Service GET 200, HTTP 404 mit curl-Exitcode 0, HEAD 200, DNS-Fehler mit curl 6, externes HTTPS 200, ungültiges TLS-Zertifikat mit curl 60 sowie erfolgreicher Aufruf bei deaktivierter Zertifikatsprüfung.
- Nicht freigegebener Quell-Namespace wird abgewiesen.
- HTTP-UI und Health-Endpoint per Port-Forward erreichbar; nach den Tests keine Probe-Jobs mehr vorhanden.
- Temporäre Test-Namespaces wurden nach dem Test gelöscht.

Im Live-Test wurde die nichtnumerische Benutzerangabe im unveränderten curl-Image erkannt. `Dockerfile.probe` behebt den Kubernetes-Startfehler durch einen numerischen Non-Root-Imagebenutzer. Im Pod selbst wird keine UID festgelegt.

Nicht im Zielsystem verifiziert:

- OpenShift-SCC-Kompatibilität und Verhalten unter beliebigen Admission-Webhooks/Service-Mesh-Injektion.
- NetworkPolicy-Sperre und Freigabe: Der vorhandene Kind-Cluster verwendet kindnet und setzt NetworkPolicies nicht durch.
- Vollständige UI-Browserinteraktion und die weiteren manuellen Abnahmefälle in `cluster-smoke.md`.

Reproduzierbare Schritte und Test-Fixtures stehen in `cluster-smoke.md`; `api-smoke.py` automatisiert die grundlegenden Live-Verbindungstests.

## Ergänzung: NetworkPolicy-Graph (2026-10-24)

- Neue tabellenbasierte Go-Tests prüfen Pod-/Namespace-Selektoren, MatchExpressions, Isolation und PolicyTypes-Standardwerte, additive Policies, gerichtetes Egress/Ingress, numerische und benannte Zielports, Portbereiche, Protokolle sowie unbekannte und teilweise erlaubte Pod-Populationen.
- API-Tests prüfen Port-/Protokollvalidierung, Namespace-Freigabeliste, Ausschluss abgeschlossener/zur Löschung markierter Pods und fehlende Policy-Leserechte.
- `go test -race ./...`, `go vet ./...`, Backend-Build, TypeScript/Vite-Build, Helm-Lint und Chart-Rendering erfolgreich.
- Das aktualisierte Containerimage wurde gebaut. Der lokale Kind-Cluster bestätigt Default-Deny, portabhängige Freigaben, geänderte Namespace-Labels, teilweise erlaubte Pod-Populationen, unbekannte ipBlock-Fälle und fehlende Leserechte anhand realer Clusterressourcen.

- Browser-Smoke-Test in Chromium: direkte Hash-Routen, Navigation zwischen beiden Seiten, Portfilter, Graph-Auswahl, Pod-Paar-Details, Quellwechsel und mobile Ansicht ohne horizontalen Seitenüberlauf. Keine JavaScript-Laufzeitfehler.
- Die Analyse erzeugte keine Probe-Jobs. Test-Helm-Release, ClusterRole/-Binding und temporäre Namespaces wurden anschließend entfernt.

Die vollständigen Abnahmeschritte und Policy-Fixtures stehen in `topology-smoke.md` und `topology-policies.yaml`. Die Auswertung beschreibt ausschließlich Standard-NetworkPolicies; CNI-Durchsetzung und OpenShift-spezifische Regelsysteme bleiben außerhalb dieser Analyse.

## Ergänzung: SealedSecrets-Editor (2026-10-26)

- Go-Tests mit Race Detector, `go vet`, nativer Backend-Build, TypeScript/Vite-Build und Containerbuild erfolgreich.
- Helm-Lint/Rendering sowohl mit deaktivierter Funktion als auch mit aktiviertem Operator-Namespace erfolgreich.
- Backend-Tests prüfen deaktivierte Funktion ohne Clusterzugriff, freigegebene Namespaces, fehlende CRD/Leserechte, partielle Namespace-Fehler, aktives Schlüssel-Label, Ausschluss nicht relevanter Secret-Daten, getrennte Zertifikats-/Schlüsselantworten, `no-store` und ausschließlich lesende Kubernetes-Aufrufe.
- Fünf Kryptografie-Tests mit der offiziellen Sealed-Secrets-Go-Bibliothek v0.32.2 erfolgreich: alle drei Scopes, PKCS#1/PKCS#8, Schlüsselrotation, UTF-8, Binärdaten, leere Werte, manipulierte Ciphertexte, falsche Bindung/Schlüssel, Export und Validierung. Beide Richtungen wurden geprüft: upstream → Browser und Browser → upstream.
- Browser-Smoke-Test in Chromium gegen die echte Cluster-API: Schlüsselabruf erst nach Entschlüsselungsklick, zunächst verdeckte Werte, neues gültiges Zertifikat vorausgewählt, Werte ändern/hinzufügen/entfernen, Download verschlüsselten YAMLs, Zurücksetzen, Seitennavigation und mobile Ansicht ohne horizontalen Seitenüberlauf. Keine JavaScript-/CSP-Fehler.
- Ein isolierter Kind-Test verwendete synthetische Schlüssel und drei Test-SealedSecrets. Die heruntergeladenen Exporte wurden unabhängig mit upstream `HybridDecrypt` entschlüsselt und inhaltlich geprüft.
- JSON-Hashes der Test-SealedSecrets und Controller-Schlüssel-Secrets waren vor und nach der Browser-Bearbeitung identisch. Für die SealedSecrets-Funktion wurden ausschließlich GET-Anfragen ohne Bearbeitungsdaten beobachtet; LocalStorage und SessionStorage blieben leer.
- Temporäres Helm-Release, sämtliche Test-Namespaces und die nur dafür angelegte Test-CRD wurden entfernt. Kein produktiver Controller und keine produktiven SealedSecrets wurden geändert.

Dieser Smoke-Test verwendet die echte Kubernetes-API mit einer isolierten Test-CRD und synthetischen Controller-Schlüsseln, keinen laufenden produktiven Sealed-Secrets-Controller. Formatkompatibilität ist durch die unabhängige offizielle Go-Bibliothek geprüft. Die Anwendung führt keine serverseitige Entschlüsselung durch.

## Ergänzung: Labels für Verbindungstests (2026-11-10)

- `go test -race ./...` und `go vet ./...` erfolgreich. Neue Tests prüfen gültige/ungültige Kubernetes-Labels, leere Werte, reservierte Schlüssel, Default-Verhalten, Übernahme nur auf dem Pod-Template, unveränderliche Test-ID, unabhängige Label-Maps sowie Namespace-Freigabeliste und fehlende Pod-Leserechte.
- TypeScript-/Vite-Produktionsbuild erfolgreich. Die bestehende Warnung zum großen SealedSecrets-Chunk bleibt bestehen; diese Funktion wurde nicht verändert.
- Browser-Smoke-Test in Chrome mit simulierten authentifizierten API-Antworten erfolgreich: unverändertes Verhalten ohne Labels, Pod-Abruf erst beim Öffnen, Einzel- und Gesamtübernahme, Überschreiben gleicher Schlüssel, Bearbeiten/Entfernen, doppelte Schlüssel, Namespace-Wechsel, manuelle Eingabe trotz Pod-Lesefehler, Labels im abgesendeten Request und Ergebnis sowie mobile Ansicht ohne Seitenüberlauf. Keine JavaScript-Laufzeitfehler.
- Keine Cluster-Ressourcen für diese Änderung angelegt oder geändert. Die erzeugte Job-/Pod-Konfiguration wurde mit Backend-Tests geprüft. Zusätzliche RBAC-Rechte sind nicht erforderlich.
