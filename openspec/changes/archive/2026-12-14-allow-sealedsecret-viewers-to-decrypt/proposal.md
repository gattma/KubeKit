# Proposal

## Why

OpenShift-Benutzer können freigegebene SealedSecrets öffnen, bleiben beim Entschlüsseln aber auf lokale Administratoren angewiesen. Wer zusätzlich das zugehörige Secret lesen darf, soll die Werte selbst entschlüsseln können.

## What Changes

- OpenShift benötigt neben der Detailberechtigung (`list sealedsecrets.bitnami.com` im sichtbaren Namespace) auch `get secrets` für den konkreten Namen.
- KubeKit zeigt Klartext erst auf ausdrückliche Anforderung. Bearbeiten, erneutes Verschlüsseln und Export bleiben verfügbar.
- Private Controller-Schlüssel bleiben lokalen Sitzungen vorbehalten. Inventar, Zertifikate und lokale Entschlüsselung bleiben kompatibel.

## Capabilities

### New Capabilities

Keine.

### Modified Capabilities

- `user-namespace-access` regelt die Entschlüsselung pro sichtbarer Ressource und trennt sie vom Abruf privater Schlüssel.

## Impact

Das Go-Backend erhält einen objektbezogenen API-Aufruf. Der React-Editor, Tests und die README werden angepasst. Das Listenrecht allein erlaubt weiterhin nur die Ansicht der verschlüsselten Daten. Betreiber sollten die betroffenen Rollen vor dem Rollout prüfen. Zusätzliche Clusterrechte sind nicht vorgesehen.
