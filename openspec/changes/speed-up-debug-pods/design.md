# Design

## Context

Shell tauscht beim Routenwechsel die aktive View aus. DebugPods verliert dabei den lokalen Zustand. Der bisherige Effekt lädt zuerst die Konfiguration und danach Namespaces und Inventar parallel. Das Backend prüft die Rechte und liest anschließend Jobs und Pods jeweils seriell über alle Namespaces.

## Goals / Non-Goals

Der Zustand überlebt die Navigation innerhalb der angemeldeten Shell. Terminal, WebSocket und Countdown bleiben an die Ansicht gebunden. Sitzungsprüfungen, serverseitige Autorisierung, Job-Laufzeit und Bereinigung bleiben unabhängig von der Anzeige aktiv. Es gibt keine dauerhafte Speicherung oder Synchronisierung zwischen Tabs.

## Decisions

### Lebensdauer und Anfragen

Ein schlanker React-Provider unter AuthGate oberhalb der wechselnden View hält Daten, Auswahl, Fehler, Zeitstempel und laufende Anfragen. Der vorhandene Schlüssel accessVersion und das Entfernen der Shell bei Sitzungsende begrenzen seine Lebensdauer. Ein globaler Modulcache würde eigenes Aufräumen über Sitzungen hinweg benötigen. Terminalcode bleibt im dynamischen Import.

Erst die Debug-Ansicht stößt das Laden an. Ein gemeinsames Promise verhindert doppelte Abrufe bei schneller Navigation und React StrictMode. Der Provider führt auch begonnene Aktionen samt Folgeabruf beim Routenwechsel zu Ende. Bei Sitzungsende Anfragen abbrechen und verspätete Ergebnisse verwerfen. authFetch bleibt für alle HTTP-Aufrufe zuständig. Während einer Aktion oder Aktualisierung konkurrierende Auslöser sperren.

Konfiguration und Namespaces gleichzeitig starten. Sobald die Konfiguration aktiv ist, Inventar unabhängig vom Namespace-Ergebnis anfordern. Der Server ermittelt die erlaubten Namespaces selbst. Ein spekulativer Inventarabruf würde bei deaktivierter Funktion einen vermeidbaren 404 erzeugen. Bei deaktivierter Funktion ausstehende Namespace-Daten verwerfen und frühere Inhalte löschen.

Ergebnisse gemeinsam übernehmen, einschließlich namespacebezogener Fehler. Bei Transportfehlern den letzten Stand als veraltet anzeigen und Aktionen bis zum erfolgreichen Neuladen sperren. Bei Verlust des Zugriffs den Stand sofort entfernen. „Aktualisieren“ außerhalb des bedingten Inventarbereichs platzieren. Nach akzeptiertem Start, Löschen oder bereits fehlendem Löschziel einmal neu laden. Keine Aktualisierung bei Fokus, Rückkehr oder Zeitablauf.

### Paralleles Inventar

Wie bei der Topologie höchstens acht gleichzeitige Arbeiten über alle Inventaranfragen je DebugService zulassen. Eine unbegrenzte Goroutine pro Namespace würde die API-Last mit jeder Sitzung vervielfachen. In einer ersten Phase requestNamespaces parallel mit reviewAccess für permListJobs prüfen. Lokale Sitzungen behalten ihr bisheriges Verhalten. Bei Prüffehlern vor jedem Ressourcenabruf mit bereinigtem 503 abbrechen.

In der zweiten Phase je erlaubtem Namespace Jobs lesen, nach Installation und Eigentümer filtern und nur bei eigenen Jobs Pods laden. Das bestehende Zeitlimit von 15 Sekunden für diese Phase und Abbruch beim Warten auf Kapazität beachten. Ergebnisse je Namespace getrennt sammeln, nach Abschluss zusammenführen und sortieren. Bei Zeitüberschreitung fehlende Namespaces als unvollständig melden. Bei Pod-Fehlern eigene Jobs behalten.

### Auswahl und Aktualität

Ein natives select passt zum Namespace-Feld und unterstützt Tastatursteuerung ohne neue Abhängigkeit. Gleiche Anzeigenamen durch die ID unterscheiden. Details unterhalb der Formularzeile umbrechen. Gültige Auswahlen behalten, sonst jeweils ersten gültigen Wert wählen. Bei fehlender Auswahl bleibt der Start gesperrt.

## Risks / Trade-offs

- Veralteter Status → Datum und Uhrzeit des Abrufs anzeigen. Bei „Startet“ und „Wird gelöscht“ auf manuelles Aktualisieren hinweisen. Abgelaufene Pods lokal für neue Terminals sperren und offene Terminals bei Wegfall der Berechtigung weiterhin schließen.
- Geänderte Konfiguration → Änderungen erscheinen beim nächsten gezielten Abruf. Der Server validiert jede Aktion erneut.
- Kubernetes-Drosselung → Parallelität mit realistischen Latenzen und aktivem Client-Limit messen, einschließlich kalter OpenShift-Prüfungen.

## Migration Plan

Vor dem Zusammenführen mit add-personal-debug-pods dessen Anforderung „Kubernetes-backed personal inventory“ auf die hier definierten Auslöser abstimmen und „Configured catalog“ für einzeln sichtbare Details präzisieren. Falls bereits archiviert, entsprechende MODIFIED-Deltas ergänzen. Die HTTP-Verträge bleiben kompatibel. Bei Rücknahme genügt die vorherige Anwendungsversion.
