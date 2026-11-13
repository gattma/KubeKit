# Policy-Graph: Cluster- und UI-Abnahme

Nur eigene isolierte Test-Namespaces verwenden. Die folgenden Schritte verändern deren Ressourcen. Das CNI muss für die reine Policy-Auswertung keine NetworkPolicies durchsetzen; für einen tatsächlichen Sperrtest hingegen schon.

## Installation und Fixtures

Nach Build des aktualisierten Images das Helm Chart in einem eigenen Tooling-Namespace installieren. Freigabeliste: zwei vorbereitete Test-Namespaces, beispielsweise `cm-topology-source` und `cm-topology-target`. Keine existierenden Anwendungs-Namespaces für die Fixtures verwenden.

```sh
kubectl -n cm-topology-source apply -f tests/target.yaml
kubectl -n cm-topology-target apply -f tests/target.yaml
kubectl label namespace cm-topology-source connection-master-topology-source=true
kubectl -n cm-topology-source rollout status deployment/cm-target
kubectl -n cm-topology-target rollout status deployment/cm-target
```

Nach Port-Forward im Browser `/#/policies` öffnen und mit dem Administrator-Zugang anmelden. Ohne Policies müssen beide Richtungen für TCP 8080 und TCP 443 erlaubt sein. Die Ansicht darf keine Test-Jobs starten.

```sh
kubectl -n cm-topology-target apply -f tests/topology-policies.yaml
```

Nach Aktualisierung:

- TCP 8080: Quelle → Ziel erlaubt; Die API-Begründungen enthalten `topology-default-deny` und `topology-allow-source` als additive Regeln. Umgekehrte Richtung erlaubt.
- TCP 443 oder UDP 8080: Quelle → Ziel blockiert, Gegenrichtung erlaubt.
- Label am Quell-Namespace entfernen und für TCP 8080 aktualisieren: Quelle → Ziel blockiert. Label anschließend wieder setzen.
- Einen weiteren Pod im Ziel mit Label `app=other` erstellen: TCP 8080 ist teilweise erlaubt, da die Freigabe nur `app=cm-target` selektiert. Die API liefert beide Pod-Paare.
- Ein Peer mit `ipBlock` statt Namespace-Selektor liefert unbekannt, solange keine andere Regel die Verbindung eindeutig erlaubt. Eine blockierende Gegenrichtung macht das Paar dennoch blockiert.
- In einem Namespace alle Pods entfernen: „Keine Pods“ statt einer pauschalen Freigabe.

API mit einem zuvor über `/api/auth/login` aufgebauten Sitzungscookie direkt prüfen (hier in `cookies.txt`; Origin-Header beim Login siehe README):

```sh
curl -b cookies.txt 'http://127.0.0.1:8080/api/network-policy-topology?protocol=TCP&port=8080'
```

Antwort: `observedAt`, `protocol`, `port`, `namespaces` mit Pod-Anzahlen/Fehlern und `connections` mit gerichteten Statuswerten, Zählern und Pod-Paaren. Jeder Eintrag erklärt `egress` und `ingress`. Ungültige Ports/Protokolle ergeben HTTP 400.

## Browserprüfung

- Navigation Verbindungstests ↔ NetworkPolicies und direkter Aufruf beider Hash-Routen.
- Standard ist „Ausgehend“: Quell-Namespace links, Ziele rechts, Pfeile von links nach rechts. Quelle per Select und Graph-Knoten ändern; Verbindung per Pfeil auswählen.
- Auf „Eingehend“ umschalten: der gewählte Namespace bleibt erhalten und wird zum Ziel rechts. Links erscheinen alle anderen konfigurierten Namespaces als Quellen; die Pfeile zeigen zum ausgewählten Ziel. Wechsel benötigt keinen weiteren API-Aufruf.
- Asymmetrische Verbindung prüfen: bei TCP 443 ist `cm-topology-source → cm-topology-target` blockiert, die Gegenrichtung erlaubt. In „Eingehend“ für `cm-topology-target` muss dieselbe blockierte Verbindung erscheinen; in „Eingehend“ für `cm-topology-source` die erlaubte Gegenrichtung.
- Beide Richtungen zeigen alle Statuswerte einschließlich teilweise erlaubt, unbekannt und keine Pods. Egress der tatsächlichen Quelle und Ingress des tatsächlichen Ziels bleiben maßgeblich; Port bezieht sich immer auf das tatsächliche Ziel.
- Namespace-Knoten per Klick, Enter und Leertaste auswählen: gewählte Richtung bleibt erhalten. Verbindungsauswahl wird bei Richtungs- und Namespace-Wechsel auf die erste Verbindung zurückgesetzt.
- Aktualisierung erhält Richtung und Namespace. Entfernten Namespace durch den ersten vorhandenen ersetzen. Null oder ein Namespace ergibt den bestehenden Leerzustand; Selbstverbindungen werden nicht angezeigt.
- Port-/Protokollwechsel wird erst nach Anwenden im Snapshot wirksam; Zeitstempel und Filter des Snapshots stimmen.
- Alle Statuswerte verwenden Farbe und Text, blockierte Verbindungen gestrichelte Linien.
- Richtungsumschalter und Namespace-/Verbindungsauswahl per Tastatur bedienen; Beschriftungen nennen die tatsächliche Richtung.
- Schmale Ansicht: Umschalter und Namespace-Auswahl bleiben bedienbar; Graph horizontal scrollbar, ohne Seitenüberlauf.
- Fehlende NetworkPolicy- oder Namespace-Leserechte: sichtbarer Fehler und unbekannte betroffene Verbindungen.
- Fehlgeschlagene Aktualisierung: bisheriger Snapshot mit ausdrücklichem Hinweis auf den alten Stand.

Auf einem Cluster mit durchsetzenden NetworkPolicies kann zusätzlich ein echter Verbindungstest für TCP 8080 beziehungsweise einen blockierten Port ausgeführt werden. Standard-kindnet unterstützt diesen Sperrtest nicht.

## Bereinigung

Fixtures aus beiden Namespaces entfernen und die ausschließlich hierfür angelegten Namespaces löschen. Das Test-Helm-Release vorher mit `helm uninstall` entfernen, damit auch dessen ClusterRole und ClusterRoleBinding bereinigt werden.
