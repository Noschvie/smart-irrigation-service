# Backend-Issue-Vorschlaege fuer die neue Web-GUI

## Status und Rahmen

Diese Liste ergaenzt die [Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md).
Die Punkte sind als GitHub-Issues angelegt; die Kennung `BE-NN` entspricht
Issue #NN (Spalte "Issue"). Umgesetzt werden sie im Go-Backend gemaess dem
[Backend-Implementierungsplan](BACKEND-IMPLEMENTIERUNGSPLAN.md); die
Node-Version ist eingefroren. Die Liste aendert weder das Backend noch dessen
Schnittstellen.

Grundlage sind die bestehende Implementierung und das GUI-Review vom 07.12.2026.
Die priorisierten Punkte sind nach ihrer Bedeutung fuer eine sichere und
zuverlaessige GUI eingeordnet, nicht nach geschaetztem Umsetzungsaufwand:

- **P0:** Sicherheitsrelevantes Verhalten; die GUI darf bis zur Klaerung oder
  Behebung keine weitergehende Sicherheit zusichern.
- **P1:** Fehler mit direkter Auswirkung auf Betrieb oder persistente Einstellungen.
- **P2:** Verbesserungen und optionale Erweiterungen fuer eine aussagekraeftige GUI.

Bestehende Pfade, Methoden und Felder bleiben grundsaetzlich erhalten.
Zusaetzliche Felder oder Endpunkte sind als additive Erweiterungen zu behandeln.
Wo eine Fehlerkorrektur das beobachtbare Verhalten bestehender Clients aendert,
ist dies im jeweiligen Issue einschliesslich Migration und Regressionstests
ausdruecklich zu entscheiden; keine stille Breaking Change.

## Uebersicht

| Kennung | Issue | Prioritaet | Vorschlag | Einordnung |
|---|---|---|---|---|
| BE-01 | [#1](https://github.com/Noschvie/smart-irrigation-service/issues/1) | P0 | Globalen Stopp fuer laufende Bewaesserungsablaeufe zuverlaessig machen | Korrektur |
| BE-02 | [#2](https://github.com/Noschvie/smart-irrigation-service/issues/2) | P0 | Fehler bei Ventilsteuerung und Interlock zuverlaessig melden | Korrektur |
| BE-03 | [#3](https://github.com/Noschvie/smart-irrigation-service/issues/3) | P1 | Zonen mit passender Steuerungsart und Zielzuordnung anlegen | Korrektur, additive Eingabe |
| BE-04 | [#4](https://github.com/Noschvie/smart-irrigation-service/issues/4) | P1 | MQTT-Konfiguration ueber Neustarts hinweg persistieren | Korrektur |
| BE-05 | [#5](https://github.com/Noschvie/smart-irrigation-service/issues/5) | P1 | Gemessene 0 % von fehlenden Feuchtigkeitsdaten unterscheiden | Korrektur, evtl. additive Metadaten |
| BE-06 | [#6](https://github.com/Noschvie/smart-irrigation-service/issues/6) | P1 | Saisonfaktor 0 % im Daily-Check-Einzelzonenmodus beruecksichtigen | Korrektur, Verhaltensentscheidung |
| BE-07 | [#7](https://github.com/Noschvie/smart-irrigation-service/issues/7) | P1 | Fehler beim Speichern der Anwendungskonfiguration melden | Korrektur |
| BE-08 | [#8](https://github.com/Noschvie/smart-irrigation-service/issues/8) | P2 | Saisonale Faktoren atomar als Ganzes speichern | Korrektur |
| BE-09 | [#9](https://github.com/Noschvie/smart-irrigation-service/issues/9) | P2 | Verfuegbarkeit und Zeitraum von Regenwahrscheinlichkeiten kennzeichnen | Additive Erweiterung |
| BE-10 | [#10](https://github.com/Noschvie/smart-irrigation-service/issues/10) | P2 | Effektive Scheduler-Zeitzonen fuer die GUI bereitstellen | Additive Erweiterung |
| BE-11 | [#11](https://github.com/Noschvie/smart-irrigation-service/issues/11) | P2 | Laufstatus und Ergebnis von Bewaesserungsablaeufen bereitstellen | Optionale Erweiterung |
| BE-12 | [#12](https://github.com/Noschvie/smart-irrigation-service/issues/12) | P2 | Gruende fuer wetterbedingte Automatik-Sperren bereitstellen | Optionale Erweiterung |

## BE-01: Globalen Stopp fuer laufende Bewaesserungsablaeufe zuverlaessig machen

**Problem:** `POST /api/operations/stop-all` stoppt die ermittelten aktiven Zonen
und signalisiert den registrierten Sequenzen den Abbruch. Der Daily-Check im
Einzelzonenmodus ist nicht Teil dieser Registrierung und kann nach seiner
Wartezeit weitere Zonen starten. Auch waehrend eines laufenden Sequenzschritts
ist dessen Wartezeit nicht abbruchfaehig. Gleichzeitig koennen Start- und
Stoppvorgaenge sowie mehrere Starts derselben Sequenz konkurrieren.

**Ziel:** Bereits gestartete oder vor dem Stopp eingeleitete Bewaesserungslaeufe
geordnet abbrechen, ohne den Endpunkt zu ersetzen. Der Stopp soll nicht
unbeabsichtigt zukuenftige, unabhaengig geplante Ausfuehrungen dauerhaft
deaktivieren. Eine physische Abschaltung kann nur entsprechend den tatsaechlich
verfuegbaren Geraeterueckmeldungen zugesichert werden; siehe BE-02.

**Akzeptanzkriterien:**

- Ein Stopp waehrend Daily-Check, Sequenzschritt, Zwischenpause oder
  feuchtigkeitsbasierter Automatik verhindert weitere Zonenstarts aus den
  betroffenen, bereits laufenden Ablaeufen.
- Ein Stopp waehrend eines noch nicht abgeschlossenen Startvorgangs fuehrt nicht
  zu einem nachtraeglich unkontrolliert laufenden Ventil. Mehrfachstarts
  derselben Sequenz gehen nicht durch Ueberschreiben der Laufregistrierung verloren.
- Laufende Wartezeiten/Timer werden beendet; alte Timer duerfen spaetere,
  unabhaengige Laeufe nicht versehentlich stoppen.
- Teilfehler beim Stoppen werden gemeldet; bei wiederholtem Stopp und spaeterem
  planmaessigem Start ist das Verhalten definiert und getestet.
- Der bestehende Endpunkt und die Felder `success`, `zones_stopped` und
  `sequences_stopped` bleiben fuer erfolgreiche Antworten erhalten. Bedeutung
  von Zaehlern und eventuell unbestaetigten Abschaltungen dokumentieren.

**Zu entscheiden:** Soll der Einzelstopp einer Zone nur diese Zone stoppen oder
auch den zugehoerigen Sequenz-/Daily-Check-Lauf abbrechen? Die Wintersperre ist
derzeit eine separate Aktion und nicht automatisch ein globaler Stopp.

**Umsetzung im Go-Backend:** Der Einzelstopp bricht den ganzen zugehoerigen
Lauf ab (E-04); die Wintersperre bleibt eine eigene Einstellung. Verhalten je
Lage, Bedeutung der Zaehler und zugehoerige Tests stehen in
[BACKEND.md](BACKEND.md), Abschnitt Ablaufsteuerung, "Globalstopp im
Detail".

**Belege:** [operations.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/operations.js),
[daily-check.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/daily-check.js),
[sequences.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/sequences.js),
[zone-runner.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/zone-runner.js).

## BE-02: Fehler bei Ventilsteuerung und Interlock zuverlaessig melden

**Problem:** Ein fehlgeschlagener Loxone-/MQTT-/Tasmota-Steuerungsversuch kann
in `controlZone` lediglich protokolliert werden. Aufrufer werten das Ergebnis
nicht durchgehend aus; API-Antwort und gespeicherter Status koennen deshalb
Erfolg oder Aktivitaet anzeigen, obwohl der Schaltversuch fehlschlug. Auch ein
Interlock kann den alten Datenbankstatus bereinigen, obwohl das Abschalten der
alten Zone nicht erfolgreich war.

**Akzeptanzkriterien:**

- Bekannte Fehler beim Senden von Start-/Stoppbefehlen erreichen Einzel- und
  Globalaktionen sowie automatische Ausfuehrungen als Fehler; kein
  success-geformtes Ergebnis fuer einen bekannten Fehlversuch.
- Ein Start einer weiteren Zone wird nicht als sicherer Interlock behandelt,
  wenn das Abschalten der vorherigen Zone bekanntlich fehlgeschlagen ist.
- Angeforderter, vom Geraet gemeldeter und nicht bestaetigter Zustand werden
  fachlich unterschieden. Ohne Hardware-Feedback wird kein physischer
  Ventilzustand behauptet; ein Timeout ist keine positive Geraetebestaetigung.
- Fehler, Timeout und Geraeterueckmeldung sind fuer Loxone, Tasmota und
  generisches MQTT mit simulierten Geraeten abgedeckt.
- Vorhandene Routen und Erfolgsfelder bleiben erhalten. Korrigierte
  Fehlerstatus/`success`-Semantik ist eine Verhaltensaenderung und wird auch
  gegen bestehende Clients getestet und dokumentiert.

**Umsetzung im Go-Backend:** Schaltfehler werden als HTTP 502 gemeldet,
der Interlock startet keine Zone, solange eine andere nicht nachweislich aus
ist, und Tasmota-Befehle tragen `confirmed`. Fehler automatischer Ablaeufe
erreichen die Clients als WebSocket-Ereignis `zone_error`, `GET /api/zones`
zeigt den Ventilzustand in `valve_state`, MQTT- und WebSocket-Status werden
nur fuer bekannte Zustaende gesendet, und der Daily-Check weist Fehler je
Zone aus. Wo welcher Fehler ankommt und welche Tests das belegen, steht in
[BACKEND.md](BACKEND.md), Abschnitt Ablaufsteuerung, "Schaltfehler im
Detail".

**Belege:** [zone-control.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/zone-control.js),
[zone-runner.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/zone-runner.js),
[zones.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/zones.js).

## BE-03: Zonen mit passender Steuerungsart und Zielzuordnung anlegen

**Problem:** Die GUI sendet beim Anlegen einen `loxone_output`. Die aktuelle
Insert-Abfrage setzt jedoch keine Steuerungsart; im aktuellen Schema ist der
Default `tasmota`, waehrend ein `tasmota_topic` fehlt. Die Zone kann dadurch
eine Steuerungsart erhalten, die nicht zur bereitgestellten Zieladresse passt.
Ausserdem ignoriert das Backend die vom alten Frontend vorgeschlagene ID:
Nach Loeschungen oder konkurrierenden Anfragen koennen ID und vorgeschlagener
Ventilname auseinanderlaufen.

**Akzeptanzkriterien:**

- Ein neuer Client kann Steuerungsart und zugehoeriges Ziel bei der Erstellung
  zusammen angeben und erhaelt die tatsaechliche ID und Konfiguration.
- Fehlende oder widerspruechliche Zielzuordnungen werden nicht still als
  betriebsbereite Zone ausgewiesen. Loxone, Tasmota und generisches MQTT werden
  entsprechend ihrer jeweiligen Eingaben behandelt.
- Automatisch vergebene Zielnamen, sofern angeboten, werden anhand der
  tatsaechlich vergebenen ID und ohne Konkurrenzkonflikt bestimmt.
  Explizit uebermittelte Ziele duerfen nicht still ersetzt werden.
- Das Verhalten alter `POST /api/zones`-Payloads wird entschieden und
  regressionsgetestet. Bestehende Zonen werden nicht pauschal umkonfiguriert;
  eine etwaige Migration muss eindeutig und nachvollziehbar sein.

**Hinweis:** `PUT /api/zones/{id}/control` existiert bereits. Eine atomare
Erstellung oder die Aufnahme dieser Funktion in die neue GUI ist eine
bewusste Erweiterung, keine Behauptung ueber den bisherigen GUI-Umfang.

**Belege:** [setup.html](../webfrontend/html/setup.html),
[zones.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/zones.js),
[queries.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/database/queries.js),
[init.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/database/init.js).

## BE-04: MQTT-Konfiguration ueber Neustarts hinweg persistieren

**Problem:** `POST /api/mqtt/config` aktualisiert die separate
MQTT-Laufzeitkonfiguration und ruft danach das Speichern der allgemeinen
Konfiguration auf. Die geaenderten Werte werden dabei nicht erkennbar in
das zu speichernde Konfigurationsobjekt uebernommen. Ein Statusabruf kann
die neuen Werte anzeigen, obwohl nach einem Neustart alte Werte geladen werden.

**Akzeptanzkriterien:**

- `enabled` und `baseTopic` nach erfolgreichem Speichern und simuliertem
  Neustart erneut laden und unveraendert zurueckgeben.
- Vorhandene Broker- und Zugangsdaten bleiben unveraendert; Geheimnisse werden
  weder in Antwort noch Logs ausgegeben.
- Schreib- und Neustartfehler fuehren zu einer nachvollziehbaren Fehlerantwort;
  ein Zustand mit nur teilweise erfolgreicher Aenderung wird klar beschrieben.
- Bestehendes `POST /api/mqtt/config` und `GET /api/mqtt/status` behalten ihre
  Felder und Datentypen. Fehlermeldung bei Schreibfehler mit BE-07 abstimmen.

**Belege:** [mqtt.js (Route)](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/mqtt.js),
[mqtt.js (Runtime)](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/mqtt.js),
[loader.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/config/loader.js).

## BE-05: Gemessene 0 % von fehlenden Feuchtigkeitsdaten unterscheiden

**Problem:** Die feuchtigkeitsbasierte Entscheidung verwendet `moisture || 100`
und ersetzt damit eine gemessene `0` durch `100`; fuer Schwell- und Optimalwert
gibt es analoge Truthiness-Fallbacks. Gleichzeitig werden neue Zonen aktuell
mit `moisture: 0` angelegt, auch bevor eine Sensormessung vorliegt.
Eine blosse Umstellung auf Nullish-Fallback wuerde diese beiden Faelle nicht
voneinander unterscheiden und koennte unbeabsichtigte Bewaesserung ausloesen.

**Akzeptanzkriterien:**

- Eine nachweislich empfangene Messung von 0 % wird als gueltiger Messwert
  behandelt; Schwell- und Optimalwert 0 werden nicht automatisch ersetzt.
- Keine Messung, ungueltige Werte und veraltete Messwerte sind von einer
  aktuellen 0-%-Messung unterscheidbar. Das Verhalten der Automatik fuer
  fehlende/veraltete Daten wird vor Umsetzung festgelegt und getestet.
- Bestandsdaten mit `0` ohne Herkunft sind mehrdeutig. Eine Migration darf sie
  nicht still als echte Messung klassifizieren; sie darf keine unerwartete
  automatische Bewaesserung ausloesen.
- Die GUI kann den Messstatus ohne Raten anzeigen. Falls dafuer Metadaten
  ergaenzt werden, bleibt das bestehende Feld `moisture` fuer alte Clients
  kompatibel; Schema- und MQTT-Migration dokumentieren.
- Grenzfaelle `0`, `100`, Schwelle gleich Messwert, fehlender Sensor und
  Aktivierungs-/Wetter-/Wintersperre sind abgedeckt.

**Belege:** [watering-logic.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/watering-logic.js),
[queries.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/database/queries.js),
[init.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/database/init.js).

## BE-06: Saisonfaktor 0 % im Daily-Check-Einzelzonenmodus beruecksichtigen

**Problem:** Die Setup-Hilfe beschreibt 0 % als keine Bewaesserung. Sequenzen
ueberspringen bei sehr niedrigem Faktor Schritte; der Dauer-Helper fuer den
Daily-Check liefert dagegen selbst bei Faktor 0 mindestens eine Minute.
Der Daily-Check kann dadurch trotz 0-%-Monat eine Einzelzone starten.

**Vorschlag:** Fuer den Daily-Check-Einzelzonenmodus soll 0 % keinen
automatischen Zonenstart ausloesen. Die Behandlung anderer Ausfuehrungspfade
ist vor einer Verhaltensaenderung ausdruecklich festzulegen.

**Akzeptanzkriterien:**

- Bei Faktor 0 und sonst erlaubten Bedingungen startet der Daily-Check im
  Einzelzonenmodus keine Zone und protokolliert den Grund.
- Faktoren knapp ueber 0, Rundung und Mindestdauer werden nach einer
  dokumentierten Regel getestet; bestehende Sequenz- und manuelle Einzelstarts
  werden nicht versehentlich geaendert.
- Die Entscheidung, ob die separate feuchtigkeitsbasierte Automatik ebenfalls
  Saisonfaktoren beruecksichtigt, ist explizit; sie wird heute anders behandelt.
- Die bestehenden Faktoren-Endpunkte und Wertebereiche bleiben erhalten.

**Belege:** [seasonal-adjustment.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/seasonal-adjustment.js),
[daily-check.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/daily-check.js),
[scheduler.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/scheduler.js).

## BE-07: Fehler beim Speichern der Anwendungskonfiguration melden

**Problem:** `saveConfig()` faengt Dateisystemfehler ab und protokolliert sie,
ohne den Fehler an Aufrufer weiterzugeben. Eine API-Aktion kann deshalb
`success:true` melden, obwohl die Konfiguration nicht auf Datentraeger
geschrieben wurde. Beim Setup koennen zudem bereits Zonennamen oder
Laufzeitwerte geaendert worden sein.

**Akzeptanzkriterien:**

- Ein simulierter Schreibfehler fuehrt nicht zu einer Erfolgsmeldung;
  der API-Fehler ist fuer die GUI sichtbar und enthaelt keine Geheimnisse.
- Erfolgreich gespeicherte Einstellungen bleiben nach Neustart erhalten.
- Sind Datenbank, Laufzeitkonfiguration und Datei betroffen, ist das Verhalten
  bei Teilfehlern dokumentiert und wird entweder zurueckgerollt oder als
  Teilfehler gemeldet; ein vollstaendiger Erfolg wird nicht behauptet.
- Bestehende Fehlerformen und Aufrufer von `saveConfig()` werden beruecksichtigt;
  BE-04 soll dieselbe Fehlerbehandlung verwenden.

**Belege:** [loader.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/config/loader.js),
[settings.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/settings.js),
[mqtt.js (Route)](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/mqtt.js).

## BE-08: Saisonale Faktoren atomar als Ganzes speichern

**Problem:** Der Bulk-Endpunkt validiert und speichert jeden Monat nacheinander.
Ist beispielsweise der dritte Faktor ungueltig, koennen Januar und Februar
bereits geaendert sein, obwohl die API einen Fehler liefert.

**Akzeptanzkriterien:**

- Alle zwoelf Werte vor dem Schreiben validieren und innerhalb einer
  Datenbanktransaktion speichern.
- Bei ungueltigem Wert oder simuliertem Datenbankfehler bleibt kein Teilupdate
  zurueck; die GUI erhaelt eine Fehlerantwort.
- Bei gueltigen Werten werden alle Monate aktualisiert. Bestehende Route,
  `factors`-Array und Erfolgsantwort bleiben kompatibel.

**Beleg:** [seasonal-factors.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/seasonal-factors.js).

## BE-09: Verfuegbarkeit und Zeitraum von Regenwahrscheinlichkeiten kennzeichnen

**Problem:** `forecast.daily` repraesentiert nicht durchgaengig echte
Kalendertage. Open-Meteo liefert rollierende 24-Stunden-Maxima;
OpenWeatherMap liefert einen Maximalwert und danach Platzhalter `0, 0`.
Die GUI kann daraus echte 0-%-Wahrscheinlichkeiten fuer spaetere Tage ableiten.

**Akzeptanzkriterien:**

- Fuer neue Clients sind Zeitraum, Verfuegbarkeit und Wert einer Prognose
  eindeutig unterscheidbar; fehlende Werte werden nicht als echte 0 %
  ausgegeben.
- Gelieferte Providerdaten, kurze/fehlende Prognosen und Zeitzonenwechsel sind
  abgedeckt. Keine Werte erfinden und die bestehende wetterbasierte
  Bewaesserungsentscheidung nicht unbeabsichtigt aendern.
- Neue Metadaten/Felder sind additiv. Das vorhandene Zahlenarray fuer
  Bestandsclients wird nicht ohne gesonderte Kompatibilitaetsentscheidung
  durch einen anderen Typ ersetzt; seine Legacy-Semantik dokumentieren.

**Alternative ohne Backend-Aenderung:** Die GUI kann die betreffenden Werte
providerabhaengig als nicht verfuegbar kennzeichnen. Dieses Issue ist keine
Voraussetzung fuer die grundsaetzliche Portierung.

**Beleg:** [weather.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/weather.js).

**Umsetzung im Go-Backend:** `forecast.dailyPeriods` beschreibt jeden Wert
von `forecast.daily` mit Zeitraum, Abdeckung und Verfuegbarkeit; fehlende
Werte sind `null`. Fuer Kalendertage gibt es
`dailyForecast[].precipitationProbabilityMax`. `daily` behaelt seine
Legacy-Semantik. Einzelheiten in [BACKEND.md](BACKEND.md),
"Regenwahrscheinlichkeiten im Detail".

## BE-10: Effektive Scheduler-Zeitzonen fuer die GUI bereitstellen

**Problem:** Wochenzeitplaene verwenden `TZ` bzw. `Europe/Vienna`; der
Daily-Check-Cron wird ohne explizite Zeitzonenoption registriert. Die GUI kennt
die effektiven Zeitzonen nicht und kann einen naechsten Termin in einer anderen
Browser-/Serverzeitzone falsch darstellen.

**Akzeptanzkriterien:**

- Ein additiver, dokumentierter Lesezugriff liefert die tatsaechlich verwendete
  Zeitzone fuer Wochenzeitplaene und Daily-Check getrennt, vorzugsweise als
  IANA-Zeitzonenkennung; unbekannt bleibt explizit unbekannt.
- Unterschiedliche Server-/Browserzeitzonen und Sommer-/Winterzeit sind in
  Tests abgedeckt. Die Anzeige darf aus Uhrzeit und Wochentagen keinen
  bestaetigten Bewaesserungslauf ableiten.
- Die existierenden Scheduler-Regeln werden nicht allein durch Bereitstellung
  der Metadaten geaendert. Eine Vereinheitlichung der Zeitzonen oder
  DST-Ausfuehrungsregeln erfordert eine gesonderte Entscheidung.

**Umsetzung im Go-Backend:** `GET /api/scheduler/timezones` liefert
`weekly_schedules` und `daily_check` getrennt als IANA-Kennung oder explizit
`null`. Beide verwenden bereits gemaess E-08 `IRRIGATION_TIMEZONE`;
der Lesezugriff aendert weder diese Entscheidung noch die in Schritt 5.6
beschlossenen DST-Regeln. Er liefert keine Laufbestaetigung.
Vertrag und Grenzfaelle stehen in [API.md](API.md), die Umsetzung und
zugehoerigen Tests in [BACKEND.md](BACKEND.md), Abschnitt Scheduler.
Die eingefrorene Node-Version bleibt unveraendert.

**Belege:** [constants.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/config/constants.js),
[scheduler.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/scheduler.js).

## BE-11: Laufstatus und Ergebnis von Bewaesserungsablaeufen bereitstellen

**Problem:** Ein manueller Sequenzstart wird asynchron angenommen. Die
bisherige GUI erhaelt Zonenereignisse, aber keinen verknuepften
Sequenzfortschritt oder Abschluss. Ein Erfolg beim Start ist kein Nachweis,
dass alle Schritte ausgefuehrt wurden.

**Akzeptanzkriterien:**

- Ein additiver Lesevertrag stellt laufende Sequenz-/Daily-Check-Laeufe
  einschliesslich eindeutiger Lauf-ID, Startquelle und Zustand bereit.
- Fortschritt und Abschluss unterscheiden mindestens angenommen, laufend,
  abgeschlossen, abgebrochen, teilweise fehlgeschlagen und fehlgeschlagen;
  soweit verfuegbar auch aktuelle Zone und Schrittresultate.
- Mehrere Starts derselben Sequenz sind voneinander unterscheidbar. Nach
  WebSocket-Reconnect kann die GUI den aktuellen Zustand erneut abrufen.
- Geraetezustand und Laufstatus nicht verwechseln; ohne Geraetebestaetigung
  keinen physisch bestaetigten Erfolg ausweisen.
- Vorhandene Startantworten und `zone_update`-/`moisture_update`-Events bleiben
  kompatibel. Ein neues Event oder ein neuer Endpunkt ersetzt sie nicht.

**Entschieden / umgesetzt (Go, Schritt 5.8):** Aktive Laeufe plus
SQLite-Historie fuer 30 Tage, maximal 500 abgeschlossene Eintraege;
beide Grenzen gelten gleichzeitig und nach Neustart. Beim Shutdown/Neustart
aktive Laeufe enden `interrupted`, keine Fortsetzung. BE-01 ist mit PR #37
erfuellt. Additive Endpunkte `/api/runs` und `/api/runs/{id}` sowie `run_id`
in Sequenz-/manuellen Zeitplanstartantworten, ohne Aenderung bestehender
Events. Vertragsdetails und Bestaetigungssemantik:
[BACKEND.md](BACKEND.md), "Laufstatus und Ergebnis".

**Belege:** [sequences.js (Route)](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/sequences.js),
[sequences.js (Service)](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/sequences.js),
[websocket-manager.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/websocket-manager.js).

## BE-12: Gruende fuer wetterbedingte Automatik-Sperren bereitstellen

**Problem:** `GET /api/weather/status` meldet bereits Wetterverfuegbarkeit
und `allowed`, `blocked` oder `suspended`, aber keinen strukturierten Grund
wie Regen, Temperatur, ungueltige Konfiguration oder veraltete Daten.
Die Wintersperre ist ein eigenstaendiger Zustand und nicht in diesem
Wetterstatus enthalten.

**Akzeptanzkriterien:**

- Die bestehende Wetterstatus-Antwort kann additiv um einen stabilen,
  dokumentierten Grund und die relevanten Schwellen/Zeitstempel erweitert werden.
- Wetterbedingte Sperre, nicht verfuegbare/veraltete Daten und ungueltige
  Einstellungen sind unterscheidbar; Grenzwerte und Zweistundenfrist sind getestet.
- Der Wetterstatus wird nicht als vollstaendige Aussage ueber Wintersperre,
  jede einzelne Zone oder den Erfolg eines kuenftigen Laufs bezeichnet.
  Wintersperre bleibt getrennt erkennbar.
- Bestehende Felder und Bedeutung von `GET /api/weather/status` bleiben erhalten.

**Alternative ohne Backend-Aenderung:** Den vorhandenen Status und den
Wintersperren-Endpunkt getrennt anzeigen, ohne einen genaueren Grund zu behaupten.

**Umsetzung im Go-Backend (Schritt 5.8):** `GET /api/weather/status`
erhaelt additiv `restriction` mit stabilem `reason` (`none`, `rain`,
`temperature`, `setup_incomplete`, `no_data`, `stale_data`,
`invalid_settings`, `invalid_data`), den geprueften Werten
(`rainForecastMm`, `temperatureCelsius`, nur bei aktuellen Daten), den
konfigurierten Schwellen, `staleAfter` (letztes erfolgreiches Update plus
zwei Stunden) und `outageGraceMinutes`. Bestehende Felder und ihre
Bedeutung bleiben; der Grund widerspricht `automaticIrrigation` nie. Die
Wintersperre bleibt getrennt (`GET /api/settings/winter-mode`) und aendert
den Wetterstatus nicht. Vertrag, Grenzen und Tests:
[BACKEND.md](BACKEND.md), "Gruende der Wettersperre"; Node-Abweichung
`BE-12-WEATHER-REASON`. Die eingefrorene Node-Version bleibt unveraendert.

**Beleg:** [weather.js](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/services/weather.js),
[weather.js (Route)](https://github.com/Noschvie/smart-irrigation-service/blob/2968276/src/routes/weather.js).

## Nicht automatisch als Backend-Issues anlegen

Layout, Viewer-Navigation, lokale Logsuche, bessere Fehleranzeige,
Zeitplan-Editorverhalten und Beibehaltung der Sequenzreihenfolge sind primaer
GUI-Aufgaben. Ein vollstaendiger Backup-/Restore-Dialog, serverseitige Logsuche
oder eine Syslog-Verwaltung waeren neue Produktfunktionen und sind nicht allein
aus der bestehenden GUI abzuleiten.
