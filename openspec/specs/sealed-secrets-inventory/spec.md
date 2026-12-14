# sealed-secrets-inventory Specification

## Purpose

Die SealedSecrets-Übersicht hilft, Ressourcen in freigegebenen Namespaces schnell zu finden und einzelne verschlüsselte Manifeste für die weitere Bearbeitung zu öffnen.

## Requirements

### Requirement: Schnell ladendes SealedSecrets-Inventar

KubeKit SHALL beim Öffnen und Aktualisieren der Übersicht pro Ressource nur Name und Namespace an den Browser liefern. Bei vielen Namespaces SHALL die Zeit bis zur nutzbaren Liste im definierten Vergleich mindestens halbiert werden. Die bestehende API für vollständige Inventar-Manifeste SHALL kompatibel bleiben.

#### Scenario: Vergleich bei vielen Namespaces

- **WHEN** die Übersicht im Referenzaufbau mit 50 freigegebenen Namespaces, zehn SealedSecrets pro Namespace und 50 ms simulierter Antwortzeit pro Kubernetes-Abfrage geöffnet wird
- **THEN** beträgt die mediane Zeit bis zur vollständig geladenen, auswählbaren Liste höchstens die Hälfte der bisherigen Version unter denselben Bedingungen, jeweils für lokale Sitzungen und OpenShift-Sitzungen mit leerem Cache für Zugriffsentscheidungen und erlaubten Reviews

#### Scenario: Übersicht öffnen oder aktualisieren

- **WHEN** eine Person die Übersicht öffnet oder „Liste aktualisieren“ auslöst
- **THEN** liefert die Inventarantwort pro Ressource ausschließlich Name und Namespace und der Browser fordert ohne Auswahl kein vollständiges Manifest an

#### Scenario: Bestehendes Inventar abrufen

- **WHEN** ein bestehender API-Client `GET /api/sealed-secrets` aufruft
- **THEN** behält die Antwort ihren bestehenden Aufbau mit vollständigen verschlüsselten Manifesten

### Requirement: Kompakte Ressourcenauswahl

KubeKit SHALL SealedSecrets als kompakte, per Tastatur auswählbare Einträge mit Name und Namespace anzeigen. Die Einträge SHALL keine Namen von Secret-Schlüsseln anzeigen. Der Namespace-Filter SHALL die angezeigten Einträge einschränken.

#### Scenario: Ressource über ihren Namespace finden

- **WHEN** eine Person einen Namespace auswählt und mehrere Ressourcen gleich heißen oder unterschiedlich viele Secret-Schlüssel enthalten
- **THEN** enthält die Liste nur Ressourcen des gewählten Namespace und jeder Eintrag bleibt anhand von Name und Namespace identifizierbar

### Requirement: Manifest beim Auswählen laden

KubeKit SHALL das vollständige verschlüsselte Manifest erst beim Auswählen der Ressource abrufen und für die aktuelle Auswahl anzeigen. Die Ansicht SHALL einen Ladefehler für die betreffende Auswahl anzeigen und die Übersicht bedienbar halten.

#### Scenario: Auswahl wechseln

- **WHEN** eine Person eine zweite Ressource auswählt, bevor die erste Antwort eingetroffen ist
- **THEN** kann die verspätete erste Antwort das Detail der zweiten Ressource nicht überschreiben

#### Scenario: Ressource zwischen Übersicht und Auswahl gelöscht

- **WHEN** eine Ressource nach dem Laden der Übersicht aus dem Cluster gelöscht wurde und anschließend ausgewählt wird
- **THEN** zeigt die Ansicht einen Fehler für diese Ressource und erlaubt weiterhin die Auswahl anderer Ressourcen

#### Scenario: Manifest öffnen und bearbeiten

- **WHEN** eine Person mit entsprechender Berechtigung ein unterstütztes SealedSecret öffnet
- **THEN** erscheint das vollständige verschlüsselte YAML und der bisherige Entschlüsselungs-, Bearbeitungs- und Exportablauf ist für diese Person verfügbar

### Requirement: Berechtigungen und Teilergebnisse

Übersicht und Einzelabruf SHALL die Namespace-Freigabe und bei OpenShift die persönliche Berechtigung `list sealedsecrets.bitnami.com` durchsetzen. Die Übersicht SHALL bei Kubernetes-Lesefehlern in freigegebenen und erlaubten Namespaces die erfolgreichen Ergebnisse zusammen mit den betroffenen Namespaces anzeigen.

#### Scenario: Fehlende Namespace-Sicht oder Listenberechtigung

- **WHEN** der Namespace außerhalb der Sitzungssicht liegt oder ein OpenShift-Benutzer dort keine persönliche Listenberechtigung hat
- **THEN** erscheinen weder Ressourcen noch Fehler dieses Namespace in der Inventarantwort und ein direkter Einzelabruf liefert 404 ohne Manifest

#### Scenario: Zugriffsprüfung nicht möglich

- **WHEN** eine für die Anfrage erforderliche OpenShift-Zugriffsprüfung nicht abgeschlossen werden kann
- **THEN** antwortet das Backend mit 503 ohne geschützte Ergebnisdaten

#### Scenario: Einzelner Namespace kann nicht gelesen werden

- **WHEN** die Zugriffsprüfungen erfolgreich abgeschlossen sind, aber ein erlaubter Namespace beim Kubernetes-Lesen fehlschlägt
- **THEN** bleiben Einträge aus erfolgreich gelesenen Namespaces auswählbar und der fehlgeschlagene Namespace erscheint in der Fehlermeldung
