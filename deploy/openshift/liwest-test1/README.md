# KubeKit-SSO auf c-liwest-test1

## Eingerichteter Stand

- Namespace / Deployment / Service: `liwest-debugging` / `kubekit` / `kubekit`.
- URL: https://kubekit-liwest-debugging.apps.c-liwest-test1.ocp.liwest.at
- OAuth-Server: https://oauth-openshift.apps.c-liwest-test1.ocp.liwest.at
- OAuthClient-ID: `kubekit-liwest-debugging`.
- Exakter Callback: `https://kubekit-liwest-debugging.apps.c-liwest-test1.ocp.liwest.at/api/auth/openshift/callback`.
- OAuth-Secret: `liwest-debugging/kubekit-openshift`, Schlüssel `clientSecret`. Zufällig erzeugt und ausschließlich im Cluster gespeichert.
- Lokaler Login: bestehendes Secret `kubekit-auth`, nun mit sicheren HTTPS-Cookies.
- Image: `ghcr.io/gattma/connection-master:openshift-login-20261111`, im Deployment per Digest `sha256:80ad3aa10d6219c84b1dae796e648506ef938782ca23348f69b58c352e371c76` fixiert.
- OpenShift-Version: `4.21.42`, Kubernetes `v1.34.9`.
- PKCE: aktiviert; der OAuth-Server meldet S256-Unterstützung. Erfolgreicher SSO-Codeaustausch durch die vorliegenden OpenShift-Browser-Sitzungen bestätigt; ein gezielt falscher Verifier wurde live noch nicht getestet.

Die Installation ist derzeit kein Helm-Release. Vorhandenes Deployment wurde gezielt erweitert; diese Dateien dokumentieren die Route und die beiden angewendeten Konfigurationspatches. `deployment-stage.patch.json` lässt OAuth zunächst deaktiviert, `deployment-enable.patch.json` aktiviert die bestätigten Gruppen. Keine Secrets aus dem Cluster in diese Dateien übernehmen.

## OAuthClient registriert

Der OAuthClient wurde mit der vom Benutzer ausdrücklich vorgegebenen Impersonation `--as=system:admin` registriert. Sein Secret und die exakte Callback-URL wurden anschließend gegen das vorhandene Namespace-Secret geprüft. Der normale Benutzer darf keine OAuthClients anlegen; der separat gespeicherte Admin-Kontext ist abgelaufen. Die autorisierte Impersonation funktioniert auf diesem Cluster:

```sh
python3 deploy/openshift/liwest-test1/register-oauth-client.py --as system:admin
```

Bei einer späteren Einrichtung alternativ einen bereits gültigen Admin-Kontext ausdrücklich angeben, ohne den aktuellen Kontext zu ändern:

```sh
python3 deploy/openshift/liwest-test1/register-oauth-client.py --context ADMIN_CONTEXT_NAME
```

Das Skript kontrolliert den API-Server, liest den vorhandenen Secret-Wert im Speicher und erstellt den OAuthClient mit passender Callback-URL und `grantMethod: prompt`. Es gibt keine Zugangsdaten aus und speichert sie nicht in Dateien. Existiert ein abweichender Client bereits, bricht es ab, statt seine Einstellungen oder Credentials zu überschreiben. Die JSON-Vorlage allein ist unvollständig und darf nicht direkt angewendet werden.

Die Registrierung ist abgeschlossen; ein weiterer Deployment-Neustart ist nicht nötig. Das Registrieren des OAuthClients hat keine Benutzerrollen oder Namespace-Rechte geändert.

## Zwei Benutzer prüfen

| Browserprofil | OpenShift-Benutzer | Zugelassene Gruppe | Erwartete Namespace-Sicht |
| --- | --- | --- | --- |
| A | `marko.gattringer@gepardec.com` | `ocp-dev-administration` (aktueller Stand nach Live-Test) | Alle fünf konfigurierten Namespaces |
| B | `gepa-mgattringer1` | `liwest-openshiftroot` | Eigene sichtbare Projekte ∩ konfigurierte Freigaben |

Die Login-Freigaben enthalten `ocp-dev-administration`, `liwest-openshiftroot` und die nach der Gruppenänderung ausdrücklich zusätzlich freigegebene Gruppe `ocp-dev-net_team_editor`. Die bestehenden Namespace-Freigaben wurden beibehalten:

- `hsm-connector-vprod-100`
- `merkurbooster-vprod-100`
- `workitem-routing-vprod-100`
- `ktpweb-vprod-100`
- `ems-acs-vprod-100`

Zwei getrennte Browserprofile verwenden; jedes Profil zuerst mit dem vorgesehenen Benutzer bei OpenShift anmelden und dann **Mit OpenShift anmelden** in KubeKit wählen. Eine leere Schnittmenge ist ein gültiges Ergebnis. Für die Abnahme unterschiedlicher Sichten müssen die Benutzer sich innerhalb dieser fünf Freigaben tatsächlich unterscheiden. Es wurden keine Projekt- oder Gruppenberechtigungen geändert.

Im jeweiligen Browser nach dem Login:

```js
await fetch('/api/auth/session').then(r => r.json());
await fetch('/api/namespaces').then(r => r.json());
await fetch('/api/sealed-secrets/keys').then(r => r.status); // OpenShift: 403
```

Beim Vergleich nur Identität, Namespaces und Statuscodes festhalten; keine Cookies, Codes oder Tokens kopieren. Für einen fremden Namespace müssen direkte Service-/Pod-Label-Anfragen und Teststarts 403 liefern; fremde Test-IDs 404. Vollständige Abnahme inklusive Rechteentzug und lokalem Login: [Smoke-Test](../../../tests/openshift-login-smoke.md).

## Bisher geprüft

- Container-Build und Image-Push erfolgreich; Rollout erfolgreich, Pod bereit.
- Route vom Router angenommen; HTTPS-Zertifikat erfolgreich validiert.
- OAuth-TLS zusätzlich mit dem CA-Bundle des deployten Images geprüft; keine zusätzliche CA erforderlich.
- `/healthz`: 200, `/api/auth/providers`: 200 mit `local=true`, `openshift=true`.
- `/api/namespaces` ohne Sitzung: 401.
- OAuth-Start: 302 zum richtigen Provider mit exakter Callback-URL, korrekter Client-ID, minimalen Scopes, S256 und sicherem Transaktions-Cookie.
- OAuthClient mit `--as=system:admin` erstellt und Secret-/Callback-Übereinstimmung geprüft. Der echte OAuth-Start erreicht die OpenShift-Anmeldeseite (HTTP 200).
- Beide Browserberichte bestätigen erfolgreiche OpenShift-Sitzungen, die unterschiedliche Namespace-Sicht, erlaubte/gesperrte Direktzugriffe und die Sperre privater Controller-Schlüssel.
- Bestehende Test-ID `382fe901d17f41d0d746ddcc`: `gepa-mgattringer1` erhält 200 und sieht den Eintrag in der Historie; Marko erhält 404 und keinen Historieneintrag.
- Test `382fe901d17f41d0d746ddcc` erfolgreich ausgeführt: `completed`, HTTP 200, Exitcode 0; Job und Pod anschließend nicht mehr vorhanden.
- Live-Entzug der Login-Berechtigung bestanden: Marko erhält nach rund 49,6 Sekunden 401, zweiter Benutzer weiterhin 200; kein Pod-Neustart. Die Mitgliedschaft wurde automatisch wiederhergestellt.
- Erneute Anmeldung nach Wiederherstellung bestätigt: Marko erhält wieder 200 und alle fünf Namespaces.
- Laufende Namespace-Verengung bei weiter erlaubtem Login vom Benutzer bestätigt: Marko bleibt bei 200, sieht keine Namespaces und erhält 403/404 für entzogene Zugriffe; zweiter Benutzer unverändert.
- Wiederherstellung in derselben Sitzung bestätigt: HTTP 200 und wieder fünf Namespaces, ohne Neuanmeldung oder Pod-Neustart.
- Lokaler Administratorzugriff bestätigt: lokale Sitzung 200, alle fünf Namespaces, `canDecrypt=true`, Schlüsselzugriff 200 mit 30 Schlüsseln und ohne Fehler.
- Rollback bestanden: OpenShift-Endpunkte deaktiviert, lokaler Login mit allen fünf Namespaces und 30 Schlüsseln bestätigt. OpenShift anschließend wieder aktiviert; beide Loginmethoden verfügbar.
- HTTP-Port 80 war beim externen Test nicht erreichbar; die Route ist mit `insecureEdgeTerminationPolicy: Redirect` konfiguriert. Für die Abnahme die HTTPS-URL direkt verwenden.

## Laufende Namespace-Abnahme

Der Benutzer hatte die Anmeldung mit beiden Identitäten bestätigt. Bei der ersten Referenzprüfung sahen beide dieselben 223 Projekte. Nach der vom Benutzer vorgenommenen Gruppenänderung ist der aktuelle Stand anders: Marko gehört nun zu `ocp-dev-net_team_editor` und sieht nur `cc-ki-kundenservice-vprod-100`, `fieldservice-techweb-vprod-100` und `ki-kundenservice-vprod-100`. Keines dieser Projekte gehört zur Installationsfreigabe. Seine erwartete KubeKit-Liste ist daher leer; `gepa-mgattringer1` sieht weiterhin alle fünf konfigurierten Namespaces. Die Referenz verwendet Impersonation mit den aktuellen gespeicherten OpenShift-Gruppen. Die echten Browserantworten sind zusätzlich damit abzugleichen; Impersonation ersetzt keinen persönlichen OAuth-Token.

Die neue Gruppe fehlte zunächst in der Login-Freigabe, womit eine erfolgreiche Revalidierung die alte Sitzung mit 401 hätte invalidieren müssen. Auf ausdrücklichen Wunsch wurde sie zusätzlich freigegeben. Der Konfigurationsrollout beendet bestehende Anwendungssitzungen; beide Benutzer müssen sich danach erneut anmelden. Die Revalidierung der alten Sitzung ist damit nicht durch diesen Rollout nachgewiesen.

Für die Prüfung der bestehenden Sitzungen [browser-acceptance.js](browser-acceptance.js) vollständig in die Entwicklerkonsole der KubeKit-Seite jedes Browserprofils kopieren. Der Ausdruck liefert einen Bericht mit Identität, Namespaces, PASS/FAIL und höchstens zehn Test-IDs. Keine Cookies, Tokens, private Schlüssel oder Secret-Inhalte werden ausgegeben. Service-/Pod-Label-Listen, Historie, Topologie und Inventar werden gelesen. Abgelehnte Teststarts verwenden zusätzlich eine ungültige URL, sodass auch bei einer fehlerhaften Namespace-Prüfung kein Job erzeugt wird.

Der Bericht unterscheidet den Schutz von `kube-system` als Namespace außerhalb der Installationsfreigaben vom persönlichen Namespace-Schutz. Für Marko müssen nach der Änderung nun auch alle fünf **konfigurierten** Namespaces direkte Anfragen mit 403 zurückweisen. Das Prüfskript erwartet für ihn eine leere Liste und für `gepa-mgattringer1` die fünf Freigaben. Die Anwendungskonfiguration hat keine Gruppenmitgliedschaften, Rollen oder Namespace-Freigaben verändert; die Gruppenmitgliedschaft wurde vom Benutzer selbst angepasst.

Die Berichte aus beiden neu angemeldeten Browserprofilen liegen vor und enthalten ausschließlich PASS. Marko erhält keine Namespaces und für alle fünf konfigurierten Namespaces jeweils 403 bei Services, Pod-Labels und Teststarts. `gepa-mgattringer1` erhält alle fünf Namespaces und jeweils 200 bei Services und Pod-Labels. Für beide liefern Zugriffe auf `kube-system` und auf private Controller-Schlüssel 403; öffentliche Zertifikate liefern 200. Historie, Topologie und Inventar bestehen die Prüfung ihrer zurückgelieferten Namespace-Zuordnung.

Die Historien waren im ersten Skriptlauf leer. Anschließend wurde als `gepa-mgattringer1` ein Test angelegt (202, ID `382fe901d17f41d0d746ddcc`). Der Benutzer hat für dieselbe bestehende ID 200 und Historienzugehörigkeit im Erstellerprofil sowie 404 und keinen Historieneintrag im Marko-Profil bestätigt. Die Konsolenmeldungen `ERR_ABORTED 403` passen zum absichtlichen Abbruch der Antwortkörper im Prüfskript; die Statusprüfungen haben jeweils das erwartete 403 erhalten. Ohne Sitzung lieferten die geprüften APIs zuvor jeweils 401. Die weiteren Abnahmefälle bleiben offen.

Das Ausführungsergebnis ist inzwischen durch den Benutzer bestätigt: `completed`, HTTP 200, Exitcode 0. Der anschließende Live-Entzug ist im folgenden Abschnitt dokumentiert.

## Live-Entzug der Login-Berechtigung

Vor dem Live-Test zeigten beide persönlichen Sitzungen HTTP 200. Die Vorprüfung stellte fest, dass Marko inzwischen wieder ausschließlich zu `ocp-dev-administration` gehörte. Der Benutzer gab ausdrücklich frei, diese aktuelle Mitgliedschaft vorübergehend zu entfernen und automatisch wiederherzustellen. Die Net-Team-Referenz und deren erfolgreicher Isolationstest oben beschreiben deshalb einen früheren Gruppenstand.

`temporary-group-revocation.py` entfernte nur Markos Mitgliedschaft um `2026-11-11T20:27:14.961372Z`. Um `20:28:04.558Z`, etwa 49,6 Sekunden später, lieferte seine bestehende Sitzung 401. Die Sitzung von `gepa-mgattringer1` lieferte weiterhin 200. Der gleiche Pod lief währenddessen mit Neustartzähler 0 weiter. Der Login-Entzug greift damit innerhalb der vorgesehenen 60 Sekunden.

Die automatische Wiederherstellung wurde um `20:30:16.163384Z` verifiziert. Marko ist wieder Mitglied von `ocp-dev-administration` und sieht laut unabhängiger Projektreferenz 223 Projekte, einschließlich aller fünf Anwendungsfreigaben. Das Browser-Prüfskript erwartet nach einer **neuen Anmeldung** deshalb wieder diese fünf Namespaces. Seine widerrufene Anwendungssitzung muss durch eine neue Anmeldung ersetzt werden.

Der Benutzer hat die erneute Anmeldung inzwischen bestätigt: Marko erhält 200 und wieder alle fünf Namespaces.

Dieser Test prüft den vollständigen Entzug der Login-Zulassung. Eine Änderung von fünf auf weniger Namespaces bei weiterhin erlaubtem Login ist ein zusätzlicher Test; ein Deployment-Neustart würde den Nachweis der laufenden Rechteprüfung nicht ersetzen.

## Namespace-Verengung bei laufender Sitzung

Ausgangspunkt ist Markos bestätigte bestehende Sitzung mit 200 und allen fünf Namespaces. Für diesen ausdrücklich angeforderten Live-Test unterstützt `temporary-group-revocation.py` zusätzlich `--fallback-group` und eine rein lesende Vorprüfung mit `--dry-run`:

```sh
python3 deploy/openshift/liwest-test1/temporary-group-revocation.py \
  --group ocp-dev-administration \
  --fallback-group ocp-dev-net_team_editor \
  --user marko.gattringer@gepardec.com --seconds 180 --dry-run
```

Ohne `--dry-run` wird zuerst die bereits zum Login freigegebene Ersatzgruppe hinzugefügt und danach die ursprüngliche Mitgliedschaft kurz entzogen. Nach spätestens dem Testfenster beginnt die automatische Wiederherstellung: zuerst die ursprüngliche Mitgliedschaft, dann Entfernung der nur für den Test hinzugefügten Ersatzmitgliedschaft. Andere Gruppenmitglieder bleiben erhalten; Gruppenidentität und Ressourcenversion werden geprüft. Die Sitzung soll durchgehend 200 liefern, während ihre Namespace-Liste nach der Rechteprüfung leer wird. Nach Wiederherstellung soll dieselbe Sitzung wieder alle fünf Namespaces sehen.

Die Ersatzmitgliedschaft wurde um `2026-11-11T20:34:17.675073Z` hinzugefügt, die primäre Mitgliedschaft um `20:34:23.245300Z` entfernt. Die unabhängige Referenz bestätigt währenddessen nur drei Net-Team-Projekte und keine Schnittmenge mit den Anwendungsfreigaben. Deployment-Generation 5 und Pod ohne Neustart sind unverändert.

Der Benutzer bestätigt die erfolgreiche Browserprüfung: Markos bestehende Sitzung bleibt bei 200, die Liste wird leer; Services und Pods eines zuvor sichtbaren Namespace liefern 403, die bestehende Test-ID 404. Der zweite Benutzer bleibt bei 200 und sieht weiterhin alle fünf Namespaces. Es wurde kein Zeitstempelbericht übermittelt; eine genaue Aktualisierungsdauer ist damit für diesen Test nicht belegt.

Um `20:37:24.232995Z` wurde die primäre Mitgliedschaft automatisch wiederhergestellt, um `20:37:25.043976Z` die temporäre Ersatzmitgliedschaft entfernt. Eine separate Prüfung bestätigt die ursprünglichen Gruppenidentitäten, nur die ursprüngliche Admin-Mitgliedschaft, 223 sichtbare Projekte einschließlich aller fünf Freigaben sowie denselben bereiten Pod mit Neustartzähler 0.

Der Browser lieferte um `20:37:56.456Z` weiterhin 200 für Sitzung und Namespace-Abfrage. Die anschließende kompakte Antwort bestätigt `{status: 200, namespaces: Array(5)}`. Damit ist auch die erneute Erweiterung in derselben Sitzung ohne Neuanmeldung bestätigt. Es liegen keine temporären Gruppenänderungen mehr vor.

## Rückrollen

Nur OpenShift-Login deaktivieren; HTTPS und lokaler Login bleiben bestehen:

```sh
oc -n liwest-debugging set env deployment/kubekit AUTH_OPENSHIFT_ENABLED=false
oc -n liwest-debugging rollout status deployment/kubekit --timeout=120s
```

Ein privates Backup der ursprünglichen Pod-Vorlage liegt auf dem Einrichtungsrechner unter `/private/tmp/kubekit-openshift-rollback/deployment-template.json`. Es referenziert Secrets, enthält aber keine Secret-Werte. Bei vollständigem Rückrollen die öffentliche Route zuerst entfernen, bevor die ursprüngliche HTTP-Cookie-Konfiguration wiederhergestellt wird. OAuthClient und OAuth-Secret bei endgültigem Rückbau separat entfernen; bestehendes lokales Login-Secret erhalten.


## Abnahme des lokalen Zugriffs und Rollbacks — 2026-11-12

Der echte Browserbericht bei aktiviertem OpenShift bestätigt den lokalen Administrator: HTTP 200, Provider `local`, `canDecrypt=true`, fünf Namespaces und Schlüsselzugriff 200 mit 30 Schlüsseln und null Fehlern. Es wurden keine Schlüsselwerte oder Zugangsdaten protokolliert.

Für den angeforderten Rollback-Test wurde nur `AUTH_OPENSHIFT_ENABLED=false` gesetzt. Der Rollout war erfolgreich; Generation 6 ist mit einer Replik bereit, sichere Cookies bleiben aktiv. HTTPS-Healthcheck liefert 200, Provider-Abfrage `local:true, openshift:false`, beide OpenShift-Endpunkte 404 und anonyme geschützte Anfragen 401. Die lokale Neuanmeldung ist im Browser bestätigt: Provider `local`, Sitzung 200, `canDecrypt=true`, fünf Namespaces und Schlüsselzugriff 200 mit 30 Schlüsseln ohne Fehler. OpenShift wurde danach wieder aktiviert; auch dieser Neustart beendet bestehende Anwendungssitzungen. OAuthClient, OAuth-Secret und lokale Zugangsdaten bleiben erhalten.


Der abschließende Check um 2026-11-12 05:20 UTC bestätigt Generation 7 mit einer bereiten Replik und unverändertem Image, sicheren Cookies und den drei bisherigen Login-Gruppen. HTTPS-Healthcheck liefert 200, Provider-Abfrage `local:true, openshift:true`, OAuth-Start 302 und anonyme geschützte Anfragen 401. Der Endzustand ist OpenShift **aktiviert**; für die weitere Nutzung neu anmelden. Eine weitere vollständige OAuth-Browseranmeldung nach diesem letzten Neustart wurde nicht durchgeführt. Die Abnahmeergebnisse und Grenzen sind in [validation.md](../../../openspec/changes/optional-openshift-login/validation.md) dokumentiert.
