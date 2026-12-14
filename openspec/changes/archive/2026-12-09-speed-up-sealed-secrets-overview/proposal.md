# Proposal

## Why

Die SealedSecrets-Ansicht wartet auf serielle Namespace-Abfragen und lädt dabei jedes verschlüsselte Manifest vollständig. Bei vielen konfigurierten Namespaces dauert die Übersicht dadurch lange, obwohl zum Finden einer Ressource Name und Namespace genügen.

## What Changes

- Die Übersicht lädt eine kleine Inventarantwort mit Name und Namespace pro SealedSecret. Namespace-Abfragen laufen mit begrenzter Parallelität.
- Die Liste zeigt kompakte Einträge mit Name und Namespace. Das vollständige verschlüsselte Manifest wird beim Auswählen eines Eintrags geladen.
- Namespace-Filter und manuelle Aktualisierung bleiben verfügbar. Lesefehler pro Namespace bleiben erkennbar, während erfolgreiche Ergebnisse angezeigt werden.
- Die bestehende API für das vollständige Inventar bleibt kompatibel. Übersicht und Einzelabruf wenden die bestehende Namespace- und OpenShift-Autorisierung an.

## Capabilities

### New Capabilities

- `sealed-secrets-inventory` — Laden, Filtern und Öffnen von SealedSecrets über eine kompakte Übersicht.

### Modified Capabilities

## Impact

- Go-Backend für SealedSecrets-Inventar, Einzelabruf und Namespace-Autorisierung sowie Kubernetes-Client-Konfiguration.
- React-Ansicht und Listenlayout für SealedSecrets.
- Die vorhandenen namespaced Kubernetes-Rechte für `list` und `get` reichen aus.
