# Design

## Context

`internal/app/topology.go` prüft die Namespace-Berechtigungen seriell, liest pro Namespace Labels, Pods und NetworkPolicies und wertet danach jedes gerichtete Namespace-Paar aus. Jeder Vergleich verarbeitet alle Pod-Paare und erzeugt deren Begründungen. `web/src/Topology.tsx` filtert erst im Browser auf den gewählten Namespace und sucht pro Gegenstelle erneut nach der passenden Kante.

Die API-Discovery im aktuell konfigurierten Cluster listete keine `isovalentegressgatewaypolicies`. Die Herstellerdokumentation ist zugangsbeschränkt. Die Umsetzung benötigt deshalb eine belegte CRD-Version als Testgrundlage für den Decoder.

## Goals / Non-Goals

- Die Wartezeit überwiegend durch weniger Cluster-Arbeit, weniger Policy-Auswertungen und eine kleinere Browser-Antwort senken.
- Die bisherigen Kubernetes-NetworkPolicy-Entscheidungen, inklusive der konservativen Behandlung von `ipBlock`, `hostNetwork` und Lesefehlern, erhalten.
- Den statischen Graphen um konfiguriertes Gateway-Routing erweitern. Beobachteter Traffic, Gateway-Gesundheit und weitere Cilium-Policy-Typen liegen außerhalb des Funktionsumfangs.

## Decisions

### Übersicht nur für den Fokus, Details bei Bedarf

Der vorhandene Vollabruf unter `GET /api/network-policy-topology` bleibt kompatibel. Die neue Variante `view=summary` nimmt zusätzlich zum bisherigen Protokoll und Port optional einen Fokus-Namespace und die Richtung entgegen. Ohne Fokus wählt der Server den ersten autorisierten Namespace in stabiler Reihenfolge, damit der Einstieg nur eine Graphanfrage braucht. Die Antwort enthält auswählbare Namespaces, Lesefehler und für die gewählte Richtung nur Status und Zähler der Fokus-Kanten. Beide Filterzustände verwenden dieselbe Übersicht.

Der Einzelabruf unter `GET /api/network-policy-topology/details` erhält Quelle, Ziel, Protokoll und Port. Er prüft beide Endpunkte erneut, bevor er deren Snapshots liest und Details berechnet. Unsichtbare oder verweigerte Endpunkte ergeben 404, nicht verifizierbare Basisberechtigungen das vorhandene 503-Verhalten. Übersicht und Details tragen ihren jeweiligen Erfassungszeitpunkt. Eine erneute Auswahl kann damit aktuellere Detaildaten liefern. Die getrennten Abrufe brauchen keinen gemeinsam genutzten Datencache und schützen bei geänderter Namespace-Sicht vor der Ausgabe alter Daten.

### Autorisierte Daten begrenzt laden und Policy-Auswertung wiederverwenden

Die neue Übersicht führt Zugriffsprüfungen und anschließende namespaced Lesevorgänge mit einem gemeinsamen Limit für parallele Arbeit und unter einem Gesamtzeitbudget aus. Das Backend nutzt die vorhandenen Review-Regeln und deren Cache. Ein Fehler bei einer erforderlichen Basisprüfung beendet die Anfrage ohne geschützte Teilergebnisse. Das client-go-Ratenlimit wird im Referenzbenchmark mitgemessen und bei Bedarf für diese Operationen gezielt angepasst.

Selektoren und zugehörige Richtung werden je Snapshot einmal vorbereitet. Der Evaluator zählt Ergebnisse für Pod-Gruppen mit identischen entscheidungsrelevanten Merkmalen, einschließlich Labels, `hostNetwork` und zum Protokoll passenden benannten Ports. Gruppengewichte ergeben dieselben Paarzahlen wie die Einzelauswertung. Gemeinsame Bewertungslogik für Übersicht und Details hält Status und Begründungen über beide Pfade konsistent. Bestands- und Differenztests sichern die Regeln ab.

### Sichtbare Kanten treiben das Layout

Das Frontend bestimmt Gegenstellen, SVG-Höhe, Legende und auswählbare Details aus den tatsächlich sichtbaren Kanten. Der zusätzliche Statusfilter bleibt im Browser und benötigt keine Anfrage. Die Auswahl einer ausgeblendeten Kante wird aufgehoben. Fokus, Richtung sowie Protokoll und Port lösen bei Anwendung eine neue Übersicht aus. Überholte Übersichts-, Detail- und Gateway-Anfragen werden abgebrochen. Wechsel der Kante, des Filters oder der Route dürfen keine veralteten Details einblenden.

### Gateway-Routen optional laden und als Routing darstellen

Der ausgehende Graph lädt die Gateway-Ergänzung für seinen autorisierten Fokus über einen eigenen Abruf. Ein langsamer oder fehlender Gateway-API-Server liegt dadurch außerhalb des kritischen Pfads der Basisansicht. Discovery ermittelt die am Cluster angebotene Ressource nach Kind und Plural. Ein Decoder akzeptiert nur anhand eines realen oder veröffentlichten CRD-Schemas belegte Gruppe und Version. Das Testmanifest hält die belegten Quellselektoren, Zielnetze, Ausnahmen und Gateway-Angaben fest. Andere Versionen und nicht auswertbare Felder führen zu einem sichtbaren Hinweis statt einer geratenen Route.

Für die clusterweite Ressource erhält der ServiceAccount bei explizit eingerichteter Helm-Berechtigung ausschließlich `list` auf die belegte Ressource. Alternativ kann der Clusterbetreiber die Berechtigung separat vergeben. Das Backend erkennt die Funktion bei verfügbarer API und passenden Rechten. Bei OpenShift kommt vor dem Listen ein clusterweiter SubjectAccessReview für den Benutzer hinzu. Gateway-Daten werden auf den autorisierten Quell-Namespace projiziert. Rohe Policy-Objekte, Selektoren und Treffer aus anderen Namespaces gehen nicht an den Browser.

Die Auswertung verbindet nachgewiesene Quelltreffer mit den konfigurierten Zielbereichen und Gateway-Angaben. Sie beachtet Ausnahmen und lässt Überschneidungen ohne belegbare Vorrangregel als mehrdeutig erkennbar. Der Graph zeigt eigenständige Routing-Kanten und Ziele mit eigener Legende, auch wenn nur ein Namespace autorisiert ist. Ein Gateway-Routing-Treffer ändert keinen Kubernetes-NetworkPolicy-Status.

## Risks / Trade-offs

- Beim Einzelabruf können sich Clusterzustand oder Berechtigungen geändert haben. Der Detailzeitpunkt und die erneute Autorisierung machen diese Grenze nachvollziehbar.
- Gateway-Schemata können sich zwischen Versionen ändern. Versionierte Testdaten und ein expliziter Verfügbarkeitsstatus halten den Basisgraphen auch bei inkompatibler oder fehlender Erweiterung verwendbar.
- Selektorgruppen reduzieren Berechnungen vor allem bei replizierten Workloads. Der Referenztest und ein Test mit unterschiedlichen Pod-Labels prüfen Laufzeit und Ergebnisgleichheit für beide Datenformen.

## Migration Plan

Frontend und Backend werden gemeinsam ausgeliefert. Für die Gateway-Ergänzung dokumentiert das Helm-Chart das gezielte Leserecht, die unterstützte API-Version und die zusätzliche OpenShift-Prüfung. Die bisherige API und das Datenmodell im Cluster ermöglichen ein Rollback auf das vorherige Image.
