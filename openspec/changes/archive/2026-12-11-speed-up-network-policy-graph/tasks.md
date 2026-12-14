# Tasks

## 1. Topologie-Übersicht und Verbindungsdetails

- [x] 1.1 Vorbereitete Policy-Selektoren und gewichtete Pod-Gruppen für die Fokus-Übersicht implementieren. Differenztests mit Einzelpaaren prüfen alle Statuswerte, Paarzahlen, benannte Ports, Portbereiche, Richtungen und konservative Entscheidungen bei `ipBlock`, `hostNetwork` und Lesefehlern.
- [x] 1.2 Die kompakte API-Variante ergänzen und Namespace-Reviews sowie Datenabrufe begrenzt parallel und abbrechbar ausführen. Handler-Tests prüfen Standardfokus, Richtungs- und Portparameter, fehlende Pod-Paar-Details, Berechtigungsfehler ohne Datenabfluss, Lastgrenzen bei überlappenden Anfragen und das bestehende Vollformat.
- [x] 1.3 Den Einzelabruf für eine gerichtete Kante ergänzen. Handler-Tests prüfen die vollständige Begründung, 404 für unzugängliche Endpunkte, 503 bei nicht verifizierbaren Basisrechten und einen Berechtigungsentzug zwischen Übersicht und Detailabruf nach Ablauf des Review-Caches.

## 2. NetworkPolicies-Ansicht

- [x] 2.1 Den Graphen auf den kompakten Abruf umstellen und die Verbindungsdetails erst bei Auswahl laden. Im Browser prüfen, dass Fokus- und Richtungswechsel sowie verzögerte oder fehlschlagende Detailantworten zu keinem veralteten Inhalt führen.
- [x] 2.2 Den Standardfilter und den Schalter für weitere Verbindungen umsetzen. Im Browser beide Richtungen mit allen Statuswerten, Tastaturbedienung in beiden Themes, die Rücknahme ausgeblendeter Detailauswahl und einen Leerzustand mit weiterhin auswählbaren Namespaces prüfen. Das Netzwerkprotokoll bestätigt, dass der Schalter ohne erneute Graphanfrage funktioniert.

## 3. Isovalent-Egress-Gateway-Policies

- [x] 3.1 Aus einer Installation mit der CRD oder aus einem veröffentlichten Herstellerschema Gruppe, Version, Scope und unterstützte Felder belegen. Daraus versionierte, bereinigte Testdaten für Quellselektoren, Zielnetze, Ausnahmen, Gateway-Konfiguration und Überschneidungen erstellen. Der Fixture-Nachweis enthält die Quelle und die belegte Version.
- [x] 3.2 Discovery, Decoder, Gateway-Auswertung und den autorisierten Abruf ergänzen. Tests prüfen fehlende und inkompatible APIs, fehlende ServiceAccount-Rechte, positive und negative OpenShift-Reviews, mehrdeutige Routen, passende und unpassende Quell-Pods, Zielausnahmen und die Projektion ohne Informationen zu versteckten Namespaces.
- [x] 3.3 Die optionalen Helm-Leserechte und die OpenShift-Voraussetzungen dokumentieren. `helm template` bestätigt, dass die optionale ClusterRole ausschließlich `list` auf die belegte Gateway-Ressource vergibt und bei deaktivierter Konfiguration fehlt.
- [x] 3.4 Gateway-Routen im ausgehenden Graphen mit eigener Beschriftung und Detailauswahl darstellen. Im Browser prüfen, dass bei blockierter Namespace-Verbindung, langsamer Gateway-Antwort, fehlender CRD und nur einem sichtbaren Namespace der erlaubte Basisgraph und die Routing-Informationen den jeweiligen Zustand korrekt zeigen.

## 4. Integrierte Prüfung

- [x] 4.1 Die bisherige und die neue Ansicht jeweils mindestens fünfmal mit 25 freigegebenen Namespaces, je 20 Pods und drei NetworkPolicies, gemischten Kantenstatuswerten und 30 ms simulierter Antwortzeit pro Kubernetes-Aufruf messen. Mediane ab Navigation bis zum bedienbaren Fokusgraphen für lokale Sitzungen und OpenShift mit frischem Berechtigungscache getrennt dokumentieren. Mindestens 50 Prozent kürzere Ladezeit in beiden Fällen nachweisen und bei einer gezielten Anpassung des Client-Limits die Lastgrenzen erneut prüfen. `go test -race ./...` und den Web-Build ausführen.

## Messergebnis

Chrome lud beide Versionen abwechselnd jeweils fünfmal mit 25 Namespaces, 20 Pods und drei NetworkPolicies je Namespace. Derselbe simulierte Kubernetes-Server fügte jedem Aufruf 30 ms Latenz hinzu. Die OpenShift-Läufe starteten mit einem leeren Berechtigungscache. Die bisherige Ansicht wurde mit dem bisherigen Backend und allen 24 Fokus-Kanten gemessen. Die neue Standardansicht zeigte in denselben Daten die neun erlaubten Fokus-Kanten. Die Isovalent-Ergänzung war im Referenzaufbau nicht verfügbar.

| Sitzung | Bisheriger Median | Neuer Median | Kürzere Ladezeit |
| --- | ---: | ---: | ---: |
| Lokal | 9,069 s | 1,772 s | 80,5 % |
| OpenShift mit leerem Berechtigungscache | 17,081 s | 3,028 s | 82,3 % |

Die neue Übersicht teilt sich pro Backend-Instanz ein Budget von 40 Kubernetes-Aufrufen pro Sekunde mit einem Burst von acht. Höchstens acht Namespace-Aufgaben laufen gleichzeitig. Der Überlappungs- und Abbruchtest hat diese Parallelitätsgrenze bestätigt.
