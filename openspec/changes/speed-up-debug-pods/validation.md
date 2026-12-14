# Laufzeit des Inventars

Median aus drei Abrufen je Variante mit jeweils frischem Client und leerem Berechtigungscache. Der lokale HTTP-Testserver beantwortet jeden Kubernetes-Aufruf nach 30 ms. Alle 25 Namespaces sind erlaubt und enthalten keine Jobs. Beide Versionen lieferten HTTP 200 mit leerer Liste und ohne Namespace-Fehler.

| Sitzung | Bisher | Parallel |
| --- | ---: | ---: |
| Lokal | 3034 ms | 599 ms |
| OpenShift mit 25 zusätzlichen Berechtigungsprüfungen | 6068 ms | 1432 ms |

Die Messung umfasst auch die Client-Drosselung. Bisher galten die Standardwerte von client-go, jetzt teilen sich Prüfungen und Lesezugriffe 30 Anfragen pro Sekunde mit bis zu acht gleichzeitig aktiven Arbeiten. Clusterlast, Pod-Abfragen für vorhandene Jobs und Browserzeiten sind hier nicht erfasst.

Zum Wiederholen im Projektstamm `KUBEKIT_DEBUG_BENCH=1 go test ./internal/app -run '^TestDebugInventoryLatency$' -count=1 -v` ausführen. Für den Ausgangswert dieselbe Testdatei mit der vorherigen Version von debugpods.go verwenden.
