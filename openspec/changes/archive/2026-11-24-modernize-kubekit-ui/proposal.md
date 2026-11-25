## Why

Die erste Überarbeitung hat Formularzeilen vereinheitlicht und Petrol als Akzent etabliert. Die horizontale Navigation nimmt auf schmalen Ansichten mehrere Zeilen ein, während weiße Außenkacheln die Arbeitsbereiche unterbrechen. Ein gemeinsames Dashboard-Layout soll die Navigation kompakter und die Seiten übersichtlicher machen.

Das Dashboard erhält zusätzlich eine einklappbare Desktop-Navigation, einen kompakteren Kommunikationsgraphen und eine dunkle Darstellung. Beim Verbindungstest soll der HTTP-Status das angezeigte Ergebnis bestimmen, sobald eine abschließende HTTP-Antwort vorliegt.

## What Changes

- Labels in gemeinsamen Formularzeilen bündig ausrichten und Textfelder, Dropdowns und Standardbuttons auf eine gemeinsame Höhe und Kante bringen.
- Formularzeilen bei geringer Breite in vollständige Feldgruppen umbrechen lassen und Status-, Hilfe- und Fehlermeldungen unterhalb der zugehörigen Steuerelemente platzieren.
- Eine helle Palette aus kühlen neutralen Flächen, dunkler Schrift und Petrol für Hauptaktionen, aktive Navigation und Tastaturfokus einführen. Status bleiben zusätzlich über Text oder Symbole erkennbar.
- Die Gestaltung auf Login, App-Navigation, Verbindungstests einschließlich Pod-Labels, NetworkPolicies, SealedSecrets und Debug-Pods anwenden. Topologiegraph, YAML-Editor und Terminal übernehmen passende Fokus-, Auswahl- und Statusfarben.
- Auf breiten Ansichten eine linke Hauptnavigation mit Petrol-Markierung für die aktive Route und auf schmalen Ansichten ein aufklappbares Menü in der Kopfzeile einführen.
- Weiße Außenkacheln durch eine durchgehende helle Arbeitsfläche mit Überschriften, Abständen und feinen Trennlinien ersetzen. Eingaben, Auswahlzustände, Statusmeldungen, YAML-Editor und Terminal behalten ihre funktionalen Flächen.
- Den Kommunikationsgraphen mit kompakten Knoten, feineren Linien und kleineren Pfeilspitzen gestalten. Status, Auswahl und Tastaturfokus bleiben erkennbar.
- Die linke Desktop-Navigation zwischen Icons mit Beschriftungen und einer schmalen Icon-Leiste umschaltbar machen.
- Beendete Verbindungstests in Detail und Verlauf nach dem HTTP-Status bewerten. 2xx wird auch bei fehlgeschlagener Ausführung als Erfolg angezeigt. Technische Diagnosedaten bleiben sichtbar.
- Ein helles und ein dunkles Theme mit Petrol als Akzent anbieten. Login und Kopfzeile bieten einen Umschalter. Die Anwendung berücksichtigt anfangs die Systemeinstellung und speichert eine manuelle Wahl im Browser.

## Capabilities

### New Capabilities

- `kubekit-ui-design` beschreibt das gemeinsame Dashboard-Layout, responsive Navigation, Formularausrichtung, Themes, Graphdarstellung und die Bewertung angezeigter Testergebnisse.

### Modified Capabilities

## Impact

React-Ansichten und gemeinsames CSS unter `web/src`, Browser-Theme-Farbe in `web/index.html` sowie die visuelle Browser-Abnahme für die betroffenen Ansichten. Der Change betrifft die Darstellung der bestehenden Bedienabläufe und Zustände.
