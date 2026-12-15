# Design

## Context

`sealedDetail` prüft mit `permitted` die Namespace-Sicht und `permListSealedSecrets`. Der Editor nutzt bisher `canDecrypt` als Voraussetzung für den lokalen Browserablauf mit `/keys`. Die bisherige Spezifikation verbietet OpenShift-Sitzungen damit jede Entschlüsselungsaktion. Der Entwurf ändert diese UI-Regel und erhält den Schlüsselschutz.

## Goals / Non-Goals

Ziel ist eine zusätzliche namengebundene Freigabe für die Entschlüsselung. Der bestehende Editor verarbeitet weiterhin Text und Binärdaten. Der Umfang bleibt auf unterstützte Cluster-Manifeste mit `spec.encryptedData` beschränkt. Uploads, Cluster-Schreibzugriffe und neue Helm-Rechte sind ausgeschlossen.

## Decisions

1. **Objektbezogener Aufruf.** Für OpenShift erhält `POST /api/sealed-secrets/{namespace}/{name}/decrypt` ausschließlich die erforderliche `resourceVersion` im JSON-Body. Unbekannte Felder werden abgelehnt. Der Handler nutzt den Sitzungsschutz und dieselbe Ladefunktion wie der Einzelabruf einschließlich Feature-Schalter, Namensprüfung, Autorisierung und Fehlercodes. Die bestehenden Aktualisierungsfristen gelten. Für OpenShift prüft ein zusätzlicher SubjectAccessReview `get secrets` im selben Namespace mit `name` aus dem Pfad. Der Name ist Teil des Cache-Schlüssels. Der Detailabruf signalisiert die Freigabe per `X-KubeKit-Can-Decrypt` und bleibt bei fehlender Freigabe verschlüsselt lesbar. Der POST prüft beide Rechte unabhängig vom Header. Erst nach erfolgreichem Versionsvergleich beginnt die Entschlüsselung. Ein früher geladener Listeneintrag allein belegt keine aktuelle Berechtigung.
2. **Serverseitige Verarbeitung für OpenShift.** Die Freigabe von `/keys` würde auch andere Namespaces betreffen. Das Backend verarbeitet ausschließlich das geladene Manifest mit einer kompatiblen Sealed-Secrets-Bibliothek und den bereits zugänglichen Controller-Schlüsseln. Tests sichern Scope-Bindung und Schlüsselrotation ab. Das erzeugte Kubernetes-Secret könnte veraltet sein oder fehlen. Die Antwort enthält nur bei vollständigem Erfolg eine Zuordnung von Feldnamen zu Base64-kodierten Bytes mit `Cache-Control: no-store`. Fehler bleiben frei von Nutzdaten.
3. **Kompatibler Editor.** Die bisherige Sitzungsantwort einschließlich `canDecrypt` bleibt für ältere Clients erhalten. Der neue Editor nutzt dieses Flag nur für den lokalen Schlüsselabruf. Für OpenShift bietet er nach bestätigter Freigabe im Detailabruf die Serveraktion an. Beide Wege verwenden die bestehende Feldkonvertierung und Zertifikatsauswahl. Auswahlwechsel, Zurücksetzen und Sitzungsende verwerfen Entwürfe und verspätete Antworten.

## Risks / Trade-offs

- Namensgebundene Freigaben können sich ändern → Vor dem Upgrade Rollen und Namespace-Freigaben prüfen. Die bestehenden Prüfintervalle von bis zu 60 Sekunden gelten auch bei Rechteentzug.
- Klartext durchläuft Backend und Browser → TLS einsetzen, Antwortinhalte von Logs und persistenten Speichern ausschließen und keine Teilergebnisse liefern.
- Verschiebbare, clusterweit gültige SealedSecrets können in einem sichtbaren Namespace erscheinen → Die Berechtigung folgt dem sichtbaren Objekt und dem Leserecht auf das gleichnamige Secret. Betreiber müssen dies bei Schreibrechten berücksichtigen.

## Migration Plan

README und Upgrade-Hinweise zusammen mit Backend und Web-Bundle ausliefern. Mit einer OpenShift-Sitzung einen sichtbaren und einen gesperrten Namespace sowie lokal den bisherigen Ablauf prüfen. Ein Rollback beider Komponenten stellt die alte Zugriffsregel wieder her. Bereits gelesene Werte bleiben bekannt.
