# kubekit-ui-design Specification

## Purpose
TBD - created by archiving change modernize-kubekit-ui. Update Purpose after archive.

## Requirements

### Requirement: Einheitliche Ausrichtung von Formularzeilen

KubeKit SHALL die Labels von Feldern in derselben Formularzeile an einer gemeinsamen Oberkante ausrichten. Textfelder, Dropdowns und Standardbuttons in dieser Zeile SHALL dieselbe sichtbare Höhe sowie bündige Ober- und Unterkanten haben. Das SHALL auch für mehrzeilige Feldlabels gelten. Inline-Labels von Checkboxen und Radios SHALL vertikal mit ihrem Steuerelement zentriert sein.

#### Scenario: Formularaktion neben einem Dropdown

- **WHEN** der Namespace-Filter und „Liste aktualisieren“ in SealedSecrets nebeneinander dargestellt werden
- **THEN** haben Dropdown und Button dieselbe sichtbare Höhe und bündige Ober- und Unterkanten

#### Scenario: Mehrzeiliges Label neben einem weiteren Feld

- **WHEN** eines von zwei Feldlabels in derselben Formularzeile umbricht
- **THEN** beginnen beide Labels auf derselben Höhe und die zugehörigen Steuerelemente bleiben bündig

#### Scenario: Meldung zu einer Eingabe oder Aktion

- **WHEN** zu einer Eingabe oder Aktion ein Hilfe-, Fehler- oder Statustext erscheint
- **THEN** steht die Meldung unter dem zugehörigen Steuerelement oder der zugehörigen Zeile und die Steuerelemente derselben Zeile bleiben bündig

### Requirement: Formularlayout bei wenig Platz

KubeKit SHALL bei geringer Inhaltsbreite oder vergrößertem Text Formularfelder samt ihren Labels und zugehörigen Meldungen in vollständigen Gruppen umbrechen. Formularaktionen SHALL ohne horizontales Scrollen der Seite erreichbar bleiben. Die Fokusreihenfolge SHALL der Bedienreihenfolge entsprechen.

#### Scenario: Schmale Ansicht

- **WHEN** eine Formularzeile bei 320 CSS-Pixeln Viewportbreite dargestellt wird und ihre Elemente nebeneinander keinen Platz haben
- **THEN** erscheinen Label, Eingabe und zugehörige Meldung zusammen und die Formularaktionen bleiben ohne horizontales Scrollen der Seite erreichbar

#### Scenario: Bedienung mit vergrößertem Text

- **WHEN** die Textgröße auf 200 Prozent erhöht wird
- **THEN** bleiben Labels, Eingaben und Buttons lesbar und in ihrer Bedienreihenfolge per Tastatur erreichbar

### Requirement: Gemeinsame Farbgestaltung mit Petrol

KubeKit SHALL in Login, Navigation, Verbindungstests, NetworkPolicies, SealedSecrets und Debug-Pods eine helle und eine dunkle Palette mit passenden neutralen Flächen und Textfarben verwenden. Petrol SHALL in beiden Themes Hauptaktionen, aktive Navigation und Fokus kennzeichnen.

#### Scenario: Wechsel zwischen Ansichten

- **WHEN** eine Person zwischen den Hauptansichten wechselt
- **THEN** sind die aktuelle Navigation und vorhandene Hauptaktionen durch dieselben Petrol-Farbrollen erkennbar

#### Scenario: Tastaturfokus in App und Arbeitsbereichen

- **WHEN** eine Person mit der Tastatur ein Formularfeld, einen Button, den YAML-Editor oder das Terminal fokussiert
- **THEN** ist der Fokus auf dem jeweiligen Hintergrund sichtbar

### Requirement: Erkennbare Statusanzeigen

Status SHALL zusätzlich durch Text, ein aussagekräftiges Symbol oder ein unterscheidbares Linienmuster erkennbar sein.

#### Scenario: Status im Topologiegraph oder in einem Ergebnis

- **WHEN** die App unterschiedliche fachliche Zustände im Topologiegraph oder in Ergebnissen anzeigt
- **THEN** lassen sich die Zustände auch anhand von Text, Symbolen oder Linienmustern unterscheiden

### Requirement: Mindestkontrast für Text und Steuerelemente

Normaler Text SHALL mindestens 4,5:1 Kontrast zum Hintergrund haben. Großer Text sowie visuelle Merkmale zur Erkennung aktiver Steuerelemente und ihrer Zustände SHALL mindestens 3:1 Kontrast zur angrenzenden Farbe haben.

#### Scenario: Kontrast der verwendeten Farbpaare

- **WHEN** eine Ansicht in einem der beiden Themes Text oder visuelle Merkmale zur Erkennung aktiver Steuerelemente und ihrer Zustände darstellt
- **THEN** erreicht normaler Text mindestens 4,5:1 zum Hintergrund und großer Text sowie diese visuellen Merkmale erreichen mindestens 3:1 zur angrenzenden Farbe

### Requirement: Gemeinsame Dashboard-Navigation

KubeKit SHALL auf breiten Ansichten Logo und Hauptnavigation links sowie Seitentitel und Kontoaktionen über dem Arbeitsbereich anzeigen. Die vier Hauptansichten SHALL über ihre bestehenden Routen erreichbar bleiben. Die Hauptnavigation SHALL die aktive Route mit einem Petrol-Strich, einer dezenten Petrol-Tönung und `aria-current="page"` kennzeichnen.

#### Scenario: Hauptansicht direkt öffnen

- **WHEN** eine Person auf einer breiten Ansicht eine der bestehenden Routen direkt öffnet
- **THEN** sind der passende Seitentitel und die Kontoaktionen sichtbar und der entsprechende Link ist in der linken Navigation sichtbar und programmatisch als aktuell markiert

### Requirement: Aufklappbare Navigation bei wenig Platz

KubeKit SHALL bei wenig Platz dieselben Routen über einen beschrifteten Menübutton in der Kopfzeile anbieten. Bei Auswahl einer Route SHALL das Menü schließen und der Fokus auf den neuen Seitentitel wechseln. Navigation und Kontoaktionen SHALL ohne horizontales Scrollen der Seite erreichbar sein.

#### Scenario: Route mit der Tastatur bei geringer Breite wechseln

- **WHEN** eine Person bei 320 CSS-Pixeln Viewportbreite das Menü mit der Tastatur öffnet und eine andere Hauptansicht auswählt
- **THEN** öffnet sich die gewählte Ansicht, das Menü schließt und der Fokus steht auf dem neuen Seitentitel

#### Scenario: Navigation mit vergrößertem Text

- **WHEN** die Textgröße auf 200 Prozent erhöht wird
- **THEN** bleiben Routenbeschriftungen und Kontoaktionen lesbar und per Tastatur ohne horizontales Scrollen der Seite erreichbar

### Requirement: Durchgehende Arbeitsfläche ohne weiße Außenkacheln

KubeKit SHALL Hauptansichten und Login auf einer durchgehenden Arbeitsfläche im aktuellen Theme darstellen. Überschriften, Abstände und feine Trennlinien SHALL die Abschnitte gliedern. Eingaben, Auswahlzustände, Statusmeldungen, YAML-Editor und Terminal SHALL visuell erkennbare funktionale Flächen behalten.

#### Scenario: Hauptansicht und Login betrachten

- **WHEN** eine Person eine Hauptansicht oder den Login öffnet
- **THEN** erscheinen Filter, Formulare und Arbeitsbereiche ohne weiße Außenkacheln mit geschlossenem Rahmen und Schatten

### Requirement: Einklappbare Desktop-Navigation mit Icons

KubeKit SHALL die linke Desktop-Navigation per Tastatur und Maus zwischen Icons mit Beschriftungen und einer schmalen Icon-Leiste umschaltbar machen. In der Icon-Leiste SHALL jeder Link einen zugänglichen Namen haben und seine Beschriftung bei Hover und Tastaturfokus zeigen. Die aktive Route SHALL sichtbar markiert bleiben.

#### Scenario: Desktop-Navigation einklappen und Route wechseln

- **WHEN** eine Person die Navigation einklappt und mit der Tastatur zu einem Routen-Icon wechselt
- **THEN** sieht sie die Beschriftung des fokussierten Links, kann ihn öffnen und erkennt die neue aktive Route an der Petrol-Markierung
- **AND** beim Ausklappen erscheinen die Beschriftungen wieder neben den Icons

### Requirement: Kompakter und bedienbarer Kommunikationsgraph

KubeKit SHALL den Kommunikationsgraphen mit kompakten Knoten, feinen Verbindungslinien und kleinen Pfeilspitzen darstellen. Petrol SHALL den gewählten Namespace hervorheben. Die Trefferfläche einer Verbindung SHALL breiter als ihre sichtbare Linie sein. Statusbeschriftungen, Linienmuster sowie Auswahl und Fokus SHALL in beiden Themes sichtbar bleiben.

#### Scenario: Verbindung in beiden Themes auswählen

- **WHEN** eine Person in Hell oder Dunkel eine Verbindung mit Maus oder Tastatur auswählt
- **THEN** sind Richtung und Status der Verbindung erkennbar, die Auswahl ist sichtbar und die Verbindungsdetails passen zur ausgewählten Verbindung

### Requirement: HTTP-Status bestimmt das angezeigte Testergebnis

KubeKit SHALL beendete Tests im Detail und Verlauf bei HTTP 2xx als „Erfolgreich“, bei 3xx als „Weiterleitung“ und bei 4xx oder 5xx als „Fehlgeschlagen“ anzeigen. Ohne abschließenden HTTP-Code SHALL die bestehende Bewertung anhand der Ausführung gelten. Wartende und laufende Tests SHALL ihren Fortschritt anzeigen. Technische Diagnosedaten SHALL sichtbar bleiben.

#### Scenario: HTTP-Erfolg bei fehlgeschlagener Ausführung

- **WHEN** ein beendeter Test HTTP 200 und einen fehlgeschlagenen Jobzustand oder einen curl-Exitcode ungleich null meldet
- **THEN** steht im Detail und Verlauf „Erfolgreich“ und die vorhandene technische Diagnose bleibt im Detail sichtbar

#### Scenario: HTTP-Weiterleitung oder HTTP-Fehler

- **WHEN** ein beendeter Test HTTP 302, 404 oder 500 meldet
- **THEN** steht bei 302 „Weiterleitung“ und bei 404 oder 500 „Fehlgeschlagen“, unabhängig vom gemeldeten Ausführungsstatus

#### Scenario: Keine abschließende HTTP-Antwort

- **WHEN** ein Test noch läuft oder ein beendeter Test keinen gültigen abschließenden HTTP-Code meldet
- **THEN** zeigt KubeKit den laufenden Zustand oder das bisherige Ausführungsergebnis an. Eine vorhandene 1xx-Antwort bleibt als informative HTTP-Antwort erkennbar.

### Requirement: Umschaltbare und gespeicherte Theme-Wahl

KubeKit SHALL im Login und in der App unten links am sichtbaren Seitenrand einen per Tastatur bedienbaren Icon-Button für den Theme-Wechsel anbieten. Das Icon und der zugängliche Name SHALL das Theme anzeigen, zu dem der Button wechselt. Ohne gespeicherte Wahl SHALL die Systemeinstellung gelten. Eine manuelle Wahl SHALL im Browser gespeichert und sofort auf alle geöffneten Bereiche der aktuellen Ansicht angewendet werden.

#### Scenario: Theme wechseln und Seite neu laden

- **WHEN** eine Person das Theme umschaltet und die Seite anschließend neu lädt
- **THEN** wechselt die Darstellung sofort und das gewählte Theme bleibt nach dem Neuladen und beim Wechsel zwischen Login und App erhalten

#### Scenario: Erster Besuch mit dunkler Systemeinstellung

- **WHEN** KubeKit ohne gespeicherte Theme-Wahl bei dunkler Systemeinstellung geöffnet wird
- **THEN** erscheint die App im dunklen Theme
