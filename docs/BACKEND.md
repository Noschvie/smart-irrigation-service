# Go-Backend `irrigationd`

Das Go-Backend ersetzt das fruehere Node-Backend
([Backend-Implementierungsplan](BACKEND-IMPLEMENTIERUNGSPLAN.md)). Es behaelt
die REST-API und Datenbank; die alte Konfigurationsdatei wird beim ersten
Start einmalig in SQLite migriert.

Stand: Schritt 7 ([#19](https://github.com/Noschvie/smart-irrigation-service/issues/19)),
restliche Routen, auf Schritt 6
([#18](https://github.com/Noschvie/smart-irrigation-service/issues/18),
Scheduler, Wetter, MQTT und WebSocket), Schritt 5
([#17](https://github.com/Noschvie/smart-irrigation-service/issues/17),
Zonen, Sequenzen und Fachlogik), Schritt 4
([#16](https://github.com/Noschvie/smart-irrigation-service/issues/16),
Ablaufsteuerung und Aktoren) und Schritt 3
([#15](https://github.com/Noschvie/smart-irrigation-service/issues/15),
Grundgeruest, Konfiguration und Persistenz). Das Go-Backend bedient alle
45 Pfade (56 Operationen) aus `openapi.yaml` sowie die statischen Seiten
des Node-Backends und besteht die gesamte API-Konformitaetssuite.
Schritt 9 ([#20](https://github.com/Noschvie/smart-irrigation-service/issues/20))
beschreibt Umstellung und Rueckfall: `docker-compose.yml` startet das
Go-Backend auf den Verzeichnissen der Node-Installation. Die fruehere
Rueckfall-Anleitung und ihr Stand vor der Stilllegung sind in
[UMSTELLUNG.md](UMSTELLUNG.md) dokumentiert.

## Aufbau

| Paket | Aufgabe |
|---|---|
| `cmd/irrigationd` | Programm: Start, Graceful Shutdown, Unterkommandos `healthcheck` und `version` |
| `internal/config` | Betriebsparameter aus Umgebungsvariablen `IRRIGATION_*` (E-11) |
| `internal/appconfig` | Fachkonfiguration (Wetter und Einrichtungsstatus) als Key/Value-Eintraege in SQLite; Loxone-/MQTT-Laufzeitwerte kommen aus `internal/config` |
| `internal/store` | SQLite-Datenbank mit dem Schema des Node-Backends, versionierte Migrationen, Repository-Funktionen, Transaktionen (BE-08) |
| `internal/logbuf` | `slog`-Handler: Ringpuffer der letzten 2000 Zeilen fuer `GET /api/logs` (E-12), reicht jede Meldung an `internal/logsplit` weiter |
| `internal/logsplit` | `slog`-Handler: JSON auf stdout, ab `ERROR` auf stderr fuer die Severity des Docker-Syslog-Treibers (#95); auch vom Viewer genutzt |
| `internal/api` | REST-API unter `/api` mit `net/http` und `http.ServeMux` |
| `internal/control` | Ablaufsteuerung: einziger Ort, der Ventile schaltet; Interlock, Laeufe mit Lauf-ID und eigenem `context.Context`, Einzel- und Globalstopp (BE-01, BE-02) |
| `internal/irrigation` | Fachlogik: Bewaesserungsentscheidung nach Feuchte (BE-05, E-06), Saisonanpassung (BE-06, E-07) und Wetterfaktor (#115), Planung von Sequenzen, Daily-Check und Feuchte-Automatik; startet Sequenzen ueber den Ablaufsteuerer |
| `internal/actuator` | Aktoren Loxone (HTTP) und Tasmota (MQTT mit Rueckmeldung) hinter einer Schnittstelle |
| `internal/mqtt` | Broker-Verbindung mit paho `autopaho` (wie PMSS): Senden, Tasmota-Rueckmeldungen, Feuchte, Befehle, Zonen- und Systemstatus |
| `internal/scheduler` | Eigener Scheduler (E-02): Wochen- und Tageszeiten sowie Intervalle in einer IANA-Zeitzone (E-08), Sommer-/Winterzeit |
| `internal/weather` | Wetter von Open-Meteo oder OpenWeatherMap, Cache, Ausfallfrist und Bewaesserungsregeln wie im Node-Backend |
| `api/openapi.yaml` | API-Spezifikation im Repository; die Auslieferung erfolgt nur durch den Viewer |
| `internal/ws` | WebSocket-Server auf `IRRIGATION_WS_PORT`: `zone_update`, `moisture_update`, `mqtt_status` |
| `internal/clock` | Uhr als Schnittstelle; Tests stellen eine kuenstliche Uhr vor, statt Laufzeiten abzuwarten |

## Betriebsparameter

| Variable | Standard | Bedeutung |
|---|---|---|
| `IRRIGATION_LISTEN_ADDR` | `:3000` | Adresse der REST-API |
| `IRRIGATION_WS_PORT` | `3001` | Port des WebSocket-Servers, gemeldet von `GET /api/config/ws-port` |
| `IRRIGATION_DB_PATH` | `/data/irrigation.db` | SQLite-Datenbank |
| `IRRIGATION_CONFIG_FILE` | `/data/config.json` | Quelle fuer die einmalige Migration aus einer alten Konfigurationsdatei; danach nicht mehr verwendet |
| `IRRIGATION_TIMEZONE` | `Europe/Vienna` | Zeitzone fuer Zeitplaene, Daily-Check, Intervalle, aktuellen Monat und Logzeilen (E-08) |
| `IRRIGATION_LOG_LEVEL` | `info` | `debug`, `info`, `warn` oder `error` |
| `IRRIGATION_SHUTDOWN_TIMEOUT` | `10s` | Wartezeit fuer offene Anfragen beim Beenden |
| `IRRIGATION_HTTP_READ_HEADER_TIMEOUT` | `10s` | Zeitlimit fuer Anfrage-Header |
| `IRRIGATION_HTTP_IDLE_TIMEOUT` | `120s` | Zeitlimit fuer Keep-Alive-Verbindungen |
| `IRRIGATION_MAX_REQUEST_BYTES` | `10485760` | Hoechstgroesse eines Request-Body (mindestens 1 MiB) |
| `IRRIGATION_EXPORT_DIR` | `/data/exports` | Verzeichnis der Dateien von `POST /api/backup/export` |
| `IRRIGATION_DATABASE_RESET` | `false` | `true` schaltet `POST /api/database/reset` frei; sonst 404 wie das Node-Backend im Betrieb |
| `IRRIGATION_LOXONE_HOST` | leer | Loxone-Hostname, `host:port` oder HTTP(S)-URL; zusammen mit Benutzername und Passwort setzen |
| `IRRIGATION_LOXONE_USERNAME` | leer | Loxone-Benutzername; alle drei Loxone-Werte muessen gesetzt sein, um Loxone zu konfigurieren |
| `IRRIGATION_LOXONE_PASSWORD` | leer | Loxone-Passwort |
| `IRRIGATION_MQTT_ENABLED` | `false` | MQTT beim Start aktivieren |
| `IRRIGATION_MQTT_BROKER` | leer | Broker-URL (`mqtt`, `mqtts`, `tcp`, `ssl`, `ws` oder `wss`); bei aktiviertem MQTT erforderlich |
| `IRRIGATION_MQTT_USERNAME` | leer | Optionaler MQTT-Benutzername |
| `IRRIGATION_MQTT_PASSWORD` | leer | Optionales MQTT-Passwort |
| `IRRIGATION_MQTT_BASE_TOPIC` | `irrigation` | MQTT-Basis-Topic ohne Wildcards `+`/`#` |
| `IRRIGATION_APPRISE_URL` | leer | Adresse des Apprise-API-Servers fuer Benachrichtigungen, z. B. `http://apprise:8000`; leer: keine Benachrichtigungen |

Ungueltige Werte verhindern den Start; alle Fehler werden gemeinsam gemeldet.
Loxone-, MQTT- und Apprise-Adressen werden ausschliesslich aus diesen
Umgebungsvariablen geladen und weder in der App-Konfiguration noch im Backup
gespeichert.

## Container

Das `Dockerfile` baut nach PMSS-Muster (`golang:1.27-trixie`,
`debian:trixie-slim`, `CGO_ENABLED=0`, Benutzer und Gruppe 1000 (#97), `HEALTHCHECK` ueber
`irrigationd healthcheck`) fuer `linux/amd64` und `linux/arm64`. Das
Root-Dateisystem kann read-only sein. Veroeffentlicht wird es als
`ghcr.io/noschvie/smart-irrigation-service` (`edge` aus `development`,
`YYYY.MM.DD` (Git-Tag `vYYYY.MM.DD`) bei Releases, siehe [RELEASE.md](RELEASE.md)).
Node-Images werden hier nicht mehr gebaut oder veroeffentlicht.

```yaml
services:
  irrigationd:
    image: ghcr.io/noschvie/smart-irrigation-service:edge
    read_only: true
    environment:
      TZ: Europe/Vienna
    volumes:
      - irrigation-data:/data
    ports:
      - "3000:3000"
      - "3001:3001"
```

Die Datenbank liegt im Volume `/data`. Fuer die erste Migration bindet die
Compose-Datei weiterhin `volumes/config` als `/config` ein und setzt
`IRRIGATION_CONFIG_FILE=/config/config.json`. Das Backend importiert die
bekannten Wetter- und Einrichtungswerte transaktional in SQLite und entfernt
die alte Datei erst nach erfolgreicher Migration. Neue Installationen benoetigen
keine Konfigurationsdatei.
`TZ` bestimmt die Ortszeit der SQLite-Funktion `datetime('now','localtime')`
(etwa `updated_at` der Saisonfaktoren) wie beim Node-Backend.

Logs gehen als JSON auf stdout, Meldungen ab `ERROR` auf stderr (#95), und von
dort ueber den Docker-Logging-Treiber an den phylax-syslog-service (Plan 3.1,
dort das Beispiel fuer `docker-compose.override.yml` mit dem Servicenamen
`smart-irrigation`). Dort kommen Fehler als `err` (3) an, alles andere,
auch Warnungen, als `info` (6).

## Persistenz

- Die Datenbank wird mit dem Schema des Node-Backends geoeffnet (gleiche
  Tabellen, Indizes und Views, WAL-Modus, Fremdschluessel an wie bei
  better-sqlite3). Standardzeilen (Wintersperre, Daily-Check-Einstellungen,
  zwoelf Saisonfaktoren, zwoelf Tasmota-Zonen in einer leeren Datenbank)
  entstehen bei jedem Start wie im Node-Backend.
- Migrationen sind nummeriert; `PRAGMA user_version` haelt die Zahl der
  angewandten Migrationen. Migration 1 ist das Node-Schema mit
  `CREATE ... IF NOT EXISTS` und laeuft deshalb auf leeren und bestehenden
  Datenbanken. Das Node-Backend ignoriert `user_version` und kann die
  Datenbank weiter oeffnen, solange Migrationen nur ergaenzen. Eine Datenbank
  mit hoeherer Version als das Programm kennt, wird nicht geoeffnet.
- Migration 2 (BE-05) ergaenzt `zones.moisture_updated_at` (Zeitpunkt der
  letzten Feuchtemessung, RFC 3339 in UTC). Bestehende Werte bleiben, die
  Spalte ist dort `NULL`: Eine 0 ohne Herkunft gilt nicht als Messung. Das
  Node-Backend liest die Datenbank danach unveraendert; es gibt die Spalte in
  Zonenantworten mit aus (`SELECT *`), aktualisiert sie aber nicht
  (Umstellungstest, [UMSTELLUNG.md](UMSTELLUNG.md) "Rueckfall").
- Datumsspalten werden wie gespeichert als Zeichenkette ausgeliefert.
- Wetterwerte und `initialized` liegen als einzelne `app.*`-Schluessel in der
  bestehenden `config`-Key/Value-Tabelle. Der Migrationsmarker verhindert,
  dass eine alte Datei spaeter erneut importiert wird.
- Setup-Aenderungen an Wetter und Zonennamen werden gemeinsam in einer
  Datenbanktransaktion geschrieben; ein Fehler uebernimmt weder die
  Zonennamen noch die Konfiguration.

## Einmalige Migration der Konfigurationsdatei

- Wenn in der Datenbank noch kein `app.schema_version` vorhanden ist, liest
  das Backend die durch `IRRIGATION_CONFIG_FILE` angegebene Datei. Fehlt sie,
  werden sichere Standardwerte gespeichert. Eine unlesbare oder ungueltige
  Datei verhindert den Start.
- Wetterwerte und `initialized` werden als validierte `app.*`-Key/Value-Werte
  atomar in die Datenbank geschrieben. Das alte Wetterformat (`lat`, `lon`,
  `rainAmountThreshold`) wird beim Import normalisiert. Alte `loxone`- und
  `mqtt`-Abschnitte werden verworfen; Zugangsdaten muessen vorher in
  `IRRIGATION_LOXONE_*` bzw. `IRRIGATION_MQTT_*` gesetzt sein.
- Erst nach erfolgreicher Datenbankmigration wird die alte Datei geloescht.
  Bei einem Fehler bleibt sie erhalten und der Start wird abgebrochen. Nach
  der Migration ist sie nicht mehr erforderlich oder lesbar.
- Neue Installationen erstellen keine `config.json`. Wetterkonfiguration und
  Einrichtungsstatus werden ausschliesslich in SQLite gespeichert; der
  Wetter-API-Key wird nicht in API-Antworten oder Logs ausgegeben.
- `POST /api/settings/config` schreibt Wetterwerte und Zonennamen zusammen in
  einer SQLite-Transaktion. Ein Fehler laesst beide unveraendert.
- `POST /api/mqtt/config` wird aus Kompatibilitaetsgruenden registriert, aendert
  aber keine Einstellungen und antwortet mit HTTP 409: MQTT wird ausschliesslich
  ueber `IRRIGATION_MQTT_*` konfiguriert. Der MQTT-Status zeigt den effektiven
  Laufzeitstatus und das konfigurierte Basis-Topic; Zugangsdaten werden nicht
  ausgegeben.
- Loxone-Verbindungsdaten werden ebenfalls ausschliesslich ueber
  `IRRIGATION_LOXONE_*` konfiguriert. `GET /api/settings/config` gibt den
  konfigurierten Host ohne Zugangsdaten zurueck.

## Ablaufsteuerung und Aktoren (Schritt 4)

Ventile schaltet nur der Ablaufsteuerer (`internal/control`). Er
serialisiert alle Schaltbefehle und fuehrt den Ventilzustand im Speicher.

**Laeufe.** Jeder Lauf (manueller Start, spaeter Sequenz, Daily-Check,
Feuchte-Automatik, Zeitplan) hat eine eindeutige Lauf-ID, einen eigenen
`context.Context` und eine Liste von Schritten (Zone, Dauer) mit Pause
dazwischen. Alle Wartezeiten laufen ueber die Uhr-Schnittstelle und sind
abbrechbar. Ein Lauf schaltet am Ende eines Schritts nur das Ventil ab, das
er noch besitzt; alte Timer koennen spaetere Laeufe deshalb nicht stoppen.
Laufstatus und Fortschritt liegen in SQLite; aktive Laeufe und eine begrenzte
Historie sind per API abrufbar (BE-11, E-09; siehe unten).

### Laufstatus und Ergebnis (BE-11, Schritt 5.8)

`GET /api/runs` liefert `{"success":true,"runs":[...]}`, neueste Annahme
zuerst (bei gleicher Zeit nach ID). `GET /api/runs/{id}` liefert
`{"success":true,"run":{...}}`, fuer unbekannte oder abgelaufene IDs
HTTP 404 mit `success:false` und `error`. Datenbankfehler ergeben HTTP 500,
nicht eine scheinbar erfolgreiche leere Liste. Ohne Eintraege ist `runs:[]`.
Die Startantworten von `POST /api/sequences/{id}/start` und
`POST /api/schedules/{id}/run` erhalten nur das additive Feld `run_id`;
`success`, Meldung, Zaehler und Statuscodes bleiben erhalten.
`success:true` beim Start bedeutet weiterhin nur Annahme.

Jeder Start erhaelt eine eigene, eindeutige `id`, auch wiederholte Starts
derselben Sequenz. Die `id` ist eine zufaellige Zeichenkette ohne inhaltliche
Bedeutung (derzeit 26 Zeichen Base32): Clients duerfen sie nur speichern,
vergleichen und an `GET /api/runs/{id}` zurueckgeben, aber weder Datum,
Sequenz noch Reihenfolge daraus ablesen oder selbst IDs zusammenbauen. Der Snapshot enthaelt `kind` (`manual`, `sequence`, `daily_check`,
`moisture`, `schedule`), gegebenenfalls `sequence_id`, `trigger_type` und
`trigger_source`, `started_at` (Annahme inklusive Vorbereitung),
`finished_at` (bis zum Ende `null`), `state`, `steps` sowie
`current_zone_id`/`current_step` (nullbasierter Index; ohne laufenden Schritt
`null`, auch in Pausen). Bei angepassten Dauern nennt `factor` den Wert und
seine Quelle (Abschnitt "Wetterfaktor"). Zeiten sind RFC3339. Die aktuelle Zone bezeichnet
den bearbeiteten Schritt, nicht einen bestaetigten Ventilzustand.

| Zustand | Bedeutung |
|---|---|
| `accepted` | Angenommen, gegebenenfalls noch in Vorbereitung |
| `running` | Schritte werden ausgefuehrt oder Pause zwischen Schritten |
| `completed` | Alle vorgesehenen Schritte erledigt oder geplant uebersprungen |
| `aborted` | Einzel-/Globalstopp oder Ventiluebernahme durch spaeteren Start |
| `partially_failed` | Mindestens ein Schritt erledigt, andere fehlgeschlagen |
| `failed` | Vorbereitung fehlgeschlagen oder kein Schritt erfolgreich |
| `interrupted` | Beim Shutdown/Neustart noch aktiv; keine Fortsetzung |

Schritte enthalten `zone_id`, `duration_seconds` (geplante angepasste Dauer,
keine Ist-Laufzeit), `state` (`pending`, `running`, `done`, `failed`,
`skipped`, `interrupted`, `aborted`), `start_feedback`, `stop_feedback`,
`device_confirmed` und soweit vorhanden `error` (auch Ueberspringgrund).
Feedback ist leer, solange es nicht vorliegt, `none` ohne vorgesehenen
Rueckkanal, `confirmed` bei Bestaetigung, `unconfirmed` bei ausgebliebener
Bestaetigung. OFF-Feedback beschreibt das regulaere Schrittende, nicht
einen spaeteren/externalen Stopp.

**Ablaufabschluss ist kein physischer Erfolgsnachweis.** `completed`/`done`
beschreiben die Software-Ausfuehrung. `device_confirmed:true` am Schritt
setzt `done` und bestaetigtes ON **und** OFF voraus; am Lauf zusaetzlich
`completed`, mindestens einen ausgefuehrten Schritt und diese Bestaetigungen
fuer alle ausgefuehrten Schritte. Ohne Rueckkanal, bei unbestaetigtem
Tasmota-ON oder ausschliesslich uebersprungenen Schritten bleibt es `false`.
Auch Geraetebestaetigungen belegen keinen gemessenen Wasserfluss.
Ventilzustand bleibt separat in `/api/zones` (`valve_state`).

Daily-Checks werden bereits vor Winter-/Wetterpruefung als `accepted`
registriert, auch wenn am Ende nichts zu bewaessern ist. Dieselbe ID geht
an den Schrittlauf und den bisherigen MQTT-Ergebnisbericht. Soweit vorhanden
stehen `reason` und der vollstaendige Daily-Check-Bericht unter `result`
(einschliesslich uebersprungener Zonen). Dessen Bestandsfelder
`zonesWatered`/`zonesSkipped` sind keine Geraetebestaetigungen.

**Aufbewahrung und Neustart.** Die additive Tabelle `irrigation_runs`
(Migration 3) speichert Statuswechsel und Schrittergebnisse als Snapshot,
unabhaengig vom Fortbestand einer Zone/Sequenz. Aktive Laeufe werden nicht
verdraengt. Abgeschlossene Laeufe bleiben **30 x 24 Stunden ab Abschluss,
hoechstens 500 Eintraege insgesamt**; beide Grenzen gelten gleichzeitig,
auch nach Neustart. Bereinigung erfolgt bei Schreib-/Lesezugriff und beim
Start. Das betrifft auch einzelne Detailabrufe. Der In-Memory-Cache dient
nur internen Warteaufrufen, nicht als Quelle der API-Historie.
Beim Shutdown aktive Laeufe enden `interrupted`. Nach einem unkontrollierten
Ende noch aktive SQLite-Eintraege werden beim Start mit Abschlusszeit und
Neustartgrund auf `interrupted` gesetzt; offene Schritte ebenso.
Es gibt keine Wiederaufnahme und keinen neuen Ventilstart aus diesen Daten.
Die bestehende Abschaltung aller Ventile beim Shutdown bleibt bestehen; nach
einem unkontrollierten Ende schliesst das Backend offene Ventile beim
naechsten Start (siehe "Ventile nach einem Absturz").

Der Viewer kann `/api/runs` pollen und nach jedem WebSocket-Reconnect
erneut laden, ohne verpasste Events rekonstruieren zu muessen. Kein neues
WebSocket-Event ist erforderlich; `zone_update`, `moisture_update` und
`zone_error` bleiben unveraendert. Das eingefrorene Node-Backend wird nicht
angepasst und antwortet auf die neuen Endpunkte mit 404
(Konformitaetsabweichung `BE-11-RUNS`). Tests: `internal/store/runs_test.go`,
`internal/control/runs_test.go`, `internal/api/runs_test.go`,
Daily-Check-Tests und `test/conformance/runs_test.go`.

### Bestehende Schaltregeln

**Interlock.** Es ist hoechstens ein Ventil offen. Vor jedem Start wird jedes
andere Ventil abgeschaltet, das nicht nachweislich aus ist. Scheitert das
oder bestaetigt ein Geraet mit Rueckmeldung das Abschalten nicht, startet
die neue Zone nicht (HTTP 502, BE-02). Das gilt bewusst auch fuer ein
Tasmota-Geraet, das dauerhaft nicht antwortet: Es blockiert weitere Starts,
bis sein Ventil nachweislich aus ist (vom Product Owner bestaetigt 2026-12-08). Ein Start, der einem laufenden Ablauf
das Ventil abnimmt, beendet diesen Ablauf; der spaetere Start gewinnt. Ein
Ablauf in seiner Pause besitzt kein Ventil und laeuft weiter.

**Stoppen.** `POST /api/zones/{id}/stop` bricht den Lauf ab, dem die Zone
gehoert, auch eine Sequenz oder den Daily-Check (E-04), und sendet den
Abschaltbefehl auch dann, wenn die Zone nicht als offen bekannt ist.
`POST /api/operations/stop-all` und `POST /api/zones/stopall` brechen alle
Laeufe ab und schalten jedes Ventil ab, das nicht nachweislich aus ist,
einschliesslich der in der Datenbank als aktiv gespeicherten Zonen. Ein
Stopp waehrend eines laufenden Startbefehls wartet diesen ab und schaltet
die Zone danach ab. Kuenftige, unabhaengig geplante Laeufe bleiben
moeglich. Beim Beenden des Programms (SIGTERM) werden ebenfalls alle Laeufe
abgebrochen und alle Ventile abgeschaltet.

**Globalstopp im Detail (BE-01).** Wie sich `POST /api/operations/stop-all`
(und `POST /api/zones/stopall`) in jeder Lage verhaelt:

| Lage beim Stopp | Verhalten | Unit-Test |
|---|---|---|
| Sequenz, Zeitplan, Daily-Check oder Feuchte-Automatik in einem Schritt | Lauf abgebrochen, Ventil abgeschaltet, keine weitere Zone | `TestStopAllDuringSequenceStep`, `TestDailyCheckStopAll` |
| Lauf in der Pause (5 s Sequenz/Automatik, 60 s Daily-Check) | Pause endet sofort, keine weitere Zone | `TestStopAllInSequencePause`, `TestStopAllInDailyCheckWait`, `TestStopAllInMoistureRunPause` |
| Automatik noch in Vorbereitung (Wetterpruefung, Datenbank) | der Lauf startet nicht mehr; Daily-Check meldet `Durch Globalstopp vor dem Start abgebrochen` | `TestStopAllDuringPreparation` (control, irrigation) |
| Startbefehl gerade unterwegs | Stopp wartet den Befehl ab und schaltet die Zone danach ab | `TestStopDuringStart` |
| Neuer Start, waehrend der Stopp noch abschaltet | abgelehnt, HTTP 409 | `TestStartsRejectedDuringStopAll`, `TestStartDuringStopAll` (api) |
| Zwei Starts derselben Sequenz | beide haben eigene Lauf-IDs; der spaetere gewinnt das Ventil, der Stopp beendet den verbliebenen | `TestRepeatedStartOfSequence` |
| Alter Timer eines beendeten Laufs | schaltet nur ein Ventil ab, das sein Lauf noch besitzt | `TestOldTimerDoesNotStopLaterRun` |
| Wiederholter Stopp | erneut 200; schaltet Zonen, die nicht nachweislich aus sind, nochmals ab | `TestStopAllRoutes` (api), `TestStopAllDuringPreparation` |
| Spaeterer planmaessiger Start | laeuft normal; der Stopp deaktiviert keine Zeitplaene und keine Automatik | `TestStopAllDuringPreparation`, Konformitaet `TestTimingSchedule` |
| Abschalten scheitert bei einzelnen Zonen | uebrige Zonen werden trotzdem abgeschaltet; HTTP 502 mit `failed_zones` | `TestStopAllPartialFailure` |

Die Vorbereitung erkennt den Stopp ueber einen Stoppzaehler im
Ablaufsteuerer: Automatiklaeufe merken sich den Zaehlerstand, bevor sie
Wetter und Datenbank pruefen, und starten nicht, wenn inzwischen ein
Globalstopp stattfand. Solange ein Globalstopp laeuft (er wartet auf die
Abschaltbefehle, bei Tasmota bis zu 3 s je Zone), lehnt der Ablaufsteuerer
jeden Start ab: manuelle Zonenstarts, Sequenz- und Zeitplanstarts per API
antworten mit HTTP 409 und `Globalstopp läuft, Start nicht möglich`. Danach
sind Starts sofort wieder moeglich; eine dauerhafte Sperre gibt es nicht
(dafuer ist die Wintersperre da).

Bedeutung der Felder: `zones_stopped` zaehlt die Zonen, an die ein
Abschaltbefehl zugestellt wurde, auch unbestaetigte Tasmota-Befehle; diese
stehen zusaetzlich in `unconfirmed_zones` und gelten weiter als unklar, bis
das Geraet `OFF` meldet. `sequences_stopped` zaehlt die abgebrochenen
laufenden Ablaeufe ausser manuellen Einzelstarts (Sequenzen, Zeitplaene,
Daily-Check, Feuchte-Automatik); Ablaeufe, die noch in Vorbereitung waren,
zaehlen nicht mit. Die Wintersperre bleibt eine eigene Einstellung und
loest keinen Globalstopp aus; sie verhindert nur neue Starts.

**Ergebnisse der Aktoren (E-03).**

| Steuerungsart | Befehl | Erfolg | Fehler |
|---|---|---|---|
| Loxone | `GET http://<host>/dev/sps/io/<ausgang>/<1\|0>` mit Basic-Auth, 5 s | HTTP 2xx und `Code="200"` (soweit vorhanden); keine Rueckmeldung des Ventils | Netzfehler, Zeitueberschreitung, anderer Status oder Code |
| Tasmota | `cmnd/<topic>/POWER<n>` `ON`/`OFF`, QoS 1 | Geraet meldet den Zustand ueber `stat/<topic>/POWER<n>` oder `RESULT` binnen 3 s: `confirmed:true`; keine Meldung: Erfolg mit `confirmed:false` | nicht verbunden, Senden fehlgeschlagen, Geraet meldet weiterhin den alten Zustand |

Fehlt das Steuerungsziel, ist Loxone nicht eingerichtet oder MQTT nicht
verbunden, wird nichts gesendet; der Ventilzustand bleibt dann, wie er war.
Ein Timeout ist nie eine Geraetebestaetigung. Schlaegt ein Start fehl,
sendet der Ablaufsteuerer vorsorglich einen Abschaltbefehl.

**Angeforderter und gemeldeter Zustand.** `is_active` in der Datenbank ist
bei Loxone der zugestellte Befehl, bei Tasmota die Meldung des
Geraets; ein unbestaetigter Tasmota-Befehl aendert `is_active` nicht. Der
Ablaufsteuerer fuehrt zusaetzlich offene und unklare Ventile; nach einem
Neustart gelten die als aktiv gespeicherten Zonen als unklar und werden
sofort abgeschaltet (naechster Absatz). `GET /api/zones` und
`GET /api/zones/{id}` zeigen diesen Stand im Feld `valve_state` (siehe
unten).

**Ventile nach einem Absturz (#114).** Endet das Backend unkontrolliert
(Absturz, Stromausfall, `kill -9`), kann ein Ventil offen bleiben. Dagegen
gibt es zwei voneinander unabhaengige Sicherungen:

1. *Schliessen beim Start.* Das Backend sendet nach dem Start sofort einen
   Abschaltbefehl an jede Zone, die als aktiv gespeichert ist oder deren
   Schritt beim Ende gerade lief. Loxone-Zonen kommen gleich an die Reihe,
   Tasmota-Zonen, sobald MQTT verbunden ist. Schlaegt das Abschalten fehl
   oder bestaetigt ein Tasmota-Geraet es nicht, wiederholt das Backend den
   Befehl nach 5 Sekunden, dann mit jeweils doppeltem Abstand bis hoechstens
   alle 5 Minuten, bis das Ventil nachweislich aus ist. Bis dahin bleibt es
   `uncertain` und blockiert andere Starts. Jeder Fehlversuch steht im Log,
   das WebSocket-Ereignis `zone_error` (`phase: stop`) kommt einmal je Zone.
   Die Historie nennt `system`/`backend_restart` als Ausloeser. Der
   unterbrochene Lauf wird nicht fortgesetzt. Wird die Zone inzwischen
   gestartet oder gestoppt oder meldet das Geraet sie als aus, endet die
   Wiederholung.
2. *Abschaltung am Geraet.* Kommt das Backend nicht zurueck, hilft nur das
   Geraet selbst: Tasmota schaltet ein Relais nach Ablauf von `PulseTime`
   aus. Das Backend liest diesen Wert nur und meldet Abweichungen (naechster
   Absatz). Loxone-Ausgaenge brauchen eine eigene Zeitbegrenzung in der
   Loxone-Konfiguration; das Backend kann sie nicht pruefen.

Auch ein von Hand am Geraet eingeschaltetes Ventil wird beim Start
abgeschaltet, wenn es als aktiv gespeichert war: Das Backend kann es nicht
von einem vergessenen unterscheiden.

**Tasmota `PulseTime` pruefen (#114).** Das Backend fragt den Wert jedes
Relais einer Tasmota-Zone taeglich um 3 Uhr (`IRRIGATION_TIMEZONE`) und
einmal nach dem Start ab, sobald MQTT verbunden ist (leere Nachricht an
`cmnd/<topic>/PulseTime<n>`, Antwort auf `stat/<topic>/RESULT`). Es aendert
nichts am Geraet. Je Zone entsteht hoechstens eine Warnung im Log:

| Lage | Meldung im Log (WARN) |
|---|---|
| Geraet antwortet nicht | `Tasmota PulseTime unknown: no answer from the device` |
| Wert 0, Geraet schaltet nie selbst ab | `Tasmota PulseTime is off: the device does not close the valve by itself` |
| kuerzer als die laengste geplante Laufzeit | `Tasmota PulseTime is shorter than the longest planned run` |
| ungleich Sollwert | `Tasmota PulseTime deviates from the expected value` |

Danach steht `Tasmota PulseTime checked` mit der Zahl der Relais und der
abweichenden Zonen im Log. Geplante Laufzeiten sind die Standarddauer, alle
Sequenzschritte und, wenn die Zone daran teilnimmt, die Feuchte-Automatik
(hoechstens 30 Minuten). Der Sollwert steht in der Fachoption
`app.tasmota.pulse_time_minutes`
(`{"tasmota":{"pulseTimeMinutes":15}}` ueber `GET/POST
/api/settings/config`, ganze Minuten von 1 bis 1080, Standard 15). Eine
Aenderung wirkt bei der naechsten Pruefung. Aeltere Datenbanken und Backups
ohne die Option erhalten den Standard; umgekehrt lehnt eine aeltere
Backend-Version Datenbanken und Backups mit der Option ab, wie schon bei
`app.moisture.enabled`.

Einstellen am Geraet: Werte ab 112 sind Sekunden plus 100, 15 Minuten also
`PulseTime1 1000` in der Tasmota-Konsole (Relais 2: `PulseTime2`).

Festlegungen (vom Product Owner am 2026-12-25 freigegeben):

- **A1:** `PulseTime` wird fest am Geraet eingestellt; das Backend liest nur.
  So bleibt die Sicherung unabhaengig vom Backend.
- **A2:** Empfohlen ist ein Wert mindestens 60 Sekunden ueber der laengsten
  Laufzeit, damit das Backend regulaer abschaltet und nicht das Geraet. Eine
  Warnung gibt es erst, wenn eine Laufzeit den Geraetewert uebersteigt.
- **A3:** Die Abschaltung gilt auch, wenn das Relais von Hand am Geraet oder
  in dessen Weboberflaeche eingeschaltet wird. Das ist gewollt.
- **A4:** Ist eine Laufzeit laenger als der zuletzt gelesene Geraetewert,
  startet die Zone trotzdem; im Log steht `zone started for longer than the
  Tasmota PulseTime: the device closes the valve early`.
- **A5:** Der Sollwert ist eine globale Option mit Standard 15 Minuten.

**Vorzeitiges Abschalten durch das Geraet (#114, Teil C).** Meldet ein
Tasmota-Geraet waehrend eines Schritts `OFF`, ohne dass das Backend
abgeschaltet hat, endet der Schritt sofort als `failed` mit der tatsaechlichen
Dauer im Grund: `Vom Gerät nach 15:00 von 20:00 Minuten abgeschaltet`
(Minuten:Sekunden). Der Lauf geht nach der ueblichen Pause mit der naechsten
Zone weiter und endet als `partially_failed`, ohne erledigten Schritt als
`failed`. Einen weiteren Abschaltbefehl sendet das Backend nicht, das Ventil
ist laut Geraet aus. Dazu kommen:

- Warnung im Log: `device closed the valve before the end of the step`,
- Historie mit Ausloeser `device`/`tasmota`,
- WebSocket-Ereignis `zone_error` mit `phase: device_off`,
- Benachrichtigung ueber die Option `valveFailure`, als Warnung,
- Daily-Check: Die Zone steht mit `error` und der tatsaechlichen Dauer
  (volle Minuten) in `zonesWatered`.

Festlegungen (vom Product Owner am 2026-12-27 bestaetigt):

- Die Benachrichtigung laeuft ueber `valveFailure`, auch wenn jemand das
  Relais von Hand am Geraet ausschaltet: Von abgelaufenem `PulseTime` ist das
  nicht zu unterscheiden.
- Schaltet das Geraet hoechstens 10 Sekunden vor dem geplanten Ende ab, gilt
  der Schritt als erledigt. Sonst schluege jeder Lauf fehl, dessen Dauer genau
  `PulseTime` entspricht.

Grenzen:

- Hat das Geraet das Einschalten nie bestaetigt, zaehlt ein `OFF` nicht als
  vorzeitig; die Meldung kann aelter sein als der Befehl.
- Geht die Meldung verloren, etwa weil MQTT gerade getrennt ist, endet der
  Schritt wie bisher nach der geplanten Zeit als `done`.
- Loxone meldet keinen Zustand; dort ist ein vorzeitiges Ende nicht
  erkennbar.

**Schaltfehler im Detail (BE-02).** Jeder fehlgeschlagene Schaltbefehl
erreicht den, der ihn ausgeloest hat, als Fehler; Fehler, die kein
API-Aufrufer sieht, gehen zusaetzlich an die WebSocket-Clients.

| Lage | Meldung | Unit-Test | Konformitaetstest |
|---|---|---|---|
| Start scheitert (Loxone-Fehler, Zeitueberschreitung, Tasmota meldet den alten Zustand, MQTT nicht verbunden, kein Ziel) | HTTP 502, `success:false`; Zone bleibt inaktiv; vorsorglicher Abschaltbefehl | `TestFailedStartSwitchesOffAgain`, `TestFailureStart`, `TestZoneStartFailure`, `TestZoneStartMQTTNotConnected` (api) | `TestZoneStartLoxoneFailure`, `TestZoneStartTasmotaStuck`, `TestZoneStartWithoutTarget` |
| Interlock: andere Zone laesst sich nicht abschalten oder bestaetigt es nicht | HTTP 502 mit `Interlock: Zone "..." konnte nicht ausgeschaltet werden`; neue Zone startet nicht, alte bleibt aktiv und `uncertain` | `TestInterlockFailingOffPreventsStart`, `TestInterlockUnconfirmedOffPreventsStart`, `TestFailureInterlock`, `TestZoneValveState` (api) | `TestZoneInterlockFailure` |
| Einzelstopp scheitert | HTTP 502, `success:false`; gespeicherter Status bleibt, Ventil `uncertain` | `TestZoneStartFailure` (api), `TestFailureStopZoneAndStopAll` | `TestZoneStopLoxoneFailure` |
| Globalstopp mit Teilfehlern | HTTP 502 mit `failed_zones`; uebrige Zonen werden abgeschaltet | `TestStopAllPartialFailure`, `TestFailureStopZoneAndStopAll` | `TestOperationsStopAllFailure` |
| Tasmota antwortet nicht | Erfolg mit `confirmed:false`; kein Status gemeldet, Ventil `uncertain` bis zur Geraetemeldung | `TestUnconfirmedStart`, `TestStatusOnlyForKnownState` | `TestZoneStartTasmotaUnconfirmed` |
| Fehler in Sequenz, Zeitplan, Feuchte-Automatik, Daily-Check oder MQTT-Befehl | WebSocket `zone_error`, Schritt im Laufstatus `failed`, Fehler im Log; der Lauf geht mit dem naechsten Schritt weiter | `TestFailureInSequence`, `TestFailureUnconfirmedOffAtStepEnd`, `TestZoneErrorEvent` (cmd) | `TestWebSocketZoneError` |
| Abschalten am Ende eines Schritts scheitert oder wird nicht bestaetigt | `zone_error` mit `phase: stop`; Ventil `uncertain`, der naechste Schritt versucht es per Interlock erneut und startet nur, wenn das gelingt | `TestFailureInSequence`, `TestFailureUnconfirmedOffAtStepEnd` | – |
| Tasmota-Geraet schaltet waehrend eines Schritts selbst ab (#114) | `zone_error` mit `phase: device_off`; Schritt `failed` mit tatsaechlicher Dauer, der Lauf geht weiter | `TestDeviceOffDuringStep`, `TestDeviceOffIgnored` | `TestRunTasmotaClosedEarly` |
| Fehler im Daily-Check | Ergebnis mit `error` an der Zone und `x Fehler` im Grund (siehe Daily-Check) | `TestDailyCheckZonesFailures`, `TestDailyCheckSequenceFailures` | – |

Festlegungen (vom Product Owner am 2026-12-09 freigegeben):

- **Ereignis `zone_error`.** Der WebSocket sendet fuer jeden
  fehlgeschlagenen Schaltbefehl und fuer ein unbestaetigtes Abschalten am
  Ende eines Schritts `{"type":"zone_error","data":{...}}` mit `zone_id`,
  `zone_name`, `phase` (`start`, `stop`, `interlock`, seit #114 auch
  `device_off`), `error`,
  `trigger_type`, `trigger_source` und `timestamp`; bei Fehlern eines
  Laufs zusaetzlich `run_id` und `run_kind` (`manual`, `sequence`,
  `schedule`, `daily_check`, `moisture`), beim Interlock
  `blocking_zone_id` und `blocking_zone_name` (die Zone, die nicht aus
  ging). Auch Fehler manueller Aktionen werden gesendet, damit alle offenen
  Oberflaechen sie sehen. Ein unbestaetigter Start oder ein unbestaetigter
  Einzel- oder Globalstopp ist kein Fehler: Der Aufrufer erhaelt
  `confirmed:false` bzw. `unconfirmed_zones`. Das Ereignis ist neu; Clients,
  die es nicht kennen, ignorieren es (GUI-Spezifikation 8.1).
- **Status nur fuer bekannte Zustaende.** `<baseTopic>/status/zone/<id>`,
  `<baseTopic>/detail/zone/<id>` und das WebSocket-Ereignis `zone_update`
  werden nach einem zugestellten Befehl an Loxone und
  nach einem bestaetigten Tasmota-Befehl gesendet, nicht nach einem
  unbestaetigten. Meldet ein Tasmota-Geraet seinen Zustand spaeter (auch
  nach Ablauf der 3 Sekunden), zieht das Backend
  `<baseTopic>/status/zone/<id>` nach; `zone_update` mit
  `source: tasmota_feedback` gab es dafuer schon. Ein fehlgeschlagener
  Befehl aendert keinen Status.
- **`valve_state`.** `GET /api/zones` und `GET /api/zones/{id}` liefern
  zusaetzlich `valve_state`: `on` = eingeschaltet (bei Loxone der
  zugestellte Befehl, bei Tasmota bestaetigt oder vom Geraet gemeldet),
  `off` = nicht als offen bekannt, `uncertain` = Zustand unklar (Befehl
  fehlgeschlagen oder unbestaetigt, oder nach einem Neustart als aktiv
  gespeichert). `is_active` bleibt der gespeicherte Status wie im
  Node-Backend. Ein `uncertain`-Ventil blockiert wegen des strengen
  Interlocks jeden Start einer anderen Zone, bis es nachweislich aus ist,
  etwa durch einen Einzel- oder Globalstopp oder eine Geraetemeldung. Der
  Zustand lebt im Speicher: Nach einem Neustart gelten nur die als aktiv
  gespeicherten Zonen und die gerade laufender Schritte als `uncertain`, bis
  das Backend sie geschlossen hat (#114).
- **Daily-Check.** Siehe Abschnitt Daily-Check: Fehler stehen als `error`
  an der Zone; der Grund nennt die Zahl der Fehler.
- **Oberflaeche.** Der Viewer wertet die API-Ergebnisse aus; die alte
  Web-GUI wird vom Backend nicht mehr ausgeliefert.

**MQTT.** Die Verbindung entsteht beim Start, wenn `mqtt.enabled` gesetzt
ist, und nach `POST /api/mqtt/config` neu. Das Backend abonniert
`stat/+/+` und verarbeitet damit Rueckmeldungen aller Tasmota-Geraete, auch
spaeter angelegter (Befund NEW-01 des Node-Backends). Nach jedem Verbinden
fragt es den Zustand aller Tasmota-Relais ab (leere Nachricht an
`cmnd/<topic>/POWER<n>`). Es veroeffentlicht `<baseTopic>/status/zone/<id>`
(`ON`/`OFF`) und beim Start `<baseTopic>/detail/zone/<id>` (JSON), beides
retained, wie das Node-Backend. Weitere Themen seit Schritt 6 stehen im
Abschnitt Scheduler, Wetter, MQTT und WebSocket.

**Zonen anlegen (BE-03, E-05).** `POST /api/zones` legt Steuerungsart und
Ziel gemeinsam an: `control_method` (`loxone`, `tasmota`) ist
Pflicht, ebenso das Ziel der Steuerungsart (`loxone_output`,
`tasmota_topic` mit `tasmota_relay` 1 bis 32). Sonst antwortet die API mit 400. Antwort und ID
entsprechen dem Node-Backend. `PUT /api/zones/{id}/control` prueft das
Ergebnis als Ganzes: Eine Steuerungsart ohne Ziel wird abgelehnt.
Generisches MQTT ist seit der PO-Entscheidung vom 2026-12-12 nicht mehr
verfuegbar. Vorhandene `mqtt`-Zonen werden beim Start einzeln protokolliert,
manuelle Starts mit 400 abgelehnt und automatische Schritte (Sequenz,
Zeitplan, Daily-Check, Feuchte-Automatik) uebersprungen; dafuer entsteht ein
Historieneintrag mit `action: skipped`, dessen `trigger_source` den Grund
nennt. Ueber `PUT /api/zones/{id}/control` lassen sie sich auf Loxone
oder Tasmota umstellen. Import mit `mqtt`-Zonen wird vor jeder Aenderung mit
400 und einer Liste der Zonen abgelehnt. Die Spalten `mqtt_control_topic`,
`mqtt_payload_format` und `mqtt_retain` bleiben fuer den Node-Rueckfall in
SQLite und GET-Antworten erhalten; Schreibanfragen ignorieren sie. Ein beim
Neustart als aktiv gespeichertes Altventil bleibt aus Sicherheitsgruenden
unklar und blockiert andere Starts (Interlock), bis es sicher geschlossen ist.
Mit dem alten Ziel kann das Backend es nicht schliessen. Abhilfe: die Zone
ueber `PUT /api/zones/{id}/control` auf Loxone oder Tasmota umstellen und
danach stoppen (Einzel- oder Globalstopp). Fuer solche Altventile nimmt der
Stopp dann das neue Ziel statt des gemerkten; sonst bleibt es beim gemerkten
Ziel, damit ein Zielwechsel kein offenes Ventil zuruecklaesst
(`TestLegacyMQTTActiveValveAfterRestart`).
`DELETE /api/zones/{id}` schaltet eine offene Zone vorher ab und loescht sie
nicht, wenn das scheitert.

## Routen in Schritt 3

`GET /api/health`, `GET /api/config/ws-port`, `GET /api/logs`,
`GET /api/zones`, `GET /api/zones/{id}`, `GET /api/sequences`,
`GET /api/schedules`, `GET /api/schedules/{id}`, `GET /api/history`,
`GET /api/database/schema`, `GET|POST /api/settings/config`,
`GET|POST /api/settings/winter-mode`, `GET|POST /api/settings/daily-check`,
`GET /api/settings/control-methods`, `GET /api/mqtt/status`,
`POST /api/mqtt/config`, `GET /api/seasonal-factors`,
`GET /api/seasonal-factors/current`, `PUT /api/seasonal-factors/{month}`,
`POST /api/seasonal-factors/bulk`.

Seit Schritt 6 veroeffentlicht `POST /api/settings/winter-mode` die
Wintersperre retained per MQTT, und `POST /api/settings/daily-check` plant
den Daily-Check sofort neu.

## Routen in Schritt 4

`POST /api/zones`, `DELETE /api/zones/{id}`, `PUT /api/zones/{id}/control`,
`POST /api/zones/{id}/start`, `POST /api/zones/{id}/stop`,
`POST /api/zones/stopall`, `POST /api/operations/stop-all`.

Erfolgsantworten wie beim Node-Backend; zusaetzlich `confirmed` bei
Tasmota-Zonen und bei Teilergebnissen `unconfirmed_zones`. Fehler:
`400` (ungueltige ID, unbekannte Zone, ungueltige Zone), `423`
(Wintersperre), `502` mit `success:false` und `error` (Schaltbefehl
fehlgeschlagen, Interlock nicht moeglich; beim Globalstopp zusaetzlich
`failed_zones` mit `zone_id` und `error`). `sequences_stopped` zaehlt alle
abgebrochenen Ablaeufe ausser manuellen Einzelstarts.

## Fachlogik (Schritt 5)

**Saisonanpassung (E-07, BE-06).** Fuer Sequenzen, Zeitplaene, Daily-Check
und Feuchte-Automatik gilt eine Regel: Dauer = Basisdauer x Faktor des
aktuellen Monats in `IRRIGATION_TIMEZONE`, kaufmaennisch gerundet. Bei einem
Faktor unter 10 % (also auch 0 %) oder einer Dauer unter 2 Minuten wird die
Zone uebersprungen; der Grund steht im Log und im Laufstatus. Manuelle
Einzelstarts bleiben unangepasst. Uebersprungene Schritte bleiben in der
Reihenfolge des Laufs und bekommen keine Pause. Ist der Wetterfaktor
eingeschaltet, ersetzt er den Monatsfaktor, ausser bei der
Feuchte-Automatik (Abschnitt "Wetterfaktor").

**Feuchte (BE-05).** `GET /api/zones` und `GET /api/zones/{id}` liefern
zusaetzlich `moisture_updated_at` und `moisture_status`:

| `moisture_status` | Bedeutung |
|---|---|
| `valid` | Messung 0..100 %, nicht aelter als 24 Stunden |
| `missing` | keine Messung empfangen (neue Zone, Altbestand mit 0) |
| `stale` | Messung aelter als 24 Stunden |
| `invalid` | gespeicherter Wert ausserhalb 0..100 |
| `disabled` | globale Bodenfeuchtefunktion ausgeschaltet |

Die Fachoption `app.moisture.enabled` steht standardmaessig auf `true`,
auch bei bestehenden Installationen und alten Backups. Sie wird ueber
`GET/POST /api/settings/config` als `{"moisture":{"enabled":false}}`
gelesen bzw. gesetzt. Bei `false` wird der Feuchte-Job sofort entfernt,
die Abos `tele/+/SENSOR` und `<base>/moisture/zone/+` entfallen und
eingehende Feuchtenachrichten werden verworfen. `POST /api/mqtt/test`
antwortet mit 409. Der Daily-Check im Einzelzonenmodus verwendet ohne
Feuchtepruefung und ohne E-06-Hinweis die saisonal angepasste Standarddauer;
Wetter- und Wintersperre gelten weiterhin. Messungen und Zoneneinstellungen
bleiben gespeichert und beschreibbar; Export und Import erhalten sie.
Wiedereinschalten aktiviert Job und Abos erneut.

`moisture` bleibt fuer alte Clients unveraendert. Schwell- und Optimalwert
werden ohne Truthiness-Fallback gelesen: 0 ist ein Wert, nur `NULL` nimmt
die Vorgaben 30 bzw. 60.

| Entscheidung | Daily-Check (Einzelzonen) | Feuchte-Automatik |
|---|---|---|
| gueltige Messung ueber Schwellwert | uebersprungen | nicht gegossen |
| gueltige Messung bis Schwellwert | Standarddauer der Zone | 10 Minuten plus 2 je 5 Punkte unter dem Optimalwert, hoechstens 30 |
| keine, veraltete oder ungueltige Messung | Standarddauer mit Hinweis (E-06) | nicht gegossen, Grund im Log (der Sensor ist optional; solche Zonen giessen ueber Zeitplan oder Daily-Check) |

Beide Dauern werden danach saisonal angepasst. Daily-Check und
Feuchte-Automatik loest seit Schritt 6 der Scheduler aus; die Feuchtewerte
schreibt der MQTT-Empfang mit Zeitstempel.

## Routen in Schritt 5

`PUT /api/zones/{id}`, `POST /api/sequences`, `PUT /api/sequences/{id}`,
`DELETE /api/sequences/{id}`, `POST /api/sequences/{id}/start`,
`POST /api/schedules`, `PUT /api/schedules/{id}`,
`DELETE /api/schedules/{id}`, `POST /api/schedules/{id}/run`.

Antworten und Fehlerformen wie beim Node-Backend. Ein Sequenzstart laeuft
im Hintergrund ueber den Ablaufsteuerer (5 Sekunden Pause zwischen Zonen,
spaeterer Start gewinnt, Globalstopp bricht ab). Die Wintersperre prueft
der Ablaufsteuerer bei jedem Schritt.

## Scheduler, Wetter, MQTT und WebSocket (Schritt 6)

**Scheduler (E-02, E-08, BE-10).** Ein eigener Scheduler auf der
Standardbibliothek ersetzt `node-cron`. Alle Zeiten gelten in
`IRRIGATION_TIMEZONE`, auch der Daily-Check (im Node-Backend ohne
Zeitzonenoption).

| Auftrag | Zeit | Wirkung |
|---|---|---|
| Zeitplan `schedule_<id>` | Uhrzeit und Wochentage des Zeitplans | startet die Sequenz als Lauf `schedule` (Historie `schedule`/`schedule_<id>`); nicht unter Wintersperre, nicht waehrend einer Pause, nicht wenn das Wetter es verbietet |
| `daily_check` | `daily_check_time`, wenn aktiviert | Daily-Check (siehe unten) |
| `moisture` | 0, 6, 12 und 18 Uhr | Feuchte-Automatik |
| `weather` | alle 20 Minuten (:00, :20, :40) | Wetter-Update |
| `tasmota_pulse_time` | taeglich 3 Uhr | liest `PulseTime` der Tasmota-Relais und protokolliert Abweichungen (#114); schaltet nichts |

Zeitplaene und Daily-Check werden beim Start und nach jeder Aenderung
ueber die API neu eingeplant. Sommer-/Winterzeit: Eine Uhrzeit, die es beim
Umstellen auf Sommerzeit nicht gibt (02:30), laeuft eine Stunde spaeter
(03:30); eine Uhrzeit, die es beim Umstellen auf Winterzeit zweimal gibt,
laeuft einmal, beim ersten Auftreten. Der Scheduler sieht mindestens einmal
je Minute auf die Uhr; ein Termin, der mehr als 5 Minuten verpasst wurde
(Rechner im Ruhezustand, Uhr verstellt), wird ausgelassen und protokolliert.
Termine waehrend einer Ausfallzeit werden nicht nachgeholt (wie Node).

Beispiel fuer `Europe/Vienna` im Jahr 2027:

| Tag | Was passiert um 02:00 | Zeitplan 02:30 | Zeitplan 03:30 |
|---|---|---|---|
| So, 28. Maerz (Sommerzeit) | Uhr springt von 02:00 auf 03:00, 02:00 bis 02:59 gibt es nicht | laeuft um 03:30 | laeuft um 03:30 (einmal) |
| So, 31. Oktober (Winterzeit) | Uhr springt von 03:00 zurueck auf 02:00, 02:00 bis 02:59 gibt es zweimal | laeuft einmal, beim ersten 02:30 | laeuft einmal |

An allen anderen Tagen laeuft jeder Termin genau zur eingestellten Uhrzeit.
Wer Umstellungsnaechte vermeiden will, legt Zeitplaene ausserhalb von
02:00 bis 02:59 an.

**Zeitzonen-Lesezugriff (BE-10, Schritt 5.8).**
`GET /api/scheduler/timezones` liefert additiv
`{"success":true,"weekly_schedules":"Europe/Vienna","daily_check":"Europe/Vienna"}`.
Die beiden Felder kommen getrennt aus den tatsaechlich verwendeten
Scheduler-Locations, nicht aus Browser-Lokalzeit oder einer erneuten
Auswertung der Umgebung. Aktuell sind beide gemaess E-08 gleich; der
Lesezugriff vereinheitlicht keine Zonen und aendert keine DST-Regel.
Auch bei deaktivierten Auftraegen bleiben ihre Zeitzonen lesbar.
Fehlt die Information oder ist keine IANA-Kennung ermittelbar (etwa nur
`Local` oder ein unbenannter fester Offset), ist das jeweilige Feld `null`;
kein Rueckfall auf UTC, Server- oder Browserzeit.

`success` bestaetigt nur den Abruf, nicht einen Bewaesserungslauf.
Es gibt keinen naechsten Lauf oder Laufstatus in dieser Antwort.
Ein Client muss Uhrzeit und Wochentage in der jeweiligen Scheduler-Zone
interpretieren; eine daraus abgeleitete Anzeige ist nur ein **geplanter
Termin**, nie eine Ausfuehrungszusage. Eine IANA-Zone bleibt ueber Sommer
und Winter dieselbe, ihr UTC-Offset nicht. Das eingefrorene Node-Backend
liefert fuer diesen zusaetzlichen Endpunkt 404; das bedeutet fehlende
Metadaten. Die bestehende alte GUI nutzt den neuen Endpunkt noch nicht.
Vertrag: [API.md](API.md), [OpenAPI](../api/openapi.yaml);
Abdeckung: `TestSchedulerTimezones`, `TestDailyNextAcrossTimezones`,
`TestAutomationsReload` (Lesezugriff aendert keine Jobs/Termine) und
`TestServe` (Verdrahtung mit `IRRIGATION_TIMEZONE`); Konformitaet:
`TestSchedulerTimezones` (Go: beide Felder `Europe/Vienna`; Node:
erwartete Abweichung BE-10-SCHEDULER-TIMEZONES, 404).

**Pause (#117).** Zeitplaene, Daily-Check und Feuchte-Automatik pruefen
beim Start die Pause, siehe Abschnitt "Pause der Automatik".

**Daily-Check.** Wintersperre: kein Lauf, Grund `Wintersperre aktiv`.
Pause: kein Lauf, Grund `Pause aktiv`, Ende zusaetzlich in `pausedUntil`.
Sonst Sequenzmodus (konfigurierte Sequenz als Lauf `daily_check`) oder
Einzelzonenmodus: aktivierte Zonen nach Prioritaet, Entscheidung nach
Feuchte und Saison wie in Schritt 5, ein Lauf mit 60 Sekunden Pause
zwischen den Zonen. Das Wetter wird nur geprueft, wenn eine Zone gegossen
wuerde; verhindert es das Giessen, nennt `weather` im Ergebnis Grund,
Werte und Schwellen wie `restriction` aus `GET /api/weather/status`, der
Text in `reason` bleibt der des Node-Backends. Jede uebersprungene Zone steht mit Grund im Log, etwa
`Saisonaler Faktor zu niedrig (0%)` (BE-06). Das Ergebnis geht nach dem
Ende des Laufs retained an `<baseTopic>/status/daily-check` (JSON wie
Node, zusaetzlich `hint` je Zone ohne gueltige Messung und `run_id`) und
`<baseTopic>/detail/daily-check/{timestamp,zones-watered,zones-skipped,reason}`.
Schaltfehler (BE-02) stehen als `error` an der Zone: ein gescheiterter
Start oder Interlock unter `zonesSkipped` (mit demselben Text als
`reason`), ein gescheitertes oder unbestaetigtes Abschalten am Ende der
Dauer unter `zonesWatered`, denn gegossen wurde. Im Einzelzonenmodus
haengt der Grund dann `, x Fehler` an (`2 Zonen bewässert, 3 übersprungen,
1 Fehler`); ohne Fehler bleibt der Text wie im Node-Backend. Im
Sequenzmodus zaehlt `x Zonen ok` nur fehlerfrei bewaesserte Zonen, `y
Fehler` auch abgebrochene und gescheiterte Schritte.

**Feuchte-Automatik.** Aktivierte Zonen mit `auto_water_enabled` und
gueltiger Messung bis zum Schwellwert, nacheinander in einem Lauf
`moisture` mit 5 Sekunden Pause; nicht unter Wintersperre, nicht waehrend
einer Pause der Automatik, nicht wenn das Wetter es verbietet.

**Wetter.** Open-Meteo und OpenWeatherMap wie im Node-Backend: Cache
20 Minuten, Regenmenge im Prognosezeitraum `>=` Schwelle oder Temperatur
`<` Minimum sperrt die Automatik, ohne erfolgreiches Update seit zwei
Stunden ist sie ausgesetzt, ohne abgeschlossene Einrichtung
(`initialized`) ebenfalls. Jedes erfolgreiche Update schreibt
`weather_log`. Ortsname per Nominatim, 7 Tage zwischengespeichert. Routen:
`GET /api/weather/status`, `current`, `forecast`, `forecast-hourly`,
`complete`, `POST /api/weather/test`, `refresh`, `clear-cache`. Die
Zertifikate des Systems gelten (`SSL_CERT_FILE` fuer eigene CAs).
Zeitraum und Verfuegbarkeit der Regenwahrscheinlichkeiten stehen in
`forecast.dailyPeriods` (BE-09, Abschnitt "Regenwahrscheinlichkeiten im
Detail"). Den Grund der Wetterentscheidung liefert
`GET /api/weather/status` additiv in `restriction` (BE-12, Abschnitt
"Gruende der Wettersperre").

**MQTT.** Zusaetzlich zu Schritt 4:

| Thema | Richtung | Inhalt |
|---|---|---|
| `<baseTopic>/moisture/zone/<id>` | empfangen | Feuchte in Prozent; gerundet, 0..100, mit Zeitstempel gespeichert, `moisture_update` per WebSocket; andere Werte werden verworfen und protokolliert |
| `tele/<geraet>/SENSOR` | empfangen | `Moisture` fuer alle Zonen mit diesem Tasmota-Topic |
| `<baseTopic>/command/zone/<id>` | empfangen | `start` (10 Minuten, Historie `mqtt`/`mqtt_command`) oder `stop` |
| `<baseTopic>/status/system` | gesendet | `Online` nach jedem Verbinden, `Offline` beim Beenden und als Last Will |
| `<baseTopic>/detail/system/version`, `uptime` | gesendet | Version, Zeitpunkt des Verbindens (ms) |
| `<baseTopic>/status/winter-mode` | gesendet | `active`/`inactive` nach dem Verbinden und bei jeder Aenderung |
| `<baseTopic>/status/pause` | gesendet | `active`/`inactive` nach dem Verbinden, bei jeder Aenderung sowie zu Beginn und Ende der Pause |
| `<baseTopic>/detail/pause` | gesendet | JSON mit `active`, `start` und `end` (Zeitpunkte mit Offset oder `null`), zugleich mit `status/pause`; zeigt auch eine geplante Pause |

Die Verbindung wird alle 5 Sekunden neu versucht; Abonnements und
Systemstatus werden nach jedem Verbinden erneuert.

**WebSocket.** Eigener Server auf `IRRIGATION_WS_PORT`, jeder Pfad, jede
Herkunft (wie Node). Nachrichten wie im Node-Backend:
`zone_update` (`zone_id`, `is_active`, `control_method`, `context` mit
`trigger_type`, `trigger_source`, beim Start `duration`; aus
Tasmota-Rueckmeldungen `zone_name`, `source: tasmota_feedback`,
`timestamp`), `moisture_update` (`zone_id`, `zone_name`, `moisture`,
`timestamp`) und `mqtt_status` (`connected`). Neu ist `zone_error` fuer
Schaltfehler (BE-02, Abschnitt Ablaufsteuerung). `zone_update` kommt nur
fuer bekannte Zustaende, nicht nach einem unbestaetigten Tasmota-Befehl.
Ein Client, der 64 Nachrichten im Rueckstand ist, wird getrennt.

### Pause der Automatik (#117)

Genau ein Zeitraum, in dem keine Automatik startet, gespeichert in der
Tabelle `automation_pause` (Migration 4). Er uebersteht einen Neustart.

| Aufruf | Wirkung |
|---|---|
| `GET /api/settings/pause` | `active`, `start`, `end`; ohne Pause und nach ihrem Ende sind beide Zeiten `null`, eine geplante Pause hat `active: false` |
| `POST /api/settings/pause` | `{"hours":24}` ab jetzt oder `{"start":...,"end":...}`; ersetzt eine vorhandene Pause |
| `DELETE /api/settings/pause` | beendet oder verwirft die Pause; ohne Pause ebenfalls `200` |

Festlegungen (D1 bis D5 vom Product Owner am 2026-12-25 angenommen):

1. **Manuelle Starts bleiben erlaubt** (D1), auch `POST
   /api/schedules/{id}/run` und MQTT-Befehle. Die Wintersperre bleibt
   unveraendert und wird vor der Pause geprueft.
2. **Laufende Bewaesserung laeuft zu Ende** (D2); zum Abbrechen gibt es den
   Globalstopp.
3. **Genau ein Zeitraum** (D4). Per MQTT wird die Pause nur gemeldet, nicht
   gesetzt (D5).
4. **Zeiten:** `start` und `end` mit Offset (RFC 3339) oder als Ortszeit
   `JJJJ-MM-TTThh:mm` in `IRRIGATION_TIMEZONE`, bei der Zeitumstellung nach
   den Regeln des Schedulers (fehlende Uhrzeit eine Stunde spaeter, doppelte
   beim ersten Auftreten). `hours` zaehlt echte Stunden. `end` gehoert nicht
   mehr zur Pause: Ein Zeitplan genau zum Ende startet.
5. **Grenzen:** Fehlender oder vergangener `start` bedeutet jetzt. Eine Pause
   dauert hoechstens 10 Tage (`hours` bis 240; bei `start`/`end` zaehlen
   Kalendertage, auch ueber die Zeitumstellung), damit eine vergessene Pause
   den Garten nicht austrocknet. Sie beginnt hoechstens 366 Tage im Voraus.
   Sonst `400`. Vom Product Owner festgelegt am 2026-12-25.
6. **Nicht nachgeholt:** Laeufe waehrend der Pause entfallen. Uebersprungene
   Zeitplaene und Feuchte-Automatik stehen mit Grund `Pause aktiv` im Log,
   der Daily-Check auch in Ergebnis und Laufhistorie.

Die Pause ist Betriebszustand wie die Wintersperre: Sie steht nicht im
Backup, und `POST /api/database/reset` loescht sie.

Tests: `internal/store` (`TestPause`), `internal/irrigation`
(`TestPauseBlocksAutomationsOnly`), `internal/api` (`TestPauseRoutes`, auch
Zeitumstellung), `cmd/irrigationd` (`TestPauseStatus`); Konformitaet:
`TestPause` (Node: Abweichung `PAUSE`, 404).

### Wetterfaktor (#115)

Passt die Dauer an den Wasserbedarf der letzten Tage an, statt nur an den
Monat. Standardmaessig ausgeschaltet.

```text
Faktor = (Verdunstung - Regen) / (Referenzwert x Tage)
```

Verdunstung (FAO-Referenzverdunstung ET0) und Regen sind die Summen der
stuendlichen Werte von Open-Meteo ueber die letzten `Tage x 24` Stunden bis
zur letzten vollen Stunde vor dem Start. Erst danach wird auf 0 % bis zur
Obergrenze begrenzt, damit ein Starkregen auf den ganzen Zeitraum wirkt, und
auf ganze Prozent gerundet.
Beispiel mit 3 Tagen und Referenz 5 mm: 12 mm Verdunstung und 3 mm Regen
ergeben (12 - 3) / 15 = 60 %.

| Einstellung (`evapotranspiration` in `GET/POST /api/settings/config`) | Schluessel | Bereich | Standard |
|---|---|---|---|
| `enabled` | `app.evapotranspiration.enabled` | `true`/`false` | `false` |
| `days`, Zeitraum | `app.evapotranspiration.days` | 1 bis 7 | 3 |
| `referenceMm`, Verdunstung pro Tag, fuer die die Basisdauern gelten | `app.evapotranspiration.reference_mm` | 0,5 bis 15 | 5 |
| `maxPercent`, Obergrenze | `app.evapotranspiration.max_percent` | 100 bis 200 | 150 |

Beim Speichern sind alle vier Felder Pflicht.

| Aufruf | Wirkung |
|---|---|
| `GET /api/weather/irrigation-factor` | aktueller Faktor mit Quelle (`season`, `weather`), Rueckfallgrund, Saisonfaktor und Bilanz; die Bilanz auch bei ausgeschaltetem Wetterfaktor. Ruft keine Wetterdaten ab |
| `GET /api/weather/reference-evapotranspiration` | Vorschlag fuer den Referenzwert: mittlere Verdunstung von Juni bis August der letzten fuenf abgeschlossenen Sommer aus `archive-api.open-meteo.com`, fuer den gespeicherten Standort oder `latitude`/`longitude`. Speichert nichts; `502`, wenn das Archiv nicht antwortet |

Festlegungen (vom Product Owner am 2026-12-25 angenommen):

1. **Ersetzt den Saisonfaktor** bei Sequenzen (auch manuell gestartet),
   Zeitplaenen und Daily-Check. Ein Monat mit 0 % (unter 10 %) bleibt
   gesperrt. Manuelle Einzelstarts bleiben unangepasst.
2. **Feuchte-Automatik** behaelt den Saisonfaktor, weil die Messung Regen und
   Verdunstung schon enthaelt.
3. **Zeitraum:** Er sollte mindestens so lang sein wie die groesste Pause
   zwischen zwei Laeufen. Was frueher war, zaehlt nicht; ein ausgefallener
   Lauf wird nicht nachgeholt.
4. **Rueckfall:** Ohne Wetterfaktor gilt der Saisonfaktor, mit sichtbarem
   Hinweis im Dashboard, im Lauf (`factor.fallback`) und im Log.
5. **Kein Pflanzenfaktor:** Unterschiede zwischen Pflanzen stecken in der
   Basisdauer der Zone.

| Rueckfallgrund | Bedeutung |
|---|---|
| `provider` | Der Wetteranbieter liefert keine Verdunstung (OpenWeatherMap) |
| `no_data` | Seit dem Start gab es noch kein erfolgreiches Wetter-Update |
| `stale_data` | Das letzte erfolgreiche Update ist zwei Stunden oder laenger her |
| `incomplete` | Im Zeitraum fehlen Werte |

Mindestfaktor (10 %) und Mindestdauer (2 Minuten) gelten wie beim
Saisonfaktor; der Grund heisst dann `Wetterfaktor zu niedrig (x%)`. Bei
Tasmota-Zonen verlaengert der Wetterfaktor hoechstens bis eine Minute unter
den Sollwert `app.tasmota.pulse_time_minutes`, beim Standard von 15 also bis
14 Minuten: Das Geraet schliesst das Ventil nach `PulseTime` selbst, und die
Reserve entspricht A2 aus #114. Eine laengere Basisdauer wird nicht gekuerzt,
aber auch nicht verlaengert.

Grenzen: Regen und Verdunstung sind Modellwerte fuer den Standort, keine
Messung im Garten; ein oertliches Gewitter kann fehlen. Die Wetterregeln
(Regenprognose, Temperatur), Pause und Wintersperre gelten unveraendert.

Es gibt keine neue Migration, aber neue Einstellungsschluessel: Ein aelteres
Go-Backend startet mit dieser Datenbank nicht mehr und lehnt neue Backups ab.

Tests: `internal/weather` (`balance_test.go`), `internal/irrigation`
(`factor_test.go`), `internal/api` (`evapotranspiration_test.go`);
Konformitaet: `TestWeatherFactor` (Node: Abweichung `WEATHER-FACTOR`, 404).

### Regenwahrscheinlichkeiten im Detail (BE-09)

`forecast.daily` bleibt fuer Bestandsclients ein Zahlenarray mit der
bisherigen Bedeutung, die aber keine Kalendertage beschreibt:

| Provider | `daily` (Legacy) |
|---|---|
| Open-Meteo | 4 Werte: Maximum je rollierendem 24-Stunden-Fenster ab der naechsten vollen Stunde; ein Fenster ohne Werte ergibt 0 |
| OpenWeatherMap | 3 Werte: Maximum ueber den konfigurierten Prognosezeitraum, danach die Platzhalter `0, 0` |

Neu und additiv ist `forecast.dailyPeriods`: zu jedem Wert von `daily` ein
Eintrag mit demselben Index.

| Feld | Bedeutung |
|---|---|
| `start`, `end` | Fenster als Zeitpunkte mit Offset in `IRRIGATION_TIMEZONE`, `end` ausschliesslich und immer 24 Stunden nach `start` |
| `kind` | `rolling_24h`: 24 Stunden ab `start`, kein Kalendertag |
| `hours` | Stunden des Fensters, fuer die der Provider einen Wert geliefert hat (OpenWeatherMap: 3 je Eintrag), 0 bis 24 |
| `available` | `true`, sobald es mindestens einen Wert gibt |
| `rainProbability` | hoechste Wahrscheinlichkeit in Prozent, `null` ohne Wert, nie ein erfundenes 0 % |

Ein teilweise gefuelltes Fenster ist verfuegbar, aber `hours` ist kleiner
als 24; die GUI kann es dann als unsicher kennzeichnen. Fuer Kalendertage
traegt `dailyForecast[]` (nur Open-Meteo) zusaetzlich
`precipitationProbabilityMax` aus `precipitation_probability_max`, ohne Wert
`null`.

Festlegungen (vom Product Owner am 2026-12-09 freigegeben):

1. **Open-Meteo fragt einen Tag mehr ab** (`forecast_days` = max(Tage + 1, 5)
   statt max(Tage + 1, 4)). Vorher war das vierte Fenster je nach Uhrzeit
   abgeschnitten (um 18 Uhr nur 6 Stunden); jetzt hat es immer 24 Stunden.
   Dadurch aendert sich nur `daily[3]`, das die alte GUI nicht anzeigt.
   `dailyForecast` behaelt die bisherige Zahl von Tagen (max(Tage + 1, 4)
   ab heute).
2. **OpenWeatherMap ruft mindestens 24 Eintraege ab** (drei Tage zu je acht
   Dreistundenwerten). Daraus entstehen drei echte 24-Stunden-Fenster ab
   jetzt; ein Eintrag gehoert zu dem Fenster, in dem sein Zeitpunkt liegt.
   `rainProbability`, `willRain`, die Regenmengen und `daily` rechnet das
   Backend weiter nur aus den ersten Tage x 8 Eintraegen. Bestandswerte und
   die wetterbedingte Sperre bleiben so unveraendert. Bei mehr als einem
   konfigurierten Tag kann `dailyPeriods[0].rainProbability` daher kleiner
   sein als `daily[0]`, weil dieser Wert den ganzen Zeitraum abdeckt.
3. **Sommer-/Winterzeit:** Die Fenster zaehlen wie bisher 24 Stundenwerte
   ab der naechsten vollen Stunde; `start` ist der Zeitpunkt des ersten
   Werts, `end` liegt 24 echte Stunden spaeter. Das setzt voraus, dass
   Open-Meteo mit `timezone=auto` Werte in Schritten von einer echten
   Stunde liefert, die lokale Uhrzeit bei der Umstellung also springt oder
   sich wiederholt; der Unit-Test bildet das nach. Beispiel: Das Fenster ab
   24.10.2026 12:00 (+02:00) endet am 25.10.2026 um 11:00 (+01:00).
   OpenWeatherMap liefert UTC-Zeitstempel, dort gibt es keine Mehrdeutigkeit.
4. **Die wetterbedingte Sperre aendert sich nicht.** Sie verwendet weiter
   nur `rainAmountForecastMm` und die Temperatur, nicht `daily`.

Tests: `internal/weather` (Fenster, fehlende Werte, kurze Prognose,
Zeitumstellung, OpenWeatherMap-Bestandswerte) und die API-Konformitaetstests
`TestWeatherDailyPeriods` und `TestWeatherDailyPeriodsOpenWeatherMap`
(Node: Abweichung `BE-09-DAILY-PERIODS`).

### Gruende der Wettersperre (BE-12, Schritt 5.8)

`GET /api/weather/status` behaelt alle bisherigen Felder mit ihrer
Bedeutung und erhaelt additiv das Objekt `restriction`. Es erklaert, warum
das Wetter die Automatik erlaubt, sperrt oder aussetzt, und widerspricht
`automaticIrrigation` nie:

| `reason` | `automaticIrrigation` | Bedeutung |
|---|---|---|
| `none` | `allowed` | aktuelle Daten, keine Wetterregel greift |
| `rain` | `blocked` | `rainForecastMm` >= `rainThresholdMm` (Regen wird vor der Temperatur geprueft) |
| `temperature` | `blocked` | `temperatureCelsius` < `minimumTemperatureCelsius`; gleich dem Minimum ist erlaubt |
| `setup_incomplete` | `suspended` | Einrichtung nicht abgeschlossen (`initialized` false); hat Vorrang vor allen anderen Gruenden |
| `no_data` | `suspended` | seit Start oder `clear-cache` kein erfolgreiches Update |
| `stale_data` | `suspended` | letztes erfolgreiches Update mindestens zwei Stunden alt (ab `staleAfter`) |
| `invalid_settings` | `suspended` | Regen-/Temperaturregeln ungueltig: Schwelle nicht endlich oder negativ, Prognosetage keine ganze Zahl 1..5, Minimum nicht endlich |
| `invalid_data` | `suspended` | Regenmenge oder Temperatur der Wetterdaten nicht endlich |

Die Werte sind stabile API; neue Gruende waeren eine Vertragsaenderung.
Es gilt der erste zutreffende Grund in der Reihenfolge der Tabelle ab
`setup_incomplete`, danach `rain` vor `temperature`. Diese Festlegungen
hat der Product Owner im Review von PR #42 angenommen (2026-12-09, Plan 5.8
"Entschieden").

| Feld | Bedeutung |
|---|---|
| `rainForecastMm`, `temperatureCelsius` | Werte der gecachten Daten, die die Regeln pruefen (`forecast.rainAmountForecastMm`, `current.temperature`); `null`, solange die Daten nicht aktuell sind (`weatherServiceAvailable` false) |
| `rainThresholdMm`, `forecastDays`, `minimumTemperatureCelsius` | konfigurierte Regeln, auch wenn ungueltig; `null` nur, wenn keine endliche Zahl |
| `staleAfter` | `lastSuccessfulUpdate` + zwei Stunden (ISO 8601, UTC); ab diesem Zeitpunkt gilt `stale_data`, wenn kein neueres Update gelingt; `null` ohne erfolgreiches Update |
| `outageGraceMinutes` | die Zweistundenfrist in Minuten (120) |

Die Gruende sind dieselben, die `Check` fuer Daily-Check und
Feuchte-Automatik verwendet; das Verhalten der Automatik aendert sich
nicht. Ein `invalid_data` war vorher bereits `suspended` und wird im Log
wie bisher als ungueltige Wetterregel gemeldet.

**Grenzen.** `restriction` beschreibt nur die Wetterregeln. Es ist keine
Aussage ueber die Wintersperre, ueber einzelne Zonen (Feuchte, Saisonfaktor,
Aktivierung) oder darueber, ob ein kuenftiger Lauf stattfindet oder gelingt.
Die Wintersperre bleibt getrennt unter `GET /api/settings/winter-mode` und
MQTT `<baseTopic>/status/winter-mode` erkennbar; sie aendert
`GET /api/weather/status` nicht. Zwischen zwei Abrufen kann der Status
veralten; die Automatik prueft das Wetter beim Lauf erneut.

Tests: `internal/weather` (`TestStatusRestriction*`: Grenzwerte von Regen
und Temperatur, ungueltige Regeln, Zweistundenfrist eine Sekunde davor und
genau an der Grenze, Einrichtung, JSON-Form; `TestEvaluateBoundaries` fuer
`invalid_data`), `internal/api` (`TestWeatherRoutes`, auch unveraenderter
Status unter Wintersperre) und die API-Konformitaetstests
`TestWeatherStatus` und `TestWeatherUnavailable` (Node: Abweichung
`BE-12-WEATHER-REASON`).

## Routen in Schritt 6

`GET /api/weather/status`, `GET /api/weather/current`,
`GET /api/weather/forecast`, `GET /api/weather/forecast-hourly`,
`GET /api/weather/complete`, `POST /api/weather/test`,
`POST /api/weather/refresh`, `POST /api/weather/clear-cache`,
`GET /api/weather/irrigation-factor`,
`GET /api/weather/reference-evapotranspiration` (beide #115).

## Restliche Routen (Schritt 7)

`POST /api/backup/export`, `POST /api/backup/import`,
`POST /api/database/reset`, `GET /api/zones/control-stats`,
`POST /api/setup/test-connection`, `POST /api/mqtt/test`,
`POST /api/mqtt/clear-retained`, `POST /api/tasmota/test`,
`POST /api/tasmota/query-all`.

**Oberflaeche.** Das Backend liefert keine GUI, kein Wall-Panel und keine
Dokumentationsseiten mehr aus; auch `/docs/openapi.yaml` antwortet mit 404.
Diese Funktionen bietet der separate Viewer an ([VIEWER.md](VIEWER.md)).
Unbekannte `/api`-Pfade antworten weiterhin mit 404.

**Antwort-Header.** Wie im Node-Backend (`cors()`, `helmet()` ohne
Content-Security-Policy) tragen alle Antworten
`Access-Control-Allow-Origin: *`, `X-Content-Type-Options: nosniff`,
`X-Frame-Options: SAMEORIGIN` und `Referrer-Policy: no-referrer`;
CORS-Preflight-Anfragen (`OPTIONS`) werden mit 204 beantwortet.

**Export.** Der Export enthaelt Zonen (alle Spalten, also auch
`moisture_updated_at`), Sequenzen und Zeitplaene wie im Node-Backend, wird
zusaetzlich die Anwendungseinstellungen unter `settings` (ohne internen
Migrationsmarker) einschliesslich Wetter-API-Key. Loxone-/MQTT-Umgebungswerte
sind nicht enthalten. Die Daten werden in einer Lesetransaktion gelesen und als
`export_<Zeitstempel>.json` in `IRRIGATION_EXPORT_DIR` geschrieben (ueber
eine temporaere Datei, damit nie ein halber Export unter dem endgueltigen
Namen liegt; Dateimodus 0600). `?download=1` liefert den Export zusaetzlich
als Download. Alte Exportdateien werden wie im Node-Backend nicht aufgeraeumt.

**Import.** Der Import ersetzt Zonen, Sequenzen und Zeitplaene in einer
Transaktion und behaelt die IDs. Wenn `data.settings` enthalten ist, werden
die validierten App-Einstellungen in derselben Transaktion wiederhergestellt
und anschliessend im laufenden Prozess aktualisiert. Backups ohne dieses
optionale Feld behalten die aktuellen App-Einstellungen. Abweichend vom
Node-Backend:

1. `data.zones`, `data.sequences` und `data.schedules` muessen Arrays sein,
   jeder Eintrag ein Objekt, IDs positive ganze Zahlen ohne Doppelte und die
   `sequence_id` eines Zeitplans muss im Import vorkommen; sonst 400 und
   nichts geaendert. Im Node-Backend loeschte ein fehlendes Array still alle
   Eintraege dieser Art, und ein Zeitplan ohne Sequenz liess sich einspielen.
2. Zonen, die im Import vorkommen, werden an Ort und Stelle aktualisiert;
   nur Zonen, die fehlen, werden geloescht. Das Go-Backend prueft
   Fremdschluessel (das Node-Backend schaltet sie nicht ein); Loeschen und
   Neuanlegen wie im Node-Backend wuerde deshalb den Zonenbezug der
   Historie (`zone_id`) verlieren. Fuer geloeschte Zonen bleibt der Name in
   der Historie, `zone_id` wird `null` wie beim Loeschen einer Zone.
3. `is_active` wird nicht aus dem Backup uebernommen, sondern auf 0 gesetzt:
   der Ventilzustand ist Laufzeitzustand, kein Datenbestand.
4. Solange eine Bewaesserung laeuft oder ein Ventil nicht sicher geschlossen
   ist, wird der Import mit 409 abgelehnt; erst alle Zonen stoppen.
5. Nach dem Import werden Zeitplaene und Daily-Check neu eingeplant.

**Datenbank zuruecksetzen.** Das Node-Backend registriert
`POST /api/database/reset` im Betrieb (`NODE_ENV=production`) nicht. Das
Go-Backend bietet die Route nur mit `IRRIGATION_DATABASE_RESET=true` an
(fuer Test- und Entwicklungsumgebungen), sonst 404. Sie loescht dieselben
Tabellen wie das Node-Backend und legt sie mit den Standardzeilen neu an;
die Saisonfaktoren und App-Einstellungen in der `config`-Tabelle bleiben
erhalten. Waehrend einer Bewaesserung 409.

**Loxone-Verbindungstest.** `POST /api/setup/test-connection` prueft die
gespeicherten Zugangsdaten mit `GET /dev/cfg/api` und Basic Auth
(5 Sekunden). Host, Benutzer und Passwort muessen gesetzt sein, sonst 400.
Ein Fehlschlag kommt wie im Node-Backend mit 200 und `success:false`; die
Meldung unterscheidet falsche Zugangsdaten (401), fehlende Berechtigung
(403), andere Statuscodes, Zeitueberschreitung und Nichterreichbarkeit
(im Node-Backend kam bei Netzwerkfehlern nur "Verbindung fehlgeschlagen").
Der Host darf wie im Node-Setup mit `http://` oder `https://` angegeben
sein; das gilt jetzt auch fuer das Schalten von Loxone-Zonen.

**MQTT- und Tasmota-Werkzeuge.** `POST /api/mqtt/test` sendet `value` an
`<baseTopic>/sensors/<sensor>/moisture`; `sensor` und `value` sind Pflicht
(400, wie in `openapi.yaml` beschrieben; das Node-Backend sendete ohne
`value` den Text `undefined`). `POST /api/mqtt/clear-retained` loescht
dieselben retained Topics wie das Node-Backend (Systemstatus,
Wintersperre, Pause, Daily-Check, Version, Laufzeit, Status und Detail je Zone).
`POST /api/tasmota/test` fragt `cmnd/<topic>/POWER<relay>` ab und wartet
3 Sekunden auf die Antwort des Geraets (auch fuer Geraete ohne Zone);
`relay` fehlt oder 0: Relais 1, negativ: 400. `POST /api/tasmota/query-all`
fragt alle Tasmota-Relais der Zonen im Hintergrund ab; ohne
MQTT-Verbindung 503 (das Node-Backend meldete Erfolg, ohne etwas zu tun).
Ohne Verbindung antworten alle vier Routen mit 503.

**Steuerungsstatistik.** `GET /api/zones/control-stats` liefert die Anzahl
der Zonen und der aktivierten Zonen je Steuerungsart, `mqtt_required` und
`mqtt_connected`; im Node-Backend war die Route durch
`GET /api/zones/{id}` verdeckt (NODE-02).

## Benachrichtigung ueber Apprise (#116)

Bei Stoerungen schickt das Backend eine kurze HTTP-Meldung an einen
[Apprise-API-Server](https://github.com/caronc/apprise-api). Apprise stellt
sie zu, zunaechst per E-Mail ueber den lokalen SMTP-Relay. Empfaenger und
Zugangsdaten stehen nur in Apprise. Ohne `IRRIGATION_APPRISE_URL` ist die
Benachrichtigung aus.

| Ereignis | Option | Standard | Wann |
|---|---|---|---|
| Ventilfehler | `valveFailure` | an | jeder Schaltfehler nach BE-02 (Start, Stopp, Interlock) sowie Start, Zonen- und Globalstopp, die das Geraet nicht bestaetigt; als Warnung, wenn ein Tasmota-Geraet das Ventil vorzeitig schliesst (#114) |
| Wetterausfall | `weatherOutage` | an | Automatik ausgesetzt, weil seit 2 Stunden Wetterdaten fehlen; Entwarnung, sobald sie wieder da sind |
| Lauf unterbrochen | `runInterrupted` | an | ein Neustart oder Absturz des Backends hat einen Lauf beendet; gemeldet beim naechsten Start, je Lauf einmal |
| Daily-Check | `dailyCheck` | aus | Ergebnis jedes automatischen Daily-Checks |

Die Auswahl steht in den Fachoptionen `app.notifications.*`
(`{"notifications":{"dailyCheck":true}}` ueber `POST /api/settings/config`,
nicht gesendete Ereignisse bleiben unveraendert) und wirkt sofort. Aeltere
Datenbanken und Backups ohne die Optionen erhalten den Standard; umgekehrt
lehnt eine aeltere Backend-Version Datenbanken und Backups mit den Optionen
ab, wie schon bei `app.moisture.enabled`.

**Zustellung.** Der Versand laeuft getrennt von der Ventilsteuerung und haelt
sie nie auf. Scheitert der erste Versuch, folgen 3 Wiederholungen im Abstand
von 2 Minuten; danach wird die Meldung verworfen und als Fehler protokolliert
(`notification not delivered, given up`). Wartende Meldungen liegen nur im
Speicher und gehen bei einem Neustart verloren. Als Erfolg gilt nur HTTP 200.
Apprise antwortet mit 424, sobald ein Ziel scheitert: Bei mehreren Zielen kann
eine Wiederholung auf den schon belieferten Kanaelen doppelt ankommen. Die
Adresse erscheint weder im Log noch in API-Antworten.

**Daily-Check.** Der Betreff nennt das Ergebnis, der Text den Grund mit
Werten, z. B. `Daily-Check: nicht bewässert, Regen erwartet` mit `Erwarteter
Regen in den nächsten 2 Tagen: 8,4 mm. Ab 5 mm wird nicht bewässert.`
Unterschieden werden Regen, Temperatur, fehlende oder ungueltige Wetterdaten,
ungueltige Wetterregeln, unvollstaendige Einrichtung, Wintersperre und Pause
mit Ende. Zonen mit demselben Grund stehen in einer Zeile. Fehler und Gruende,
um die man sich kuemmern muss, kommen als Warnung.

**Zusammenfassen.** Derselbe Ventilfehler derselben Zone wird sofort gemeldet,
Wiederholungen innerhalb einer Stunde werden gezaehlt und am Ende der Stunde
in einer Meldung zusammengefasst. Fallen mehrere Zonen aus, etwa weil MQTT
nicht verbunden ist, kommt je Zone eine Meldung.

**Wetterausfall.** Das Backend prueft den Wetterstatus jede Minute. Bei
aktiver Wintersperre und waehrend einer Pause (#117) wird kein Ausfall
gemeldet, weil die Automatik ohnehin ruht; dauert er danach noch an, folgt die
Meldung. Nach einem Neustart waehrend eines Ausfalls beginnen die 2 Stunden neu;
eine Entwarnung fuer den Ausfall davor entfaellt.

**Testnachricht.** `POST /api/notifications/test` sendet einmal ohne
Wiederholung: 200 bei Erfolg, 400 ohne `IRRIGATION_APPRISE_URL`, 502 mit
Grund, wenn Apprise oder ein Ziel nicht erreichbar ist.

**Einrichten.** In der `.env` neben `docker-compose.yml`:

```sh
IRRIGATION_APPRISE_URL=http://apprise:8000
APPRISE_STATELESS_URLS=mailto://relay.lan:25?from=bewaesserung@example.at&to=du@example.at
```

Danach `docker compose --profile viewer --profile apprise up -d` und im Viewer
unter „Einstellungen“, Reiter „Anlage“, eine Testnachricht senden. Der Relay
muss vom Docker-Host ohne Anmeldung Mails annehmen; laeuft er auf demselben
Host, dessen LAN-Adresse eintragen, nicht `localhost`. Weitere Ziele kommen
durch Komma getrennt dazu ([Dienste](https://appriseit.com/services/)).
Der Container hat keinen Port am Host, weil dieses Profil keine Anmeldung
verlangt.

**Vorhandener Apprise-Server.** Wer schon einen Apprise-Server betreibt, laesst
das Profil weg und traegt dessen Adresse ein, z. B. fuer eine in der
Apprise-Oberflaeche gespeicherte Konfiguration `apprise` mit einem
Mail-Eintrag, der das Tag `mail` hat:

```sh
IRRIGATION_APPRISE_URL=https://admin:<Passwort>@apprise.example.at/notify/apprise?tag=mail
```

- **Anmeldung:** Mit `APPRISE_AUTH_REQUIRED=yes` am Apprise-Server gehoeren
  `APPRISE_USER` und `APPRISE_PASSWORD` in die Adresse. Sonderzeichen im
  Passwort werden kodiert, z. B. `/` als `%2F`, `@` als `%40`, `$` als `%24`.
- **Schluessel:** `/notify/<Schluessel>` waehlt die gespeicherte
  Konfiguration. Ohne Pfad ruft das Backend `/notify` auf; dann gelten nur die
  Empfaenger aus der Umgebungsvariable `APPRISE_STATELESS_URLS` des
  Apprise-Servers.
- **Tag:** Haben die Eintraege ein Tag, muss es mit `?tag=<Tag>` genannt
  werden; `?tag=all` erreicht alle Eintraege.

Eine geaenderte `.env` gilt erst nach `docker compose up -d` mit den benutzten
Profilen; `docker compose restart` uebernimmt sie nicht.

| Antwort auf die Testnachricht | Ursache |
|---|---|
| HTTP 400 | Aufruf ohne Schluessel, und `APPRISE_STATELESS_URLS` ist am Apprise-Server leer oder ungueltig (z. B. ohne `mailto://` oder `from=`) |
| HTTP 401 | Apprise verlangt eine Anmeldung; Benutzer oder Passwort fehlen in der Adresse oder sind falsch |
| HTTP 404 | Aufruf mit einem Schluessel, den Apprise nicht kennt |
| Ziel nicht erreicht (HTTP 424) | Relay oder Dienst nicht erreichbar, oder das Tag in der Adresse fehlt |

Den genauen Grund nennt das Log des Apprise-Containers.

Festlegungen C1 bis C4 vom Product Owner am 2026-12-25 bestaetigt (#116).

## Abweichungen zum Node-Backend

| Bereich | Node-Backend | Go-Backend |
|---|---|---|
| `GET /api/logs` | Zeilen aus `logs/app.log` seit Anlage der Datei | Ringpuffer seit dem letzten Start (E-12); nur INFO, WARN und ERROR, Debug-Ausgaben nur auf stdout |
| Saisonfaktoren `POST /bulk` | Teilaenderung bei ungueltigem Wert (BE-08) | 400, kein Monat geaendert |
| Konfiguration speichern | Fachkonfiguration in JSON-Datei | Wetter-/Setup-Einstellungen in SQLite |
| `POST /api/mqtt/config` | Laufzeitwerte nicht dauerhaft gespeichert | Schreibversuch abgelehnt (HTTP 409); Werte nur aus Env |
| `GET /api/settings/control-methods` | HTTP 500 (NODE-01) | 200 wie dokumentiert |
| Ungueltige Konfigurationsdatei | Start mit leerer Konfiguration | Fehler bei ungueltiger Legacy-Migration; neue Installationen benoetigen keine Datei |
| Aktueller Monat der Saisonfaktoren | Zeitzone des Containers (`TZ`) | `IRRIGATION_TIMEZONE` (E-08) |
| Schaltfehler beim Start/Stopp | Erfolg, Zone als aktiv gespeichert (BE-02) | HTTP 502, `success:false`, Zone bleibt inaktiv |
| Schaltfehler automatischer Ablaeufe | nur im Log | zusaetzlich WebSocket `zone_error` (BE-02) |
| Status nach unbestaetigtem Tasmota-Befehl | MQTT-Status und `zone_update` melden den angeforderten Zustand | kein Status; MQTT-Status folgt der Geraetemeldung (BE-02) |
| Ventilzustand | nur `is_active` | zusaetzlich `valve_state` (`on`, `off`, `uncertain`) in Zonenliste und -detail (BE-02) |
| Daily-Check-Ergebnis | Schaltfehler nicht erkennbar | `error` an der Zone, Zahl der Fehler im Grund (BE-02) |
| Tasmota ohne Rueckmeldung | Erfolg ohne Hinweis | Erfolg mit `confirmed:false` (E-03) |
| Interlock | alte Zone wird in der Datenbank auch bei Fehlschlag als aus gefuehrt | neue Zone startet nur, wenn die alte nachweislich aus ist |
| Globalstopp | Daily-Check und laufende Sequenzschritte laufen weiter (BE-01) | alle Laeufe abgebrochen, auch Automatik in Vorbereitung; Teilfehler als HTTP 502 mit `failed_zones` |
| Einzelstopp einer Zone aus einem Ablauf | nur die Zone | der ganze Ablauf (E-04) |
| Programmende | Ventile bleiben offen | alle Ventile werden abgeschaltet |
| Tasmota-Geraet schaltet waehrend eines Laufs selbst ab | nicht erkennbar | Schritt `failed` mit tatsaechlicher Dauer (#114) |
| Start nach einem Absturz | offene Ventile bleiben offen | als aktiv gespeicherte Zonen werden abgeschaltet, mit Wiederholung bis zum Erfolg (#114) |
| `POST /api/zones` | ignoriert Steuerungsart, legt `tasmota` ohne Topic an (BE-03) | Steuerungsart und Ziel Pflicht, sonst 400 (E-05) |
| Tasmota-Rueckmeldungen | nur fuer beim Verbinden bekannte Geraete (NEW-01) | fuer alle Geraete |
| `PUT /api/zones/{id}` | speichert ungeprueft | Schwell-/Optimalwert 0..100, Schwelle nicht ueber Optimalwert, Dauer ab 1, sonst 400 |
| Feuchtestatus | nicht vorhanden; 0 neuer Zonen sieht wie eine Messung aus | `moisture_status`, `moisture_updated_at` (BE-05) |
| `POST /api/sequences` | speichert Schritte ungeprueft (NODE-03) | Zone muss existieren, Dauer ganze Minuten ab 1, sonst 400 |
| `POST/PUT /api/schedules` | `enabled:true` und unbekannte Sequenz: 500; ungueltige Tage/Uhrzeit gespeichert (NODE-03) | `enabled` als Boolean oder 0/1; Tage 0..6, Uhrzeit HH:MM, Sequenz muss existieren, sonst 400 |
| Saisonfaktor im Daily-Check-Einzelzonenmodus | mindestens 1 Minute, auch bei 0 % (BE-06) | Regel aus E-07: 0 % und unter 10 % giessen nicht |
| Sequenzstart | stoppt vorab alle Zonen, auch bei nur uebersprungenen Schritten | Interlock erst beim ersten Schritt, der laeuft |
| Feuchte-Automatik | alle Zonen, auch deaktivierte; Faktor nicht beruecksichtigt; alle faelligen Zonen werden fast gleichzeitig gestartet, der Interlock laesst nur die letzte laufen | nur aktivierte Zonen; Saisonanpassung (E-07); nacheinander in einem Lauf mit 5 Sekunden Pause |
| Daily-Check-Zeit | ohne Zeitzonenoption (Zeitzone des Containers) | `IRRIGATION_TIMEZONE` (E-08); ungueltige Uhrzeit: nicht eingeplant, Fehler im Log |
| Sommer-/Winterzeit | Verhalten von `node-cron` | fehlende Uhrzeit eine Stunde spaeter, doppelte einmal (Abschnitt Scheduler) |
| Historie eines Zeitplans | `trigger_type` ohne Zeitplanbezug | `schedule`/`schedule_<id>` |
| Daily-Check-Ergebnis | ohne Hinweis zu fehlenden Messwerten | zusaetzlich `hint` je Zone und `run_id` |
| Feuchte per MQTT | jeder Zahlenwert wird gespeichert, auch ausserhalb 0..100 und mit Nachkommastellen | gerundet; Werte ausserhalb 0..100 verworfen |
| `<baseTopic>/status/system` beim Beenden | bleibt `Online` (Last Will nur bei Verbindungsabbruch) | `Offline` |
| Wettervorhersage `dailyForecast` | "heute" nach UTC-Datum | "heute" in `IRRIGATION_TIMEZONE` |
| Regenwahrscheinlichkeiten | nur `forecast.daily`; fehlende Werte und OpenWeatherMap-Platzhalter als 0 (BE-09) | zusaetzlich `forecast.dailyPeriods` mit Zeitraum, Abdeckung und `null` ohne Wert; `dailyForecast[].precipitationProbabilityMax` |
| Wetterabfrage | Open-Meteo max(Tage + 1, 4) Tage, OpenWeatherMap Tage x 8 Eintraege | Open-Meteo max(Tage + 1, 5) Tage, OpenWeatherMap mindestens 24 Eintraege (BE-09) |
| WebSocket-Port belegt | Programm bricht ab | Programm startet nicht, Fehler im Log |
| `GET /api/zones/control-stats` | 400, verdeckt durch `/zones/{id}` (NODE-02) | 200 wie dokumentiert |
| `POST /api/backup/import` | fehlende Listen loeschen still alle Eintraege dieser Art; Zeitplan ohne Sequenz moeglich; `is_active` aus dem Backup | Listen Pflicht, Pruefung vorab (400); Zonen an Ort und Stelle aktualisiert; `is_active` 0; 409 waehrend einer Bewaesserung |
| `POST /api/database/reset` | im Betrieb 404 | 404, ausser `IRRIGATION_DATABASE_RESET=true`; 409 waehrend einer Bewaesserung |
| `POST /api/mqtt/test` ohne `value` | sendet `undefined` | 400 |
| `POST /api/tasmota/query-all` ohne MQTT | 200, keine Abfrage | 503 |
| Verzeichnis ohne `index.html` | 404 | 404 (keine Auflistung) |
| `GET /api/scheduler/timezones` | nicht vorhanden (404) | effektive IANA-Zeitzonen von Wochenzeitplaenen und Daily-Check (BE-10) |
| Laufstatus `GET /api/runs`, `/api/runs/{id}` | nicht vorhanden (404); Sequenz- und Zeitplanstart ohne Lauf-ID | aktive Laeufe und Historie in SQLite (30 Tage, hoechstens 500 Abschluesse), `run_id` in Startantworten, beim Neustart `interrupted` (BE-11) |
| `GET /api/weather/status` | kein Grund: Regen, Temperatur, ungueltige Regeln und fehlende/veraltete Daten nicht unterscheidbar | zusaetzlich `restriction` mit `reason`, Werten, Schwellen, `staleAfter` und `outageGraceMinutes` (BE-12) |
| Bewaesserungsdauer | nur Saisonfaktor des Monats | auf Wunsch Wetterfaktor aus Verdunstung und Regen; `GET /api/weather/irrigation-factor`, `GET /api/weather/reference-evapotranspiration`, `evapotranspiration` in der Konfiguration, `factor` im Laufstatus (#115) |

Beibehalten wird auch, dass das Speichern eines Saisonfaktors dessen
Beschreibung leert.

## Tests

```sh
go test -race -count=1 ./...
```

Die Unit-Tests decken Konfiguration (Schreibfehler, Neustart, altes Format),
Migrationen auf leerer und auf der anonymisierten Bestandsdatenbank,
Transaktionsabbruch bei ungueltigem Saisonwert, den Ablaufsteuerer mit
kuenstlicher Uhr, die Fachlogik tabellengetrieben (Feuchte 0, 100, gleich
Schwelle, fehlender Sensor, Saisonfaktor mit Rundung und Mindestdauer), den
Scheduler ueber Zeitzonen und Sommer-/Winterzeit, die Wetterentscheidung an
den Grenzwerten, das Parsen aufgezeichneter Antworten beider Provider
(`internal/weather/testdata`), die MQTT-Zuordnung, Daily-Check (auch
BE-06: Faktor 0 % giesst nicht), Zeitplaene und Feuchte-Automatik mit
kuenstlicher Uhr und die Routen ab, auch Export und Import (Rundlauf,
Historienbezug, Ablehnungen), Loxone-Verbindungstest gegen einen
Test-Server, Tasmota-Abfrage mit simuliertem Geraet und die statischen
Seiten. Fuer BE-02 kommen die Fehlermeldung je Lage (Start, Interlock,
Stopp am Schrittende, Einzel- und Globalstopp), der Status nur fuer
bekannte Zustaende, `valve_state` und die Fehler im Daily-Check-Ergebnis
dazu (Tabelle "Schaltfehler im Detail"). Der Geraetesimulator kennt dafuer
den Tasmota-Modus `stuck`: Das Relais bleibt, wie es ist, und das Geraet
meldet den alten Zustand. Die API-Konformitaetstests laufen in CI vollstaendig
gegen das Go-Backend, siehe [README der Suite](../test/conformance/README.md).
Der fruehere Umstellungstest ist in der Repository-Historie erhalten.
