# Proposal

## Why

Die NetworkPolicies-Ansicht lädt und berechnet derzeit die Pod-Details sämtlicher Namespace-Verbindungen, obwohl der Graph jeweils nur einen ausgewählten Namespace zeigt. Bei vielen Namespaces dauert der Aufbau lange, und die Darstellung aller Verbindungszustände erschwert es, erlaubte Pfade zu finden.

## What Changes

- Den Graphen schneller mit einer kompakten Übersicht für den ausgewählten Namespace aufbauen und die Pod-Paar-Details bei Auswahl einer Verbindung laden.
- Standardmäßig nur vollständig erlaubte Namespace-Verbindungen mit ihren Gegenstellen zeigen. Ein Schalter blendet teilweise erlaubte, blockierte, unbekannte und leere Verbindungen ein.
- Verfügbare und lesbare `isovalentegressgatewaypolicies` auswerten. Passende ausgehende Gateway-Routen mit Zielnetzen und konfigurierten Gateway-Informationen im Graphen anzeigen.
- Optionale Gateway-Daten als Routing-Information kennzeichnen. Der bisherige Kubernetes-NetworkPolicy-Status bleibt fachlich eigenständig.

## Capabilities

### New Capabilities

- `network-policy-topology` — Aufbau und Filterung des Kommunikationsgraphen, Verbindungsdetails und Auswertung von Egress-Gateway-Routen.

### Modified Capabilities

- `user-namespace-access` — Scope der Autorisierung für die optionalen Gateway-Daten und Namespace-Grenzen für daraus abgeleitete Graphdaten.

## Impact

- Go-Topologie-API, Policy-Auswertung, Kubernetes-Discovery und Helm-RBAC für optionale Leserechte.
- NetworkPolicies-Ansicht mit Statusfilter, nachgeladenen Details und ausgehenden Gateway-Routen.
- Die bestehende Topologie-API bleibt kompatibel. Cluster ohne Isovalent-CRD zeigen weiterhin den Kubernetes-NetworkPolicy-Graphen.
