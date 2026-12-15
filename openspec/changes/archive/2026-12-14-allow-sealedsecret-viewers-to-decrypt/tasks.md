# Tasks

## 1. Backend und Zugriffsregeln

- [x] 1.1 Die autorisierte Ladefunktion aus `sealedDetail` in `internal/app/sealedsecrets.go` extrahieren und die namensgebundene Freigabe als Header ergänzen. Mit den bestehenden Detailtests Erfolg, deaktivierte Funktion und Fehlercodes prüfen.
- [x] 1.2 Serverseitige Verarbeitung von `spec.encryptedData` integrieren. Mit synthetischen Testdaten alle drei Scopes, Schlüsselrotation, Binärdaten und vollständigen Abbruch bei einem beschädigten Feld prüfen.
- [x] 1.3 Den geschützten POST-Aufruf in `internal/app/app.go` registrieren und implementieren. In Handler-Tests mit Listenrecht den Erfolg mit passendem Secret-Leserecht, die Ablehnung ohne dieses Recht, die Cache-Trennung nach Namen, `no-store`, Versionskonflikte und die Ablehnung mitgelieferter Manifeste prüfen.
- [x] 1.4 In `openshift_test.go` und `sealedsecrets_test.go` fehlende Sitzung, verborgene Namespaces, entzogene Rechte nach Cache-Ablauf, gelöschte Objekte und Prüfausfälle abdecken. Sicherstellen, dass dabei keine Schlüssel gelesen werden und `/keys` für OpenShift weiterhin 403 liefert.
- [x] 1.5 README und Upgrade-Hinweise aktualisieren. Berechtigungstabelle, zusätzliches namensgebundenes Secret-Leserecht, TLS, Rollenprüfung und den lokalen Schlüsselabruf mit den Handler-Tests abgleichen.

## 2. Editor

- [x] 2.1 In `SealedSecrets.tsx` die Aktion für berechtigte unterstützte Details anbieten und den Admin-Hinweis ersetzen. Mit simulierten API-Antworten prüfen, dass OpenShift erst nach Klick die gewählte Version anfordert und ausschließlich lokale Sitzungen `/keys` aufrufen.
- [x] 2.2 Die Feldkonvertierung in `sealedCrypto.ts` für beide Wege nutzen. In `sealedCrypto.test.ts` maskierte Text- und Binärwerte sowie erneutes Verschlüsseln ohne Datenverlust prüfen.
- [x] 2.3 Versionskonflikte mit Neuladehinweis behandeln und veraltete Antworten verwerfen. Im UI-Test sicherstellen, dass nach Auswahlwechsel, Zurücksetzen, Fehler oder Sitzungsende kein alter Klartext erscheint.
- [x] 2.4 Den Ablauf für OpenShift und lokale Sitzungen in der README beschreiben. Mit Testdaten für beide Anmeldearten das Öffnen, Entschlüsseln, Bearbeiten und Exportieren eines wieder verschlüsselten Manifests überprüfen.
