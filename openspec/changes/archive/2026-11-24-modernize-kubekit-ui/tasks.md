## 1. Gemeinsame Gestaltung

- [x] 1.1 Farbvariablen für Flächen, Text, Rahmen, Petrol, Fokus und semantische Zustände in `web/src/style.css` einführen und die Theme-Farbe in `web/index.html` angleichen.
- [x] 1.2 Gemeinsame Stile für Textfelder, Dropdowns, Standardbuttons und Inline-Labels einführen. Die Steuerelemente im YAML-Editor und Terminal gezielt von den Formularstilen abgrenzen.
- [x] 1.3 Das gemeinsame responsive Formularraster für Labels, Steuerelemente und Meldungen umsetzen. Mehrzeilige Labels, gemeinsame Steuerelementhöhen und den Umbruch vollständiger Feldgruppen berücksichtigen.

## 2. Ansichten migrieren

- [x] 2.1 Login und App-Navigation einschließlich Abmelden, aktivem Navigationspunkt und Fokus auf die gemeinsamen Stile umstellen.
- [x] 2.2 Verbindungstests einschließlich Pod-Label-Auswahl, dynamischen Labelzeilen, Ergebnisstatus und Verlaufsfiltern anpassen.
- [x] 2.3 NetworkPolicies-Filter und Ansichtswechsel angleichen. Graph, Legende und Details auf gemeinsame Statusrollen abbilden.
- [x] 2.4 SealedSecrets-Toolbar, Zertifikatsauswahl und Editor-Aktionen angleichen. CodeMirror-Flächen, Auswahl und Fokus thematisch integrieren.
- [x] 2.5 Debug-Pod-Katalog, Namespace-Auswahl, Startaktion und Inventar anpassen. Terminalfarben und sichtbaren Fokus auf dem dunklen Hintergrund prüfen.
- [x] 2.6 Durch die Migration überholte Höhen-, Abstands- und Farbregeln aus den betroffenen Ansichten entfernen.

## 3. Abnahme

- [x] 3.1 Den Frontend-Build mit `npm run build` in `web` prüfen und die Darstellung aller Ansichten im Browser kontrollieren.
- [x] 3.2 Bündige Label-Oberkanten und identische Steuerelementhöhen in gemischten Formularzeilen prüfen, einschließlich mehrzeiliger Labels, langer Werte sowie eingeblendeter Hilfe-, Fehler- und Statustexte.
- [x] 3.3 Bei 320 CSS-Pixeln Viewportbreite und separat bei 200 Prozent Textgröße Umbruch, Lesbarkeit, Erreichbarkeit der Aktionen und Fokusreihenfolge prüfen.
- [x] 3.4 Die spezifizierten Kontraste, sichtbaren Tastaturfokus und die Erkennbarkeit der Zustände über Text, Symbole oder Linienmuster prüfen. Login, Filterung, Editoraktionen und Terminalbedienung auf Darstellungsregressionen kontrollieren.

## 4. Dashboard und Navigation umsetzen

- [x] 4.1 Die gemeinsame App-Shell mit linker Navigation, dynamischem Seitentitel und Kontoaktionen umsetzen. Bestehende Routen und Petrol-Markierung der aktiven Ansicht integrieren.
- [x] 4.2 Das aufklappbare Menü für schmale Ansichten umsetzen und Zustand, Tastaturbedienung und Fokuswechsel zum Seitentitel prüfen.
- [x] 4.3 Die gemeinsamen Außenkacheln entfernen und Verbindungstests, NetworkPolicies und Login auf die durchgehende Arbeitsfläche umstellen.
- [x] 4.4 In SealedSecrets Filter und Ressourcenliste neben dem YAML-Arbeitsbereich anordnen. Debug-Pod-Start, Inventar und Terminal auf die durchgehende Arbeitsfläche umstellen.

## 5. Dashboard abnehmen

- [x] 5.1 Frontend-Build ausführen und alle Ansichten im Browser auf gemeinsame Navigation, verständliche Gliederung ohne weiße Außenkacheln und erkennbare Funktionsflächen prüfen.
- [x] 5.2 Direkte Routenaufrufe, aktiven Navigationspunkt und Tastaturfokus nach der Menüauswahl prüfen. Bei 320 CSS-Pixeln und separat bei 200 Prozent Textgröße Navigation, Kontoaktionen und Umbruch kontrollieren.
- [x] 5.3 Formularausrichtung, Kontrast und Statusdarstellung in der neuen Arbeitsfläche erneut prüfen. Filterung, Editor und Terminal einschließlich ihrer lokalen Scrollbereiche auf Darstellungsregressionen kontrollieren.

## 6. Dashboard erweitern

- [x] 6.1 Helle und dunkle Farbrollen sowie den Theme-Zustand für Systemeinstellung und gespeicherte Wahl umsetzen. Den Umschalter im Login und in der Kopfzeile ergänzen und native Felder, Statusanzeigen, Browser-Theme-Farbe, YAML-Editor und Terminal einbinden.
- [x] 6.2 Die einklappbare Desktop-Navigation mit Icons, zugänglichen Namen und Beschriftungen bei Hover und Fokus ergänzen. Die aktive Route und das mobile Menü prüfen.
- [x] 6.3 Den Kommunikationsgraphen mit kompakten Knoten, feineren Linien und kleineren Pfeilspitzen gestalten. Trefferflächen, Richtungsanzeige und Auswahl von Knoten und Verbindungen in beiden Themes prüfen.
- [x] 6.4 Detail und Verlauf auf die gemeinsame HTTP-Vorrangregel umstellen. Technische Diagnose, laufende Zustände und die bestehende Bewertung ohne abschließenden HTTP-Code erhalten.

## 7. Erweiterungen abnehmen

- [x] 7.1 Frontend-Build ausführen und Login, Navigation und Hauptansichten in beiden Themes im Browser prüfen. Systemeinstellung, dauerhafte Theme-Wahl, Kontrast, Tastaturfokus und Wechsel bei geöffnetem Editor oder Terminal kontrollieren.
- [x] 7.2 Icon-Navigation und Graph mit Maus und Tastatur prüfen. Bei geringer Breite und 200 Prozent Textgröße Navigation und lokale Scrollbereiche kontrollieren.
- [x] 7.3 Die Ergebnisanzeige in Detail und Verlauf für 2xx trotz fehlgeschlagener Ausführung, 3xx, 4xx, 5xx sowie laufende Tests und fehlende oder informative HTTP-Antworten prüfen.
