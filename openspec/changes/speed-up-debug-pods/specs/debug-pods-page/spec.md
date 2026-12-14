# Spec Delta

## Purpose

Die Debug-Pods-Seite zeigt den letzten persönlichen Datenstand ohne erneute Wartezeit an und hält die Image-Auswahl auch bei großen Katalogen übersichtlich.

## ADDED Requirements

### Requirement: Persönlicher Datenstand im Arbeitsspeicher
KubeKit SHALL Konfiguration, Namespaces und persönliche Pod-Liste beim ersten Aufruf laden und ausschließlich im Speicher des aktuellen Tabs für die aktuelle Sitzung und Zugriffsversion behalten.

#### Scenario: Seite wieder öffnen
- **WHEN** die Person nach erfolgreichem Laden zu einer anderen Ansicht und zurück wechselt
- **THEN** erscheinen Daten und Abrufzeit sofort ohne Ladeanzeige oder erneute Datenanfrage, auch bei leerer Liste

#### Scenario: Rückkehr während des Ladens
- **WHEN** die Person vor Abschluss des ersten Abrufs zurückkehrt
- **THEN** verwendet die Seite den laufenden Abruf ohne doppelte Anfragen

#### Scenario: Sitzungsgrenze
- **WHEN** die Sitzung endet, die Zugriffsversion wechselt oder der Tab neu geladen wird
- **THEN** sind alte Daten und nachträglich eintreffende Antworten für den neuen Aufruf ausgeschlossen

### Requirement: Gezielte Aktualisierung
Nach dem Erstabruf SHALL die Seite alle Seitendaten ausschließlich auf „Aktualisieren“ oder nach erfolgreichem Start oder Löschen einmal neu laden. Der Zeitpunkt des letzten erfolgreichen Abrufs SHALL sichtbar sein.

#### Scenario: Seite bleibt offen
- **WHEN** die Seite 30 Sekunden ohne Aktion geöffnet bleibt
- **THEN** erfolgen keine weiteren Seitendatenabrufe und die Restzeit läuft lokal weiter

#### Scenario: Änderung am Cluster
- **WHEN** ein Start oder eine Löschung akzeptiert wurde oder die Person „Aktualisieren“ wählt
- **THEN** ersetzt ein neuer Abruf den gespeicherten Stand einschließlich der aktuellen Pod-Zustände, ohne weitere Folgeabfragen

#### Scenario: Abruffehler
- **WHEN** ein Netzwerkfehler das Laden verhindert
- **THEN** zeigt die Seite einen Fehler und „Aktualisieren“ an und kennzeichnet einen vorhandenen Stand mit unveränderter Abrufzeit als veraltet

#### Scenario: Funktion deaktiviert
- **WHEN** die Konfiguration Debug-Pods deaktiviert
- **THEN** verschwinden Inventar, Start und Terminal, und die Seite erlaubt eine manuelle Aktualisierung

### Requirement: Parallele Datenabfragen
KubeKit SHALL unabhängige Seitenanfragen überlappend ausführen und die Prüfung und Abfrage mehrerer Namespaces mit begrenzter Parallelität durchführen. Die bestehenden Zugriffs- und Eigentumsregeln SHALL weiterhin gelten.

#### Scenario: Verzögerte Antworten
- **WHEN** die Konfiguration verzögert antwortet
- **THEN** läuft die Namespace-Anfrage bereits und bei aktivierter Funktion kann das Inventar vor Abschluss der Namespace-Anfrage laden

#### Scenario: Mehrere Namespaces
- **WHEN** mehrere freigegebene Namespaces langsam antworten und Kapazität verfügbar ist
- **THEN** laufen mehrere Namespace-Abfragen gleichzeitig und die Liste erscheint nach Erstellungszeit absteigend sortiert

#### Scenario: Teilausfall
- **WHEN** das Auflisten der Jobs in einem erlaubten Namespace fehlschlägt
- **THEN** bleiben eigene Ergebnisse anderer erlaubter Namespaces mit einem Hinweis auf die unvollständige Liste sichtbar

### Requirement: Image-Dropdown
Die Seite SHALL alle freigegebenen Images in einem beschrifteten, per Tastatur bedienbaren Dropdown anbieten und für die aktuelle Auswahl die Image-Referenz und die vorhandene Beschreibung anzeigen.

#### Scenario: Auswahl und Start
- **WHEN** eine Person ein Image über seinen Anzeigenamen auswählt und den Start auslöst
- **THEN** entsprechen die sichtbaren Details der Auswahl und die Anfrage enthält die zugehörige Image-ID und den gewählten Namespace

#### Scenario: Katalog geändert
- **WHEN** der aktualisierte Katalog die gewählte ID nicht mehr enthält
- **THEN** ist das erste verfügbare Image ausgewählt oder bei leerem Katalog der Start mit einem Hinweis deaktiviert
