# Tasks

## 1. Inventar parallel laden

- [x] 1.1 In internal/app/debugpods.go die Namespace-Prüfungen mit gemeinsamem Limit parallelisieren. In debugpods_test.go lokale Sitzungen, abgelehnte Namespaces und 503 ohne Ressourcenabruf bei Prüffehlern testen.
- [x] 1.2 Jobs und bedarfsweise Pods mit demselben Limit je DebugService parallel lesen. Mit blockierenden Testantworten Überlappung, höchstens acht gleichzeitige Arbeiten über mehrere Anfragen und Freigabe bei Abbruch nachweisen.
- [x] 1.3 Ergebnisse zusammenführen und sortieren. Eigentümerfilter, Zeitlimit, Job- und Pod-Teilfehler sowie deaktivierte Funktion mit `go test -race ./internal/app` prüfen.
- [x] 1.4 Median der Inventarlaufzeit vor und nach der Änderung für 25 Namespaces mit 30 ms Verzögerung je Aufruf lokal und mit kaltem OpenShift-Berechtigungscache dokumentieren. Gleiche Ergebnisse und kürzere Ladezeit prüfen.

## 2. Daten innerhalb der Sitzung behalten

- [x] 2.1 In web/src/main.tsx den Zustand unter AuthGate oberhalb der View anbinden. Mit verzögerten Antworten testen, dass Navigation laufende Abrufe teilt und Abmeldung oder geänderte Zugriffsrechte alte Antworten verwerfen.
- [x] 2.2 In DebugPods.tsx die unabhängigen Anfragen parallel starten und das Polling entfernen. Mit kontrollierten Antworten im TypeScript-Test die Startreihenfolge, leere Ergebnisse und ausbleibende Inventaranfragen bei deaktivierter Funktion prüfen.
- [x] 2.3 Manuelle Aktualisierung und Folgeabruf nach Start oder Löschen über denselben Ladepfad führen. Mit Anfragezählern genau einen Durchlauf je Erfolg, keinen bei gescheiterter Aktion und korrektes Verhalten bei zwischenzeitlichem Seitenwechsel prüfen.
- [x] 2.4 Zeitstempel, Wiederholung nach Fehlern und Hinweise bei laufenden Änderungen ergänzen. Im Browser Erstfehler, veralteten Stand, erfolgreiche Wiederholung, lokalen Countdown und Schließen des Terminals beim Verlassen prüfen.
- [x] 2.5 In README.md die Aktualisierung erklären und die überlappenden Anforderungen aus add-personal-debug-pods gemäß Migrationsplan abgleichen. Prüfen, dass die zusammengeführten Vorgaben keinen automatischen Inventarabruf mehr verlangen.

## 3. Image-Auswahl vereinfachen

- [x] 3.1 Image-Karten durch ein beschriftetes Dropdown mit Details ersetzen. Bei gleichen Namen, geänderter Auswahl und leerem Katalog die übermittelte ID beziehungsweise den gesperrten Start prüfen.
- [x] 3.2 Kartenstile in web/src/style.css bereinigen und lange Referenzen umbrechen. Mit großem Katalog beide Themes, Tastatur, 320 CSS-Pixel und 200 Prozent Textgröße ohne horizontales Seitenscrollen prüfen.
- [x] 3.3 In web den Build mit `npm run build` und die Tests mit `npx tsx --test src/*.test.ts` ausführen. Im Netzwerkprotokoll nach 30 Sekunden und wiederholter Navigation null zusätzliche Seitendatenabrufe bestätigen.
