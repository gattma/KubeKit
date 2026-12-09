# Tasks

## 1. Kompaktes Inventar im Backend

- [x] 1.1 Die kompakte Antwortvariante und namespaced Metadaten-Listen einschließlich HTTP-406-Fallback umsetzen. Handler-Tests prüfen Name und Namespace als einzige Felder pro Eintrag, deaktivierte Funktion, Sortierung, Teilfehler und die kompatible Vollantwort ohne Parameter.
- [x] 1.2 Reviews und Listen für die kompakte Variante mit begrenzter, abbrechbarer Parallelität und gemeinsamem Anfragebudget ausführen. Tests belegen gleichzeitige Arbeit über mehrere Namespaces, die Obergrenze bei überlappenden Anfragen, Abbruch und Deadline. Autorisierungstests prüfen lokale Sitzungen ohne Reviews, verweigerte und unsichtbare Namespaces ohne Lesezugriffe, Cache-Ablauf sowie bereinigte 503 ohne Teilergebnisse bei fehlgeschlagenen oder ausstehenden Reviews.

## 2. Einzelabruf im Backend

- [x] 2.1 Den Abruf per Namespace und Name mit vorhandener Namespace- und Listenberechtigungsprüfung ergänzen. Handler-Tests prüfen das vollständige Manifest bei erlaubtem Zugriff, 404 bei fehlender Sicht, verweigerter Berechtigung oder gelöschter Ressource, 503 bei Prüfausfall und die bestehenden Grenzen für Zertifikate und Controller-Schlüssel.

## 3. SealedSecrets-Ansicht

- [x] 3.1 Die Ansicht auf die kompakte Inventarantwort umstellen und Listeneinträge auf Name und Namespace verdichten. Im Browser Filter, Aktualisierung, Teilfehler, Darstellung bei geringer Breite und Bedienung per Tastatur prüfen. Im Netzwerkprotokoll prüfen, dass vor Auswahl keine Manifestanfrage erfolgt.
- [x] 3.2 Den Einzelabruf mit Lade- und Fehlerzustand an die Auswahl binden und bei Auswahl-, Filter- oder Routenwechsel sowie Aktualisierung abbrechen. Im Browser mit absichtlich verzögerter und fehlschlagender Detailantwort prüfen, dass die Liste bedienbar bleibt und nur das ausgewählte Manifest angezeigt wird. Den YAML- und Exportablauf prüfen und `npm run test:crypto` sowie `npm run build` in `web/` ausführen.

## 4. Ladezeit im Referenzaufbau

- [x] 4.1 Die bisherige und die neue Ansicht mit je 50 Namespaces, zehn SealedSecrets pro Namespace und 50 ms simulierter Laufzeit pro Kubernetes-Aufruf vergleichen. Je mindestens fünf Läufe mit gleicher Umgebung und frischem Cache pro Lauf durchführen. Für lokale und OpenShift-Sitzungen separat den Median von der Navigation bis zur vollständig befüllten, auswählbaren Liste dokumentieren und mindestens 50 Prozent Verkürzung nachweisen. Falls das Client-Ratenlimit die Verbesserung begrenzt, das gemeinsame Budget gezielt für Inventar und zugehörige Reviews abstimmen und Lastgrenzen sowie Laufzeit erneut prüfen.

## Messergebnis

Chrome lud die bisherige und die neue Ansicht abwechselnd jeweils fünfmal gegen denselben simulierten Kubernetes-Server. Pro Lauf wurden 500 auswählbare Einträge erwartet. Der Server wartete 50 ms pro Kubernetes-Aufruf. Für jeden Lauf wurden die Kubernetes-Clients und der Berechtigungscache neu erstellt. Die OpenShift-Sitzungen hatten Zugriff auf alle 50 Namespaces.

| Sitzung | Bisheriger Median | Neuer Median | Verkürzung |
| --- | ---: | ---: | ---: |
| Lokal | 8,414 s | 1,823 s | 78,3 % |
| OpenShift mit kaltem Berechtigungscache | 16,463 s | 3,486 s | 78,8 % |

Die kompakte Inventarabfrage nutzt ein gemeinsames Budget von 30 Kubernetes-Aufrufen pro Sekunde mit einem Burst von acht und höchstens acht gleichzeitig bearbeiteten Namespaces pro Backend-Instanz.
