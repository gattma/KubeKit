# Abnahme im Zielcluster

Diese Schritte verändern den Cluster und werden bewusst manuell in dafür vorgesehenen Test-Namespaces ausgeführt. Installation und Port-Forward siehe README. Die Freigabeliste muss `cm-source` und `cm-target` enthalten. Beide Namespaces vorher anlegen.

## Test-Service

```sh
kubectl -n cm-target apply -f tests/target.yaml
kubectl -n cm-target rollout status deployment/cm-target --timeout=120s
```

Zunächst mit dem konfigurierten Administrator-Zugang anmelden. Im UI `cm-source` als Quelle wählen. Ziel: `http://cm-target.cm-target.svc.cluster.local:8080/`. Erwartet: grünes Gesamtergebnis „Erfolgreich“, grünes HTTP-200-Badge, curl-Exitcode 0, Ziel-IP und Zeitpunkte. Die Serviceauswahl muss dieselbe Zieladresse erzeugen. Bei abweichender Cluster-DNS-Domain die Adresse anpassen.

## Testszenarien

| Test | Eingabe/Aktion | Erwartung |
| --- | --- | --- |
| Externes HTTPS | `https://example.org/` | HTTP-Antwort bei freigegebenem Internetzugriff, TLS-Zeit > 0 |
| HTTP-Fehler | Service-URL mit `/missing` | HTTP 404 und Gesamtergebnis rot als „HTTP-Fehler“, Exitcode 0, Gegenstelle erreicht |
| DNS-Fehler | `http://does-not-exist.invalid/` | curl 6, fehlgeschlagen |
| Verbindung verweigert | Service-URL mit Port 8081 | Fehler oder Timeout; bei bekannter aktiv abweisender Gegenstelle curl 7 |
| TLS-Fehler | `https://expired.badssl.com/` | curl 60 bei freiem Egress ohne TLS-Interception; mit deaktivierter Prüfung erreichbar |
| HEAD | Service-URL mit Methode HEAD | HTTP 200, Header ohne Response-Body |
| Redirect | Ziel mit HTTP 301/302 | Originalstatus und Gesamtergebnis gelb als „Weiterleitung“, keine zweite Anfrage |
| Nicht freigegeben | POST mit anderem Namespace | HTTP 400, kein Job |
| Fehlende RBAC-Rechte | RoleBinding in isoliertem Test-Namespace entfernen, Test starten | fehlgeschlagen, Forbidden sichtbar; Binding danach per Helm wiederherstellen |
| Image-Pull-Fehler | temporär `curlImage=invalid.invalid/curl:missing` konfigurieren | Waiting-Grund sichtbar, endlicher Timeout, Job bereinigt; Image wiederherstellen |
| Parallelität | fünf durch NetworkPolicy blockierte Tests starten, sofort sechsten starten | HTTP 429 für den sechsten Test |
| Bereinigung | abgeschlossenen Test beobachten | Ergebnis bleibt, Job und Pod verschwinden |
| Neustart | Backend während eines Tests neu starten | Verlauf leer, alter Job durch Deadline/TTL bereinigt |
| OpenShift | reguläre restricted/restricted-v2 SCC verwenden | Backend und curl starten ohne zusätzliche SCC-Freigabe |

Die externen Ziele sind Hilfsmittel; in abgeschotteten Clustern eigene kontrollierte HTTPS-Testendpunkte mit passendem Zertifikat bereitstellen.

## Ergebnisdarstellung im Browser

- 2xx grün als „Erfolgreich“, 3xx gelb als „Weiterleitung“, 4xx/5xx rot als „HTTP-Fehler“; Statusnummer und Erklärung stehen zusammen im Badge.
- DNS-, TLS-, Timeout- und Job-Fehler ergeben ein rotes Gesamtergebnis „Fehlgeschlagen“. Ohne gültigen HTTP-Code erscheint „Keine HTTP-Antwort“ statt `0` oder `000`.
- Ein Ausführungsfehler nach empfangenen HTTP-200-Headern bleibt im Gesamtergebnis rot; das HTTP-Badge beschreibt weiterhin die empfangene Antwort.
- Abgeschlossene Tests ohne auswertbaren HTTP-Status erscheinen neutral als „Ergebnis unklar“. Wartende und laufende Tests bleiben als „Wartet“ beziehungsweise „Läuft“ gekennzeichnet.
- Zwischen Ergebnissen wechseln und auf schmalem Bildschirm prüfen: Status, Erklärung, Exitcode, Ziel-IP und Diagnoseausgabe bleiben lesbar; kein horizontaler Seitenüberlauf. Die API-Zustände bleiben unverändert.

## NetworkPolicy: blockieren und freigeben

Das CNI muss NetworkPolicies unterstützen. Die Policy betrifft nur den bereitgestellten Test-Service.

```sh
kubectl -n cm-target apply -f tests/deny-target.yaml
```

Erneut von `cm-source` den Service testen: Verbindung muss innerhalb des konfigurierten Timeouts fehlschlagen. Anschließend:

```sh
kubectl -n cm-target delete -f tests/deny-target.yaml
```

Derselbe Test muss wieder HTTP 200 liefern. Bestehende erlaubende NetworkPolicies können diese additive Policy überstimmen; isolierte Namespaces verwenden.

Nach der Abnahme Test-Deployment und Service entfernen:

```sh
kubectl -n cm-target delete -f tests/target.yaml
```

Die grundlegenden API-Prüfungen lassen sich nach dem Port-Forward auch automatisieren:

```sh
python3 tests/api-smoke.py --source cm-source \
  --target http://cm-target.cm-target.svc.cluster.local:8080/ --external
```

`--external` weglassen, wenn der Cluster keinen Internetzugriff hat. Das Skript startet kurzlebige Test-Jobs über das Backend, ändert aber keine Clusterkonfiguration.

## Login und Upgrade

- Ohne `auth.existingSecret` muss Helm mit einer verständlichen Meldung abbrechen. Ohne gültige Secret-Dateien muss das Backend den Start verweigern.
- `/healthz` und Loginoberfläche bleiben öffentlich; alle `/api/`-Fachendpunkte einschließlich `/api/sealed-secrets/keys` liefern ohne Sitzung HTTP 401.
- Falscher Benutzer und falsches Passwort erzeugen dieselbe Fehlermeldung. Nach fünf Versuchen pro Minute folgt HTTP 429 mit `Retry-After`.
- Anmelden, Neuladen und direkter Aufruf von `/#/policies` beziehungsweise `/#/sealed-secrets` prüfen. Vor erfolgreicher Anmeldung darf kein Fach-API-Aufruf erfolgen.
- Cookie prüfen: HttpOnly, SameSite=Strict, Path=/, acht Stunden Laufzeit und standardmäßig Secure. Für HTTP-Port-Forward ausdrücklich `auth.allowInsecureHttp=true` verwenden.
- Abmelden, Ablauf und HTTP 401 müssen die Fachseiten einschließlich entschlüsseltem Secret-Editor aushängen. Nach erneuter Anmeldung darf kein Klartext wieder erscheinen.
- Netzwerkfehler bei Login/Sitzungsprüfung verständlich anzeigen. Fehlgeschlagene Abmeldung darf nicht als erfolgreich erscheinen; lokale Secret-Bearbeitungsstände werden dabei bereits verworfen.
- Backend-Neustart widerruft alle Sitzungen. Passwortwechsel erfordert Secret-Aktualisierung und Pod-Neustart.
- Login und Abmelden per Tastatur sowie auf schmalem Bildschirm prüfen. Keine Zugangsdaten in Browser-Speichern oder Logs.

Das API-Smoke-Skript fragt das Passwort interaktiv ab; `--username` setzt bei Bedarf einen anderen Benutzernamen als `admin`. Es verwaltet Sitzungscookies und sendet den erforderlichen Origin-Header.
