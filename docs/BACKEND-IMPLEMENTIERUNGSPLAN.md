# Implementierungsplan fuer das Smart-Irrigation-Backend in Go

## 1. Ziel und Geltungsbereich

Dieser Plan ordnet die Portierung des Backends von Node.js nach Go in
abgrenzbare Schritte. Das Go-Backend ersetzt das Node-Backend vollstaendig
und erhaelt dessen REST- und WebSocket-Schnittstelle gemaess der
[Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md), Abschnitte 7 und 8.
Die [Backend-Issue-Vorschlaege](BACKEND-ISSUES-WEB-GUI.md) BE-01 bis BE-12
werden nicht mehr im Node-Code korrigiert, sondern sind Anforderungen an das
Go-Backend. Der Plan ergaenzt den
[Implementierungsplan der Web-GUI](WEB-GUI-IMPLEMENTIERUNGSPLAN.md).

Grundsaetze:

- **API-Spezifikation erhalten:** Pfade, Methoden, Felder, Datentypen, Statuscodes und
  WebSocket-Ereignisse bleiben wie spezifiziert. Der neue Viewer und
  bestehende Automationen funktionieren ohne Aenderung mit beiden Backends.
- **Gewollte Abweichungen sind benannt:** Wo ein BE-Item beobachtbares
  Verhalten korrigiert (etwa `success:false` bei fehlgeschlagener
  Ventilsteuerung), wird die Abweichung je Item entschieden, dokumentiert und
  als erwartete Differenz getestet. Alles andere ist ein Portierungsfehler.
- **Erweiterungen sind additiv:** Neue Felder oder Endpunkte (BE-09 bis BE-12)
  ergaenzen die API-Spezifikation und ersetzen nichts.
- **Bestandsdaten bleiben nutzbar:** Datenbank und Konfigurationsdatei
  bestehender Installationen werden uebernommen; ein Rueckfall auf das
  Node-Backend bleibt bis zur Abnahme moeglich.
- **Getrennte Programme:** Viewer und Backend bleiben getrennte Programme und
  Images. Der Viewer greift nicht direkt auf die Datenbank zu und enthaelt
  keinen eigenen Scheduler (GUI-Spezifikation 11.6, A26).

Die Node-Version ist eingefroren: Sie bleibt bis zur Umstellung produktiv,
erhaelt aber keine Korrekturen oder Erweiterungen mehr. Ihr Image entsteht
ausserhalb dieses Repositorys; GitHub veroeffentlicht nur noch das Go-Backend
und baut das Node-Backend allein als Referenz der API-Konformitaetstests
(festgelegt 2026-12-08). Alle notwendigen
Verbesserungen werden ausschliesslich im Go-Backend umgesetzt.

```text
Heute:      Browser --> Viewer (Go) --> Backend (Node)  --> Loxone / MQTT / Tasmota
Umstellung: Browser --> Viewer (Go) --> Backend (Go)    --> Loxone / MQTT / Tasmota
            (gleiche Ports, Pfade, Datenbank und Konfiguration)
```

## 2. Grundlagen und Referenzen

| Dokument | Verwendung |
|---|---|
| [Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md), Abschnitte 7 und 8 | Verbindliche API-Spezifikation (REST und WebSocket) zwischen Backend und Frontend fuer den GUI-Core. |
| [API-Dokumentation](API.md) und [OpenAPI](../api/openapi.yaml) | Endpunkte ausserhalb des GUI-Core, die Automationen nutzen koennen. |
| [Backend-Issue-Vorschlaege](BACKEND-ISSUES-WEB-GUI.md) | Akzeptanzkriterien BE-01 bis BE-12 als Anforderungen an das Go-Backend. |
| Node-Backend unter `src/` | Referenzimplementierung fuer alles, was die Dokumente nicht festlegen; bekannte Fehler laut BE-Liste ausgenommen. |
| [Web-GUI-Implementierungsplan](WEB-GUI-IMPLEMENTIERUNGSPLAN.md) | Reihenfolge des Viewers, Stufenmodell (Port 8030, Service-Accounts), Deployment. |
| PMSS: [Design](https://github.com/Noschvie/phylax-mqtt-security-service/blob/300bc4d7d92af79e26c5664c2ba9b0f49f16821f/docs/phylax-mqtt-security-service-design.md) (7.3, 7.6 bis 7.9), [Implementierungsplan](https://github.com/Noschvie/phylax-mqtt-security-service/blob/300bc4d7d92af79e26c5664c2ba9b0f49f16821f/docs/pmss-implementation-plan.md), [Workflows](https://github.com/Noschvie/phylax-mqtt-security-service/blob/300bc4d7d92af79e26c5664c2ba9b0f49f16821f/.github/workflows), [Dockerfile](https://github.com/Noschvie/phylax-mqtt-security-service/blob/300bc4d7d92af79e26c5664c2ba9b0f49f16821f/Dockerfile) | Vorlage fuer die allgemeinen Rahmenbedingungen in Abschnitt 3; festgelegt auf Commit `300bc4d`. Spaetere Aenderungen gelten nicht automatisch. |
| phylax-syslog-service: [README](https://github.com/Noschvie/phylax-syslog-service/blob/3432cdbd5a283ffa6be04358599ec7a8fc5dce57/README.md), [Deployment](https://github.com/Noschvie/phylax-syslog-service/blob/3432cdbd5a283ffa6be04358599ec7a8fc5dce57/docs/deployment.md) | Zentrales Logziel nach 3.1; festgelegt auf Commit `3432cdb`. |

## 3. Rahmenbedingungen

Die allgemeinen Rahmenbedingungen werden vom Phylax MQTT Security Service
(PMSS) uebernommen und nicht neu erfunden. Abweichungen gibt es nur, wo
Irrigation andere Anforderungen hat; sie sind in der rechten Spalte genannt.

| Bereich | Festlegung (aus PMSS) | Anpassung fuer Irrigation |
|---|---|---|
| Sprache und Version | Go, jeweils aktuelle Minor-Version (derzeit 1.27); Wechsel auf die naechste Minor-Version bewusst in `go.mod` und Dockerfile gemeinsam | keine |
| Abhaengigkeiten | So weit wie moeglich Standardbibliothek; kleine, pruefbare Abhaengigkeitsliste | Zusaetzlich noetig: SQLite-Treiber ohne cgo (`modernc.org/sqlite`), WebSocket ueber `coder/websocket`, eigener Scheduler statt Cron-Bibliothek (E-02) |
| HTTP | `net/http` mit `http.ServeMux` und Methoden-/Pfadmustern (`r.PathValue`), kein Web-Framework | Pfade, Statuscodes und Fehlerformen der bestehenden API-Spezifikation; PMSS-`problem+json` wird fuer bestehende Endpunkte nicht uebernommen |
| MQTT | Eclipse Paho Go, MQTT 5, `autopaho` fuer Verbindungsaufbau und Reconnect, keine eigene Reconnect-Schicht | Broker muss MQTT 5 unterstuetzen (Mosquitto 2 tut das); Tasmota-Geraete bleiben davon unberuehrt |
| Nebenlaeufigkeit | Goroutinen, Channels und `context.Context` fuer Timeouts und Abbruch | Grundlage des Ablaufsteuerers (5.4) |
| Projektstruktur | `cmd/<programm>/`, `internal/<paket>/`, `api/openapi.yaml`, `test/integration/`, `docs/` | Festgelegt (E-01): ein Go-Modul in diesem Repository mit `cmd/viewer` (Web-GUI) und `cmd/irrigationd` (Backend); gemeinsame Pakete unter `internal/` |
| Quelltext | Englisch (Bezeichner, Kommentare, Commit-Nachrichten); SPDX-Kopfzeile in jeder Quelldatei; `gofmt`, `go vet`, `go mod tidy -diff` in CI | SPDX mit der Irrigation-Lizenz MIT statt AGPL-3.0-or-later. Texte der API (Fehlermeldungen in Antworten) bleiben wie in der API-Spezifikation |
| Konfiguration | Betriebsparameter ueber Umgebungsvariablen mit einheitlichem Praefix und Defaults, validiert beim Start | Festgelegt: Nur Betriebsparameter (Ports, Pfade, Log-Level, Zeitlimits, Zeitzone) kommen aus Umgebungsvariablen, Praefix `IRRIGATION_` (E-11). Die per API aenderbare Fachkonfiguration bleibt in der bestehenden Konfigurationsdatei |
| Logging | `log/slog` mit JSON-Handler auf stdout, Log-Level per Umgebungsvariable; Geheimnisse nie loggen, sensible Typen implementieren `slog.LogValuer` | Festgelegt: zentrale Ablage im phylax-syslog-service, siehe 3.1 |
| Fehler | Feste, dokumentierte Fehlercodes | Innerhalb der bestehenden Fehlerformen (`success:false`, `error`) |
| Container | Multi-Stage-Build `golang:1.27-trixie` und `debian:trixie-slim`, `ca-certificates` und `tzdata` verpflichtend, `CGO_ENABLED=0`, Nicht-Root mit fester UID/GID, `HEALTHCHECK` ueber Unterkommando `healthcheck` | Root-Dateisystem read-only; Datenbank, Konfiguration, Exporte und gegebenenfalls Logs in einem beschreibbaren Volume |
| Release | Images nur aus GitHub Actions nach `ghcr.io`; Tests vor dem Push; `edge` und `sha-<commit>` vom Hauptzweig, `vYYYY.MM.DD` mit GitHub-Release aus Tags; woechentlicher Rebuild; Pruefung des gepushten Images (beide Architekturen, Version, UID) | Festgelegt: Arbeitszweig ist `development`; Pull Requests gehen dorthin, `edge` und `sha-<commit>` entstehen aus `development`, Releases aus Tags. `main` erhaelt nur Releases: ein Workflow fuehrt `development` nach `main` und erzeugt Tag `vYYYY.MM.DD` und Image `YYYY.MM.DD` (E-13; Datumsversionen wie in phylax-syslog-service, festgelegt 2026-12-09, siehe `docs/RELEASE.md`). Das Image `ghcr.io/noschvie/smart-irrigation-service` enthaelt das Go-Backend; Node-Images werden hier nicht mehr veroeffentlicht |
| Wartung | Dependabot fuer Go-Module, Actions, Docker-Images und Compose; Wartungs-Workflow prueft Go-Version und `govulncheck` | keine |
| Tests | `go test -race -count=1 ./...` in jedem Lauf; Unit-Tests mit `httptest`-Gegenstellen; Integrationstests in einer Compose-Umgebung mit echtem Mosquitto vor dem Image-Build | Simulierte Loxone-, Tasmota- und Wetter-Gegenstellen statt Keycloak/DynSec |
| API-Dokument | `api/openapi.yaml` im Repository; CI prueft Routen und aufgezeichnete Antworten gegen das Dokument | Die kanonische Spezifikation ist Grundlage der API-Konformitaetstests (5.2) und wird vom Viewer eingebettet |
| Arbeitsweise | Jeder Planschritt ein eigener Pull Request; der Plan fuehrt eine Statustabelle mit PR-Verweisen und Checklisten je Schritt | Statustabelle in Abschnitt 4 |
| Sprache | PMSS-Dokumente sind englisch, deutsche Fassungen archiviert | Festgelegt: Dokumentation vorerst Deutsch; Implementierung (Code, Kommentare, Tests, Workflows) Englisch |

### 3.1 Logging ueber den phylax-syslog-service

Wie bei PMSS schreibt das Backend mit `log/slog` als JSON auf stdout, Meldungen
ab `ERROR` auf stderr (siehe Severity unten, #95). Docker
leitet die Ausgabe ueber den `syslog`-Logging-Treiber per UDP an den
phylax-syslog-service weiter, der sie pro Host in Dateien ablegt, rotiert und
optional in seiner Nachrichtendatenbank fuer den Syslog Viewer speichert:

Der Logging-Treiber wird nicht in der `docker-compose.yml` des Repositorys
gesetzt, weil die Adresse des Syslog-Dienstes je Installation verschieden ist.
Er kommt in eine `docker-compose.override.yml` neben der Compose-Datei; Docker
Compose liest sie automatisch mit ein. Die Servicenamen muessen denen der
Compose-Datei entsprechen: `smart-irrigation` (Backend) und
`smart-irrigation-viewer` (Viewer, nur mit `--profile viewer`). Seit #96
stimmen sie mit den Containernamen und den Syslog-Tags ueberein; bis dahin
hiessen die Services `smartirrigation` und `viewer`.

```yaml
# docker-compose.override.yml
services:
  smart-irrigation:
    logging:
      driver: syslog
      options:
        syslog-address: "udp://<host-des-phylax-syslog-service>:514"
        syslog-format: rfc5424
        tag: smart-irrigation
  smart-irrigation-viewer:
    logging:
      driver: syslog
      options:
        syslog-address: "udp://<host-des-phylax-syslog-service>:514"
        syslog-format: rfc5424
        tag: smart-irrigation-viewer
```

- `<host-des-phylax-syslog-service>` ist die IP-Adresse oder der Hostname des
  Rechners, auf dem der phylax-syslog-service laeuft. Die Adresse loest der
  Docker-Daemon auf dem Host auf, nicht der Container; ein
  Compose-Servicename funktioniert hier nicht.
- Mit `syslog-format: rfc5424` landet `tag` im Feld APP-NAME; der
  phylax-syslog-service fuehrt es als Tag. Als Hostname schickt Docker den
  Namen des Docker-Hosts mit, nicht den Containernamen. Backend und Viewer
  sind dadurch ueber den Tag getrennt. Ohne `tag` setzt Docker die ersten
  zwoelf Zeichen der Container-ID, die sich bei jedem Neuanlegen aendern.
- Ein Override fuer `smart-irrigation-viewer` ohne aktives Profil `viewer` schadet nicht;
  Compose startet den Dienst trotzdem nur mit dem Profil.
- Nach dem Anlegen oder Aendern: `docker compose --profile viewer up -d`
  legt die Container mit dem neuen Treiber neu an; ein `restart` reicht
  nicht. Pruefen mit
  `docker inspect -f '{{.HostConfig.LogConfig}}' smart-irrigation`.
- UDP blockiert das Backend nicht, wenn der Syslog-Dienst nicht erreichbar ist.
  Einzelne verlorene Zeilen sind hinnehmbar; `docker logs` bleibt ueber
  Dockers Dual Logging verfuegbar.
- Das Backend schreibt fuer die Langzeitablage keine eigene Logdatei mehr; das
  Root-Dateisystem kann read-only bleiben.

**Alternative `daemon.json`:** Statt je Dienst laesst sich der Treiber als
Standard fuer alle Container des Hosts in `/etc/docker/daemon.json` setzen:

```json
{
  "log-driver": "syslog",
  "log-opts": {
    "syslog-address": "udp://<host-des-phylax-syslog-service>:514",
    "syslog-format": "rfc5424",
    "tag": "{{.Name}}"
  }
}
```

`{{.Name}}` ergibt den Containernamen, hier also `smart-irrigation` und
`smart-irrigation-viewer`, wie im Override oben. Das betrifft dann aber alle
Container des Hosts, erfordert einen Neustart des Docker-Daemons
(`systemctl restart docker`) und gilt nur fuer neu angelegte Container.
Eine Angabe `logging:` in Compose hat Vorrang vor `daemon.json`.

**Severity:** Der Syslog-Treiber kennt nur zwei Stufen: Zeilen auf stdout
kommen als `info` (6) an, Zeilen auf stderr als `err` (3). Festgelegt vom
Product Owner (2026-12-13, #95): Backend und Viewer schreiben `slog`-Meldungen
ab `ERROR` auf stderr, `DEBUG`, `INFO` und `WARN` auf stdout (Paket
`internal/logsplit`). Im phylax-syslog-service kommen damit nur echte Fehler
als `err` an, und der Filter "errors or worse" des Syslog Viewers zeigt sie.
Warnungen bleiben bewusst `info`, damit voruebergehende Probleme (etwa ein
MQTT-Reconnect) die Fehlerzahl nicht aufblaehen; `warning` (4) ist ueber den
Docker-Treiber ohnehin nicht erreichbar. Die genaue Stufe steht weiterhin im
JSON-Feld `level`. Go-Laufzeitfehler (`panic`) gehen ebenfalls auf stderr.
Pruefen im phylax-syslog-service:

```sql
SELECT tag, severity, count(*) FROM messages
WHERE hostname = '<docker-host>'
  AND tag IN ('smart-irrigation', 'smart-irrigation-viewer')
GROUP BY tag, severity;
```

Erwartet: `6` fuer normale Meldungen und Warnungen, `3` nur fuer Fehler.
`docker logs` zeigt beide Stroeme zusammen.

**Folge fuer `GET /api/logs`:** Der Endpunkt gehoert zur API-Spezifikation
(GUI-Spezifikation 6.2) und bleibt erhalten. Er liefert weiterhin formatierte
Textzeilen mit den Markern `INFO`, `WARN` und `ERROR`, auf denen die
Klassifikation der GUI beruht, sowie die Felder `success`, `source`, `logs`
und `count`; `lines` bleibt auf 2000 begrenzt. Festgelegt (E-12): Ein zweiter
`slog`-Handler haelt die letzten 2000 Zeilen als Ringpuffer im
Speicher und formatiert sie im bisherigen Textformat. Abweichungen gegenueber
heute sind als erwartete Differenzen zu dokumentieren: Die Zeilen reichen nur
bis zum letzten Neustart zurueck, aeltere Logs stehen im phylax-syslog-service.
`source` behaelt den Wert `file`, damit bestehende Clients unveraendert bleiben. Die Viewer-GUI
greift nicht direkt auf den phylax-syslog-service zu.

## 4. Reihenfolge und Abhaengigkeiten

| Schritt | Ergebnis | Voraussetzung | Issue | Status | Pull Request |
|---|---|---|---|---|---|
| 1 | Entscheidungen zu Verhalten und Go-Stack | Backend-Issue-Liste | [#13](https://github.com/Noschvie/smart-irrigation-service/issues/13) | erledigt | – |
| 2 | API-Konformitaetstests gegen das Node-Backend, simulierte Geraete, CI | 1 (teilweise) | [#14](https://github.com/Noschvie/smart-irrigation-service/issues/14) | erledigt | [#24](https://github.com/Noschvie/smart-irrigation-service/pull/24) |
| 3 | Go-Grundgeruest, Konfiguration und Persistenz (BE-04, BE-07, BE-08) | 1, 2 | [#15](https://github.com/Noschvie/smart-irrigation-service/issues/15) | erledigt | [#31](https://github.com/Noschvie/smart-irrigation-service/pull/31) |
| 4 | Ablaufsteuerung und Aktoren (BE-01, BE-02); vorgezogen: Zonenanlage mit Ziel (BE-03, E-05) und MQTT-Verbindung | 3 | [#16](https://github.com/Noschvie/smart-irrigation-service/issues/16) | erledigt | [#32](https://github.com/Noschvie/smart-irrigation-service/pull/32) |
| 5 | Zonen, Sequenzen und Fachlogik (BE-03, BE-05, BE-06) | 4 | [#17](https://github.com/Noschvie/smart-irrigation-service/issues/17) | erledigt | [#33](https://github.com/Noschvie/smart-irrigation-service/pull/33) |
| 6 | Scheduler, Wetter, MQTT und WebSocket (BE-10) | 4, 5 | [#18](https://github.com/Noschvie/smart-irrigation-service/issues/18) | erledigt | [#34](https://github.com/Noschvie/smart-irrigation-service/pull/34) |
| 7 | Restliche Routen und Vollstaendigkeit der API | 3 bis 6 | [#19](https://github.com/Noschvie/smart-irrigation-service/issues/19) | erledigt | [#35](https://github.com/Noschvie/smart-irrigation-service/pull/35) |
| 8 | Additive Erweiterungen (BE-09, BE-11, BE-12, BE-10-Lesezugriff) | 7; BE-11 nach 4 | #9 bis #12 | erledigt | [#39](https://github.com/Noschvie/smart-irrigation-service/pull/39), [#40](https://github.com/Noschvie/smart-irrigation-service/pull/40), [#41](https://github.com/Noschvie/smart-irrigation-service/pull/41), [#42](https://github.com/Noschvie/smart-irrigation-service/pull/42) |
| 9 | Paritaet, Umstellung und Rueckfall | 7 (Viewer-Abnahme nicht mehr noetig, siehe 5.9) | [#20](https://github.com/Noschvie/smart-irrigation-service/issues/20) | in Arbeit | [#36](https://github.com/Noschvie/smart-irrigation-service/pull/36) |
| 10 | Node-Backend stilllegen | 9 und Bewaehrung im Betrieb | [#21](https://github.com/Noschvie/smart-irrigation-service/issues/21) | Entwurf; Freigabe erst nach Voraussetzung | – |

Die Backend-Portierung kann parallel zum Viewer laufen, da beide nur ueber
die bestehende API-Spezifikation gekoppelt sind. Der Viewer wird gegen das Node-Backend
entwickelt und spaeter ohne Aenderung gegen das Go-Backend betrieben.
Schritt 8 ist optional und kann nach der Umstellung erfolgen.

## 5. Umsetzungsschritte

### 5.1 Entscheidungen klaeren

Alle Entscheidungen sind festgelegt (2026-12-08; Issue #13):

- Node-Version eingefroren; alle Verbesserungen nur im Go-Backend.
- E-01: Ein Go-Modul in diesem Repository mit `cmd/viewer` und
  `cmd/irrigationd`; Viewer und Backend bleiben getrennte Programme und Images.
- E-02: SQLite ueber `modernc.org/sqlite` wie im phylax-syslog-service,
  WebSocket ueber `coder/websocket`, eigener kleiner Scheduler auf Basis der
  Standardbibliothek (keine Cron-Bibliothek).
- E-03: Ein bekannter Schaltfehler liefert HTTP 502 mit `success:false` und
  `error`. Fehlt die Tasmota-Rueckmeldung, bleibt die Antwort ein Erfolg mit
  dem zusaetzlichen Feld `confirmed:false`.
- E-04: Der Einzelstopp einer Zone, die zu einem Sequenz- oder Daily-Check-Lauf
  gehoert, bricht den ganzen Lauf ab.
- E-05: `POST /api/zones` ohne Steuerungsart wird mit HTTP 400 abgelehnt.
  Das ist eine gewollte Abweichung gegenueber dem Node-Backend; die alte GUI
  kann damit keine Zonen mehr anlegen.
- E-06: Fehlen gueltige oder aktuelle Feuchtigkeitsdaten, wird trotzdem
  gegossen (Standarddauer der Zone). Das Fehlen wird als Hinweis im Log und im
  Lauf-/Zonenstatus ausgewiesen. Damit gilt das BE-05-Kriterium "keine
  unerwartete Bewaesserung durch Bestandswerte" nur fuer die Unterscheidung
  von 0 %, nicht als Sperre.
- E-07: Saisonfaktor 0 % sperrt jede Automatik (Daily-Check, Zeitplaene und
  Feuchte-Automatik). Sonst gilt einheitlich: Dauer = Basisdauer x Faktor,
  gerundet; uebersprungen wird unter 2 Minuten oder bei Faktor unter 10 %.
- E-08: Eine IANA-Zeitzone fuer alle Zeitplaene aus `IRRIGATION_TIMEZONE`,
  Standard `Europe/Vienna`.
- E-09: Laufstatus fuer aktive und abgeschlossene Laeufe, zusaetzlich in SQLite
  gespeichert und nach Neustart abrufbar.
- E-10: Alle Pfade aus `openapi.yaml` werden portiert. Wo Dokument und
  Node-Backend abwichen, gelten die Node-Pfade (2026-12-08); das korrigierte
  Dokument umfasst 45 Pfade mit 56 Operationen, die Deltas stehen in
  [API-ABWEICHUNGEN.md](API-ABWEICHUNGEN.md).
- E-11: Betriebsparameter aus Umgebungsvariablen mit Praefix `IRRIGATION_`;
  Fachkonfiguration bleibt in der Konfigurationsdatei.
- E-12: Logging ueber den phylax-syslog-service; `GET /api/logs` aus einem
  Ringpuffer mit 2000 Zeilen, `source` bleibt `file` (3.1).
- E-13: Arbeitszweig `development`; `main` nur fuer Releases, die ein Workflow
  aus `development` erzeugt.
- Dokumentation vorerst Deutsch, Implementierung Englisch.

**Fertig, wenn:** Alle Entscheidungen dokumentiert sind. Erledigt.

### 5.2 API-Konformitaetstests und Testumgebung

Unit-Tests allein belegen keine API-Kompatibilitaet. Deshalb entsteht zuerst
eine API-Konformitaetssuite, die das heutige Verhalten des Node-Backends festhaelt.

- Black-Box-Tests fuer REST und WebSocket, die gegen eine laufende Instanz per
  URL laufen. Sie pruefen Statuscodes, Feldnamen, Datentypen, `null` gegenueber
  `0`, nackte Arrays, `days` als JSON-String und Fehlerformen.
- Zuerst gegen das Node-Backend ausfuehren (Referenz), spaeter unveraendert
  gegen das Go-Backend. Gewollte Abweichungen aus den BE-Items werden je Test
  als erwartete Differenz markiert, nicht still angepasst.
- Simulierte Geraete: Loxone-HTTP-Stub mit steuerbaren Fehlern und Timeouts,
  Tasmota-Simulator per MQTT mit und ohne Rueckmeldung, generischer
  MQTT-Empfaenger, Wetterprovider-Stubs. Reale Bewaesserung wird nie ausgeloest.
- Testdaten aus einer anonymisierten Kopie einer echten Datenbank und
  Konfiguration, damit Bestandsdaten und Grenzfaelle abgedeckt sind.
- Bestehendes `openapi.yaml` mit der API-Spezifikation abgleichen und wie bei
  PMSS in CI gegen Routen und aufgezeichnete Antworten pruefen.
- Workflows nach PMSS-Vorbild aufbauen (`ci.yml` fuer jeden Pull Request,
  `release.yml` mit Tests vor dem Push und Release-Workflow von `development`
  nach `main`, `maintenance.yml`, Dependabot) und das
  auf den Arbeitszweig `development` ausrichten. Die heutigen Node-Workflows testen weder
  `development` noch `main` und veroeffentlichen Images ohne Tests.

**Fertig, wenn:** Die API-Konformitaetssuite gegen das Node-Backend gruen laeuft,
in CI auf den relevanten Branches ausgefuehrt wird und die bekannten Fehler
aus BE-01 bis BE-08 als markierte Abweichungen sichtbar sind.

### 5.3 Go-Grundgeruest, Konfiguration und Persistenz

- `cmd/irrigationd` im gemeinsamen Go-Modul (E-01) nach den Rahmenbedingungen
  (Abschnitt 3) und E-02 anlegen:
  Betriebsparameter aus Umgebungsvariablen (E-11), `log/slog` mit Ringpuffer
  fuer `GET /api/logs` (3.1, E-12), Graceful
  Shutdown, `healthcheck`-Unterkommando, SPDX-Kopfzeilen.
- Bestehende Konfigurationsdatei lesen und atomar schreiben (temporaere Datei
  und Umbenennen); Schreibfehler erreichen den Aufrufer (BE-07).
- MQTT-Einstellungen `enabled` und `baseTopic` werden persistiert und nach
  Neustart geladen (BE-04).
- Bestehendes SQLite-Schema unveraendert oeffnen; Migrationen versioniert,
  idempotent und fuer das Node-Backend bis zur Stilllegung lesbar.
- Datenzugriff in einer Repository-Schicht; Mehrfachschreibvorgaenge in
  Transaktionen, insbesondere die zwoelf Saisonfaktoren (BE-08).
- Dockerfile und Release-Workflow nach PMSS-Muster; Multi-Arch-Image
  `linux/amd64` und `linux/arm64`. Das `Dockerfile` baut das Go-Backend, das
  Release-Image enthaelt nur noch dieses; die Node-Referenz der
  API-Konformitaetstests wurde in Schritt 10 entfernt.

**Unit-Tests:** Konfiguration laden/speichern mit simuliertem Schreibfehler,
Migrationen auf leerer und auf Bestandsdatenbank, Transaktionsabbruch bei
ungueltigem Saisonwert.

**Fertig, wenn:** Das Programm eine Kopie einer Bestandsdatenbank oeffnet,
die lesenden API-Konformitaetstests fuer Health, Zonen, Sequenzen und Zeitplaene
besteht und BE-04, BE-07 und BE-08 erfuellt sind.

### 5.4 Ablaufsteuerung und Aktoren

Kern des Go-Backends. Er loest BE-01 und BE-02 durch seinen Aufbau, statt sie
nachtraeglich zu korrigieren.

- Ein zentraler Ablaufsteuerer besitzt den Ventilzustand und serialisiert
  Start, Stopp und Interlock. Eine Zone wird nur gestartet, wenn das Abschalten
  der vorherigen bekanntlich erfolgreich war (BE-02).
- Aktoren fuer Loxone, Tasmota und generisches MQTT hinter einer gemeinsamen
  Schnittstelle. Ergebnis ist Erfolg, Fehler oder unbestaetigt; ein Timeout
  ist keine Geraetebestaetigung. Angeforderter und gemeldeter Zustand werden
  getrennt gefuehrt; Fehler als HTTP 502, unbestaetigt als `confirmed:false`
  (BE-02, E-03).
- Jeder Lauf (manuell, Sequenz, Daily-Check, Feuchtigkeitsautomatik) erhaelt
  eine eindeutige Lauf-ID und einen eigenen `context.Context`. Alle
  Wartezeiten sind abbrechbar; der globale Stopp bricht alle Laeufe ab und
  schaltet alle Zonen aus (BE-01, E-04).
- Mehrfachstarts derselben Sequenz bleiben unterscheidbar; alte Timer koennen
  spaetere Laeufe nicht beeinflussen. Teilfehler beim Stoppen werden gemeldet.
- Uhr als Schnittstelle, damit Laufzeiten in Tests nicht real abgewartet werden.

- Vorgezogen, weil die API-Konformitaetstests fuer Start und Stopp sie
  brauchen: Zonenanlage mit Steuerungsart und Ziel (BE-03, E-05, aus 5.5) und
  die MQTT-Verbindung mit Tasmota-Rueckmeldungen und Zonenstatus (aus 5.6).

- Nachgezogen fuer BE-02 (2026-12-09, vom Product Owner freigegeben): Schaltfehler
  aller Ablaeufe gehen als WebSocket-Ereignis `zone_error` an die Clients;
  MQTT-Status und `zone_update` nur fuer bekannte Zustaende, der MQTT-Status
  folgt spaeten Tasmota-Meldungen; `valve_state` (`on`, `off`, `uncertain`)
  in `GET /api/zones` und `GET /api/zones/{id}`; Daily-Check-Ergebnis mit
  `error` je Zone; die alte Web-GUI wertet den Zonen-Stopp aus.
  API-Konformitaetstests fuer Stopp-, Interlock-, Tasmota- und
  MQTT-Fehler, Globalstopp mit `failed_zones` und `zone_error`. Einzelheiten
  in [BACKEND.md](BACKEND.md), "Schaltfehler im Detail".

**Unit-Tests:** Interlock mit fehlschlagendem Abschalten, Stopp waehrend Start,
Laufzeit, Zwischenpause und Daily-Check-Wartezeit, Mehrfachstart, Timeout und
Fehler je Aktor, Nebenlaeufigkeit mit dem Race-Detector (`go test -race`).

**Fertig, wenn:** Die Akzeptanzkriterien von BE-01 und BE-02 und die
API-Konformitaetstests fuer Einzelstart, Einzelstopp und `POST /api/operations/stop-all`
gegen simulierte Geraete erfuellt sind.

### 5.5 Zonen, Sequenzen und Fachlogik

- Zonen mit Steuerungsart und passendem Ziel atomar anlegen; tatsaechliche ID
  zurueckgeben; Anlage ohne Steuerungsart mit HTTP 400 ablehnen (BE-03, E-05).
  Mit Schritt 4 vorgezogen (`POST /api/zones`, `PUT /api/zones/{id}/control`,
  `DELETE /api/zones/{id}`).
- Feuchtigkeit: gemessene 0 % von fehlenden, ungueltigen und veralteten Daten
  unterscheiden; keine Truthiness-Fallbacks fuer Mess-, Schwell- und
  Optimalwert; ohne gueltige oder aktuelle Daten wird mit der Standarddauer
  gegossen und das Fehlen als Hinweis ausgewiesen (BE-05, E-06).
- Saisonfaktoren: Faktor 0 % sperrt jede Automatik; sonst einheitlich
  Basisdauer x Faktor, gerundet, Ueberspringen unter 2 Minuten oder unter 10 %
  (BE-06, E-07).
- Wintersperre, Sequenzen, Zeitplaene und Historie wie im Node-Backend,
  einschliesslich Reihenfolge der Sequenzschritte.

- Umsetzung (2026-12-08): Paket `internal/irrigation`; Feuchtemessungen mit
  Zeitstempel (Migration 2, `moisture_status` in der API); Grenze fuer
  veraltete Messungen 24 Stunden. Daily-Check und Feuchte-Automatik sind
  als Planung fertig und werden in 5.6 vom Scheduler ausgeloest; die
  Akzeptanztests fuer den Daily-Check (BE-06) folgen dort.
- Entschieden (2026-12-08): Der Feuchtesensor ist optional. Die
  Feuchte-Automatik giesst ohne gueltige Messung nicht (E-06 gilt fuer den
  Daily-Check); Grenze fuer veraltete Messungen 24 Stunden fest im Code;
  Feuchte-Automatik nur fuer aktivierte Zonen; ein Sequenzstart stoppt nicht
  vorab alle Zonen, der Interlock greift beim ersten laufenden Schritt.

**Unit-Tests:** Tabellengetriebene Tests fuer Bewaesserungsentscheidung
(0, 100, Schwelle gleich Messwert, fehlender Sensor, Sperren), Saisonanpassung
mit Rundung und Mindestdauer, Zonenerstellung je Steuerungsart.

**Fertig, wenn:** Die Akzeptanzkriterien von BE-03, BE-05 und BE-06 und die
zugehoerigen API-Konformitaetstests erfuellt sind.

### 5.6 Scheduler, Wetter, MQTT und WebSocket

- Wochenzeitplaene, Daily-Check, Wetter-Update und Auto-Watering ueber den
  eigenen Scheduler (E-02) mit einer IANA-Zeitzone aus `IRRIGATION_TIMEZONE`; Verhalten bei Sommer-/Winterzeit getestet
  (BE-10, E-08). Ausfuehrung ausschliesslich ueber den Ablaufsteuerer.
- Wetterprovider Open-Meteo und OpenWeatherMap mit unveraenderter
  Entscheidungslogik (Regen `>=` Schwelle, Temperatur `<` Minimum,
  Zweistundenfrist), Cache und Zeitstempel wie bisher.
- MQTT: Statusmeldungen (retained), Tasmota-Feedback, Feuchtigkeitssensoren,
  Systemstatus und Reconnect wie bisher.
- WebSocket auf dem bisherigen Port mit `zone_update` und `moisture_update`
  im bisherigen Format.

- Umsetzung (2026-12-08): Pakete `internal/scheduler`, `internal/weather`,
  `internal/ws`; Daily-Check, Zeitplaene und Feuchte-Automatik in
  `internal/irrigation`. Der BE-06-Akzeptanztest des Daily-Checks
  (`TestTimingDailyCheckSeasonZero`) gehoert hierher. Sommer-/Winterzeit:
  fehlende Uhrzeit eine Stunde spaeter, doppelte Uhrzeit einmal; verpasste
  Termine werden nicht nachgeholt. Details in [BACKEND.md](BACKEND.md).
- Entschieden (2026-12-08, im Review von #34 angenommen):
  1. Sommer-/Winterzeit: Eine Uhrzeit, die es bei der Umstellung auf
     Sommerzeit nicht gibt (Ende Maerz fehlt 02:00 bis 02:59), laeuft eine
     Stunde spaeter (02:30 laeuft um 03:30). Eine Uhrzeit, die es bei der
     Umstellung auf Winterzeit zweimal gibt (Ende Oktober 02:00 bis 02:59),
     laeuft nur einmal, beim ersten Auftreten.
  2. Verpasste Termine werden nicht nachgeholt; ein Termin, der mehr als
     5 Minuten zu spaet bemerkt wird, entfaellt und wird protokolliert.
  3. Die Feuchte-Automatik giesst die faelligen Zonen nacheinander in einem
     Lauf `moisture`, mit 5 Sekunden Pause zwischen den Zonen.
  4. Zeitplanlaeufe stehen in der Historie mit `schedule` und
     `schedule_<id>`.
  5. Feuchtewerte ueber MQTT werden auf ganze Prozent gerundet; Werte
     ausserhalb 0 bis 100 werden verworfen und protokolliert.
  6. Beim Beenden sendet das Backend `Offline` an
     `<baseTopic>/status/system`.
  7. Das Daily-Check-Ergebnis wird nach dem Ende des Laufs veroeffentlicht
     und enthaelt zusaetzlich `hint` (Zone ohne gueltige Messung) und
     `run_id`.

**Unit-Tests:** Cron-Berechnung ueber Zeitzonen und DST, Wetterentscheidung an
den Grenzwerten, Parsen der Providerantworten aus aufgezeichneten Beispielen,
MQTT-Nachrichtenzuordnung.

**Fertig, wenn:** Die API-Konformitaetstests fuer Wetter, Zeitplaene, MQTT und
WebSocket gruen sind und Zeitplaene in der Testumgebung mit kontrollierter
Zeit wie im Node-Backend ausloesen.

### 5.7 Restliche Routen und Vollstaendigkeit der API

- Setup und Loxone-Verbindungstest, Backup/Export, Datenbank, Logs, Tasmota,
  `GET /api/config/ws-port` und die statische Auslieferung von Wall-Panel und
  OpenAPI, soweit sie bis zur Abloesung durch den Viewer noch noetig sind.
- Alle 45 Pfade aus `openapi.yaml` portieren, auch ausserhalb des GUI-Core (E-10),
  einschliesslich der in Node defekten Routen mit ihrem beabsichtigten Verhalten.
- Logformat von `GET /api/logs` fuer die GUI-Logansicht beibehalten.

- Umsetzung (2026-12-08): `internal/api` (Backup, Datenbank, Setup-Test,
  MQTT-/Tasmota-Werkzeuge, Steuerungsstatistik, statische Seiten, CORS- und
  Sicherheits-Header), Paket `webfrontend` (eingebettete Seiten),
  `store.Export`/`Import`/`Reset`, `actuator.Probe` und
  `Loxone.Check`. Neue Betriebsparameter `IRRIGATION_EXPORT_DIR` und
  `IRRIGATION_DATABASE_RESET`. Die gesamte Suite laeuft in CI gegen das
  Go-Backend, `go-tests.txt` entfaellt; die OpenAPI-Pruefung verlangt fuer
  Go jede Operation (`--require-all`). Details in
  [BACKEND.md](BACKEND.md), Abschnitt "Restliche Routen".
- Festlegungen (2026-12-08, mit dem Merge von #35 angenommen):
  1. Statische Seiten (alte GUI, Wall-Panel, Icons, Swagger UI) werden wie
     im Node-Backend ausgeliefert, in das Programm eingebettet; keine
     Verzeichnisauflistung.
  2. CORS (`*`) und die Sicherheits-Header von `helmet` bleiben wie im
     Node-Backend, bis der Viewer mit Anmeldung davor steht.
  3. `POST /api/database/reset` bleibt im Betrieb 404 wie heute; nur mit
     `IRRIGATION_DATABASE_RESET=true` (Test/Entwicklung) verfuegbar.
     Saisonfaktoren bleiben dabei wie im Node-Backend erhalten.
  4. Import: alle drei Listen Pflicht, Pruefung vorab (IDs, Schritte,
     Sequenzbezug der Zeitplaene), sonst 400 ohne Aenderung; Zonen an Ort
     und Stelle aktualisieren, damit die Historie ihren Zonenbezug behaelt;
     `is_active` nicht aus dem Backup; 409 waehrend einer Bewaesserung
     (gilt auch fuer den Reset).
  5. Exportdateien unter `IRRIGATION_EXPORT_DIR` (Standard
     `/data/exports`), wie bisher ohne automatisches Aufraeumen.
  6. `POST /api/mqtt/test`: `value` Pflicht (400); `POST /api/tasmota/query-all`
     ohne MQTT-Verbindung 503 statt Erfolg ohne Wirkung.
  7. Loxone-Verbindungstest mit genaueren Fehlermeldungen; Host mit
     `http://`/`https://` wird auch beim Schalten akzeptiert.

**Fertig, wenn:** Die gesamte API-Konformitaetssuite gegen das Go-Backend gruen ist
und jede Abweichung zum Node-Backend einem entschiedenen BE-Item zugeordnet ist.

### 5.8 Additive Erweiterungen

- Prognosezeitraum und Verfuegbarkeit kennzeichnen, ohne das bestehende
  Zahlenarray zu ersetzen (BE-09). Umgesetzt (2026-12-09, vom Product Owner
  freigegeben): `forecast.dailyPeriods` mit `start`, `end`, `kind`
  (`rolling_24h`), `hours`, `available` und `rainProbability` (`null` ohne
  Wert) je Wert von `daily`; `dailyForecast[].precipitationProbabilityMax`;
  Open-Meteo fragt einen Tag mehr ab, damit alle vier Fenster voll sind;
  OpenWeatherMap ruft mindestens drei Tage ab und bildet drei echte
  Fenster, die Bestandswerte kommen weiter nur aus dem konfigurierten
  Zeitraum. `daily` und die wetterbedingte Sperre bleiben unveraendert.
  Einzelheiten und Begruendungen in [BACKEND.md](BACKEND.md),
  "Regenwahrscheinlichkeiten im Detail".
- Effektive Zeitzonen fuer Wochenzeitplaene und Daily-Check lesbar machen
  (BE-10). Umgesetzt: `GET /api/scheduler/timezones` mit getrennten
  `weekly_schedules`/`daily_check` (IANA-Kennung oder `null`), ohne
  Laufzusage oder Aenderung der bestehenden E-08-/DST-Regeln aus 5.6.
  Tests decken getrennte/unbekannte Zonen, Server-/Browserzeit, Sommer-/
  Winterzeit und unveraenderte Jobs/Termine nach dem Abruf ab; Node-
  Abweichung BE-10-SCHEDULER-TIMEZONES. Einzelheiten in
  [BACKEND.md](BACKEND.md), "Zeitzonen-Lesezugriff" (PR #40).
- Laufstatus und Ergebnis aus der Laufregistrierung des Ablaufsteuerers
  bereitstellen, in SQLite gespeichert und nach WebSocket-Reconnect und
  Neustart abrufbar (BE-11, E-09). Umgesetzt: `GET /api/runs` und
  `GET /api/runs/{id}`, additive `run_id` in Sequenz-/Zeitplanstartantworten.
  Aktive Laeufe plus maximal 500 Abschluesse fuer 30 Tage, beide Grenzen
  persistent; beim Shutdown/Neustart aktive Laeufe `interrupted`, niemals
  fortgesetzt. Daily-Checks haben bereits vor der Wetterpruefung eine ID.
  Annahme, Fortschritt, Abschluss, Abbruch, Teilfehler und Fehler werden
  getrennt; ON-/OFF-Feedback und `device_confirmed` verhindern, dass ein
  Software-Abschluss als physisch bestaetigter Erfolg gilt. Unit-/API- und
  Konformitaetstests sowie OpenAPI/GUI-Spezifikation ergaenzt; Bestands-
  Events unveraendert. Einzelheiten in [BACKEND.md](BACKEND.md),
  "Laufstatus und Ergebnis"; Node-Abweichung `BE-11-RUNS`.
- Strukturierten Grund fuer wetterbedingte Sperren ergaenzen (BE-12).
  Umgesetzt: additives Objekt `restriction` in `GET /api/weather/status`
  mit stabilem `reason`, geprueften Werten, Schwellen, `staleAfter` und
  `outageGraceMinutes`; Wetterregel, fehlende/veraltete Daten, ungueltige
  Einstellungen und unvollstaendige Einrichtung sind unterscheidbar.
  Bestehende Felder und das Verhalten der Automatik bleiben; die
  Wintersperre bleibt getrennt. Grenzwerte und Zweistundenfrist sind
  getestet. Einzelheiten in [BACKEND.md](BACKEND.md), "Gruende der
  Wettersperre"; Node-Abweichung `BE-12-WEATHER-REASON`; PR
  [#42](https://github.com/Noschvie/smart-irrigation-service/pull/42).
  Damit sind alle BE-Items von Schritt 8 umgesetzt.
- Entschieden (2026-12-09, im Review von #42 vom Product Owner angenommen), BE-12:
  1. Feldname `restriction` und die acht `reason`-Werte (`none`, `rain`,
     `temperature`, `setup_incomplete`, `no_data`, `stale_data`,
     `invalid_settings`, `invalid_data`) sind stabile API; ein neuer Grund
     waere eine Vertragsaenderung.
  2. `reason` widerspricht `automaticIrrigation` nie: `none` gehoert zu
     `allowed`, `rain` und `temperature` zu `blocked`, alle anderen zu
     `suspended`.
  3. Pruefreihenfolge: `setup_incomplete`, `no_data`, `stale_data`,
     `invalid_settings`, `invalid_data`, `rain`, `temperature`; der erste
     zutreffende Grund gilt.
  4. Gepruefte Werte (`rainForecastMm`, `temperatureCelsius`) nur bei
     aktuellen Daten, sonst `null`; konfigurierte Schwellen werden auch
     angezeigt, wenn sie ungueltig sind (`null` nur, wenn nicht endlich).
  5. `invalid_data` wird von ungueltigen Einstellungen getrennt gemeldet,
     bleibt aber `suspended`; Log und Historientext ("Wetterregeln ungueltig
     konfiguriert") bleiben wie bisher.
  6. Die Wintersperre bleibt getrennt (`GET /api/settings/winter-mode`) und
     aendert den Wetterstatus nicht; `restriction` ist keine Aussage ueber
     einzelne Zonen oder kuenftige Laeufe.
- Erweiterungen zuerst in OpenAPI und GUI-Spezifikation nachtragen, dann im
  Viewer nutzen.

**Fertig, wenn:** Die gewaehlten Erweiterungen dokumentiert und getestet sind
und bestehende Felder unveraendert bleiben.

### 5.9 Paritaet, Umstellung und Rueckfall

Historischer Umsetzungsstand: Die genannten Node-Dateien und der
Umstellungstest sind nach Schritt 10 nur noch im Repository-Stand `2968276`
verfuegbar. Der Entwurf fuer Schritt 10 ersetzt nicht die ausstehende
Abnahme und Bewaehrung.

- Zwei Backends steuern nie gleichzeitig dieselben Ventile. Paritaet wird mit
  der API-Konformitaetssuite, simulierten Geraeten und Datenbankkopien geprueft, nicht
  im Parallelbetrieb an echter Hardware.
- Probelauf auf einer Testinstallation mit Kopie der produktiven Datenbank und
  Konfiguration; Zeitplaene und Daily-Check ueber mehrere Tage beobachten.
- Umstellung durch Austausch des Backend-Images; Ports, Pfade und WebSocket
  bleiben gleich, Viewer und Automationen benoetigen keine Aenderung.
- Backup vor der Umstellung; Rueckfall auf das Node-Image (ausserhalb dieses
  Repositorys gebaut) erprobt.

- Umsetzung (2026-12-08): Anleitung [UMSTELLUNG.md](UMSTELLUNG.md);
  `docker-compose.yml` startet das Go-Backend auf den Verzeichnissen der
  Node-Installation, `docker-compose.node.yml` den Rueckfall; Umstellungstest
  `TestHandover` mit `test/conformance/env/handover.sh` (CI-Job `handover`:
  Node -> Go -> Node -> Go auf einer Kopie der Bestandsdatenbank);
  Probelauf mit `deploy/probe/compose.yaml`, `tools/prepare-probe.py` und
  `tools/compare-history.py`. Befund des Umstellungstests: Das Node-Backend
  gibt `zones.moisture_updated_at` mit aus, aktualisiert die Spalte aber
  nicht (Folgen in UMSTELLUNG.md, "Rueckfall").
- Entschieden (2026-12-08, vom Product Owner angenommen):
  1. Keine Kopie, keine Migration: Das Go-Backend bindet die bisherigen
     Verzeichnisse ein (`volumes/data` als `/data`, `volumes/config` als
     `/config`). Rueckfall und erneute Umstellung tauschen nur das Image;
     Daten der Go-Zeit bleiben beim Rueckfall erhalten.
  2. Vor jedem Start des Go-Backends nach einem Node-Lauf gehen beide
     Verzeichnisse an den Benutzer des Containers (`chown -R`, seit #97
     1000:1000, vorher 10001); das Image bleibt
     ohne Root-Rechte, das Node-Backend (root) arbeitet weiter darauf.
  3. `docker-compose.yml` im Repository startet ab jetzt das Go-Image
     (`latest`, mit `IRRIGATION_IMAGE_TAG` festzuhalten);
     `docker-compose.node.yml` startet fuer den Rueckfall das Node-Image
     aus der eigenen Registry (`IRRIGATION_NODE_IMAGE`) oder baut es aus
     `Dockerfile.node`.
  4. Produktiv laeuft ein Release-Image. Erstes Go-Release: eine
     Datumsversion `vYYYY.MM.DD` (z. B. `v2026.12.09`), wie in den
     anderen Repositories (geaendert 2026-12-09, statt des zuvor geplanten
     `v4.0.0`; das Node-Backend fuehrte zuletzt 3.0.0). Inkompatible
     Aenderungen wie die Korrekturen der Fehlersemantik zeigt die Version
     nicht mehr an; sie stehen im CHANGELOG.
  5. Probelauf mindestens drei Tage mit je einem Zeitplanlauf und einem
     Daily-Check, gegen simulierte Geraete, mit echtem Wetter und den
     Sensorwerten des produktiven Brokers ueber eine nur empfangende
     Bridge; jede Abweichung im Laufvergleich muss in BACKEND.md
     stehen, sonst wird sie vor der Umstellung behoben.
  6. Die Umstellung wartet nicht auf den neuen Viewer: Alte Web-GUI und
     Wall-Panel liefert das Go-Backend selbst aus (Schritt 7).
  7. Node-Image und `docker-compose.node.yml` bleiben fuer den Rueckfall
     bis zum Ende der Bewaehrung (Vorschlag: vier Wochen ohne Rueckfall);
     danach Schritt 10.
  8. Der Umstellungstest laeuft in CI bei jedem Pull Request, solange
     Schritt 10 das Node-Backend nicht entfernt hat.

**Fertig, wenn:** Umstellung und Rueckfall in der Testinstallation erprobt und
dokumentiert sind und das Go-Backend produktiv laeuft.

### 5.10 Node-Backend stilllegen

- Node-Code, Abhaengigkeiten, Jest-Tests und `Dockerfile.node` entfernen
  (eine Node-Image-Pipeline gibt es seit Schritt 3 nicht mehr); README,
  API-Dokumentation und Docker-Compose aktualisieren. Die
  API-Konformitaetstests laufen danach nur noch gegen das Go-Backend.
- Abschnitt 1 der GUI-Spezifikation ("Das bestehende Backend bleibt
  unveraendert") auf das Go-Backend anpassen.

**Fertig, wenn:** Nur noch Go-Viewer und Go-Backend gebaut und ausgeliefert werden.

## 6. Teststrategie

| Ebene | Zweck | Werkzeug |
|---|---|---|
| Unit-Tests | Fachlogik, Ablaufsteuerung, Persistenz, Parser je Paket | `go test -race -count=1 ./...`, tabellengetrieben, `httptest`-Gegenstellen, Fakes fuer Aktoren und Uhr |
| Integrationstests | Gesamter Weg REST -> Ablaufsteuerer -> MQTT/HTTP gegen simulierte Geraete | Compose-Umgebung mit echtem Mosquitto, eigener Workflow vor dem Image-Build (wie PMSS `integration.yml`) |
| API-Konformitaetstests | Kompatibilitaet der REST-/WebSocket-Schnittstelle mit Node-Referenz | Black-Box-Suite per URL gegen beide Backends; aufgezeichnete Antworten werden gegen `openapi.yaml` geprueft |
| Systemtest | Zeitplaene und Ablaeufe ueber mehrere Tage | Testinstallation mit simulierten Geraeten |

Die API-Konformitaetssuite ist die Abnahmegrundlage fuer "REST-API erhalten". Gewollte
Abweichungen sind einzeln markiert und einem BE-Item zugeordnet.

## 7. GitHub-Issues

Die BE-Kennungen sind als Issues #1 bis #12 angelegt (Kennung `BE-NN` =
Issue #NN), mit Problem, Ziel und Akzeptanzkriterien aus der Issue-Liste und
dem Hinweis auf die Umsetzung im Go-Backend. Labels: `backend`, `go-port`,
Prioritaet `P0`/`P1`/`P2`, Art `bug` bzw. `enhancement`.

| Issue | Titel | Labels | Planschritt |
|---|---|---|---|
| [#1](https://github.com/Noschvie/smart-irrigation-service/issues/1) BE-01 | Globalen Stopp fuer laufende Bewaesserungsablaeufe zuverlaessig machen | backend, go-port, P0, bug | 5.4 |
| [#2](https://github.com/Noschvie/smart-irrigation-service/issues/2) BE-02 | Fehler bei Ventilsteuerung und Interlock zuverlaessig melden | backend, go-port, P0, bug | 5.4 |
| [#3](https://github.com/Noschvie/smart-irrigation-service/issues/3) BE-03 | Zonen mit passender Steuerungsart und Zielzuordnung anlegen | backend, go-port, P1, bug | 5.5 |
| [#4](https://github.com/Noschvie/smart-irrigation-service/issues/4) BE-04 | MQTT-Konfiguration ueber Neustarts hinweg persistieren | backend, go-port, P1, bug | 5.3 |
| [#5](https://github.com/Noschvie/smart-irrigation-service/issues/5) BE-05 | Gemessene 0 % von fehlenden Feuchtigkeitsdaten unterscheiden | backend, go-port, P1, bug | 5.5 |
| [#6](https://github.com/Noschvie/smart-irrigation-service/issues/6) BE-06 | Saisonfaktor 0 % im Daily-Check-Einzelzonenmodus beruecksichtigen | backend, go-port, P1, bug | 5.5 |
| [#7](https://github.com/Noschvie/smart-irrigation-service/issues/7) BE-07 | Fehler beim Speichern der Anwendungskonfiguration melden | backend, go-port, P1, bug | 5.3 |
| [#8](https://github.com/Noschvie/smart-irrigation-service/issues/8) BE-08 | Saisonale Faktoren atomar als Ganzes speichern | backend, go-port, P2, bug | 5.3 |
| [#9](https://github.com/Noschvie/smart-irrigation-service/issues/9) BE-09 | Verfuegbarkeit und Zeitraum von Regenwahrscheinlichkeiten kennzeichnen | backend, go-port, P2, enhancement | 5.8 |
| [#10](https://github.com/Noschvie/smart-irrigation-service/issues/10) BE-10 | Effektive Scheduler-Zeitzonen fuer die GUI bereitstellen | backend, go-port, P2, enhancement | 5.6, 5.8 |
| [#11](https://github.com/Noschvie/smart-irrigation-service/issues/11) BE-11 | Laufstatus und Ergebnis von Bewaesserungsablaeufen bereitstellen | backend, go-port, P2, enhancement | 5.8 |
| [#12](https://github.com/Noschvie/smart-irrigation-service/issues/12) BE-12 | Gruende fuer wetterbedingte Automatik-Sperren bereitstellen | backend, go-port, P2, enhancement | 5.8 |

Fuer die Planschritte gibt es eigene Issues mit Verweis auf die zugeordneten
BE-Issues (Labels `backend`, `go-port`); Schritt 8 ist durch #9 bis #12
abgedeckt:

- [#13](https://github.com/Noschvie/smart-irrigation-service/issues/13) Backend-Schritt 1
- [#14](https://github.com/Noschvie/smart-irrigation-service/issues/14) Backend-Schritt 2
- [#15](https://github.com/Noschvie/smart-irrigation-service/issues/15) Backend-Schritt 3
- [#16](https://github.com/Noschvie/smart-irrigation-service/issues/16) Backend-Schritt 4
- [#17](https://github.com/Noschvie/smart-irrigation-service/issues/17) Backend-Schritt 5
- [#18](https://github.com/Noschvie/smart-irrigation-service/issues/18) Backend-Schritt 6
- [#19](https://github.com/Noschvie/smart-irrigation-service/issues/19) Backend-Schritt 7
- [#20](https://github.com/Noschvie/smart-irrigation-service/issues/20) Backend-Schritt 9
- [#21](https://github.com/Noschvie/smart-irrigation-service/issues/21) Backend-Schritt 10

## 8. Uebergangsrisiken

- Bis zur Umstellung bleiben die Fehler aus BE-01 und BE-02 im produktiven
  Node-Backend bestehen: Der globale Stopp ist kein garantierter Not-Aus, ein
  angezeigter Start keine Ventilbestaetigung. Da die Node-Version eingefroren
  ist, gilt dies bis zur Umstellung; Viewer und Betrieb duerfen keine
  weitergehende Sicherheit zusichern.
- Ohne vollstaendige API-Konformitaetssuite koennen undokumentierte Eigenheiten des
  Node-Backends verloren gehen, auf die Automationen sich verlassen.
- Korrigierte Fehlersemantik (BE-02, BE-07) und die Ablehnung alter
  Zonen-Anlagen ohne Steuerungsart (E-05) koennen Automationen und die alte
  GUI betreffen, die bisher immer `success:true` erhielten.
- Schema-Migrationen muessen bis zur Stilllegung von beiden Implementierungen
  gelesen werden koennen.
- Ohne CI auf `development` werden Regressionen erst im Betrieb sichtbar.
