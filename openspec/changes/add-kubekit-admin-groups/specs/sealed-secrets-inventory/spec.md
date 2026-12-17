# Spec Delta

## MODIFIED Requirements

### Requirement: Berechtigungen und Teilergebnisse

Übersicht und Einzelabruf SHALL die Namespace-Freigabe und nur bei regulären OpenShift-Sitzungen die persönliche Berechtigung `list sealedsecrets.bitnami.com` durchsetzen. Die Übersicht SHALL bei Kubernetes-Lesefehlern in freigegebenen und erlaubten Namespaces die erfolgreichen Ergebnisse zusammen mit den betroffenen Namespaces anzeigen.

#### Scenario: Fehlende Namespace-Sicht oder Listenberechtigung

- **WHEN** der Namespace außerhalb der Sitzungssicht liegt oder ein regulärer OpenShift-Benutzer dort keine persönliche Listenberechtigung hat
- **THEN** erscheinen weder Ressourcen noch Fehler dieses Namespace in der Inventarantwort und ein direkter Einzelabruf liefert 404 ohne Manifest

#### Scenario: Zugriffsprüfung nicht möglich

- **WHEN** eine für die Anfrage erforderliche OpenShift-Zugriffsprüfung nicht abgeschlossen werden kann
- **THEN** antwortet das Backend mit 503 ohne geschützte Ergebnisdaten

#### Scenario: Einzelner Namespace kann nicht gelesen werden

- **WHEN** die Zugriffsprüfungen erfolgreich abgeschlossen sind, aber ein erlaubter Namespace beim Kubernetes-Lesen fehlschlägt
- **THEN** bleiben Einträge aus erfolgreich gelesenen Namespaces auswählbar und der fehlgeschlagene Namespace erscheint in der Fehlermeldung

#### Scenario: Admin ohne persönliche Listenberechtigung

- **WHEN** ein OpenShift-Admin im freigegebenen Namespace eine für KubeKit lesbare Ressource auswählt
- **THEN** sind Übersicht und Einzelabruf ohne persönliche Listenberechtigung verfügbar
