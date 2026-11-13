# Optionalen OpenShift-Login einrichten und abnehmen

Die folgenden Schritte sind eine manuelle Abnahme im Zielcluster. Sie verändern Clusterressourcen erst bei explizitem Ausführen der Installationsbeispiele. Standardmäßig ist die Funktion deaktiviert; eine Installation ohne OpenShift benötigt keine dieser Ressourcen.

## Registrierung und Konfiguration

Ein Clusteradministrator registriert einen eigenen vertraulichen OAuthClient außerhalb des Charts. Beispiel mit **synthetischem Platzhalter**, der durch ein zufälliges Secret ersetzt werden muss:

```yaml
apiVersion: oauth.openshift.io/v1
kind: OAuthClient
metadata:
  name: kubekit
secret: REPLACE_WITH_RANDOM_CLIENT_SECRET
redirectURIs:
  - https://kubekit.apps.example.com/api/auth/openshift/callback
grantMethod: prompt
```

Genau denselben Wert in einem bestehenden Secret im Installations-Namespace unter `clientSecret` hinterlegen. Beispielsweise aus einer lokal geschützten Datei, ohne den Wert in Helm values oder Kommandoargumente zu schreiben:

```sh
oc -n kubekit create secret generic kubekit-oauth --from-file=clientSecret=/secure/path/clientSecret
```

Die Callback-URL muss exakt zur öffentlichen HTTPS-Origin passen. OAuthClient-Registrierung erfordert Clusterrechte; die Anwendung erhält keine OAuthClient-Verwaltungsrechte. OAuth- und API-Aufrufe validieren TLS. Für eine private OAuth-CA ein weiteres Secret mit `ca.crt` bereitstellen. Die API-Verbindung verwendet die In-Cluster-CA und den persönlichen Token, niemals den Pod-Token für Projektsicht oder Gruppenprüfung.

```yaml
allowedNamespaces:
  - team-a
  - team-b
auth:
  existingSecret: kubekit-local-auth
  allowInsecureHttp: false
  openshift:
    enabled: true
    publicURL: https://kubekit.apps.example.com
    oauthURL: https://oauth-openshift.apps.example.com
    clientID: kubekit
    existingSecret: kubekit-oauth
    clientSecretKey: clientSecret
    allowedGroups:
      - kubekit-users
    pkce: false
    # Optional: zusätzliche vertrauenswürdige CA für den OAuth-Endpunkt.
    caSecret: ""
    caKey: ca.crt
```

Das Chart erzeugt weiterhin weder Route/Ingress noch OAuthClient. Beispiel für eine separat verwaltete Route; Servicename entspricht dem Helm-Release:

```yaml
apiVersion: route.openshift.io/v1
kind: Route
metadata:
  name: kubekit
  namespace: kubekit
spec:
  host: kubekit.apps.example.com
  to:
    kind: Service
    name: kubekit
  port:
    targetPort: http
  tls:
    termination: edge
    insecureEdgeTerminationPolicy: Redirect
```

Originalen Host erhalten, keine Callback-Queryparameter in Proxy-Zugriffslogs aufnehmen und HTTPS verwenden. `publicURL` und `oauthURL` dürfen keine Pfade, Anmeldedaten, Query oder Fragmente enthalten. `auth.allowInsecureHttp=true` ist mit OpenShift-Login unvereinbar. Der lokale Administrator bleibt auch über diese Route anmeldbar und unterliegt dem bestehenden Login-Limit.

## API- und Versionsprüfung vor Freigabe

Zwei vorhandene persönliche CLI-Kontexte verwenden: Alice sieht `team-a`, Bob `team-b`; beide gehören zur zugelassenen Gruppe. Keine neuen Accounts oder Clusterberechtigungen durch dieses Verfahren automatisch erstellen. Versionsnummer und Ergebnisse im Abnahmeprotokoll notieren:

```sh
oc get --raw=/version --request-timeout=10s
oc --context=alice get --raw=/apis/user.openshift.io/v1/users/~
oc --context=alice get --raw='/apis/project.openshift.io/v1/projects?limit=1'
oc --context=bob get --raw=/apis/user.openshift.io/v1/users/~
oc --context=bob get --raw='/apis/project.openshift.io/v1/projects?limit=1'
```

Die Anwendung fordert ausschließlich `user:info` und `user:list-projects` an. Die CLI-Kontexte können weitergehende Tokens besitzen: Daher **zusätzlich mit einem tatsächlich über die Anwendung ausgestellten OAuth-Token** im Browserablauf prüfen, dass die User API UID, Name und aktuelle Gruppen liefert und die Projects API ausschließlich persönliche Projekte liefert. Nicht ausgefüllte Gruppen werden als fehlende Zulassung behandelt. Kein Rückfall auf die Namespaces des Backend-ServiceAccounts. Bei Abweichungen die Integration vor Freigabe korrigieren, keine pauschalen Clusterleserechte vergeben.

PKCE ist zunächst deaktiviert, bis S256-Unterstützung für die Zielversion bestätigt ist. Zur Prüfung `auth.openshift.pkce=true` setzen: Im Authorization-Request müssen `code_challenge_method=S256` und eine Challenge, im serverseitigen Token-Austausch der passende `code_verifier` verwendet werden. Erfolgreichen Login und serverseitige Ablehnung eines fehlenden/falschen Verifiers in einer isolierten Testregistrierung nachweisen. Nur bei bestandener Prüfung dauerhaft aktivieren. Autorisierungscode und Token niemals in das Abnahmeprotokoll kopieren.

## Browser- und Autorisierungsabnahme

1. Mit deaktiviertem Feature installieren: ausschließlich lokaler Login, keine OpenShift-Mounts oder Abhängigkeit. Lokalen Login sowie einen gültigen Verbindungstest prüfen.
2. Feature mit obigen Werten aktivieren. Zwei Loginoptionen müssen erscheinen. Alice und Bob in getrennten Browserprofilen über OpenShift anmelden. Die Kopfzeile zeigt die jeweilige persönliche Identität.
3. Alice sieht nur `team-a`, Bob nur `team-b`. Ein zusätzliches persönliches Projekt außerhalb `allowedNamespaces` bleibt unsichtbar. Ein zugelassener Benutzer ohne Schnittmenge erhält eine leere Ansicht mit Erklärung.
4. Im jeweiligen Browser mit seinen Sitzungscookies direkte Aufrufe testen:

   ```js
   await fetch('/api/namespaces').then(r => r.json());
   await fetch('/api/namespaces/team-b/services').then(r => r.status); // Alice: 403
   await fetch('/api/namespaces/team-b/pods').then(r => r.status); // Alice: 403
   await fetch('/api/tests', {
     method: 'POST', headers: {'Content-Type': 'application/json'},
     body: JSON.stringify({namespace:'team-b',url:'https://example.com'})
   }).then(r => r.status); // Alice: 403, kein Job
   await fetch('/api/sealed-secrets/keys').then(r => r.status); // beide: 403
   ```

5. In jedem sichtbaren Namespace einen Test starten. Alice erhält Bobs Ergebnis weder in `/api/tests` noch per bekannter `/api/tests/<id>` (404). Zwei Benutzer mit Sicht auf denselben Namespace sehen dessen gemeinsame Historie. Ausführung erfolgt mit dem Backend-ServiceAccount.
6. NetworkPolicy-Topologie und aktiviertes SealedSecrets-Inventar prüfen: keine fremden Knoten, Kanten, Objekte oder Fehler; keine Clusterabfragen an unsichtbare Namespaces. Öffentliche Zertifikate funktionieren. **Entschlüsseln** fehlt und direkte Schlüsselabfrage bleibt 403. Lokaler Administrator kann weiterhin Schlüssel abrufen. Auch ein OpenShift-Anzeigename gleich dem lokalen Benutzernamen ändert die Einschränkung nicht.
7. Mit Hilfe eines Administrators Alices Projektsicht entziehen. Nach Ablauf der maximal 60 Sekunden einen API-Aufruf auslösen: Namespace, Historie und Details verschwinden; UI verwirft vorherige Ansichten. Bereits akzeptierte Jobs werden fertiggestellt und aufgeräumt. Gruppenentzug beziehungsweise Tokenwiderruf führt nach Revalidierung zu 401 und erneuter Anmeldung.
8. In einer Testumgebung die Erreichbarkeit von User/Projects API unterbrechen. Nach Cacheablauf 503 ohne geschützte Daten, kein Rückfall auf alle Namespaces. Die UI verwirft geschützte Ansichten. Lokaler Login bleibt funktionsfähig. Nach Wiederherstellung ist eine erneute Sitzungsprüfung möglich.
9. Provideranmeldung abbrechen; fehlerhafte, abgelaufene, wiederverwendete und aus anderem Browser kopierte Callback-Transaktionen erzeugen keine Sitzung. Callback-Fehler werden ohne Providerdetails auf der Loginseite angezeigt. Exakte Redirect-Registrierung testen, indem ein abweichender Callback beim Provider abgelehnt wird.
10. Abmelden: Sitzung und serverseitige Tokenreferenz verschwinden. Erneutes OpenShift-Login darf die vorhandene SSO-Sitzung verwenden. Neustart widerruft alle Anwendungssitzungen.
11. Rollback: `auth.openshift.enabled=false` setzen und Deployment neu starten. Lokaler Login funktioniert, OAuth-Endpunkte sind deaktiviert. Externe Registrierung und Secret bei endgültiger Deinstallation separat entfernen.

## Automatisierte Checks

```sh
go test -race ./...
go vet ./...
npm run build --prefix web
node --import ./web/node_modules/tsx/dist/loader.mjs --test web/src/authFetch.test.ts
node tests/helm-openshift.mjs
helm lint charts/connection-master --set 'allowedNamespaces={team-a,team-b}' --set auth.existingSecret=local-auth
```

## Abnahmeprotokoll

Zielcluster: OpenShift `4.21.42`, Kubernetes `v1.34.9`. Die Abnahme am 2026-11-11/12 mit `marko.gattringer@gepardec.com`, `gepa-mgattringer1` und dem lokalen Administrator ist in [validation.md](../openspec/changes/optional-openshift-login/validation.md) mit Referenzen, Browserergebnissen und Einschränkungen dokumentiert.

Live bestätigt: echter OAuth-Login mit PKCE, zwei unterschiedliche Namespace-Sichten, direkte Zugriffssperren, bestehende fremde Test-ID/History-Filterung, erfolgreiche Job-Ausführung, Login-Rechteentzug, Namespace-Verengung und Wiederherstellung in derselben Sitzung, Schlüsselzugriff ausschließlich lokal sowie lokaler Login nach deaktiviertem OpenShift-Feature. OpenShift wurde nach dem Rollback-Test wieder aktiviert; vorhandene Anwendungssitzungen wurden durch die Rollouts beendet.

Nicht alle negativen Varianten der Schritte 8–9 wurden im Cluster ausgeführt. Insbesondere API-Ausfallinjektion, explizite Providerablehnung eines falschen PKCE-Verifiers und sämtliche manipulierten Callback-Varianten bleiben ohne Live-Nachweis; automatisierte Abdeckung ist im Protokoll separat aufgeführt. Keine OAuth-Tokens, Codes, Client-Secrets oder Controller-Schlüssel protokollieren.
