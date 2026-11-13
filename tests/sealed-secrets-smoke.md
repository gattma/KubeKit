# SealedSecrets-Abnahme

Nur isolierte Test-Namespaces und synthetische Schlüssel verwenden. Keine produktiven SealedSecrets für Bearbeitungstests verändern. Die Testschlüssel werden zur Laufzeit mit `tests/sealed-compat` erzeugt und nicht im Repository gespeichert.

## Backend und Kryptografie

```sh
go test -race ./...
go vet ./...
cd tests/sealed-compat
go mod download
cd ../../web
npm run test:crypto
npm run build
```

Das separate Go-Testmodul bindet `github.com/bitnami-labs/sealed-secrets` v0.32.2 ein. `generate` erstellt RSA-PKCS#1- und PKCS#8-Schlüssel, Zertifikate und upstream-verschlüsselte Testmanifeste für alle drei Scopes. `verify` entschlüsselt Browser-Ausgaben mit upstream `HybridDecrypt`. Optional lässt sich das Programm vorab bauen und sein Pfad über `CM_COMPAT_BIN` an den npm-Test übergeben.

## Cluster-/Browser-Smoke-Test

1. Eigene Anwendungs-, Tooling- und Operator-Testnamespaces bereitstellen. Eine vorhandene Controller-Installation nicht verändern. Falls die CRD fehlt, nur in einem dedizierten Testcluster eine Test-CRD bereitstellen.
2. Synthetische `kubernetes.io/tls`-Secrets mit `tls.key`, `tls.crt` und Label `sealedsecrets.bitnami.com/sealed-secrets-key=active` im Operator-Testnamespace erstellen. Mindestens einen älteren abgelaufenen und einen aktuellen Schlüssel verwenden.
3. Passend zur tatsächlichen Namespace-/Namensbindung erzeugte SealedSecrets-Fixtures in die freigegebenen Testnamespaces laden. `CM_FIXTURE_NAMESPACE` setzt den Namespace beim Generator.
4. Aktualisiertes Image und Chart mit `sealedSecrets.enabled=true` und dem Operator-Testnamespace installieren; Zugriff per lokalem Port-Forward.
5. Vorherige JSON-Snapshots der Test-SealedSecrets und Schlüssel-Secrets sichern beziehungsweise hashen, ohne sie in Logs auszugeben.
6. Mit dem Administrator-Zugang anmelden und `/#/sealed-secrets` öffnen: Liste, Namespace-Filter und Originalmanifest prüfen. Vor einem Entschlüsselungsklick darf kein `/keys`-Abruf erfolgen.
7. Entschlüsseln: vollständiges Secret links im YAML-Code-Editor sichtbar, UTF-8-Werte unter `stringData`, binäre Daten unter `data` in Base64; rechts verschlüsseltes Original, älterer Schlüssel wird unterstützt. Default-Zertifikat muss das neueste aktuell gültige Zertifikat sein.
8. Im YAML einen Wert ändern, einen hinzufügen, einen entfernen; Typ, Labels und Annotationen ändern; neu verschlüsseln und YAML herunterladen. Export mit der offiziellen Go-Bibliothek und dem neuen Schlüssel entschlüsseln und Daten vergleichen. Manifest darf keine UID, ResourceVersion oder Status enthalten; Scope bleibt erhalten; äußere und Template-Identität entsprechen dem bearbeiteten Secret; bearbeitete Labels, Annotationen und Typ stehen im Template, bestehende Template-Ausdrücke bleiben erhalten. Name und Namespace einzeln sowie gemeinsam ändern: der Button bleibt bei gültigen Namen aktiv. Quelle und Exportziel werden angezeigt; Download-Dateiname entspricht dem Exportziel. Originalmanifest und Cluster-Ressourcen bleiben unverändert. Strict bindet an den neuen Namespace und Namen, Namespace-wide an den neuen Namespace, Cluster-wide bleibt ungebunden. Ein gültiger Namespace außerhalb der Freigabeliste ist für den reinen Export zulässig.
9. Netzwerkverkehr prüfen: ausschließlich GET-Abrufe für diese Funktion, keine Klartexte/Schlüssel in Anfrage-URLs oder -Bodies, kein Apply-/Patch-/Update-Aufruf. Kubernetes-Ressourcen anschließend mit den Vorher-Snapshots vergleichen.
10. Zurücksetzen, Ressourcenwechsel und Seitennavigation müssen Editor und Export verwerfen. Nach Rückkehr ist eine neue explizite Entschlüsselung nötig.
11. Auf Desktop links Ressourcenliste, daneben Secret-Editor und verschlüsseltes YAML prüfen; auf schmalem Bildschirm stehen die Bereiche untereinander. Syntaxhervorhebung, Zeilennummern, Scrollen und Tastaturbedienung einschließlich Tab-Fokus prüfen. Keine JavaScript-/CSP-Fehler.
12. YAML-Syntaxfehler (mit Zeilenangabe), mehrere Dokumente, doppelte Schlüssel, falsche Typen und ungültiges Base64 müssen Neuverschlüsselung verhindern. Bei gleichnamigen Werten in `data` und `stringData` gewinnt `stringData`.
13. Nach einem Export Secret oder Zertifikat ändern: Exportaktionen verschwinden, rechts erscheint wieder das Original. Erneutes Verschlüsseln erzeugt den aktuellen Export.
14. Verbindungsprüfungen, Topologie und SealedSecrets auf Desktop und Mobilgröße prüfen: flächige Bereiche mit dezenten Trennlinien, klare Auswahl-/Statusanzeigen, keine überlaufenden Hauptspalten. Bestehende Formulare, Ergebnislisten, Navigation und Diagramm-Interaktionen funktionieren weiterhin.

Fehlerfälle: leere oder ungültige Namen/Namespaces (einschließlich Längenlimits und Großbuchstaben), deaktivierte Funktion, fehlende CRD, verweigerte Namespace-Leserechte, verweigerte Schlüssel-Leserechte, fehlende aktive Schlüssel, ungültiges PEM, nicht zusammengehörige Schlüssel/Zertifikate, veraltetes `spec.data`, beschädigte Ciphertexte, falscher Scope, ungültiges Base64 und doppelte/ungültige Datenfeldnamen. Fehlgeschlagene Entschlüsselung darf keinen bearbeitbaren Teilstand erzeugen.

Anschließend Test-Release mit `helm uninstall` entfernen, damit auch ClusterRole/-Binding aufgeräumt werden; nur selbst erstellte Test-Namespaces und gegebenenfalls eine ausschließlich für diesen Test angelegte CRD löschen.
