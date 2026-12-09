# Design

## Context

`internal/app/sealedsecrets.go` prüft erst alle Namespaces über `authorizedNamespaces` und listet anschließend die SealedSecrets je Namespace. Beide Schleifen sind seriell. Der 20-Sekunden-Kontext für die Listen beginnt erst nach den Reviews. Das Frontend in `web/src/SealedSecrets.tsx` verwendet dieselbe Antwort zum Filtern der Liste und zum Bearbeiten des ausgewählten Manifests. Das Chart vergibt bereits `list` und `get` auf SealedSecrets in den konfigurierten Namespaces.

## Goals / Non-Goals

- Den kritischen Pfad zur bedienbaren Liste verkürzen und die Last auf die Kubernetes-API begrenzen.
- Auf der vorhandenen Zuordnung der Berechtigungen, den Cache-Regeln und den bestehenden YAML- und Kryptofunktionen aufbauen.
- Helm-RBAC und die bestehenden Schnittstellen für das vollständige Inventar, Zertifikate und Controller-Schlüssel beibehalten.

## Decisions

### Übersicht und Einzelabruf getrennt anbieten

Die Ansicht verwendet `GET /api/sealed-secrets?view=summary`. Die Antwort enthält wie bisher `enabled`, `items` und `errors`. In dieser Antwortvariante enthält jeder Eintrag nur `name` und `namespace`. Ohne Parameter führt der Handler weiterhin die bisherige Inventarabfrage aus.

Die schnelle Variante verwendet einen namespaced Kubernetes-Metadaten-List-Aufruf und reduziert das Ergebnis auf Name und Namespace. Meldet der API-Server HTTP 406 für die Metadatenrepräsentation, verwendet der Collector für diesen Namespace einen normalen List-Aufruf und projiziert dessen Ergebnis auf dieselben zwei Felder. Fehlende Rechte und sonstige Lesefehler bleiben Fehler. Eine clusterweite Abfrage würde die vom Chart gesetzte Namespace-Grenze für den ServiceAccount erweitern.

`GET /api/sealed-secrets/{namespace}/{name}` liefert das vollständige verschlüsselte Custom Resource-Manifest. Der Handler prüft vor dem namespaced Kubernetes-`get` mit `permitted` die aktuelle Namespace-Sicht und bei OpenShift die bestehende Listenberechtigung. Diese Prüfung erhält den Zugriff für bisherige Listenberechtigte, da die alte Antwort das Manifest bereits enthält. Fehlende Sicht, fehlende Listenberechtigung und gelöschte Ressourcen ergeben für den Einzelabruf 404. Ein Prüfausfall ergibt ein bereinigtes 503. Zertifikat- und Schlüsselrouten behalten ihre bisherigen Berechtigungen.

### Namespace-Arbeit begrenzen und abbrechbar machen

Ein begrenzter Worker-Pool bearbeitet Namespaces aus `requestNamespaces` und prüft je Namespace mit `reviewAccess` vor dem ersten Leseschritt. Der vorhandene Cache behält Identität, Gruppen, Namespace und Permission als Schlüssel und gilt weiterhin höchstens 60 Sekunden. Lokale Sitzungen benötigen keine Reviews.

Ein Gesamtbudget für die kompakte Inventarabfrage erfasst auch die Reviews. Abbruch oder Deadline beenden wartende und laufende Clusteraufrufe. Ist ein erforderliches Review fehlgeschlagen oder beim Ablauf noch offen, liefert die Anfrage für OpenShift 503 ohne geschützte Ergebnisse. Sind die erforderlichen Reviews abgeschlossen, bleiben Kubernetes-Lesefehler und beim Ablauf unvollständige Listen als Fehler der betroffenen Namespaces sichtbar. Erfolgreiche Einträge werden deterministisch nach Namespace und Name sortiert.

Ein gemeinsames Limit für gleichzeitig laufende Inventaraufrufe an Kubernetes schützt auch bei mehreren Browser-Anfragen. Das vorhandene client-go-Ratenlimit ist bei der Messung zu berücksichtigen, da ein Worker-Pool allein bei vielen Namespaces weiterhin daran warten kann. Falls die Messung eine gezielte Anpassung erfordert, erhalten Inventar-Listen und zugehörige Reviews ein eigenes gemeinsames Budget mit begrenzter Rate und Burst. Andere Kubernetes-Aktionen behalten ihre Limits.

### Detailzustand an Auswahl binden

Das Frontend rendert kompakte Auswahlbuttons mit Name und Namespace. Beide Informationen dürfen bei wenig Platz umbrechen. Fokus, Auswahl, Ressourcenanzahl, Namespace-Filter und explizites Aktualisieren bleiben nutzbar. Die Liste bleibt während einer Detailanfrage bedienbar.

Der Einzelabruf bekommt einen eigenen Lade- und Fehlerzustand. Auswahl-, Filter- und Routenwechsel sowie Aktualisieren brechen die laufende Detailanfrage ab und verwerfen verspätete Antworten. Der Detailbereich leert sich beim Auswahlwechsel, damit das vorherige Manifest und dessen Bearbeitungszustand nicht unter der neuen Auswahl erscheinen. Nach erfolgreichem Abruf wird das Manifest wie bisher an YAML-Editor und Kryptofunktionen übergeben.

## Risks / Trade-offs

- Viele parallele Benutzer können die API belasten. Ein gemeinsames Limit, ratenbegrenzte Client-Aufrufe und ein abbrechbares Zeitbudget begrenzen diese Last.
- Der zusätzliche Einzelabruf kann eine inzwischen geänderte oder gelöschte Ressource vorfinden. Die Ansicht zeigt das aktuelle Manifest oder meldet den Fehler bei der Auswahl.
- Lokale Clusterbedingungen und API-Drosselung beeinflussen die absolute Ladezeit. Der Vergleich misst die bisherige und die neue bedienbare Liste im selben Referenzaufbau und prüft lokale Sitzungen und kalte OpenShift-Reviews separat.

## Migration Plan

Backend und Frontend werden gemeinsam im KubeKit-Image ausgeliefert. Ein Rollback auf das vorherige Image stellt die bisherige Ansicht wieder her. Datenmigrationen und neue Helm-Werte sind dafür nicht erforderlich.
