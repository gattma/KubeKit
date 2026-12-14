# network-policy-topology Specification

## Purpose

Der Kommunikationsgraph zeigt die NetworkPolicy-Entscheidungen für einen ausgewählten Namespace und macht passende Egress-Gateway-Routen sichtbar.

## Requirements

### Requirement: Schneller Aufbau des Kommunikationsgraphen

KubeKit SHALL zuerst eine Übersicht für den ausgewählten Namespace und die Richtung liefern. Pod-Paar-Begründungen SHALL erst nach Auswahl der betreffenden Verbindung geladen werden. Die bestehende Topologie-API für vollständige Auswertungen SHALL kompatibel bleiben.

#### Scenario: Ladezeit bei vielen Namespaces

- **WHEN** die Ansicht mit 25 freigegebenen Namespaces, je 20 Pods und drei NetworkPolicies sowie 30 ms simulierter Antwortzeit pro Kubernetes-Aufruf geöffnet wird
- **THEN** ist die mediane Zeit bis zum bedienbaren Graphen mit vollständiger Übersicht des gewählten Namespace höchstens halb so lang wie bisher, jeweils für lokale Sitzungen und OpenShift-Sitzungen mit leerem Berechtigungscache

#### Scenario: Verbindung auswählen

- **WHEN** eine Person nach dem Aufbau des Graphen eine Kante auswählt
- **THEN** zeigt KubeKit die zugehörigen Pod-Paare mit Egress- und Ingress-Begründungen und verwirft verspätete Detailantworten für zuvor ausgewählte Kanten

#### Scenario: Bisherige API verwenden

- **WHEN** ein bestehender Client die Topologie-API ohne Auswahl des neuen Übersichtsformats aufruft
- **THEN** erhält er das bisherige Antwortformat mit Namespace-Verbindungen und Pod-Paar-Details

### Requirement: Nur erlaubte Namespace-Verbindungen im Standardgraphen

KubeKit SHALL beim Öffnen ausschließlich vollständig erlaubte Namespace-Verbindungen und deren Gegenstellen anzeigen. Ein per Tastatur bedienbarer Schalter SHALL weitere Statuswerte ein- und ausblenden. Die Namespace-Auswahl SHALL auch Namespaces ohne sichtbare Verbindung anbieten.

#### Scenario: Gemischte Statuswerte

- **WHEN** die gewählte Richtung erlaubte, teilweise erlaubte, blockierte, unbekannte und leere Verbindungen enthält und der Schalter ausgeschaltet ist
- **THEN** sind nur die vollständig erlaubten Namespace-Kanten und ihre Gegenstellen sichtbar

#### Scenario: Weitere Verbindungen einblenden

- **WHEN** eine Person den Schalter für weitere Verbindungen aktiviert und wieder ausschaltet
- **THEN** erscheinen die zusätzlichen Statuswerte und verschwinden beim Ausschalten mitsamt ihren nur darüber sichtbaren Gegenstellen und Details

#### Scenario: Keine erlaubte Verbindung

- **WHEN** der ausgewählte Namespace in der gewählten Richtung keine vollständig erlaubte Verbindung hat
- **THEN** zeigt die Ansicht einen passenden Leerzustand und erlaubt weiterhin den Namespace-Wechsel und das Einblenden weiterer Verbindungen

### Requirement: Isovalent-Egress-Gateway-Routen im Graphen

KubeKit SHALL verfügbare und lesbare `IsovalentEgressGatewayPolicy`-Ressourcen auswerten. Der ausgehende Graph SHALL die für Pods des gewählten Namespace passenden Routen mit Zielnetzen, Ausnahmen und verfügbaren konfigurierten Gateway-Angaben anzeigen. Routing-Kanten SHALL von Kubernetes-NetworkPolicy-Freigaben unterscheidbar sein.

#### Scenario: Passende und unpassende Quellen

- **WHEN** die Policy Quell-Pods selektiert und Zielnetze mit Ausnahmen definiert
- **THEN** zeigt der ausgehende Graph die Route nur für einen Namespace mit passenden Pods und macht die Zielnetze und ausgenommenen Bereiche erkennbar

#### Scenario: Gateway-Routing neben einer Netzwerkentscheidung

- **WHEN** für den gewählten Namespace eine passende Gateway-Route und eine blockierte Kubernetes-NetworkPolicy-Verbindung vorliegen
- **THEN** erscheint die Route als Routing-Information und die blockierte Namespace-Verbindung bleibt blockiert und in der Standardansicht ausgeblendet

#### Scenario: Cluster ohne Isovalent-Ressource

- **WHEN** die Kubernetes-API keine `IsovalentEgressGatewayPolicy` anbietet
- **THEN** bleibt der Kubernetes-NetworkPolicy-Graph ohne Gateway-Anteil verfügbar

#### Scenario: Gateway-Daten unvollständig

- **WHEN** eine angebotene Gateway-API nicht gelesen werden kann oder die bereitgestellten Daten keine eindeutige Auswertung zulassen
- **THEN** bleibt der Kubernetes-NetworkPolicy-Graph bedienbar und die Ansicht kennzeichnet die betroffenen Gateway-Angaben als nicht verfügbar oder nicht eindeutig
