# Changelog

All important changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and releases use date versions `vYYYY.MM.DD` (a further release on the same
day: `vYYYY.MM.DD.N`), see `docs/RELEASE.md`. Versions up to 3.0.0 (Node
backend) used [Semantic Versioning](https://semver.org/).

---

## [Unreleased]

### Added
- Wetterfaktor (#115, O-58): Auf Wunsch richtet sich die Dauer nach
  Verdunstung minus gefallenem Regen der letzten Tage statt nach dem
  Saisonfaktor des Monats, fuer Sequenzen, Zeitplaene und Daily-Check.
  Standardmaessig aus; Zeitraum, Referenzwert und Obergrenze stehen in der
  Einrichtung unter „Bewaesserung“, der Referenzwert laesst sich fuer den
  Standort vorschlagen. Monate mit 0 % bleiben gesperrt. Ohne passende
  Wetterdaten (nur Open-Meteo) gilt der Saisonfaktor mit Hinweis im
  Dashboard. Dashboard und Verlauf zeigen den Faktor. Neu sind
  `GET /api/weather/irrigation-factor`,
  `GET /api/weather/reference-evapotranspiration`, `evapotranspiration` in
  `GET/POST /api/settings/config` und `factor` im Laufstatus. Ein aelteres
  Go-Backend startet mit dieser Datenbank danach nicht mehr und lehnt neue
  Backups ab.
- Benachrichtigung ueber Apprise (#116): Das Backend meldet Ventilfehler,
  Wetterausfall mit Entwarnung, durch einen Neustart unterbrochene Laeufe und
  auf Wunsch das Ergebnis des Daily-Checks an einen Apprise-API-Server, der
  sie z. B. per E-Mail ueber den lokalen SMTP-Relay zustellt. Neu sind
  `IRRIGATION_APPRISE_URL` (leer: aus), das Compose-Profil `apprise`, die
  Auswahl der Ereignisse unter „Einstellungen“, Reiter „Anlage“, und
  `POST /api/notifications/test`. Ein aelteres Backend startet mit den neuen
  Optionen in der Datenbank nicht mehr; vor dem Update sichern.
- Pause der Automatik (#117): Im Dashboard laesst sich die Automatik fuer 24,
  48 oder 72 Stunden oder einen freien Zeitraum bis 10 Tage aussetzen und jederzeit
  vorzeitig fortsetzen, fuer beide Rollen. Zeitplaene, Daily-Check und
  Feuchte-Automatik starten dann nicht (Grund `Pause aktiv`) und werden nicht
  nachgeholt; danach laufen sie von selbst weiter, auch nach einem Neustart.
  Laufende Bewaesserung und manuelle Starts sind nicht betroffen. Neu sind
  `GET`, `POST` und `DELETE /api/settings/pause` sowie die MQTT-Themen
  `<baseTopic>/status/pause` und `<baseTopic>/detail/pause`. Dashboard und
  Wall-Panel zeigen „Pause bis …“. Die Datenbank erhaelt Migration 4; ein
  aelteres Go-Backend startet danach nicht mehr mit ihr.
- Viewer: Neue Seite „Verlauf“ (`/runs`) in der Uebersicht fuer beide Rollen
  (#118, O-55). Sie zeigt die Laeufe der letzten 30 Tage mit Ausloeser, Dauer,
  Ergebnis und Grund, aufklappbar je Zone, mit Filtern nach Zone (nach
  Namen sortiert) und Ergebnis.
  Laufende Bewaesserungen aktualisieren sich.
- Bodenfeuchte kann global in den Viewer-Einstellungen oder ueber
  `GET/POST /api/settings/config` (`moisture.enabled`) abgeschaltet werden.
  Standard ist weiterhin `true`, auch fuer bestehende Installationen und alte
  Backups. Bei `false` entfallen Feuchte-Automatik und MQTT-Feuchteabos;
  eingehende Messungen werden verworfen und `POST /api/mqtt/test` antwortet
  mit HTTP 409. Der Daily-Check bewaessert aktive Einzelzonen ohne
  Feuchtepruefung und E-06-Hinweis mit saisonal angepasster Standarddauer;
  Wetter- und Wintersperre gelten weiterhin. Zonen behalten ihre Feuchtefelder
  und erhalten `moisture_status: disabled`; Messwerte und Zoneneinstellungen
  bleiben gespeichert. Dashboard, Wall-Panel, Einrichtung und MQTT-Hilfe
  blenden die Feuchteanzeigen bei deaktivierter Option aus.
- Tasmota: Das Backend liest `PulseTime` aller zugeordneten Relais taeglich
  um 3 Uhr und nach dem Start und protokolliert Abweichungen vom Sollwert,
  abgeschaltetes `PulseTime` und zu kurze Werte (#114). Es aendert nichts am
  Geraet. Sollwert unter „Einstellungen“, Reiter „Anlage“, oder ueber
  `tasmota.pulseTimeMinutes` in `GET/POST /api/settings/config` (Standard 15
  Minuten). Startet eine Zone laenger als der Geraetewert, steht eine Warnung
  im Log.

### Changed
- Tasmota: Schaltet ein Geraet waehrend eines Laufs selbst ab, etwa nach
  `PulseTime`, gilt der Schritt nicht mehr als erledigt (#114). Er endet
  sofort als fehlgeschlagen mit der tatsaechlichen Dauer („Vom Gerät nach
  15:00 von 20:00 Minuten abgeschaltet“), sichtbar im Verlauf, als
  Live-Meldung und in der Benachrichtigung „Ventilfehler“; danach folgt die
  naechste Zone.
- Benachrichtigung zum Daily-Check (#116): Betreff und Text nennen jetzt den
  konkreten Grund mit Werten, etwa die erwartete Regenmenge und die Schwelle,
  statt nur „Wetterbedingungen oder fehlende Wetterdaten“. Das Ergebnis des
  Daily-Checks enthaelt dafuer zusaetzlich `weather`, auch per MQTT.
- Viewer: Die Seite „Verlauf“ nennt bei einer entfallenen taeglichen Pruefung
  ebenfalls den konkreten Grund mit Werten, bei einer Pause deren Ende.
- Viewer: Unter „Einstellungen“, Reiter „Anlage“, stehen die Kacheln fuer
  Loxone-Verbindung und Tasmota-`PulseTime` nebeneinander; auf schmalen
  Bildschirmen (Telefon) weiterhin untereinander.
- Viewer: Das Dashboard kommt fertig befuellt vom Server (#110, O-52). Zonen
  und Wetter stehen beim Klick auf „Dashboard“ und beim Wechsel von anderen
  Seiten sofort da, ohne „Wird geladen“ und ohne Layoutsprung.
  Aktualisierungen tauschen nur geaenderte Teile aus. Dashboard und
  Statusleiste teilen sich eine Live-Verbindung, die beim Seitenwechsel
  bestehen bleibt; die Statusleiste zeigt dabei keinen Zwischenzustand mehr.
  Die aktive Wintersperre erscheint als feststehender Hinweis in der
  Zonenuebersicht statt fuer 8 Sekunden. Uhrzeiten des Dashboards folgen der
  Zeitzone des Viewers (`TZ`, im Image `Europe/Vienna`) statt der des
  Browsers.
- Viewer: Auch die 24-h-Regenvorhersage kommt fertig befuellt vom Server
  (#110, O-52); „Aktualisieren“ tauscht nur geaenderte Teile aus.
- Viewer: Sequenzen, Zeitplaene, Services und Einstellungen bringen ihre
  ersten Daten mit (#110, O-53) und erscheinen ohne „Wird geladen“ und ohne
  Layoutsprung.
- Wall-Panel: Die Zeilen von „Naechste Stunden“ haben dieselbe Hoehe,
  Schriftgroessen und Abstaende wie die Tagesprognose; in schmalen Karten
  stehen Niederschlag und Wind ebenso untereinander.
- Viewer: Die Zonenverwaltung hat den eigenen Reiter „Zonen“ direkt nach
  „Anlage“ (O-51). Reiter sind per URL-Fragment verlinkbar; der
  Dashboard-Hinweis fuehrt zu `#zones`. Zonen ohne Ventilzuordnung sind in
  der Verwaltung gekennzeichnet. Feuchteeinstellungen und
  Bewaesserungsoptionen bleiben in ihren bisherigen Reitern.
- Viewer: Kompakte Dashboard-Zonenkacheln ohne Ventilzuordnung (O-50).
  Dashboard und Wall-Panel blenden Zonen ohne Loxone-Ausgang bzw.
  Tasmota-Topic aus; laufende oder unsichere Zonen bleiben sichtbar und
  bieten Stopp an. Admins erhalten Anzahl und Link zur Zonenverwaltung. Diese und
  die Planungseditoren zeigen weiterhin alle Zonen.

### Removed
- `MODULARIZATION.md` und `MQTT-Retained-Messages-Optimierte-Strategie.md`:
  Beide beschrieben nur das entfernte Node-Backend. Aufbau und MQTT-Themen des
  Go-Backends stehen in `docs/BACKEND.md`.

### Fixed
- Nach einem Absturz oder Stromausfall schliesst das Backend beim Start alle
  Ventile, die als offen gespeichert sind, und wiederholt das bis zum Erfolg
  (#114). Bisher blieben sie offen, bis eine andere Zone startete oder jemand
  stoppte.
- Viewer: Die Einstellungen blieben beim zweiten Aufruf ueber die Navigation
  bei „Wird geladen“ stehen, bis die Seite neu geladen wurde.
- Wall-Panel: In schmalen Karten (iPad quer mit vier Karten) brechen
  Temperaturen der Tagesprognose nicht mehr mitten im Wert um und
  ueberlappen den Niederschlag nicht mehr; Niederschlag und Wind stehen dort
  untereinander, breite Karten behalten eine Zeile pro Tag. Uhrzeit mit
  Wochentag der naechsten Zeitplaene, Stundenzeiten, Mengen und Feuchtewerte
  bleiben einzeilig.
- README: MQTT-Themen und Broker-Konfiguration an das Go-Backend angepasst. Bisher
  standen dort Themen, die das Backend weder sendet noch empfaengt.

## [v2026.12.13] - 2026-12-13

### Added
- Logging (#95): Backend und Viewer schreiben `slog`-Meldungen ab `ERROR` auf
  stderr, `DEBUG`, `INFO` und `WARN` weiter auf stdout (neues Paket
  `internal/logsplit`). Der Docker-Syslog-Treiber sendet Fehler damit als
  `err` (3) statt `info` (6); der Filter "errors or worse" im
  phylax-syslog-service zeigt sie. `GET /api/logs` ist unveraendert. Wer nur
  stdout auswertet, sieht Fehler jetzt auf stderr; `docker logs` zeigt beide.
- Viewer: Ventilsteuerung konfigurieren (#89, #92, Festlegungen O-46 bis O-49,
  vom Product Owner bestaetigt): Loxone- und Tasmota-Zonen anlegen und ihre
  Steuerung im Dialog bearbeiten (`PUT /api/zones/{id}/control`),
  „Geraet pruefen“ als reine Statusabfrage (`POST /api/tasmota/test`, schaltet
  nicht). Beide Routen nur fuer `irrigation-admins` in der Positivliste.
  Laufende Zonen sind im Viewer gegen Bearbeitung gesperrt. Dashboard und
  Zonenliste zeigen Steuerungsart und Ziel; Backend-Fehler werden in DE und EN
  angezeigt. Tests in `api_test.go`, `test/viewer/setup.test.js` und
  `test/viewer/dashboard.test.js` (CI-Job „Viewer wall panel tests“).

### Changed
- `docs/GO-BACKEND.md` heisst jetzt `docs/BACKEND.md`; alle Verweise in Doku,
  README und Tools sind angepasst. Aeltere Eintraege unten nennen noch den
  alten Namen.
- Die kanonische OpenAPI-Spezifikation liegt jetzt unter `api/openapi.yaml`;
  der Viewer bettet sie ueber das Paket `api` direkt ein, die bisherigen Dateien
  unter `internal/viewer/web/docs/` und `webfrontend/docs/` entfallen (#91).
  Das Backend liefert die Datei weiterhin nicht aus.
- Viewer: Die Zonenverwaltung liegt jetzt im Reiter „Bewaesserung“ statt
  „Anlage“ der Einstellungen. O-42 ist durch O-46 ersetzt.
- **Breaking:** Generische MQTT-Ventilsteuerung entfaellt; Zonen nutzen
  Loxone oder Tasmota. Altzonen mit `control_method: mqtt` werden nicht
  geschaltet und muessen umgestellt werden; Backups mit solchen Zonen werden
  abgelehnt. Automatische Ablaeufe ueberspringen solche Zonen mit einem
  Historieneintrag `skipped`. Eine als aktiv gespeicherte Altzone blockiert
  weitere Starts, bis sie auf Loxone oder Tasmota umgestellt und gestoppt
  wurde. Die MQTT-Verbindung fuer Tasmota, Sensoren und Status bleibt (#88).
- **Breaking (Images):** Backend und Viewer laufen jetzt als Benutzer und
  Gruppe `1000:1000` (bisher Backend 10001, Viewer distroless `nonroot`
  65532), wie die anderen Container-Apps; `docker-compose.yml` setzt
  `user: "${USER_ID:-1000}:${GROUP_ID:-1000}"` fuer beide Services, Vorlage in
  `.env.example` (#97). Release- und Image-Pruefung erwarten `1000:1000`.
  Zusammen mit der Umbenennung der Services (#96) auf bestehenden Hosts:
  1. `docker compose --profile viewer down` (vor dem Austausch der
     Compose-Datei),
  2. `sudo chown -R 1000:1000 volumes/data volumes/config` (bzw. die Werte
     aus `USER_ID`/`GROUP_ID`); sonst startet das Backend nicht
     ("unable to open database file" bzw. "attempt to write a readonly
     database" im Log),
  3. neue `docker-compose.yml` uebernehmen und in einer
     `docker-compose.override.yml` die Service-Schluessel auf
     `smart-irrigation` und `smart-irrigation-viewer` umbenennen,
  4. `docker compose --profile viewer up -d`, danach `docker compose ps`
     (beide `healthy`) und `docker exec smart-irrigation id`.
  Rueckfall auf ein aelteres Image mit der neuen Compose-Datei: kein
  weiterer Schritt, `user:` gilt auch fuer aeltere Images.
- **Breaking (Compose):** Die Services in `docker-compose.yml` heissen jetzt
  wie ihre Container und Syslog-Tags: `smart-irrigation` (bisher
  `smartirrigation`) und `smart-irrigation-viewer` (bisher `viewer`). Das
  Profil bleibt `viewer` (#96). Auf bestehenden Hosts vor dem Austausch der
  Compose-Datei `docker compose --profile viewer down` ausfuehren (sonst
  scheitert der Start an den belegten Containernamen), in einer
  `docker-compose.override.yml` die Service-Schluessel umbenennen und eigene
  Aufrufe wie `docker compose logs smartirrigation` anpassen. Daten in
  `volumes/` bleiben unveraendert.

## [v2026.12.11] - 2026-12-11

### Changed
- **Breaking:** Wetterkonfiguration und `initialized` werden nicht mehr in
  `config.json`, sondern als `app.*`-Key/Value-Eintraege in SQLite gespeichert.
  Eine vorhandene Datei wird beim ersten Start einmalig migriert und nach
  erfolgreicher Uebernahme geloescht; neue Installationen benoetigen keine
  Konfigurationsdatei. Zonennamen und Wetterwerte werden gemeinsam
  transaktional gespeichert.
- Backup-Export und -Import enthalten nun auch die Anwendungseinstellungen
  einschliesslich Wetter-API-Key. Exportdateien werden nur fuer den Besitzer
  lesbar angelegt; alte Backups ohne Einstellungen lassen die bestehenden
  Werte beim Import unveraendert. Loxone-/MQTT-Werte aus Env bleiben aussen vor.
- **Breaking:** Loxone- und MQTT-Verbindungsdaten, MQTT-Aktivierung und
  Basis-Topic werden nur noch ueber `IRRIGATION_LOXONE_*` bzw.
  `IRRIGATION_MQTT_*` konfiguriert. Vor dem Upgrade benoetigte Werte in `.env`
  eintragen; sie werden weder migriert noch im Backup gespeichert. Die
  Setup-Seite zeigt MQTT-Status und Basis-Topic nur noch an. Schreibversuche
  fuer Loxone- oder MQTT-Laufzeitwerte ueber die API werden mit HTTP 409
  abgelehnt.
- CI schneller: Die API-Konformitaetstests laufen nach einem Merge nur noch
  einmal (ueber den Release-Workflow statt zusaetzlich direkt), die vier
  zeitabhaengigen Tests parallel statt nacheinander, und der Probelauf eines
  Pull Requests wiederholt die Tests nicht. Image-Builds nutzen bei Pushes auf
  `development` den Layer-Cache von GitHub Actions wie phylax-syslog-service;
  Releases und der woechentliche Neubau bauen weiter ohne Cache. Ein neuer
  Push auf einen Pull Request bricht den vorigen Lauf ab.
- **Breaking:** Das Backend liefert die alte GUI, das alte Wall-Panel sowie
  Swagger UI und OpenAPI unter `/docs/` nicht mehr aus. Fuer die Oberflaeche
  und API-Dokumentation den separaten Viewer mit Keycloak konfigurieren und
  das Compose-Profil `viewer` starten; bestehende Links manuell umstellen.
  REST und WebSocket des Backends bleiben bestehen. Die Gesamtabnahme des
  Viewers und die Absicherung direkter API-Aufrufe bleiben davon unabhaengig.

### Added
- Grundgeruest des neuen Viewers `cmd/viewer` (Schritt 2 des Web-GUI-Plans, `docs/VIEWER.md`): Konfiguration ueber `IRRIGATION_*` mit Pruefung beim Start (ohne Keycloak-Konfiguration kein Start), Betrieb im Root und unter `IRRIGATION_BASE_PATH`, `/healthz`, App-Shell mit Navigationsgruppen und Benutzermenue (Darstellung, Sprache, Abmelden), Deutsch und Englisch mit Sprachdateien, Rollen `irrigation-users`/`irrigation-admins` als Grundlage, `Dockerfile.viewer` mit CI-Pruefung fuer amd64 und arm64. Das Image wird noch nicht veroeffentlicht.
- Keycloak-Anmeldung im Viewer (Schritt 3 des Web-GUI-Plans, #50, `docs/VIEWER.md` "Anmeldung und Sitzungen"): Authorization-Code-Flow mit vertraulichem Client, `state`, `nonce` und PKCE; serverseitige Sitzungen (hoechstens 48 h, Token-Erneuerung, Ende bei fehlgeschlagener Erneuerung); Client-Rollen aus dem ID-Token; CSRF-geschuetztes Abmelden mit Keycloak-Logout; Fehlerseite "Anmeldung fehlgeschlagen" in Deutsch und Englisch. Festlegungen O-18 bis O-22 in `docs/WEB-GUI-SPEZIFIKATION.md` 11.7. Sitzungen liegen nur im Speicher: nach einem Neustart des Viewers ist eine erneute Anmeldung noetig.
- Geschuetzte Backend-Anbindung im Viewer (Schritt 4 des Web-GUI-Plans, #51, `docs/VIEWER.md` "Backend-Anbindung"): REST unter `BASE_PATH/api/` nur mit Sitzung, Positivliste nach Spezifikation 7.2 (plus `/api/runs`), Rollenpruefung je Methode und Pfad und CSRF-Header `X-CSRF-Token` fuer Schreibzugriffe; WebSocket unter `BASE_PATH/ws` mit Origin-, Sitzungs- und Rollenpruefung, offene Verbindungen enden mit der Sitzung (Abmelden sofort, Ablauf spaetestens nach 15 Sekunden). Fehler im Backend-Format `success:false` in Deutsch und Englisch. Festlegungen O-23 bis O-25 in `docs/WEB-GUI-SPEZIFIKATION.md` 11.7.
- Wall-Panel im Viewer (Schritt 9 des Web-GUI-Plans, #52, `docs/VIEWER.md` "Wall-Panel"): eigenstaendige, rein lesende Ansicht unter `BASE_PATH/wall-panel` im bisherigen Erscheinungsbild, mit Keycloak-Anmeldung und beiden GUI-Rollen, Deutsch und Englisch, REST und WebSocket ueber den Viewer, Wiederaufnahme nach Ruhezustand ohne doppelte Timer oder Verbindungen, iPad-Anpassungen. Naechste Zeitplaene werden in der Zeitzone des Zeitplaners berechnet; dafuer ist `GET /api/scheduler/timezones` (BE-10) in der Positivliste des Viewers freigegeben. Nach Sitzungsende (`1008` oder `401`) fuehrt das Panel zur Anmeldung. Festlegungen O-26 bis O-28. Vom Product Owner einschliesslich iPad (Safari) abgenommen.
- Gemeinsames Design und UI-Komponenten im Viewer (Schritt 5 des Web-GUI-Plans, #53, `docs/VIEWER.md` "Design und Komponenten"): wiederverwendbare Schaltflaechen (primaer, sekundaer, kritisch), Statusanzeigen, Karten, Eingabefelder mit zugeordnetem Hinweis und Fehler sowie modale Dialoge mit Fokus-Rueckgabe; Statusfarben fuer Warnung und Fehler, Abstands- und Radius-Tokens, 44-px-Bedienelemente und 16-px-Eingaben unter `75rem`. Automatische Pruefung der Schriftgroessen-Tokens, der Kontraste beider Themes (V06) und der Touch-Regeln (V03). Festlegungen O-29 bis O-31, vom Product Owner bestaetigt. Vom Product Owner abgenommen.
- Dashboard und Wetter im Viewer (Schritt 6 des Web-GUI-Plans, #55, `docs/VIEWER.md` "Dashboard und Wetter"): Zonenuebersicht mit manuellem Start/Stopp (CSRF, keine Wiederholung), Kennzeichnung unklarer Ventile, Geraetebestaetigung und Wintersperre, globaler Stopp mit Bestaetigungsdialog und Auswertung unbestaetigter und fehlgeschlagener Zonen; getrennte Anzeigen fuer REST, Live-Verbindung, Wetterdienst, MQTT und Wintersperre; Wetteruebersicht mit Regelstatus (BE-12), Regenwarnung, ein-/ausblendbarer 24-h-Uebersicht, Prognosefenstern (BE-09) und manuellem Aktualisieren; Regenvorhersage `/rain` mit aktuellen Werten, Stundentabelle und Analyse. Der Viewer-Endpunkt `BASE_PATH/dashboard/weather-config` gibt `irrigation-users` nur Regen-Schwellwert und Prognosehorizont weiter. Die Komponentenvorschau (O-29) entfaellt. Festlegungen O-32 bis O-35, vom Product Owner bestaetigt. Vom Product Owner abgenommen.
- Viewer-Image und Deployment (Schritt 10 des Web-GUI-Plans, #56, `docs/VIEWER.md` "Betrieb"): `ghcr.io/noschvie/smart-irrigation-viewer` wird im Release-Workflow fuer `linux/amd64` und `linux/arm64` mit denselben Tags wie das Backend-Image veroeffentlicht und nach dem Push auf beiden Plattformen gegen eine simulierte Keycloak-Gegenstelle geprueft (`test/viewer/image-check.sh`, auch in der CI); die Release-Notizen nennen beide Images. `docker-compose.yml` enthaelt das Profil `viewer`; die Hostbindungen von Port 8030, 3001 und Viewer sind ueber `.env` einstellbar (Vorlage `.env.example`), ohne `.env` bleibt alles wie bisher. Dokumentiert sind HTTPS-Proxy mit WebSocket, Root- und Unterpfadbetrieb, Callback, Keycloak-Client und die ungeschuetzte LAN-Ausnahme von Port 8030 mit Firewall-Beispiel. Festlegungen O-36 und O-37 vom Product Owner bestaetigt, O-38 vorgeschlagen.
- Planung und Administration im Viewer (Schritt 7 des Web-GUI-Plans, #57, `docs/VIEWER.md` "Planung und Administration"): Sequenzen mit Schritten in Ausfuehrungsreihenfolge, Start fuer beide Rollen nach Bestaetigung (Meldung mit `run_id`, Start nur angenommen), Erstellen, Bearbeiten und Loeschen fuer Admins; Zeitplaene mit Wochentagen als JSON-String, Aktivieren/Deaktivieren, Erhalt des Aktivstatus beim Bearbeiten und naechstem Termin in der Zeitzone des Zeitplaners; Einstellungen fuer Admins mit Wettertest vor dem Speichern, Loxone-Verbindungstest, Zonenverwaltung (Namen, Standarddauer, neue Loxone-Zone, Loeschen), Wintersperre, saisonalen Faktoren, Daily-Check, MQTT-Basis-Topic, Feuchte-Einstellungen und Datenexport. Bestaetigungen als nativer Dialog (O-31). Node-Tests fuer die Anfragevertraege A07 bis A18 im CI-Job "Viewer wall panel tests". Festlegungen O-39 bis O-42, vom Product Owner bestaetigt. Vom Product Owner abgenommen.
- Setup-Einstellungen in fuenf Untertabs gegliedert: Anlage (Loxone und Zonen), Wetter, Sensoren (MQTT und Feuchtigkeit), Bewaesserung (Wintersperre, Saisonfaktoren und Daily-Check) sowie Daten & Wartung (Export). Tabs sind auf Deutsch und Englisch verfuegbar, per Tastatur bedienbar und behalten Formularwerte beim Wechsel.
- Dashboard, Logs und Hilfe verfeinert: Regenwarnung steht vor den Wetterdetails; Stunden- und Tagesprognosen sind standardmaessig eingeklappt. Log-Filter und Aktionen sind in responsive Gruppen gegliedert. Hilfethemen sind einzeln aufklappbar, das erste Thema ist standardmaessig geoeffnet.
- Logs, Hilfe und API-Dokumentation im Viewer (Schritt 8 des Web-GUI-Plans, #58, `docs/VIEWER.md` "Logs, Hilfe und API-Dokumentation"): Systemlogs fuer Admins mit Zeilenwahl 50/100/200/500, lokaler Suche, Aktualisieren, optionalem Auto-Refresh alle fuenf Sekunden und Leeren nur der Ansicht; Klassifikation nach den Textmarkern aus 6.2, Ausgabe als Text. Hilfe in Deutsch und Englisch zu Funktionen, Loxone, MQTT-Topics, API-Zugriff, Automatik und Fehlerbehebung. Swagger UI und OpenAPI-Datei nur fuer Admins unter `BASE_PATH/api-docs` bzw. `BASE_PATH/docs/`; Swagger UI 5.36.0 wird vom Viewer selbst ausgeliefert (keine Anfragen an Dritte, normale CSP), „Try it out“ laeuft ueber `BASE_PATH/api` mit CSRF-Token, Rollenpruefung und Positivliste. Festlegungen O-43 bis O-45, vom Product Owner bestaetigt. Vom Product Owner abgenommen.

## [v2026.12.09] - 2026-12-09

Erstes Release mit dem Go-Backend, als Datumsversion `vYYYY.MM.DD` (statt
des frueher geplanten 4.0.0). Releases entstehen nur per Workflow aus
`development`; der Workflow verschiebt diesen Abschnitt dabei unter die
Versionsueberschrift (siehe `docs/RELEASE.md`). Das Node-Backend bleibt auf
dem Stand 3.0.0 eingefroren und erhaelt keine Fixes mehr; alle Aenderungen
dieses Releases betreffen das Go-Backend, sofern nicht anders angegeben.

### Changed
- ⚠️ **Repository umbenannt in `smart-irrigation-service`**, Image jetzt `ghcr.io/noschvie/smart-irrigation-service` (vorher `ghcr.io/noschvie/loxberry-smart-irrigation`); Go-Modulpfad `github.com/Noschvie/smart-irrigation-service`. `docker-compose.yml` und `deploy/probe/compose.yaml` ziehen das neue Image; eigene Compose-Dateien muessen umgestellt werden. Das alte Paket erhaelt keine neuen Images.
- ⚠️ **Lizenz auf AGPL-3.0-or-later umgestellt** (vorher MIT), wie in den anderen Repositories (phylax-syslog-service, semantic-knx-gateway); `LICENSE` enthaelt den Lizenztext; Kopfzeilen `SPDX-License-Identifier`, `Copyright (c) 2026 Noschvie` und Projektzeile "Smart Irrigation Service" in allen Go-Dateien, Dockerfiles und Skripten; Image-Label angepasst. Releases bis 3.0.0 bleiben unter MIT.
- README auf "Smart Irrigation Service" und den Betrieb mit dem Go-Image umgestellt (Installation per Docker Compose, Repository-Aufbau, Lizenz).
- ⚠️ **Backend in Go neu implementiert** (`cmd/irrigationd`, Schritte 3 bis 7 des Backend-Plans, PR #31 bis #35). Das Image `ghcr.io/noschvie/smart-irrigation-service` enthaelt nur noch das Go-Backend; Node-Images werden nicht mehr veroeffentlicht (`Dockerfile.node` dient nur als Testreferenz). Die REST-API laut `webfrontend/docs/openapi.yaml` und das SQLite-Schema bleiben kompatibel; alle bewussten Abweichungen stehen in `docs/GO-BACKEND.md`, Abschnitt "Abweichungen zum Node-Backend".
- `docker-compose.yml` startet das Go-Backend auf den Verzeichnissen der Node-Installation; `docker-compose.node.yml` ist der Rueckfall auf das eingefrorene Node-Backend. Umstellung, Probelauf und Rueckfall: `docs/UMSTELLUNG.md` (PR #36).
- Versionsschema: Releases als Datumsversion `vYYYY.MM.DD`, ein weiteres Release am selben Tag als `vYYYY.MM.DD.N` (wie phylax-syslog-service); Git-Tag mit `v`, Image-Tag und `irrigationd version` ohne `v` (`:2026.12.09`, wie semantic-knx-gateway). Der Release-Workflow prueft das Format und das Datum und schreibt die Versionsueberschrift ins CHANGELOG (`scripts/update-changelog-for-release.js` aus phylax-syslog-service).
- Betriebsparameter nur noch ueber Umgebungsvariablen `IRRIGATION_*` (Adresse, Ports, Pfade, Zeitzone, Loglevel, Zeitlimits), Fachkonfiguration weiter in `config.json`.
- Zeitplaene, Daily-Check, Saisonmonat und Logzeilen nutzen `IRRIGATION_TIMEZONE` (Standard `Europe/Vienna`, E-08) mit festgelegtem Verhalten bei Sommer-/Winterzeit; verpasste Termine werden nicht nachgeholt.
- Ventilsteuerung: strenger Interlock (hoechstens ein offenes Ventil, neue Zone erst nach nachweislichem Aus), Einzelstopp einer Zone beendet den ganzen Ablauf (E-04), beim Programmende werden alle Ventile abgeschaltet.
- Globalstopp bricht alle Ablaeufe ab, auch Daily-Check, Zeitplan und Feuchte-Automatik in der Vorbereitung; Starts waehrend eines laufenden Globalstopps ergeben 409 (BE-01, PR #37).
- Schaltfehler beim Start/Stopp ergeben HTTP 502 mit `success:false`, die Zone bleibt inaktiv; unbestaetigte Tasmota-Befehle werden nicht als Erfolg gemeldet (BE-02, PR #38).
- `POST /api/zones` verlangt Steuerungsart und Ziel, sonst 400 (BE-03, E-05); Zonen-, Sequenz- und Zeitplanwerte werden geprueft.
- Saisonfaktor 0 % und unter 10 % giesst im Daily-Check-Einzelzonenmodus nicht mehr (BE-06, E-07); Feuchte-Automatik nur fuer aktivierte Zonen, nacheinander in einem Lauf.
- `GET /api/logs` liefert einen Ringpuffer der letzten 2000 Logzeilen seit dem Start; Logging zusaetzlich ueber stdout fuer den zentralen Syslog-Dienst.
- `POST /api/database/reset` nur mit `IRRIGATION_DATABASE_RESET=true`; Backup-Import prueft vorab und ist waehrend einer Bewaesserung gesperrt (409).

### Added
- Ventilzustand `valve_state` (`on`, `off`, `uncertain`) in Zonenliste und -detail und WebSocket-Event `zone_error` fuer Schaltfehler automatischer Ablaeufe (BE-02, PR #38).
- Feuchtestatus `moisture_status` und `moisture_updated_at`: gemessene 0 % sind von fehlenden Messwerten unterscheidbar (BE-05).
- Regenwahrscheinlichkeiten mit Zeitraum und Verfuegbarkeit: `forecast.dailyPeriods` und `dailyForecast[].precipitationProbabilityMax`, fehlende Werte als `null` statt 0 % (BE-09, PR #39).
- `GET /api/scheduler/timezones` mit den effektiven IANA-Zeitzonen von Wochenzeitplaenen und Daily-Check (BE-10, PR #40).
- Laufstatus und Ergebnis von Bewaesserungsablaeufen: `GET /api/runs` und `GET /api/runs/{id}` mit aktiven Laeufen und SQLite-Historie (30 Tage, hoechstens 500 abgeschlossene Laeufe); `run_id` in den Startantworten von Sequenzen und Zeitplaenen; beim Neustart noch aktive Laeufe enden als `interrupted` (BE-11, PR #41).
- Grund der wetterbedingten Automatik-Sperre: `GET /api/weather/status` additiv mit `restriction` (`reason` `none`, `rain`, `temperature`, `setup_incomplete`, `no_data`, `stale_data`, `invalid_settings`, `invalid_data`, gepruefte Werte, Schwellen, `staleAfter`, `outageGraceMinutes`); bestehende Felder unveraendert, Wintersperre bleibt getrennt (BE-12, PR #42).
- Daily-Check-Ergebnis mit `hint` je Zone und `run_id`.
- API-Konformitaetstests gegen Node- und Go-Backend mit Geraetesimulator (Loxone, Tasmota, MQTT, Wetterdienste), OpenAPI-Pruefung, Zeittests und anonymisierter Bestandsdatenbank (`test/conformance`, `test/devicesim`, PR #24, #27, #30).
- Uebergabetest Node -> Go -> Node -> Go auf einer Kopie der anonymisierten Datenbank (CI-Job `handover`).
- Werkzeuge `tools/find-sensitive-data.py` und `tools/anonymize-db.py` fuer Datenbankkopien (PR #25, #26, #28) sowie `tools/prepare-probe.py`, `tools/compare-history.py` und `deploy/probe/compose.yaml` fuer den Probelauf des Go-Backends.
- Release-, Wartungs- und Dependabot-Workflows nach pmss-Muster: Images `edge`, `sha` und `development` bei jedem Push, Release per manuellem Workflow (PR #29).

### Fixed
Nur im Go-Backend; das Node-Backend behaelt das alte Verhalten.
- Speichern der Konfiguration meldet Schreibfehler statt Erfolg (BE-07).
- MQTT-Konfiguration aus `POST /api/mqtt/config` bleibt ueber Neustarts erhalten (BE-04).
- `POST /api/seasonal-factors/bulk` speichert atomar; ein ungueltiger Wert aendert keinen Monat (BE-08).
- `GET /api/settings/control-methods` und `GET /api/zones/control-stats` antworten wie dokumentiert statt mit 500 bzw. 400.
- Tasmota-Rueckmeldungen werden auch fuer nach dem MQTT-Verbindungsaufbau angelegte Geraete abonniert.

### Removed
- Workflows `docker-publish.yml` und `ci.yml` (Jest); ersetzt durch `release.yml` und `conformance.yml`.

### Security
- `gorilla/websocket` auf eine Version ohne GO-2026-6278 aktualisiert.

### Documentation
- Web-GUI-Spezifikation und -Implementierungsplan, Backend-Issues BE-01 bis BE-12, Backend-Implementierungsplan mit Entscheidungen E-01 bis E-10, `docs/GO-BACKEND.md`, `docs/UMSTELLUNG.md`, `docs/RELEASE.md` und `docs/API-ABWEICHUNGEN.md`.
- README-Dokumentation der Tasmota-Berry-Controller-Dateien, ihrer Peripherierollen, des Ladens beim Start und der ADS1115-MQTT-Geraetetopic-Konfiguration.

## [3.0.0] - 2026-10-08

### Added
- 🌦️ **Verpflichtender Weather Service für automatische Bewässerung**
  - Open-Meteo und OpenWeatherMap liefern aktuelle Temperatur und Niederschlagsprognosen; der Anbieter ist austauschbar
  - Regenrestriktion mit konfigurierbarer Niederschlagsmenge in mm und Vorhersagezeitraum sowie Temperaturrestriktion mit Mindesttemperatur
  - Neuer Status-Endpunkt `GET /api/weather/status` mit Anbieter, letzter erfolgreicher Aktualisierung, Ausfalldauer und Freigabestatus der Automatik
  - Wetter-Verbindungstest im Setup Wizard; Wetterkonfiguration muss erfolgreich getestet werden, bevor sie gespeichert werden kann
- 🛡️ **Ausfallschutz für automatische Bewässerung**
  - Nutzt bei kurzfristigem Ausfall die letzten gültigen Wetterdaten; nach zwei Stunden ohne erfolgreiche Aktualisierung wird die Automatik gesperrt
  - Nach Neustart bleibt automatische Bewässerung bis zur ersten erfolgreichen Wetterabfrage gesperrt
  - Wetter-, Ausfall-, Wiederherstellungs- und Bewässerungsentscheidungen werden protokolliert

### Changed
- ❄️ **Wintersperre wird ausschließlich in der Datenbank verwaltet**
  - Datenbankstatus ist die einzige Quelle für Web-GUI, REST-API sowie manuelle und automatische Bewässerung
  - Standardwert ist `false`; der Wintermodus wird nicht mehr aus `config.json` gelesen oder dort gespeichert
  - Aktivieren und Deaktivieren speichert Status und Aktivierungszeitpunkt in der Datenbank
- 🔧 **Strukturierte Wetterkonfiguration**
  - Wetterstandort, Regenrestriktion und Temperaturrestriktion werden in `location`, `rain` und `temperature` gespeichert; Restriktionen besitzen keine `enabled`-Flags
  - Bestehende `lat`/`lon`-Werte werden migriert; `rainAmountThreshold` bleibt als Millimeter-Schwellwert erhalten
  - Das alte `rainThreshold` war ein Prozentwert für Regenwahrscheinlichkeit und wird nicht als Millimeterwert interpretiert
- 🧭 **Automatik und Setup**
  - Geplante Läufe und automatische Bewässerung prüfen Wetter unmittelbar vor dem Start
  - Manuelle Bewässerung unterliegt nicht den Regen- oder Temperaturrestriktionen; die Wintersperre bleibt separat und global wirksam
  - Weather Service wird im Setup und in der README als Voraussetzung für automatische Bewässerung dokumentiert; MQTT bleibt optional

### Fixed
- 🔒 Automatische Bewässerung startet nicht mehr bei fehlenden, ungültigen oder zu lange nicht aktualisierten Wetterdaten
- 🌡️ Temperaturwerte behalten ihre Genauigkeit für den Vergleich mit der Mindesttemperatur

## [2.2.2] - 2026-10-08

### Security
- 🛡️ **Helmet HTTP security headers**
  - Added Helmet middleware globally to the Express server
  - Enabled Helmet's default security headers; Content Security Policy remains disabled because existing pages use inline scripts and styles

## [2.2.1] - 2026-09-02

### Fixed
- 🔧 **Sauberer Shutdown mit `better-sqlite3`**
  - `db.close()` wird nun synchron aufgerufen (kein Callback mehr), da `better-sqlite3` – anders als das frühere `sqlite3`-Paket – keinen Callback unterstützt
  - Behebt einen hängenden Shutdown, bei dem das abschließende Schließen der Datenbankverbindung nie abgeschlossen wurde
- 🔧 **Fehler `TypeError: The database connection is not open`**
  - Der HTTP-Server wird beim Shutdown nun **vor** der Datenbank geschlossen
  - Verhindert, dass eingehende Requests (z. B. `GET /api/schedules`) während des Herunterfahrens auf die bereits geschlossene DB zugreifen

### Technical Details
- `src/services/process-lifecycle.js`
  - `setRuntimeDependencies()` akzeptiert nun optional die HTTP-`server`-Instanz
  - Shutdown-Reihenfolge: HTTP-Server → Timer/Crons → MQTT → Datenbank
  - Synchrones `db.close()` statt Callback-basiertem Aufruf
- `bin/server.js`
  - `app.listen()`-Instanz wird gespeichert und über `setRuntimeDependencies({ db, server })` an das Lifecycle-Management übergeben

### Benefits
- 🛡️ **Stabilität:** Zuverlässiger, vollständig abgeschlossener Shutdown
- 🧹 **Sauberkeit:** Keine DB-Zugriffe mehr nach dem Schließen der Verbindung

---

## [2.2.0] - 2026-09-02

### Changed
- ⬆️ **Node.js 26 Migration**
  - Aktualisierung auf Node.js 26 (`node:26-alpine` im Dockerfile)
  - `engines.node` in `package.json` auf `>=26.4.0` angehoben

- 🗄️ **Datenbank-Layer: Umstellung auf `better-sqlite3`**
  - Wechsel von der asynchronen `sqlite3`-API auf das synchrone `better-sqlite3`
  - Verbesserte Performance und vereinfachtes Error-Handling
  - Nutzung von WAL-Journal-Modus (`journal_mode = WAL`)

### Fixed
- 🔧 **WS_PORT Fallback**
  - `WS_PORT` verwendet nun einen Standardwert (`3001`), falls die Umgebungsvariable nicht gesetzt ist

### Technical Details: Docker & Build
- **Dockerfile-Optimierung**
  - Umstellung von `npm ci` auf `npm install` für mehr Flexibilität bei der Abhängigkeitsverwaltung
  - `--omit=dev --ignore-scripts` beim Installieren, um den impliziten `node-gyp`-Build-Step (npm 11) zu vermeiden
  - `better-sqlite3` 13.x nutzt den passenden Alpine/musl-Prebuild
  - Entfernen von `package-lock.json` aus `.dockerignore` für bessere Dependency-Verwaltung
  - Bereinigung nicht benötigter System-Pakete (`sqlite` entfernt, nur `curl` und `tzdata`)

### Benefits
- ⚡ **Performance:** Schnellere, synchrone DB-Zugriffe via `better-sqlite3`
- 🛡️ **Stabilität:** Robusterer Container-Build und WS-Port-Handling
- 🔐 **Aktualität:** Aktuelle Node.js-LTS-Basis

---

## [2.1.1] - 2026-07-05

### Fixed
- 🔧 **Weather Service Bugfixes**
  - Fixed `getWeatherIconFromOWM()` returning `null` - now properly maps OpenWeatherMap codes to emojis
  - Fixed `checkRainCondition()` with inconsistent condition names (mixed case) - now uses lowercase only
  - Improved `shouldSkipWateringDueToWeather()` to consider both rain conditions AND precipitation amount
  - Fixed unused variable `condition` in loop (changed to `Object.values()`)

### Improved
- 📋 **Weather Code Logging**
  - Added warning logs for unmapped weather codes in all three weather providers
  - Logs warn when OWM codes, WMO codes, or generic weather info codes are not found
  - Helps with debugging and tracking unknown weather conditions

### Changed
- 🔧 **Configuration Updates**
  - Added `rainAmountThreshold` (2mm) to default weather config in `loader.js` for consistency

### Technical Details
- `getWeatherIconFromOWM()` - Now correctly iterates through WEATHER_CONDITIONS and maps OWM codes
- `normalizeWeatherCode()` - Improved with specific warnings for OWM vs WMO code mismatches
- `getWeatherInfoFromCode()` - Added validation check and warning for unmapped codes
- `checkRainCondition()` - Now only checks lowercase condition names: 'rain', 'thunderstorm', 'drizzle'
- `shouldSkipWateringDueToWeather()` - Returns `true` if EITHER rain condition OR rain amount exceeds threshold

### Benefits
- 🛡️ **Reliability:** Unknown weather codes are now logged for debugging
- 🎯 **Correctness:** Consistent weather condition handling across providers
- 📊 **Monitoring:** Better visibility into weather data processing

---

## [2.1.0] - 2026-07-04

### Security
- 🔒 **CRITICAL:** Removed compromised `axios` dependency (MSC-2026-3522, MAL-2026-2307)
  - Detected malicious code in axios npm package
  - Immediate migration to native Fetch API

### Changed
- 🔄 **Major Refactoring: HTTP Client Migration**
  - Migrated from `axios` to native `fetch` API (available since Node 18+)
  - Removed unnecessary `node-fetch` polyfill dependency
  - Simplified HTTP request handling across all services

### Improved
- 📦 **Dependency Optimization**
  - Reduced external dependencies (removed 2 HTTP client packages)
  - Leverages native Node.js 22+ Fetch API
  - Smaller bundle size, fewer vulnerabilities
  
### Technical Details: Migration
- **Services Updated:**
  - `src/services/zone-control.js` - Loxone HTTP control
  - `src/services/weather.js` - Weather API calls (Open-Meteo, OpenWeatherMap, Nominatim)
  - `src/services/loxone.js` - Loxone connection checks
  
- **Implementation:**
  - Replaced `axios.get()` with native `fetch()`
  - Updated response handling: `response.data` → `response.json()`
  - Maintained error handling and Basic Auth support
  - All timeouts and headers work identically

- **Tests Updated:**
  - `tests/loxone.test.js` - Uses `global.fetch` mock (Jest)
  - All test cases pass without changes to logic

### Benefits
- 🛡️ **Security:** Removed malicious dependency immediately
- 📉 **Size:** Smaller production builds
- ⚡ **Performance:** Native API (no extra module overhead)
- 🔐 **Maintenance:** Fewer third-party vulnerabilities to track
- ✅ **Compatibility:** Node 22+ (as specified in `engines`)

### Migration Status
- ✅ All HTTP calls refactored
- ✅ No breaking changes to API or functionality
- ✅ Tests passing
- ✅ Error handling maintained

---

## [1.8.0] - 2026-07-03

### Improved
- 🔧 **Major Refactoring: Database Layer Abstraction**
  - Centralized all database operations in `src/database/queries.js`
  - Removed 50+ direct `db.all()`, `db.get()`, `db.run()` calls from routes
  - Consistent async/await pattern across all database operations
  - Improved error handling and validation

### Added
- ✅ 50+ database helper functions for CRUD operations
- ✅ Dedicated transaction management functions (`dbBeginTransaction()`, `dbCommit()`, `dbRollback()`)
- ✅ Query wrapper functions for zones, schedules, sequences, history
- ✅ Batch operation functions for efficient multi-record updates
- ✅ Settings management helper functions

### Technical Details: Database Layer Refactoring

#### Query Helper Functions
- **Generic Wrappers:** `dbAll()`, `dbGet()`, `dbRun()`
- **Zone Operations:** `getAllZones()`, `getZoneById()`, `getActiveZoneIds()`, `getZoneIds()`, `getZoneControlStats()`
- **Schedule Operations:** `getAllSchedules()`, `getScheduleById()`, `getScheduleDirectById()`
- **Sequence Operations:** `getAllSequences()`, `getSequenceById()`
- **History & Analytics:** `getHistory()`, `getDatabaseSchema()`

#### CRUD Operations (Now Centralized)
- **Zones:** `createZone()`, `deleteZone()`, `updateZoneSettings()`, `updateZoneControl()`
- **Schedules:** `createSchedule()`, `updateSchedule()`, `deleteSchedule()`
- **Sequences:** `createSequence()`, `updateSequence()`, `deleteSequence()`

#### Transaction Management
- `dbBeginTransaction()` - Start transaction
- `dbCommit()` - Commit changes
- `dbRollback()` - Rollback on error

#### Settings & Batch Operations
- `getSettingsByPattern()` - Query settings with wildcard
- `updateZoneNamesBatch()` - Atomic batch updates
- `updateDailyCheckSettings()` - Multi-field settings update

#### Export/Backup Functions
- `exportAllZones()`, `exportAllSequences()`, `exportAllSchedules()`

### Routes Refactored (10 files)
- ✅ `zones.js` - 8 endpoints
- ✅ `schedules.js` - 7 endpoints
- ✅ `sequences.js` - 6 endpoints
- ✅ `history.js` - 1 endpoint
- ✅ `database.js` - 1 endpoint
- ✅ `backup.js` - 2 endpoints (with transaction support)
- ✅ `settings.js` - 4 endpoints
- ✅ `mqtt.js` - 4 endpoints (removed duplicates)
- ✅ `operations.js` - 1 endpoint
- ✅ Updated `queries.js` - 50+ new functions

### Statistics
- **Direct DB calls removed:** 70+
- **Code duplication eliminated:** 100%
- **Routes now clean:** 10/10 (100%)
- **Test coverage ready:** All functions isolated and testable

### Benefits
- 📦 **Maintainability:** Database logic centralized
- 🔄 **Consistency:** Unified async/await pattern
- 🧪 **Testability:** Independent, mockable functions
- 🛡️ **Error Handling:** Consistent validation
- 📈 **Scalability:** Easy to extend with new operations
- 🎯 **Performance:** Optimized queries with batch operations

---

## [1.7.0] - 2026-07-03

### Added
- ✅ New endpoint `POST /api/operations/stop-all` for simultaneous stopping of all zones AND sequences
- ✅ AbortController-based sequence management
- ✅ Tracking of running sequences with abort signals
- ✅ GUI "Stop All" button now also stops running sequences

### Improved
- 🔧 Sequences can now be cleanly aborted (without leaving state behind)
- 🔧 Improved error handling when aborting sequences

### Details: Unified Stop-All Functionality
- **New Endpoint:** `POST /api/operations/stop-all`
- Stops **all active zones** immediately
- Stops **all running sequences** immediately
- AbortController-based implementation for clean shutdown
- Detailed response with statistics:
  ```json
  {
    "success": true,
    "message": "3 zones and 1 sequences stopped",
    "zones_stopped": 3,
    "sequences_stopped": 1
  }
  ```

### Technical Details
- Tracking of `activeSequences` map with AbortController
- Sequence abort is checked before each zone
- The current zone is cleanly stopped on abort
- User receives immediate feedback via log output

---

## [1.6.0] - 2026-01-15

### Added
- ✅ Seasonal adjustment of watering duration
- ✅ Monthly factors (0–200%) for automatic duration adjustment
- ✅ Integration into Daily-Check and sequences
- ✅ API endpoints for bulk updates

### Details: Seasonal Watering Factors
- Month-specific adjustment of watering duration (0–200%)
- Automatic application in Daily-Check and sequences
- Default values:
    - **Winter** (Jan, Feb, Nov, Dec): 60–70% (less water)
    - **Spring** (March, April): 80–90% (increasing)
    - **Summer** (May–Aug): 100% (full watering)
    - **Fall** (Sep, Oct): 90–80% (decreasing)
- API Endpoints:
    - `GET /api/seasonal-factors` - Get all factors
    - `GET /api/seasonal-factors/current` - Get current month
    - `PUT /api/seasonal-factors/:month` - Change individual month
    - `POST /api/seasonal-factors/bulk` - Change all months at once

### Fixed
- 🔧 Bugfix: Daily-Check now waits correctly between zones

---

## [1.5.0] - 2025-10-05

### Added
- ✅ History tracking with complete logging of all actions
- ✅ MQTT detail topics with context information
- ✅ Daily check: Mode selection (individual zones/sequence)
- ✅ Zone-specific settings and priorities
- ✅ Automatic watering based on soil moisture
- ✅ Improved MQTT configuration page

### Details: History Tracking System
- Complete logging of all watering actions in the SQLite database
- Trigger types: `manual`, `mqtt`, `daily_check`, `sequence`, `auto_water`, `schedule`
- Source tracking: Distinction between web_ui, mqtt_command, automatic, etc.
- API Endpoint: `GET /api/history?limit=100&zone_id=1`

### Details: Extended MQTT Integration
- Status topic: `irrigation/zone/{id}/status` (on/off with a retained flag)
- Detail topic: `irrigation/zone/{id}/detail` (JSON with trigger, duration, source, timestamp)
- Daily-Check-Results via MQTT for external monitoring systems

### Details: Daily Watering Check – Extended
- **Mode selection**: Individual zones (moisture-based) or sequence execution
- Weather-based control with a configurable rain threshold
- Winter lock integration
- Configurable via Setup UI (time, mode, sequence)

### Details: Zone-Specific Settings
- Standard watering duration per zone
- Priority system for water shortage situations
- Moisture thresholds (minimum & optimal)
- Automatic watering based on sensor data

### Fixed
- 🔧 Various bugfixes and performance improvements

---

## Versioning

- **MAJOR**: Incompatible API changes
- **MINOR**: New features, backward compatible
- **PATCH**: Bugfixes and minor improvements

---

## Future Features (Roadmap)

- [ ] Advanced analytics dashboard
- [ ] Support for additional irrigation systems

---

**For the latest development see:** https://gitea.suedtirolerstrasse.duckdns.org/noschvie/loxberry-smart-irrigation

### Added
- ✅ New endpoint `POST /api/operations/stop-all` for simultaneous stopping of all zones AND sequences
- ✅ AbortController-based sequence management
- ✅ Tracking of running sequences with abort signals
- ✅ GUI "Stop All" button now also stops running sequences

### Improved
- 🔧 Sequences can now be cleanly aborted (without leaving state behind)
- 🔧 Improved error handling when aborting sequences

### Details: Unified Stop-All Functionality
- **New Endpoint:** `POST /api/operations/stop-all`
- Stops **all active zones** immediately
- Stops **all running sequences** immediately
- AbortController-based implementation for clean shutdown
- Detailed response with statistics:
  ```json
  {
    "success": true,
    "message": "3 zones and 1 sequences stopped",
    "zones_stopped": 3,
    "sequences_stopped": 1
  }
  ```

### Technical Details
- Tracking of `activeSequences` map with AbortController
- Sequence abort is checked before each zone
- The current zone is cleanly stopped on abort
- User receives immediate feedback via log output

---

## [1.6.0] - 2026-01-15

### Added
- ✅ Seasonal adjustment of watering duration
- ✅ Monthly factors (0–200%) for automatic duration adjustment
- ✅ Integration into Daily-Check and sequences
- ✅ API endpoints for bulk updates

### Details: Seasonal Watering Factors
- Month-specific adjustment of watering duration (0–200%)
- Automatic application in Daily-Check and sequences
- Default values:
    - **Winter** (Jan, Feb, Nov, Dec): 60–70% (less water)
    - **Spring** (March, April): 80–90% (increasing)
    - **Summer** (May–Aug): 100% (full watering)
    - **Fall** (Sep, Oct): 90–80% (decreasing)
- API Endpoints:
    - `GET /api/seasonal-factors` - Get all factors
    - `GET /api/seasonal-factors/current` - Get current month
    - `PUT /api/seasonal-factors/:month` - Change individual month
    - `POST /api/seasonal-factors/bulk` - Change all months at once

### Fixed
- 🔧 Bugfix: Daily-Check now waits correctly between zones

---

## [1.5.0] - 2025-10-05

### Added
- ✅ History tracking with complete logging of all actions
- ✅ MQTT detail topics with context information
- ✅ Daily check: Mode selection (individual zones/sequence)
- ✅ Zone-specific settings and priorities
- ✅ Automatic watering based on soil moisture
- ✅ Improved MQTT configuration page

### Details: History Tracking System
- Complete logging of all watering actions in the SQLite database
- Trigger types: `manual`, `mqtt`, `daily_check`, `sequence`, `auto_water`, `schedule`
- Source tracking: Distinction between web_ui, mqtt_command, automatic, etc.
- API Endpoint: `GET /api/history?limit=100&zone_id=1`

### Details: Extended MQTT Integration
- Status topic: `irrigation/zone/{id}/status` (on/off with a retained flag)
- Detail topic: `irrigation/zone/{id}/detail` (JSON with trigger, duration, source, timestamp)
- Daily-Check-Results via MQTT for external monitoring systems

### Details: Daily Watering Check – Extended
- **Mode selection**: Individual zones (moisture-based) or sequence execution
- Weather-based control with a configurable rain threshold
- Winter lock integration
- Configurable via Setup UI (time, mode, sequence)

### Details: Zone-Specific Settings
- Standard watering duration per zone
- Priority system for water shortage situations
- Moisture thresholds (minimum & optimal)
- Automatic watering based on sensor data

### Fixed
- 🔧 Various bugfixes and performance improvements

---

## Versioning

- **MAJOR**: Incompatible API changes
- **MINOR**: New features, backward compatible
- **PATCH**: Bugfixes and minor improvements

---

## Future Features (Roadmap)

- [ ] Advanced analytics dashboard
- [ ] Support for additional irrigation systems

---

**For the latest development see:** https://gitea.suedtirolerstrasse.duckdns.org/noschvie/loxberry-smart-irrigation
