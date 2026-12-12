# Abweichungen zwischen openapi.yaml und Node-Backend

Stand: 2026-12-08. Grundlage sind die API-Konformitaetstests (Issue #14,
`test/conformance`) und die OpenAPI-Pruefung (`test/openapi/check.py`).
Dies ist eine historische Gegenueberstellung; die Node-Referenz und ihre
Baseline wurden in Schritt 10 entfernt. Aktuell prueft die Suite das
Go-Backend gegen die OpenAPI-Spezifikation.

**Entscheidung (2026-12-08):** Wo die OpenAPI-Spezifikation (heute
`api/openapi.yaml`) und das Node-Backend auseinanderliegen, gelten die Pfade
des Node-Backends. Die
GUI-Spezifikation und die bestehenden Clients verwenden sie bereits. Das
Dokument wurde entsprechend korrigiert; damals beschrieb es 45 Pfade mit 56
Operationen, und jede vom Node-Backend aufgezeichnete Antwort passte dazu.
E-10 bezieht sich auf dieses korrigierte Dokument.

## 1. Pfade

| Bisher in openapi.yaml | Jetzt (Node) | Grund |
|---|---|---|
| `POST /zones/stop-all` | `POST /zones/stopall` | Node bedient nur `stopall`; die GUI nutzt ohnehin `POST /operations/stop-all` |
| `POST /sequences/{id}/run` | `POST /sequences/{id}/start` | GUI-Spezifikation 7.2 und Node verwenden `start` |
| `GET /history/stats` | entfernt | in Node nie implementiert, von keiner GUI aufgerufen |
| `GET /tasmota/devices` | entfernt | in Node nie implementiert, von keiner GUI aufgerufen |

Ergaenzt, weil Node sie bedient und die GUI sie teilweise nutzt:

| Operation | Hinweis |
|---|---|
| `PUT /zones/{id}/control` | Steuerungsart und Ziel setzen (BE-03) |
| `GET /zones/control-stats` | in Node verdeckt, siehe Abschnitt 3 |
| `POST /schedules/{id}/run` | Zeitplan sofort ausfuehren |
| `GET /settings/control-methods` | in Node defekt, siehe Abschnitt 3 |
| `POST /setup/test-connection` | Loxone-Verbindungstest, GUI-Spezifikation 7.2 |
| `GET /config/ws-port` | WebSocket-Port, GUI-Spezifikation 8.1 |
| `GET /database/schema` | Tabellen und Spalten |

## 2. Statuscodes und Datentypen

Das Dokument beschreibt jetzt das tatsaechliche Verhalten:

| Stelle | Bisher dokumentiert | Tatsaechlich (Node) |
|---|---|---|
| `POST /zones`, `POST /sequences`, `POST /schedules` | 201 | 200 mit `success`, `id`, `message` |
| `GET /zones/{id}`, `GET /schedules/{id}` | 200, 404, 500 | zusaetzlich 400 bei nicht numerischer ID |
| `POST /database/reset` | 200, 500 | 404 im Betrieb (`NODE_ENV=production`), Route dann nicht registriert |
| Zone `is_active`, `auto_water_enabled` | Boolean | Ganzzahl 0/1; ebenso `enabled`, `mqtt_retain` |
| Zone `position` | String | Ganzzahl, im Altbestand auch Text (`"unbekannt"`) |
| Zone `loxone_output` | String | auch `null` (Tasmota-/MQTT-Zonen) |
| Zone | 12 Felder | 22 Felder, u. a. `control_method`, `mqtt_*`, `last_watered`, `created_at` |
| Schedule `enabled` | Boolean | Ganzzahl 0/1 |
| Schedule `time`, Daily-Check `time` | Format `time` (mit Sekunden) | `"HH:MM"` |
| Sequence `created_at` | ISO-Datum | SQLite-Zeitstempel `"YYYY-MM-DD HH:MM:SS"` |
| History `zone_id` | Ganzzahl | `null`, wenn die Zone geloescht wurde |
| History `duration` | Ganzzahl | `null` bei Stopp-Eintraegen |
| Wetter `location` | Objekt | Ortsname als String |
| Wetter `forecastHourly` | Array von Objekten | Objekt mit parallelen Arrays (`time`, `temperature`, ...) |
| `GET /logs` | `logs` als String | `success`, `source`, `logs` als Zeilen-Array, `count` |

## 3. Node-Routen, die nicht wie beabsichtigt funktionieren

Dokumentiert ist das beabsichtigte Verhalten; das Go-Backend setzt es um. Die
Konformitaetstests markieren das Node-Verhalten als erwartete Abweichung.

| Kennung | Route | Node heute | Ziel |
|---|---|---|---|
| NODE-01-CONTROL-METHODS | `GET /settings/control-methods` | 500 (HTML), die Route greift auf eine nicht definierte MQTT-Konfiguration zu | 200 mit `methods`, `mqtt_connected`, `mqtt_enabled` |
| NODE-02-CONTROL-STATS | `GET /zones/control-stats` | 400, weil `GET /zones/{id}` vorher greift | 200 mit Anzahl je Steuerungsart |

## 4. Weitere Befunde (noch ohne BE-Item)

- **NEW-01:** Node abonniert Tasmota-Rueckmeldungen nur fuer Geraete, die beim
  MQTT-Verbindungsaufbau in der Datenbank stehen. Spaeter angelegte Geraete
  liefern bis zur naechsten Neuverbindung keine Rueckmeldung. Als erwartete
  Abweichung in den Tests markiert.
- `POST /schedules` und `PUT /schedules/{id}` mit `enabled` als JSON-Boolean
  liefern 500 (SQLite kann Booleans nicht binden). Die GUI sendet 0/1; ob das
  Go-Backend Booleans annimmt, ist offen.
- `POST /settings/daily-check` prueft weder Uhrzeit noch Modus (`"25:99"` und
  `"bogus"` werden gespeichert). Validierung im Go-Backend ist offen.

## 5. Gewollte Abweichungen des Go-Backends

**NODE-GENERIC-MQTT (PO 2026-12-12):** Das Node-Backend erlaubt generische
MQTT-Ventilsteuerung; das Go-Backend akzeptiert bei Zonen nur `loxone` und
`tasmota`. POST/PUT mit `mqtt` sowie Backups mit solchen Zonen werden mit 400
abgelehnt. Altzonen werden nicht automatisch migriert; ihre MQTT-Spalten
bleiben lesbar. Die MQTT-Verbindung fuer Tasmota und Sensoren bleibt bestehen.

Fuer Schritt 4 (#16) ergaenzt `openapi.yaml` die Antworten des Go-Backends:
HTTP 502 (`SwitchFailed`) bei Start, Stopp und Globalstopp, das Feld
`confirmed` (`SwitchResponse`, E-03), `unconfirmed_zones`, `failed_zones` und
`error` in `StopAllResponse` sowie die Steuerungsfelder in `ZoneCreate`
(Pflicht: `name`, `control_method`). Die Antworten des Node-Backends passen
weiterhin zum Dokument.

Fuer Schritt 7 (#19) ergaenzt `openapi.yaml` die Antworten 409 bei
`POST /backup/import` und `POST /database/reset` (waehrend einer
Bewaesserung) und 503 bei `POST /tasmota/query-all` (ohne
MQTT-Verbindung). Die Abweichungen im Verhalten dieser Routen (Import mit
Pruefung vorab, Reset nur mit `IRRIGATION_DATABASE_RESET=true`, `value`
Pflicht bei `POST /mqtt/test`) stehen in
[GO-BACKEND.md](GO-BACKEND.md), Abschnitt "Restliche Routen".

Die aus BE-Items und Entscheidungen folgenden Verhaltensaenderungen (BE-02,
BE-03, E-05, BE-08 usw.) stehen mit Ist- und Zielverhalten in
[`test/conformance/README.md`](../test/conformance/README.md) und
[`test/conformance/deviations.go`](../test/conformance/deviations.go).
