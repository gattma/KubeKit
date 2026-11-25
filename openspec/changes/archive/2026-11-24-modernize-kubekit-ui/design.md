## Context

KubeKit verwendet React und ein gemeinsames Stylesheet. Vor dem Refactor definierte `style.css` unterschiedliche Abstände und Schriftgrößen für Eingaben und Buttons. NetworkPolicies und Debug-Pods richteten Formularaktionen an der Unterkante aus. SealedSecrets zentrierte sie am gesamten Feldblock. Der YAML-Editor (CodeMirror), das Terminal (xterm) und der SVG-Topologiegraph hatten jeweils eigene Darstellungsregeln.

Die erste Überarbeitung führte gemeinsame Formular- und Farbregeln ein. Danach ersetzte das Dashboard die horizontale Kopfzeilennavigation und die weißen Außenkacheln durch eine linke Navigation und eine durchgehende Arbeitsfläche. Auf schmalen Ansichten steht ein aufklappbares Menü in der Kopfzeile zur Verfügung.

## Goals / Non-Goals

**Goals**

- Formularzeilen mit gemeinsamen Höhen, Ausrichtung und Abständen über alle Ansichten hinweg.
- Helle und dunkle Flächen, klare Texthierarchie und Petrol als Akzent in beiden Themes.
- Gemeinsame Seitennavigation und eine durchgehende Arbeitsfläche für alle Hauptansichten.
- Lesbare und bedienbare Ansichten bei geringer Breite, Textvergrößerung und Tastaturnavigation.

**Non-Goals**

- Änderungen an API, Routen, Berechtigungen, Jobausführung und NetworkPolicy-Auswertung.

## Decisions

### Gemeinsamer Seitenaufbau und Navigation

Die React-App-Shell verwendet auf breiten Ansichten ein zweispaltiges Raster. Links stehen Logo und die ausgeschriebenen Links zu Verbindungstests, NetworkPolicies, SealedSecrets und Debug-Pods. Rechts stehen Seitentitel sowie Benutzername und „Abmelden“ über dem Arbeitsbereich. Die bestehende Hash-Navigation bestimmt Seitentitel und aktiven Link. Ein Petrol-Strich, eine dezente Petrol-Tönung und `aria-current="page"` kennzeichnen die aktive Route.

Bei begrenzter Breite zeigt die Kopfzeile einen beschrifteten Menübutton. Er klappt dieselben Links darunter aus und macht den Zustand mit `aria-expanded` erkennbar. Ein Seitenwechsel schließt das Menü und setzt den Fokus auf den neuen Seitentitel. Der Menübutton bleibt bei Tastaturbedienung erreichbar. Die Darstellung bricht bei 320 CSS-Pixeln und separat bei 200 Prozent Textgröße um. Die Formularausrichtung richtet sich weiterhin nach der verfügbaren Inhaltsbreite.

Auf Desktopbreite schaltet ein zugänglicher Button die Seitennavigation zwischen Icons mit Beschriftungen und einer schmalen Icon-Leiste um. Route, zugänglicher Name und aktive Markierung mit Petrol und `aria-current` bleiben in beiden Zuständen erkennbar. In der Icon-Leiste erscheint die Beschriftung bei Hover und Tastaturfokus. Das Menü für schmale Ansichten behält ausgeschriebene Links und seinen eigenen Öffnungszustand.

### Durchgehende Arbeitsfläche

Der Seitenhintergrund des aktuellen Themes zieht sich durch die Arbeitsbereiche. Überschriften, Abstände und feine Trennlinien gliedern die Inhalte. Weiße Flächen, geschlossene Rahmen, Rundungen und Schatten entfallen bei den bisherigen Außenkacheln. Eingabefelder, Auswahlzustände, Statusmeldungen, Editor und Terminal behalten ihre funktionalen Flächen.

| Ansicht | Aufbau |
| --- | --- |
| Verbindungstests | Formular links und Ergebnisse rechts. Gestapelt folgt das Ergebnis unter dem Formular. |
| NetworkPolicies | Filter unter dem Seitentitel, Graph als Hauptfläche und Details daneben oder darunter. |
| SealedSecrets | Namespace-Filter und Ressourcenliste links, YAML-Arbeitsbereich auf der übrigen Breite. Bei wenig Platz folgt der Editor unter der Liste. |
| Debug-Pods | Image-Auswahl und Startformular über dem Inventar. Darunter nutzt das geöffnete Terminal die verfügbare Breite. |
| Login | Zentriertes Formular auf dem Hintergrund des aktuellen Themes. |

### Farben nach Rolle benennen

Gemeinsame CSS-Variablen definieren Seitenhintergrund, Flächen, Text, Rahmen, Akzent, Fokus und semantische Zustände. Ausgangspunkt sind `#F4F7F8` für den Seitenhintergrund, `#FFFFFF` für Flächen, `#172F3A` für Haupttext, `#526873` für Sekundärtext, `#08786C` für Petrol und `#E0EFEB` für hinterlegte aktive Navigation. Weißer Text auf petrolfarbenen Hauptbuttons und alle tatsächlichen Farbpaare werden vor der visuellen Abnahme auf Kontrast geprüft. Erfolg, Warnung, Fehler und neutrale Zustände erhalten eigene Rollen. Das erleichtert spätere Korrekturen an einer Stelle und macht den Zusammenhang zwischen Farben und Bedeutung sichtbar.

Die Navigation, das Login und die Seiten verwenden dieselben Rollen für Hintergrund, Text und Fokus. CodeMirror übernimmt die Farben für Fläche, Auswahl und Fokus. Der Topologiegraph nutzt die semantischen Statusfarben und behält Text und Linienmuster als zusätzliche Hinweise. Das dunkle Terminal erhält passende Vordergrund-, Auswahl- und Akzentfarben für seinen eigenen Hintergrund. Die Browser-Theme-Farbe folgt dem Petrol-Akzent.

Die gemeinsamen Farbvariablen erhalten helle und dunkle Werte. Ein Theme-Zustand oberhalb des Logins und der App-Shell steuert CSS, native Formulare, Browser-Theme-Farbe und die Farben aktiver Arbeitsbereiche. Der beschriftete Umschalter im Login und in der Kopfzeile wechselt sofort zwischen Hell und Dunkel. Eine manuelle Wahl wird im Browser gespeichert. Ohne gespeicherte Wahl gilt `prefers-color-scheme`. Die bestehenden Kontrastgrenzen gelten in beiden Themes.

### Kompakter Kommunikationsgraph

Knoten, sichtbare Linien und Pfeilspitzen erhalten geringere Abmessungen. Petrol hebt den gewählten Namespace hervor. Statusbeschriftungen und Linienmuster bleiben lesbar. Auswahl und Tastaturfokus heben sich sichtbar ab. Ein separater Trefferpfad ist breiter als die sichtbare Linie. Die vorhandene Auswahl von Richtung, Namespace und Verbindung sowie die zugehörigen Verbindungsdetails bleiben bedienbar.

### HTTP-Status bestimmt das angezeigte Testergebnis

Detail und Verlauf nutzen dieselbe Ergebnisbewertung. Bei beendeten Tests haben gültige abschließende HTTP-Codes Vorrang vor Jobstatus, curl-Exitcode und Fehlertext. 2xx ergibt „Erfolgreich“, 3xx „Weiterleitung“ und 4xx oder 5xx „Fehlgeschlagen“. Ohne abschließenden HTTP-Code greifen die bestehenden Ausführungs- und Fehlerzustände. 1xx bleibt als informative Antwort sichtbar. Wartende und laufende Tests zeigen ihren Fortschritt. Jobzustand, curl-Exitcode, Fehlertext und Diagnoseausgabe bleiben als technische Informationen verfügbar.

### Formularzeilen mit gemeinsamem Raster

Ein wiederverwendbares Layout in CSS definiert separate Bereiche für Feldbeschriftung, Steuerelement und Hilfetext. Die Felder einer Zeile teilen sich die Höhe des Labelbereichs, sodass ein mehrzeiliges Label die ganze Zeile gleichmäßig erweitert. Standardaktionen sitzen in derselben Rasterzeile wie die Eingaben. Seitenspezifische Bottom-Margins und Zentrierung am kombinierten Label-Eingabe-Block entfallen zugunsten des gemeinsamen Rasters.

Textfelder, Dropdowns und Standardbuttons erhalten eine gemeinsame Mindesthöhe von 40 px bei Standard-Textgröße. Eine an Schriftgröße und Inhalt anpassbare Dimensionierung erlaubt Wachstum bei vergrößertem Text. Elemente derselben Zeile wachsen gemeinsam. Checkboxen und Radios werden mit ihrem jeweiligen Text vertikal zentriert. Die vorhandenen semantischen Formelemente und Label-Zuordnungen bleiben Grundlage der Darstellung. Kompakte Bedienelemente wie Segmentwahl oder Tabellenaktionen verwenden je Gruppe eine konsistente Höhe.

### Umbruch nach verfügbarem Platz

Bei schmalen Inhaltsbereichen wechseln Formularzeilen zu gestapelten Feldgruppen in DOM-Reihenfolge. Die Breite des Formularbereichs ist entscheidend, weil etwa SealedSecrets zwei Arbeitsbereiche nebeneinander anzeigt. Meldungen stehen unter der betroffenen Eingabe oder der gesamten Aktionszeile. YAML, Terminal, Graph und Debug-Pod-Tabelle behalten ihre lokalen Scrollbereiche, wo der Inhalt sie benötigt.

## Risks / Trade-offs

- Globale Selektoren für Inputs und Buttons können in CodeMirror oder xterm eingreifen. Gemeinsame Formularstile werden gezielt auf die Steuerelemente der App angewendet. Editor und Terminal werden separat geprüft.
- Mehrzeilige Labels, lange Namespace-Namen und Zertifikatstexte belasten die Zeilenbreite. Gemeinsame Labelzeilen, flexible Spalten und ein früher Umbruch halten die Bedienung stabil.
- Wechselnde Statusmeldungen können den Eindruck einer verschobenen Zeile erzeugen. Browser-Abnahmen prüfen Geometrie und Fokus sowohl im Normalzustand als auch bei angezeigter Meldung.

## Migration Plan

Die Dashboard-Überarbeitung baut auf den eingeführten Farb- und Formularregeln auf. Zuerst den gemeinsamen Seitenaufbau und die Navigation umstellen, anschließend die einzelnen Ansichten und den Login auf die durchgehende Arbeitsfläche migrieren. Der reguläre Frontend-Build liefert die Gestaltung gemeinsam mit der Anwendung aus.

Die weitere Überarbeitung ergänzt das zweite Theme sowie Navigation, Graph und Ergebnisbewertung auf Basis des bestehenden Dashboards.
