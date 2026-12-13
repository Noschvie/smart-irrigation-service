# Umstellung vom Node- auf das Go-Backend

**Historische Anleitung:** Nach der Stilllegung in Schritt 10 sind das
Node-Backend, `docker-compose.node.yml`, die Node-Probe und der automatische
Umstellungstest nicht mehr in diesem Stand enthalten. Fuer den unveraenderten
Stand vor der Stilllegung siehe Commit `2968276`. Diese Aenderung belegt weder
den Abschluss des Probelaufs noch die produktive Bewaehrung; diese bleiben
Voraussetzungen fuer die Freigabe von Schritt 10.

Anleitung fuer Schritt 9 des
[Backend-Implementierungsplans](BACKEND-IMPLEMENTIERUNGSPLAN.md) (Abschnitt
5.9, Issue [#20](https://github.com/Noschvie/smart-irrigation-service/issues/20)):
Probelauf, Umstellung, Rueckfall und Abnahme. Das Go-Backend selbst
beschreibt [GO-BACKEND.md](GO-BACKEND.md).

Grundsatz: Zwei Backends steuern nie gleichzeitig dieselben Ventile. Die
Paritaet wird mit der API-Konformitaetssuite, dem automatischen
Umstellungstest und einem Probelauf mit simulierten Geraeten geprueft, nicht
im Parallelbetrieb an echter Hardware.

## Ablauf im Ueberblick

| Phase | Wo | Ergebnis |
|---|---|---|
| 1. Automatische Pruefung | CI, jeder Pull Request | Konformitaetssuite gegen beide Backends, Umstellungstest Node -> Go -> Node -> Go auf der Bestandsdatenbank |
| 2. Release | GitHub, Workflow `Release` | erstes Go-Release `vYYYY.MM.DD` (z. B. `v2026.12.09`, Image-Tag `2026.12.09`) als Image `ghcr.io/noschvie/smart-irrigation-service` (Freigabe durch den Betreiber) |
| 3. Probelauf | Testinstallation, mehrere Tage | Go-Backend mit Kopie der produktiven Daten gegen simulierte Geraete; Laeufe mit denen des produktiven Node-Backends verglichen |
| 4. Umstellung | produktive Installation | Backup, Image-Tausch, Kontrolle |
| 5. Bewaehrung | produktive Installation | Rueckfall jederzeit durch erneuten Image-Tausch; danach Schritt 10 (Node stilllegen) |

## Dateien und Verzeichnisse

Das Go-Backend arbeitet auf denselben Dateien wie das Node-Backend. Die
mitgelieferte [`docker-compose.yml`](../docker-compose.yml) bindet die
bisherigen Verzeichnisse unveraendert ein, nur an anderer Stelle im
Container:

| Host | Node-Container | Go-Container | Inhalt |
|---|---|---|---|
| `volumes/data` | `/app/data` | `/data` | `irrigation.db` (mit `-wal`/`-shm`), beim Go-Backend zusaetzlich `exports/` |
| `volumes/config` | `/app/config` | `/config` | `config.json` |
| `volumes/logs` | `/app/logs` | – | `app.log` des Node-Backends; das Go-Backend schreibt JSON auf stdout und haelt `GET /api/logs` im Speicher |

Es gibt keine Datenmigration und keine Kopie: Was das Go-Backend schreibt,
findet ein Rueckfall auf das Node-Backend vor, und umgekehrt.

**Besitzer.** Das Node-Image laeuft als `root`, das Go-Image als Benutzer
und Gruppe 1000 (seit #97, vorher 10001; in Compose ueber `USER_ID` und
`GROUP_ID` einstellbar). Vor jedem Start des Go-Backends, nachdem das
Node-Backend auf den Verzeichnissen lief, gehoeren sie deshalb diesem Benutzer:

```sh
sudo chown -R 1000:1000 volumes/data volumes/config   # USER_ID:GROUP_ID
```

Ohne diesen Schritt startet das Go-Backend nicht ("attempt to write a
readonly database" im Log). Das Node-Backend liest und schreibt die Dateien
danach weiterhin, da es als `root` laeuft.

**Betriebsparameter.** Die Umgebungsvariablen des Node-Backends entsprechen
diesen des Go-Backends (vollstaendige Liste in GO-BACKEND.md):

| Node | Go | Hinweis |
|---|---|---|
| `PORT=3000` | `IRRIGATION_LISTEN_ADDR=:3000` | Standard |
| `WS_PORT=3001` | `IRRIGATION_WS_PORT=3001` | Standard |
| `TZ` | `TZ` und `IRRIGATION_TIMEZONE` | `TZ` fuer SQLite-Ortszeit, `IRRIGATION_TIMEZONE` fuer Zeitplaene und Daily-Check (E-08) |
| `NODE_ENV`, `LANG` | – | entfallen |
| fester Pfad `data/irrigation.db` | `IRRIGATION_DB_PATH=/data/irrigation.db` | |
| fester Pfad `config/config.json` | `IRRIGATION_CONFIG_FILE=/config/config.json` | |

Ports, Pfade der REST-API, WebSocket, alte Web-GUI und Wall-Panel bleiben
gleich; Loxone-Bausteine, MQTT-Automationen und Lesezeichen brauchen keine
Aenderung. Das Verhalten aendert sich nur dort, wo GO-BACKEND.md im
Abschnitt "Abweichungen zum Node-Backend" eine entschiedene Korrektur nennt
(etwa HTTP 502 bei einem Schaltfehler statt `success:true`).

## 1. Automatische Pruefung

Jeder Pull Request nach `development` faehrt in
[`conformance.yml`](../.github/workflows/conformance.yml):

- die API-Konformitaetssuite gegen das Node-Backend (Referenz) und das
  Go-Backend, auch auf der anonymisierten Bestandsdatenbank, und die
  zeitabhaengigen Tests (Zeitplaene, Daily-Check, Globalstopp);
- den **Umstellungstest** (Job `handover`,
  [`test/conformance/env/handover.sh`](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/test/conformance/env/handover.sh)):
  Node, Go, wieder Node und wieder Go laufen nacheinander auf denselben
  Verzeichnissen, angelegt wie in einer produktiven Installation und
  ausgehend von einer Kopie der Bestandsdatenbank. Jede Phase prueft, dass
  Zonen, Sequenzen, Zeitplaene, Saisonfaktoren, Wintersperre,
  Daily-Check-Einstellungen, Konfiguration und Historie genau so gelesen
  werden, wie das vorige Backend sie hinterlassen hat, und aendert dann
  selbst Daten: neue Zone, Feuchtemessung per MQTT, Schalten am simulierten
  Loxone-Ausgang mit Historieneintrag, Sequenz, Zeitplan, Saisonfaktor,
  Wintersperre, MQTT-Einstellungen in der Konfigurationsdatei. Der Wechsel
  enthaelt den Besitzerwechsel wie oben.

Lokal: `test/conformance/env/handover.sh` aus dem Repository-Wurzelverzeichnis
(Details im [README der Suite](../test/conformance/README.md)).

## 2. Release

Produktiv laeuft ein Release-Image, nicht `edge`. Das erste Go-Release
entsteht mit dem Workflow `Release` aus `development` (siehe
[RELEASE.md](RELEASE.md)); `latest` zeigt danach auf das Go-Backend.
`IRRIGATION_IMAGE_TAG=YYYY.MM.DD` (Image-Tag ohne `v`, z. B. `2026.12.09`) in einer `.env` neben `docker-compose.yml`
haelt eine Version fest.

## 3. Probelauf

Der Probelauf betreibt das Go-Backend mehrere Tage mit einer Kopie der
produktiven Datenbank und Konfiguration, waehrend das Node-Backend
produktiv weiterlaeuft. Das Go-Backend erreicht dabei nur simulierte
Geraete:

| Teil | Probelauf |
|---|---|
| Loxone | Geraetesimulator `devicesim:8081`; die Konfiguration wird umgeschrieben |
| Tasmota | eigener Mosquitto der Testinstallation; der Simulator beantwortet Tasmota-Befehle |
| Feuchtesensoren, MQTT-Befehle | mit `--bridge`: Mosquitto-Bridge vom produktiven Broker, **nur empfangend** (`<baseTopic>/moisture/zone/+`, `<baseTopic>/command/zone/+`, `tele/+/SENSOR`); die Testinstallation sendet nie an den produktiven Broker |
| Wetter | echter Wetterdienst wie produktiv |
| Ports | REST und GUI 8031, WebSocket 3002 (nicht 3001, damit die alte GUI des Probelaufs nicht das produktive Backend anspricht), Simulator nur lokal auf 18081 |

Vorbereiten auf dem Docker-Host (Repository ausgecheckt):

```sh
# Kopie ueber die SQLite-Backup-Schnittstelle, auch bei laufendem Node-Backend
python3 tools/prepare-probe.py --db volumes/data/irrigation.db \
  --config volumes/config/config.json --out /srv/irrigation-probe --bridge
sudo chown -R 1000:1000 /srv/irrigation-probe/data /srv/irrigation-probe/config

PROBE_DIR=/srv/irrigation-probe IRRIGATION_IMAGE_TAG=YYYY.MM.DD \
  docker compose -f deploy/probe/compose.yaml up -d --build
```

`mosquitto.conf` des Probelaufs enthaelt mit `--bridge` das Passwort des
produktiven Brokers (Dateirechte 0600); nicht weitergeben.

Beobachten, mindestens drei Tage mit je einem Zeitplanlauf und einem
Daily-Check:

- Geschaltete Ausgaenge im Simulator: `curl http://127.0.0.1:18081/control/loxone/calls`
  und `.../control/tasmota/power`.
- Laeufe beider Backends vergleichen (nur lesend):

  ```sh
  python3 tools/compare-history.py --node http://<host>:8030 \
    --go http://<host>:8031 --since "YYYY-MM-DD 00:00"
  ```

  Das Skript paart automatische Starts (Zone, Ausloeser, Startzeit innerhalb
  von drei Minuten) und listet andere Dauern sowie Starts, die nur ein
  Backend gemacht hat.
- Fehler im Log: `docker compose -f deploy/probe/compose.yaml logs irrigationd | grep '"level":"ERROR"'`.

Jede Abweichung muss einer Zeile in GO-BACKEND.md ("Abweichungen zum
Node-Backend") entsprechen, etwa die Feuchte-Automatik nur fuer aktivierte
Zonen oder der Saisonfaktor 0 % im Daily-Check. Eine andere Abweichung ist ein
Portierungsfehler und wird vor der Umstellung behoben. Ergebnis des
Probelaufs in Issue #20 festhalten.

**Rueckfall proben.** Auf der Testinstallation den Rueckfall einmal
durchspielen: Go stoppen, das Node-Image auf denselben Probeverzeichnissen
starten (Dienst `node`, Profil `node`), kontrollieren, dann zurueck zu Go:

```sh
P="docker compose -f deploy/probe/compose.yaml"
$P stop irrigationd && $P --profile node up -d node        # Rueckfall
$P --profile node stop node
sudo chown -R 1000:1000 /srv/irrigation-probe/data /srv/irrigation-probe/config
$P up -d irrigationd                                       # wieder Go
```

Beenden: `docker compose -f deploy/probe/compose.yaml --profile node down -v`, danach das
Probeverzeichnis loeschen (Kopie der produktiven Daten).

## 4. Umstellung

1. **Backup.** Node-Backend stoppen und die Verzeichnisse vollstaendig
   kopieren (bei gestopptem Container ist die Kopie konsistent, `-wal`
   eingeschlossen):

   ```sh
   docker compose -f docker-compose.node.yml down   # bzw. die bisherige Compose-Datei
   sudo cp -a volumes "volumes-backup-$(date +%F)"
   ```

2. **Besitzer** wie oben setzen.
3. **Go-Backend starten** mit der `docker-compose.yml` des Repositorys:

   ```sh
   docker compose pull && docker compose up -d
   ```

4. **Kontrolle:**
   - `docker compose ps` zeigt `healthy`; `GET /api/health` meldet
     `mqtt_connected: true`.
   - Zonen, Sequenzen, Zeitplaene und Einstellungen in der alten GUI wie
     vorher; Wall-Panel unter `/wall-panel/` laedt und erhaelt
     WebSocket-Ereignisse.
   - `POST /api/setup/test-connection` (Loxone) und eine Zone kurz manuell
     starten und stoppen; die Antwort enthaelt bei Tasmota `confirmed:true`.
   - Log ohne `ERROR`; aktive Zeitplaene und Daily-Check stehen beim Start
     im Log (`schedule registered`, `daily check scheduled`).
   - Keine Warnung `Steuerungsart mqtt wird nicht mehr unterstützt`. Sonst
     hat die Datenbank noch Zonen mit generischer MQTT-Steuerung, die das
     Go-Backend nicht schaltet (#88): auf Loxone oder Tasmota umstellen
     (`PUT /api/zones/{id}/control`) und, falls als aktiv gespeichert,
     danach stoppen.

## 5. Rueckfall

Der Rueckfall tauscht nur das Image; die Daten der Go-Zeit bleiben:

```sh
docker compose down
docker compose -f docker-compose.node.yml up -d       # IRRIGATION_NODE_IMAGE oder --build
```

Das Node-Image kommt aus der eigenen Registry (`IRRIGATION_NODE_IMAGE`) oder
wird aus `Dockerfile.node` gebaut. Zurueck zu Go: `docker compose -f
docker-compose.node.yml down`, Besitzer setzen, `docker compose up -d`.

Was nach einem Rueckfall gilt (im Umstellungstest geprueft):

| Bereich | Nach dem Rueckfall auf Node |
|---|---|
| Datenbank | Node oeffnet sie unveraendert; `PRAGMA user_version` (2) und die Spalte `zones.moisture_updated_at` stoeren nicht. Node gibt die Spalte in Zonenantworten mit aus (`SELECT *`), aktualisiert sie aber nicht |
| Feuchtewerte | Node speichert neue Messungen nur in `moisture`. Nach der Rueckkehr zu Go traegt eine solche Zone noch den Zeitpunkt der letzten Messung unter Go; ist er aelter als 24 Stunden, gilt die Messung als veraltet, bis der Sensor wieder sendet (BE-05) |
| Historie | Eintraege der Go-Zeit bleiben; Zeitplanlaeufe tragen `schedule_<id>` statt `schedule`; uebersprungene Schritte von Altzonen mit generischer MQTT-Steuerung stehen mit `action: skipped` darin |
| Konfiguration | `config.json` in der von Go geschriebenen Form wird von Node gelesen, MQTT-Einstellungen eingeschlossen |
| Exporte | liegen unter `volumes/data/exports/` |
| Verhalten | wieder das des Node-Backends, mit den bekannten Fehlern BE-01 und BE-02 (Plan, Abschnitt 8) |

## 6. Abnahme

Schritt 9 ist abgeschlossen, wenn

- Probelauf, Umstellung und ein Rueckfall auf der Testinstallation erprobt
  und in Issue #20 festgehalten sind und
- das Go-Backend produktiv laeuft.

Node-Image und `docker-compose.node.yml` bleiben fuer den Rueckfall bis zum
Abschluss der Bewaehrung erhalten; danach folgt Schritt 10 (Issue #21).
