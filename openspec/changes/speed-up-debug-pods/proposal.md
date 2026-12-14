# Proposal

## Why

Bei jedem Seitenwechsel verliert Debug-Pods den zuletzt geladenen Stand. Serielle Namespace-Abfragen verlängern die Wartezeit, während ein großer Image-Katalog das Startformular nach unten verdrängt.

## What Changes

- Konfiguration, Namespaces und persönliche Pod-Liste einmal pro angemeldeter Sitzung im jeweiligen Tab laden und beim Zurückkehren sofort anzeigen.
- **BREAKING** Die automatische Aktualisierung alle fünf Sekunden entfällt. Nur „Aktualisieren“ sowie ein erfolgreicher Start oder Löschvorgang laden die Daten erneut. Der letzte Abruf bleibt sichtbar.
- Unabhängige Anfragen und die Arbeit über mehrere Namespaces parallel ausführen.
- Ein beschriftetes Dropdown ersetzt die Image-Karten. Details zum gewählten Image bleiben sichtbar.

## Capabilities

### New Capabilities

- `debug-pods-page` regelt Ladeverhalten, Aktualisierung und Image-Auswahl der persönlichen Debug-Pods-Seite.

### Modified Capabilities

## Impact

Betroffen sind die React-Seite, ihr Zustand innerhalb von AuthGate, die Formularstile und das Go-Inventar. HTTP-Formate, Helm, Berechtigungen und Terminalprotokoll bleiben unverändert.

`personal-debug-pods` ist bisher nur im offenen Change `add-personal-debug-pods` definiert. Dessen Vorgabe zum Fünf-Sekunden-Takt muss vor gemeinsamer Übernahme entfallen. Die Katalogangaben bleiben über die Auswahl jedes einzelnen Images zugänglich.
