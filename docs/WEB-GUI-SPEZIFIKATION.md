# Web-GUI-Spezifikation fuer Smart Irrigation

## 1. Zweck, Geltungsbereich und Verbindlichkeit

Diese Spezifikation beschreibt die Funktionen, Daten, Bedienablaeufe und
Backend-Vertraege der ehemaligen Anwendung unter `webfrontend` sowie
Gestaltungsvorgaben fuer ihren Nachfolger. Die historische Oberflaeche ist
nicht mehr im Repository enthalten; die OpenAPI-Datei bleibt erhalten.
Der separate Go-Viewer ist die aktuelle Oberflaeche. Die OpenAPI-Datei im
Repository und die eingebettete Viewer-Kopie muessen weiterhin uebereinstimmen.

Das Go-Backend (`cmd/irrigationd`) verantwortet Bewaesserungssteuerung,
Datenbank, Scheduler, MQTT-Anbindung und Wetterdienst. Der separate Go-Viewer
bildet die Praesentationsschicht und nutzt dessen bestehende Schnittstellen.

Moegliche spaetere Korrekturen und additive Erweiterungen sind separat in der
[Backend-Issue-Liste](BACKEND-ISSUES-WEB-GUI.md) erfasst. Sie sind Vorschlaege
und aendern den hier beschriebenen aktuellen Backend-Vertrag nicht.

**Das bestehende Layout ist keine Portierungsvorgabe.** Die Gestaltung der
neuen GUI orientiert sich am Phylax Syslog Viewer. Die konkret uebernommenen
Darstellungs- und Bedienregeln stehen in Abschnitt 11; Irrigation-Funktionen
und Backend-Vertraege bleiben diejenigen dieses Dokuments. Viewer-spezifische
Funktionen und Architektur werden nicht automatisch uebernommen.
Explizit festgelegt sind die Docker-Auslieferung fuer AMD64 und ARM64, SSO
ueber Keycloak/OIDC auch fuer das Wall-Panel, Deutsch und Englisch als
Frontendsprachen mit Deutsch als Standard und
die iPad-Optimierung des Wall-Panels bei weitgehend erhaltenem Erscheinungsbild,
ein eigenes GUI-Image sowie die Rollen `irrigation-users` und
`irrigation-admins`. Die Einzelheiten stehen in 6.4 und 11.8 bis 11.10.

Der [Implementierungsplan](WEB-GUI-IMPLEMENTIERUNGSPLAN.md) ordnet die
Umsetzungsschritte und ihre Abhaengigkeiten.

Stand: 2026-12-07. Analysierter Smart-Irrigation-Repository-Commit:
`4f028256514351f57d168c18beee8859b7ed2a46`.
Der festgehaltene Viewer-Referenzstand steht in Abschnitt 11.1.

Die folgenden Begriffe trennen bewusst verschiedene Anforderungen:

- **Ist/Core:** Nachgewiesene GUI-Funktion bzw. bestehender Backend-Vertrag.
  Dieser Funktionsumfang ist Grundlage der Portierung.
- **Backend-Grenze:** Nachgewiesene Einschraenkung; die neue GUI darf keine
  weitergehende Wirkung behaupten.
- **Gestaltungsvorgabe:** Uebernommene Anforderung an die neue GUI, keine
  Behauptung ueber das Aussehen oder Verhalten der alten GUI.
- **Empfehlung:** Verbesserung ausschliesslich im neuen Frontend. Nicht Teil
  einer stillschweigenden 1:1-Portierung; vor Umsetzung bewusst uebernehmen.
- **Offen:** Eine Entscheidung ist vor dem jeweils betroffenen
  Implementierungsschritt erforderlich.

Bekannte Fehler der alten GUI sind keine zu reproduzierenden API-Anforderungen.
Abweichungen und Empfehlungen stehen in Abschnitt 10, offene Entscheidungen
zur Viewer-Uebernahme sowie bereits getroffene Entscheidungen in Abschnitt 11.7.

## 2. Funktionsbereiche und bestehende Einstiegspfade

Die Pfade dienen als Bestandsreferenz. Neue Oberflaechenrouten sind noch
festzulegen; die Backend-Pfade in Abschnitt 7 sind hingegen unveraenderlich.
Alte GUI-Links und Bookmarks werden nicht automatisch uebernommen oder
weitergeleitet, sondern muessen manuell auf die neue GUI angepasst werden.
Die alten Oberflaechen und Dokumentationsendpunkte auf Port 8030 sind
entfernt; direkte API-Aufrufe auf Port 8030 bleiben bestehen (11.8).

| Bereich | Bestehender Pfad | Fachlicher Umfang |
|---|---|---|
| Dashboard | `/`, `/index.html` | Zonenstatus, manuelles Starten/Stoppen, globaler Stopp, Wetteruebersicht |
| Sequenzen | `/sequences.html` | Erstellen, Anzeigen, Bearbeiten, Starten, Loeschen |
| Zeitplaene | `/schedules.html` | Sequenz zeitgesteuert ausfuehren; CRUD und Aktivierung |
| Setup | `/setup.html` | Verbindungstest, Wetter, Zonen, Wintersperre, Saisonfaktoren, Daily-Check, Export |
| MQTT/Sensoren | Bestandteil von `/setup.html` | MQTT-Status und Basis-Topic (nur Anzeige); Feuchtigkeitsparameter je Zone |
| Regenvorhersage | `/rain-forecast.html` | 24h-Niederschlag und Temperatur, Analyse und Aktualisierung |
| Systemlogs | `/logs.html` | Log-Tail, lokale Suche, manuelles/automatisches Aktualisieren |
| Hilfe | `/help.html` | Einrichtung, Bedienung, API-Verweise, Fehlerbehebung |
| API-Dokumentation | `/docs/swagger-ui.html`, `/docs/openapi.yaml` | Interaktive REST-Dokumentation und Spezifikation |
| Wall-Panel | `/wall-panel/`, `/wall-panel/index.html` | Separate, rein lesende Uhr-/Statusansicht |

Alle Funktionsbereiche muessen unabhaengig vom spaeteren Layout erreichbar sein.
Wall-Panel und API-Dokumentation sind eigenstaendige Oberflaechen, nicht
zusaetzliche Steuerungsfunktionen des Dashboards.

Additiv zum bestehenden GUI-Core zeigt der Viewer unter `/runs` die Laufhistorie
des Go-Backends (6.5, O-55).

Nicht zum bestehenden GUI-Core gehoeren: Statistikseite,
Import-/Restore-Dialog, manuelles Ausfuehren eines Zeitplans, Einzelstopp einer Sequenz,
generische MQTT-Testnachrichten und Loeschen retained MQTT-Nachrichten. Teilweise vorhandene Backend-Endpunkte begruenden noch keine GUI-Anforderung.

## 3. Gemeinsame Daten- und Bedienregeln

### 3.1 Datenhoheit und Einheiten

Das Backend ist Quelle fuer persistente Daten und Ausfuehrungsstatus. Die GUI
haelt geladene Listen und ungespeicherte Formularwerte nur lokal vor. Die aktuelle
GUI verwendet weder Local Storage noch Session Storage fuer diese Einstellungen.
Die rein visuelle Theme-Auswahl der neuen GUI ist davon getrennt und darf gemaess
Abschnitt 11.4 im Browser gespeichert werden.

| Wert | Vertrag |
|---|---|
| IDs | JSON-Zahlen fuer Zonen, Sequenzen, Zeitplaene; in URL-Pfaden dezimal |
| Laufzeit | Minuten; Sequenzschritte und Standarddauer als ganze Zahlen |
| Boden-/Luftfeuchtigkeit | Prozent, `0` ist ein Wert und nicht automatisch fehlend |
| Niederschlag | Millimeter; Wahrscheinlichkeit separat in Prozent |
| Wind | km/h |
| Temperatur | Grad Celsius |
| Saisonfaktor | API `0.0` bis `1.0`; GUI `0` bis `100` Prozent |
| Monat | `1` Januar bis `12` Dezember |
| Wochentag | `0` Sonntag bis `6` Samstag; Darstellung Montag zuerst |
| Uhrzeit | String `HH:mm`, 24-Stunden-Format |
| Zeitstempel | Backend-String; unter anderem ISO-8601 und SQLite-DATETIME |

Numerische SQLite-Flags wie `is_active`, `enabled` und `auto_water_enabled` sind
in REST-Listen typischerweise `0`/`1`. Wintersperre und Daily-Check liefern
`enabled` dagegen als JSON-Boolean. Diese Typen nicht vereinheitlicht ins
Backend zurueckschreiben.

`null`, fehlendes Feld, leere Liste und numerische Null muessen fachlich
unterscheidbar bleiben. Wetterdaten koennen je Provider unterschiedlich
vollstaendig sein. Zonenanzahl und IDs nicht auf 12 oder lueckenlose Nummern
fest verdrahten; die GUI kann weitere Zonen anlegen.

### 3.2 Rueckmeldung und Zustandswechsel

Ist/Core: Ladevorgaenge, leere Listen, Aktionsbestaetigungen und Fehler werden
je nach Seite als Text, Benachrichtigung oder Browserdialog angezeigt.
Erfolgsbenachrichtigungen sind im Bestand meist etwa drei Sekunden sichtbar.
Die konkrete Darstellungsform ist austauschbar.

API-Fehler koennen sowohl mit HTTP-Fehlerstatus als auch mit HTTP 200 und
`success: false` auftreten. Manche Fehlerobjekte enthalten nur `error`.
Ein abgeschlossener HTTP-Aufruf ist deshalb nicht gleichbedeutend mit einer
erfolgreichen Aktion. Siehe Abschnitt 10 fuer bestehende Fehlbehandlungen.

Folgende Aktionen verlangen im Bestand eine explizite Bestaetigung:
globaler Stopp, Sequenzstart, Loeschen einer Zone, Sequenz oder eines Zeitplans.
Abbrechen von Formularbearbeitung fuehrt zu keinem Schreibaufruf.

Stoppaktionen sind keine Wetterabfrage und duerfen nicht von einem verfuegbaren
Wetterdienst abhaengig gemacht werden. Ein Start-Response bestaetigt einen
Auftrag, nicht die gesamte spaetere Ausfuehrung oder physische Ventilrueckmeldung.

### 3.3 Zeitdarstellung

Dashboard: `last_watered` wird relativ angezeigt: unter einer Stunde
sinngemaess "Gerade", danach ganze Stunden bis unter 24h, dann ganze Tage.
Ohne Zeitstempel: "Nie".

Zeitplanseite: Der naechste Termin wird lokal aus Uhrzeit und Wochentagen
berechnet, nicht vom Backend geliefert. Er ist ein **geplanter Termin**, keine
Zusicherung einer Bewaesserung; Wetter, Wintersperre und Ausfuehrungsfehler
koennen die Ausfuehrung verhindern.

Zeitplaene des eingefrorenen Node-Backends verwenden `TZ`, standardmaessig `Europe/Vienna`
(`src/config/constants.js:29`, `src/services/scheduler.js:47-88`).
Die bestehende GUI rechnet dagegen in Browser-Lokalzeit. Daily-Check verwendet
im Bestand einen Cron ohne explizite Zeitzonenoption. Dessen REST-API liefert keine
Scheduler-Zeitzone. Ein Go-Frontend darf somit keine automatisch erkannte
Zeitzonenuebereinstimmung behaupten.

Additive Go-Erweiterung BE-10: `GET /api/scheduler/timezones` liefert
`success:true`, `weekly_schedules` und `daily_check`, die beiden
Zeitzonen jeweils als IANA-Kennung oder explizit `null`. Im Go-Backend
sind sie bereits gemaess E-08 aus `IRRIGATION_TIMEZONE` abgeleitet;
der Abruf aendert keine Scheduler-/DST-Regel. Der Endpunkt liefert keine
naechste Ausfuehrung und keine Bestaetigung einer Bewaesserung.
Der Viewer muss Wochenzeit und Wochentage in `weekly_schedules`,
die Daily-Check-Uhrzeit in `daily_check` interpretieren, bevor ein
geplanter Termin in Browserzeit dargestellt werden kann. Dabei gelten die
bestehenden DST-Regeln aus [BACKEND.md](BACKEND.md).
Bei `null`, 404 (eingefrorenes Node-Backend) oder Abruffehler bleibt die
Zeitzone unbekannt; keine stillschweigende Annahme der Browser-/Serverzone
und keine als sicher ausgegebene naechste Ausfuehrung.
`success` bestaetigt nur den Metadatenabruf. Der Endpunkt ist eine
optionale Erweiterung, keine automatische Erweiterung der
Viewer-Positivliste aus 7.2; diese ist vor einer Viewer-Nutzung bewusst
freizugeben. Fuer den Viewer ist sie mit O-26 fuer beide Rollen
freigegeben.

## 4. Dashboard und manuelle Steuerung

### 4.1 Zonenuebersicht

Dashboard und Wall-Panel zeigen Zonen mit Ventil in der vom Backend gelieferten
Reihenfolge; laufende Zonen und Zonen mit unsicherem Ventilzustand bleiben auch
ohne Ventil sichtbar (O-50). Pro Dashboard-Kachel:

| Information | Datenquelle |
|---|---|
| Identitaet und Name | `id`, `name` |
| Laeuft/Inaktiv | `is_active` |
| Ventilzustand unsicher | `valve_state = "uncertain"` (zusaetzliches Text-Badge) |
| Letzte Bewaesserung | `last_watered` |
| Bodenfeuchtigkeit, falls vorhanden | `moisture` |
| Manuelles Starten/Stoppen | Stopp bei aktivem oder unsicherem Ventilzustand, sonst Start |

Name und Status stehen in der ersten Zeile, relative letzte Bewaesserung,
Bodenfeuchte und Aktion in der zweiten; die Werte sind fuer Screenreader
beschriftet. Eine Ventilzuordnung wird hier nicht angezeigt.
Leere Liste: "Keine Zonen konfiguriert", bei ausschliesslich ausgeblendeten
Zonen "Keine Zone mit Ventil konfiguriert". Admins sehen Anzahl und Link
zur Zonenverwaltung. Keine Auswahl nach
`auto_water_enabled`; manuelle Steuerung ist eine eigene Funktion.

### 4.2 Zone starten oder stoppen

Inaktive Zone ohne unsicheren Ventilzustand: `POST /api/zones/{id}/start` mit `{}`. Dadurch wird die
Standarddauer aus dem Backend verwendet, dort mit Fallback 10 Minuten.
Die aktuelle Dashboard-GUI besitzt **kein** Eingabefeld fuer eine abweichende
manuelle Dauer, obwohl die API `{"duration":15}` unterstuetzt.

Aktive Zone oder Zone mit unsicherem Ventilzustand: `POST /api/zones/{id}/stop`, ohne Body.
Bei fehlendem oder ungueltigem Ziel kann das Backend den Stopp ablehnen.
Nach dem Aufruf wird die Zonenliste im Bestand nach etwa zwei Sekunden neu
geladen; WebSocket-Ereignisse koennen den angezeigten Status vorher aktualisieren.
Ein Einzelstopp bricht eine laufende Sequenz oder einen Daily-Check nicht
notwendigerweise ab; spaetere Schritte koennen weiterlaufen.

Backend-Grenze: Manuelle Einzelstarts sind wetterunabhaengig und nicht saisonal
skaliert. Wintersperre verhindert Starts; der Einzelstart-Endpunkt liefert
dafuer HTTP 423 mit `success:false`, `error` und `message`.
Weitere vom Backend gemeldete Steuerungsfehler sind anzuzeigen. Bekannte
Fehler bei der Ventilsteuerung koennen derzeit jedoch auch bei einer
Erfolgsantwort lediglich protokolliert werden; siehe BE-02. Die GUI
implementiert keine eigene Ventilinterlock-Logik.

### 4.3 Globaler Stopp

Nach Bestaetigung: `POST /api/operations/stop-all`, ohne Body.
Rueckmeldung anhand von `zones_stopped` und `sequences_stopped`, einschliesslich
des Falls, dass keine aktive Zone/Sequenz vorhanden war. Anschliessend Zonen
nachladen.

Backend-Grenze: Ein laufender Daily-Check im Einzelzonenmodus wird nicht als
gesamter Ablauf abgebrochen und kann nach dem Stopp weitere Zonen starten.
Auch konkurrierende Starts und noch laufende Sequenzwartezeiten begrenzen die
Abbruchgarantie. Die GUI darf den Endpunkt nicht als garantierten Not-Aus
darstellen; Verbesserung siehe BE-01.

**Nicht durch `/api/zones/stopall` ersetzen:** Dieser alternative Endpunkt
stoppt nicht die Sequenzsteuerung. Fuer die GUI-Funktion ist der gemeinsame
Operations-Endpunkt verbindlich.

### 4.4 Wetteruebersicht

Der Viewer liest Regen-Schwellwert, Prognosehorizont, Zonen und komplette
Wetterdaten serverseitig und liefert die Seite damit aus (O-52).

`GET /api/settings/config` ist Admins vorbehalten (11.10). Der Viewer liest
die Konfiguration deshalb serverseitig und gibt an `irrigation-users` nur
Regen-Schwellwert und Prognosehorizont weiter; die Gesamtkonfiguration erreicht
den Browser nur mit Admin-Rolle. Der Backend-Vertrag bleibt unveraendert
(O-11).

Anzuzeigen sind Standort, Temperatur, Beschreibung/Icon, Luftfeuchtigkeit,
Wind, historische Regenmenge 24h/48h und die ersten drei Eintraege von
`forecast.daily`. Die derzeitigen Beschriftungen lauten Heute/Morgen/Uebermorgen;
die Backendwerte sind nicht bei jedem Provider echte Kalendertagesprognosen.
OpenWeatherMap liefert fuer die beiden letzten Werte Platzhalter `0`, keine
nachgewiesene Regenwahrscheinlichkeit von 0 %. Siehe BE-09.

Das Go-Backend liefert dazu `forecast.dailyPeriods` (BE-09): je Wert von
`forecast.daily` ein Fenster mit `start`, `end`, `hours`, `available` und
`rainProbability`. Der Viewer zeigt, wenn das Feld vorhanden ist, die Werte
daraus: `available:false` bzw. `rainProbability:null` als "keine Angabe",
nicht als 0 %; ein Fenster mit `hours` unter 24 als unvollstaendig. Die
Beschriftung nennt rollierende 24 Stunden ab `start` (z. B. "naechste
24 h", "24-48 h"), keine Kalendertage. Fuer Kalendertage steht
`dailyForecast[].precipitationProbabilityMax` (nur Open-Meteo, sonst `null`)
bereit. Ohne `dailyPeriods` (Node-Backend) gilt der Hinweis oben.

Regenwarnung bei
`forecast.rainAmountForecastMm >= weather.rain.thresholdMm`.
Legacy-Fallbacks: `forecast.rainAmountNext24h` bzw.
`weather.rainAmountThreshold`. Der Warntext nennt den konfigurierten
`weather.rain.forecastDays`-Zeitraum und die Menge mit einer Nachkommastelle.
Eine Regenwarnung betrifft Automatik, nicht manuelles Bewaessern.

Eine ein-/ausblendbare 24h-Niederschlagsuebersicht zeigt die ersten 24 Werte von
`forecastHourly.precipitation` mit Zeitbezug und Link zur Detailseite.
Zusammenfassung anhand der Summe:

| Summe | Aussage |
|---|---|
| `< 0.5 mm` | Kein nennenswerter Niederschlag |
| `0.5` bis `< 5 mm` | Leichter Niederschlag |
| `5` bis `< 15 mm` | Maessiger Niederschlag |
| `>= 15 mm` | Starker Niederschlag |

Manuelles Wetter-Aktualisieren: `POST /api/weather/refresh`, danach
`GET /api/weather/complete`. Der Backend-Endpunkt umgeht den Wettercache
**nicht**. Die GUI darf keinen erzwungenen neuen Providerabruf zusichern.

Bei nicht verfuegbarem Wetter zeigt der Bestand Platzhalter und den Hinweis
"Automatische Bewaesserung gesperrt". REST-Erreichbarkeit, WebSocket,
Wetterdienst und MQTT sind verschiedene Statusinformationen.

## 5. Konfiguration und Verwaltung

### 5.1 Sequenzen

Liste mit Name, Schrittanzahl, Summe der Basislaufzeiten und den einzelnen
Zonennamen/Laufzeiten in gespeicherter Reihenfolge. Fuer unbekannte Zonen-ID
verwendet der Bestand "Zone {id}".

Erstellen/Bearbeiten: Name und mindestens eine Zone erforderlich. Je ausgewaehlter
Zone wird eine Laufzeit eingegeben; Vorbelegung 10 Minuten, HTML-Bereich 1 bis
60 Minuten. Der Bestandsdialog bietet weder Drag-and-drop-Reihenfolge noch
mehrfache Auswahl derselben Zone. Neue Schritte werden in der Reihenfolge der
Zonenliste gesammelt. Die gespeicherte Array-Reihenfolge ist jedoch fachlich
die Ausfuehrungsreihenfolge, nicht bloss ein Layoutdetail.

Speichern: `POST /api/sequences` oder `PUT /api/sequences/{id}` mit
`{"name":"Morgenrunde","zones":[{"zone_id":1,"duration":10}]}`.
Erfolgreiche Aenderung schliesst den Editor und laedt die Liste neu.
Der PUT-Vertrag verlangt ganzzahlige `zone_id`/`duration`, Dauer mindestens 1;
ein Backend-Maximum von 60 ist dort nicht definiert.

Starten: Bestaetigung mit Sequenzname und Summe der Basislaufzeiten;
`POST /api/sequences/{id}/start`, ohne Body. Das Backend stoppt vor diesem
manuellen Sequenzstart bereits aktive Zonen. Die Sequenz selbst wird asynchron
gestartet und saisonal angepasst.

Backend-Grenze: `success:true` meldet die Annahme des Sequenzstarts.
Ausfuehrungsfehler, saisonal uebersprungene Schritte oder eine Wintersperre
koennen erst danach wirksam werden. Kein REST-Fortschrittsobjekt und kein
Sequenz-Abschlussereignis werden von dieser GUI verwendet. Wetterpruefungen
fuer automatische Starts sind kein Bestandteil des manuellen Sequenz-Endpunkts.

Loeschen: Bestaetigung, `DELETE /api/sequences/{id}`, Liste neu laden.
Es gibt im Bestand keinen Einzelstopp-Button fuer eine Sequenz; der globale
Stopp steht im Dashboard zur Verfuegung.

### 5.2 Zeitplaene

Liste mit Uhrzeit, optionalem Name, Aktivierungsflag, Wochentagen,
`sequence_name`, `total_duration` und berechnetem naechstem Termin fuer aktive
Zeitplaene. Fehlende Sequenzzuordnung wird als "Unbekannt" angezeigt.
`total_duration` ist die Summe der gespeicherten Basislaufzeiten, keine
saisonal angepasste Ist-Dauer und enthaelt keine Pausen.

Erstellen/Bearbeiten: optionaler Name, erforderliche Sequenz, Uhrzeit
(Vorbelegung 06:00) und mindestens ein Wochentag. Der Bestand sendet:

```json
{
  "name": "Morgenbewaesserung",
  "sequence_id": 2,
  "days": "[1,3,5]",
  "time": "06:00",
  "enabled": 1
}
```

**`days` ist ein JSON-kodiertes Array innerhalb eines JSON-Strings**, kein direktes Array und
keine CSV-Liste. Derselbe Vertrag gilt beim Lesen.

Speichern via POST/PUT, anschliessend Liste neu laden. Der Bestand sendet auch
beim Bearbeiten immer `enabled:1` und aktiviert dadurch einen deaktivierten
Zeitplan wieder; Abschnitt 10 kennzeichnet dies als zu entscheidende Abweichung.

Aktivieren/Deaktivieren: partielles
`PUT /api/schedules/{id}` mit `{"enabled":1}` bzw. `{"enabled":0}`.
Loeschen nach Bestaetigung via DELETE.
Mehrere Uhrzeiten werden durch mehrere Zeitplaene abgebildet; pro Datensatz
gibt es nur eine Uhrzeit. Backend-Crons werden nach CRUD neu registriert.

### 5.3 Setup: Loxone und Wetter

Loxone: konfigurierte Hostadresse **nur anzeigen**. Der aktuelle Setup-Dialog
bearbeitet keine Zugangsdaten und keine Hostadresse.
Verbindungstest via `POST /api/setup/test-connection` ohne Body; das Backend
testet seine gespeicherte Konfiguration.

| Wetterfeld | Werte/Bereich | Rueckfall im bestehenden Formular |
|---|---|---|
| Provider | `open-meteo`, `openweathermap` | `open-meteo` |
| API-Key | Eingabe nur fuer OpenWeatherMap sichtbar | leer |
| Breitengrad | Zahl; Backend-Test `-90` bis `90` | `50.1109` |
| Laengengrad | Zahl; Backend-Test `-180` bis `180` | `8.6821` |
| Regen-Schwellwert | Zahl `>= 0` mm; Eingabeschritt `0.1` | `2` |
| Prognosehorizont | ganze Zahl `1` bis `5` Tage | `1` |
| Mindesttemperatur | endliche Zahl Celsius; Schritt `0.1` | `5` |

Gelieferte Konfiguration hat Vorrang vor Formular-Rueckfaellen. Die Backend-
Standortdefaults sind anders und werden nicht durch diese Tabelle ersetzt.
Legacy-Lesefallbacks: `weather.lat`/`weather.lon` und
`weather.rainAmountThreshold`. Das alte `weather.rainThreshold` war eine
Wahrscheinlichkeit und darf nicht als Millimeterwert verwendet werden.

Der Wettertest sendet die **aktuellen, noch nicht gespeicherten** Formularwerte
an `/api/weather/test`. Erfolg zeigt `currentTemperature` und `forecastRainMm`.
Testen speichert die Konfiguration nicht.

Gesamtkonfiguration speichern: erneut Wettertest ausfuehren; nur bei Erfolg
`POST /api/settings/config` mit Wetterobjekt und allen Zonennamen senden.
Im Bestand folgt nach Erfolg eine Rueckkehr zum Dashboard nach etwa zwei
Sekunden. Die bisherige Meldung "Server wird neu geladen" ist keine
Backend-Neustartgarantie.
Auch Dateischreibfehler koennen derzeit trotz Erfolgsantwort nur protokolliert
werden; siehe BE-07.

```json
{
  "weather": {
    "provider": "open-meteo",
    "apiKey": "",
    "location": {"latitude": 48.7, "longitude": 16.65},
    "rain": {"thresholdMm": 2, "forecastDays": 1},
    "temperature": {"minimumCelsius": 5}
  },
  "zones": [{"id": 1, "name": "Beet"}]
}
```

`GET /api/settings/config` entfernt Loxone-/MQTT-Passwoerter und den Wetter-
API-Key. Fuer Wetter wird `apiKeyConfigured` geliefert. Bei Test/Speichern
mit leerem Key und unveraendertem Provider verwendet das Backend den bereits
gespeicherten Key. Eine leere Eingabe ist deshalb **kein Loeschauftrag**.
Keine geheimen Werte in Go-Templates, Browserstorage oder GUI-Logs spiegeln.

### 5.4 Setup: Zonenverwaltung

Anzeigen und Bearbeiten von Name und Standarddauer. Namensaenderungen werden
mit der Gesamtkonfiguration gespeichert; Standarddauer wird dagegen sofort
bei Feldwechsel per `PUT /api/zones/{id}` mit
`{"default_duration":10}` gespeichert. Bestandsvalidierung: ganze Zahl 1 bis
120 Minuten, danach Liste neu laden.

Die Zonenverwaltung liegt im Reiter „Zonen“ der Einstellungen (O-51).
Nur die Zonenverwaltung zeigt Steuerungsart und Ziel; alle Zonen bleiben dort
und in den Editoren sichtbar. Zonen ohne Ventilzuordnung nach O-50 sind dort
dezent mit „Kein Ventil“ gekennzeichnet. Admins legen Loxone-
oder Tasmota-Zonen mit `POST /api/zones` an und bearbeiten das Ziel per
`PUT /api/zones/{id}/control` im nativen Dialog (O-46 bis O-49). Loxone
benoetigt einen Ausgang, vorgeschlagen als `IrrigationValve{hoechste ID + 1}`;
Tasmota benoetigt ein Topic ohne `/`, `+`, `#` und ein Relais 1 bis 32.
Das Backend vergibt die ID. Fuer laufende Zonen ist die Bearbeitung gesperrt;
der Viewer prueft den Status beim Oeffnen und vor dem Speichern erneut und
aktualisiert die Sperre alle 10 Sekunden, solange der Reiter sichtbar oder
der Steuerungsdialog offen ist (bei sichtbarer Seite).
Fehlermeldungen des Backends zu Steuerung und Geraetetest werden in der
Sprache der GUI angezeigt.
Der reine Geraetetest `POST /api/tasmota/test` liest den Relaisstatus, schaltet
aber nicht. Probeschalten erfolgt durch den regulaeren Zonenstart im Dashboard.
Loeschen nach Bestaetigung via `DELETE /api/zones/{id}`.

### 5.5 Setup: Wintersperre

Status laden, Aktivierungscheckbox und Hinweis "Alle Bewaesserungsfunktionen
sind deaktiviert". Aenderung wird sofort mit `{"enabled":true|false}`
gespeichert; kein Klick auf Gesamtkonfiguration erforderlich.

Backend-Grenze: Das Setzen der Wintersperre schreibt nur den Sperrstatus und
publiziert ihn ueber MQTT. Es fuehrt **keinen globalen Stopp bereits laufender
Bewaesserungen** aus. Neue Starts werden an den Backend-Pruefstellen blockiert.
Wintersperre und globaler Stopp sind unterschiedliche Aktionen.

Die Pause der Automatik (#117, O-56) ist davon getrennt: Sie hat ein Ende,
wird im Dashboard gesetzt und erlaubt manuelle Starts.

### 5.6 Setup: Saisonale Faktoren

Zwoelf Monatswerte in Prozent darstellen. Prozentwert durch 100 teilen und
gemeinsam per `/api/seasonal-factors/bulk` speichern:
`{"factors":[0,0,0,0.6,0.8,0.9,1,1,0.9,0.7,0,0]}`.
Die Reihenfolge ist Januar bis Dezember, exakt zwoelf Zahlen im Bereich 0 bis 1.

Die GUI konfiguriert nur, sie skaliert keine Startpayloads. Sequenzen werden im
Backend saisonal angepasst, einschliesslich manuell gestarteter Sequenzen.
Die pauschale Bestandshilfe "0% bedeutet keine Bewaesserung" gilt nicht fuer
alle Ausfuehrungspfade; siehe Abschnitt 10.
Insbesondere kann der Daily-Check im Einzelzonenmodus bei Faktor 0 weiterhin
eine Minute starten. Der Bulk-Endpunkt kann ausserdem bei einem Fehler bereits
einzelne Monate gespeichert haben; siehe BE-06 und BE-08.

Im Go-Backend kann der Wetterfaktor (#115, O-58) den Monatsfaktor ersetzen.
Seine vier Werte stehen unter den Monatswerten und werden getrennt davon als
`{"evapotranspiration":{"enabled":true,"days":3,"referenceMm":5,"maxPercent":150}}`
ueber `POST /api/settings/config` gespeichert. Monate unter 10 % bleiben
gesperrt; die Monatswerte sind ausserdem der Rueckfall ohne Wetterdaten.

### 5.7 Setup: Taegliche Bewaesserungspruefung

Aktivieren/Deaktivieren, Pruefzeit (Vorbelegung 04:00), Modus `zones` oder
`sequence`. Detailfelder bei Aktivierung sichtbar; Sequenzauswahl nur im
Sequenzmodus. Die Auswahl verwendet die bestehenden Sequenzen.

Speichern unabhaengig von der Gesamtkonfiguration:

```json
{"enabled":true,"time":"04:00","mode":"sequence","sequence_id":"2"}
```

Im Zonenmodus `sequence_id:null`. Bei aktivierter Pruefung im Sequenzmodus muss
eine Sequenz gewaehlt sein. Die aktuelle GUI sendet die ausgewaehlte ID als
String; GET liefert sie numerisch oder `null`. Die API speichert die Settings
und plant den Daily-Check neu.

Backend-Grenze: Daily-Check im Zonenmodus prueft aktivierte Zonen anhand ihrer
Feuchtigkeit und Standarddauer; er ist nicht mit dem separaten
`auto_water_enabled`-Cron gleichzusetzen. Sequenzmodus fuehrt die konfigurierte
Sequenz aus. Die GUI fuehrt selbst keine periodischen Bewaesserungspruefungen aus.

### 5.8 MQTT und Feuchtigkeit

MQTT-Status anzeigen: verbunden/nicht verbunden und Basis-Topic. MQTT-
Verbindungsdaten, Aktivierung und Basis-Topic sind serverseitig ausschliesslich
ueber `IRRIGATION_MQTT_*` konfigurierbar; die GUI zeigt Status und Topic nur
lesend an. `POST /api/mqtt/config` ist nicht in der Viewer-Positivliste und
antwortet im Backend mit HTTP 409, da Laufzeitkonfiguration nicht ueber die API
geaendert werden kann.

Backend-Grenze: Die bestehende GUI bearbeitet **keine Brokeradresse,
Benutzer-/Passwortdaten oder Sensor-Topics** und besitzt keinen MQTT-Aus-
Schalter. Die Karte "Sensor-Zuordnung" zeigt `loxone_input` nur lesend.

Je Zone: Name, Sensorbezeichnung oder "Kein Sensor", aktuelle Feuchtigkeit,
`moisture_threshold` und `moisture_optimal` sowie automatische Bewaesserung.
Eingabebereich Feuchtigkeitswerte 0 bis 100, Vorbelegungen im Bestand 30/60.
Feldwechsel speichern jeweils nur das geaenderte Feld:

```json
{"moisture_threshold":30}
```

Analog `{"moisture_optimal":60}` und `{"auto_water_enabled":1|0}`.
Kein Voll-Neuladen der Zonen nach Feldwechsel, damit der Eingabefokus erhalten
bleibt. Der sichtbare Hilfetext erklaert Bewaesserung unter dem Schwellwert und
ohne erwarteten Regen; die tatsaechliche Entscheidung verbleibt beim Backend.
Eine gemessene 0 % wird in der aktuellen feuchtigkeitsbasierten Backend-Logik
wie ein Ersatzwert behandelt; zugleich ist 0 der Initialwert neuer Zonen.
Die GUI kann daher nicht aus diesem Zahlenfeld allein sicher erkennen, ob eine
Messung vorliegt; siehe BE-05.

### 5.9 Export

Aktion "Backup jetzt erstellen" ruft `POST /api/backup/export` ohne Body auf.
Erfolg: serverseitigen Pfad `saved_to` anzeigen.

Der Export enthaelt Zonen, Sequenzen, Zeitplaene und die Wetter-/Setup-
Einstellungen als `data.settings` Key/Value-Objekt einschliesslich Wetter-API-
Key und `initialized`. Die Exportdatei wird mit restriktiven Dateirechten
geschrieben. Loxone-/MQTT-Umgebungsvariablen, Winter-/Daily-Check-Einstellungen,
Saisonfaktoren und Logs sind nicht enthalten. Der Import stellt die
Anwendungseinstellungen zusammen mit den Daten wieder her; alte Backups ohne
`data.settings` lassen die aktuellen Einstellungen unveraendert.
Die aktuelle GUI laedt keine Datei herunter und bietet keinen Import an.

## 6. Weitere Ansichten

### 6.1 24h-Regenvorhersage

Beim Einstieg und manuellen Aktualisieren die Stundenwerte lesen: im Bestand
`GET /api/weather/forecast-hourly`, im Viewer serverseitig aus
`GET /api/weather/complete` (gleiche Daten, O-52). Ladezustand anzeigen, Refresh waehrenddessen
deaktivieren; Fehler separat anzeigen. Kein periodischer Refresh im Bestand.

Standort, aktuelle Temperatur/Luftfeuchtigkeit/Wind, Summe des Niederschlags
der ersten 24 Werte, Zeitreihen Niederschlag/Temperatur, stundenbezogene
Niederschlagsverteilung und letzter GUI-Aktualisierungszeitpunkt anzeigen.
Zeitreihen verwenden gemeinsame Indizes von `time`, `precipitation` und
`temperature`; konkrete Balken-/Liniengestaltung ist frei.

Analyse im Bestand: Summe unter 0.5 mm bedeutet weitgehend trocken.
Andernfalls ersten Index mit Niederschlag `> 0.1 mm` suchen, zeitliche Einordnung
in `<6`, `<12`, `<18` oder spaeter; bei Maximum `>5 mm` Hinweis auf den
staerksten Niederschlag, ausserdem Gesamtsumme mit einer Nachkommastelle.
Die Bestandsanalyse verwechselt teilweise relative Stundenindizes mit Uhrzeiten;
dies ist keine verbindliche Zeitsemantik.

Backend-Grenze: OpenWeatherMap liefert aktuell kein `forecastHourly`.
Der Detailendpunkt antwortet dann HTTP 503, auch wenn aktuelles Wetter verfuegbar
ist. Keine stundenweisen Daten aus anderen APIs nachladen oder erfinden.
Provideranzeige nicht pauschal auf Open-Meteo festlegen.

### 6.2 Systemlogs

Abruf `/api/logs?lines=N`. Auswahl 50, 100, 200 oder 500; Vorgabe 100.
Die Antwort enthaelt bereits formatierte Textzeilen, keine strukturierten
Syslog-Ereignisse. Reihenfolge beibehalten und im Bestand zum Ende scrollen.

Lokale, gross-/kleinschreibungsunabhaengige Teilstringsuche ueber die geladenen
Zeilen. Filter sendet keinen Backend-Aufruf. Refresh und Wechsel der
Zeilenanzahl laden neu. Auto-Refresh ist initial aus und laedt bei Aktivierung
alle fuenf Sekunden.

"Clear" leert **nur die sichtbare Darstellung**. Es loescht weder die
Backend-Logdatei noch den lokalen `allLogs`-Cache; Refresh oder erneutes Filtern
kann die Zeilen wieder sichtbar machen.

Bestandsklassifikation anhand von Textmarkern, in dieser Prioritaet:
Fehler (`ERROR`, Fehlersymbol, `Fehler`), Warnung (`WARN`, Warnsymbol),
Erfolg (`SUCCESS`, Erfolgssymbol), Information (`INFO`, MQTT-/Wettersymbol).
Alle Logtexte als Text/escaped HTML rendern.

Backend-Grenze: Kein serverseitiger Suchfilter, Cursor, Logstream, Severity-Feld
oder Loesch-Endpunkt. Viewer-Funktionen, die solche Vertraege voraussetzen,
duerfen nicht unveraendert uebernommen werden.

### 6.3 Hilfe und interaktive API-Dokumentation

Fachliche Hilfethemen: Funktionsuebersicht, Loxone-Einrichtung, MQTT-Einrichtung,
API-Nutzung, automatische Bewaesserung, Fehlerbehebung.
Zur Hauptansicht und zur bestehenden Swagger-UI verlinken.

Swagger-UI bleibt ein separat nutzbares Dokumentationswerkzeug mit
OpenAPI-Anzeige, Suche und "Try it out". Keine Umstellung der Backend-API auf
ein vermeintlich aktuelleres OpenAPI-Schema allein fuer die GUI.
Bei Widerspruechen haben die implementierten Routen Vorrang vor veralteten
Hilfebeispielen und der mitgelieferten OpenAPI-Datei.

### 6.4 Wall-Panel

Eigenstaendige rein lesende Ansicht, ohne Start-, Stopp- oder Konfigurationsaufrufe:
Uhrzeit mit Sekunden, deutscher Wochentag/Datum und ISO-Kalenderwoche;
Standort, Verbindungsanzeige und Datenstand.

Wetter: aktueller Zustand, Temperatur, Feuchtigkeit, Wind, Regenhistorie 24h/48h.
Prognose: naechste sechs verfuegbare Stunden ab aktuellem Zeitpunkt mit
Temperatur, Wettersymbol, Niederschlag und Wind; taegliche Prognose ab heute
mit Min-/Maxtemperatur, Niederschlag und maximalem Wind.
Die Beschriftung "5-Tage Prognose" garantiert nicht fuenf gelieferte Datensaetze;
der Bestand zeigt alle gelieferten zukuenftigen Tage.

Bewaesserung: Zonenstatus/Feuchtigkeit, Zahl aktiver Zonen und die drei naechsten
aktivierten Zeitplaene, nach lokal berechnetem naechstem Termin sortiert.
Bestand zeigt nur die ersten neun Zonen; diese Begrenzung ist eine
Darstellungsentscheidung, keine Backend-Begrenzung.

Initiale Abrufe und periodische Aktualisierung gemaess Abschnitt 8.
WebSocket aktualisiert Zone und Feuchtigkeit; bei unbekanntem `zone_name`
den Namen aus der geladenen Zonenliste verwenden.

**Festgelegte Gestaltung des Nachfolgers:** Das Wall-Panel bleibt weitgehend
im bisherigen Erscheinungsbild. Vorhandene Anordnung, Farben, Informations-
hierarchie und Anzeigeschwerpunkte sind die visuelle Referenz; es erhaelt keine
vollstaendige Viewer-App-Shell und keinen grundsaetzlichen Designwechsel.
Gezielte Anpassungen fuer das iPad sind ausdruecklich vorgesehen. Das
bestehende Wall-Panel setzt dies bereits um: `100dvh` statt reinem `100vh`,
Safe-Area-Abstaende, kein haftender Hover-Schatten auf Touch-Geraeten und
die Wiederaufnahme nach Ruhezustand nach Abschnitt 10.

Referenzen sind Safari auf iPadOS 17 oder neuer bei 820 x 1180 und
1180 x 820 CSS-px, jeweils auch nach Orientierungswechsel. Texte und bestehende
Bedienelemente muessen lesbar bzw. per Touch nutzbar bleiben; keine
Ueberlagerungen oder horizontaler Seitenscroll. Dynamische Browserleisten,
Safe Areas und gegebenenfalls eingeblendete Tastatur duerfen Inhalte nicht
unbedienbar machen. Interaktive Trefflaechen haben mindestens 44 x 44 CSS-px.

Nach Ruhezustand, Tabwechsel oder Wiederherstellung aus dem Browsercache muss
die Datenaktualisierung ohne manuelles Neuladen wieder anlaufen: REST-Daten
abgleichen und eine geschlossene WebSocket-Verbindung wiederherstellen, ohne
mehrfache Timer oder Verbindungen anzulegen. Das ist keine Zusicherung einer
lueckenlosen Ereigniswiedergabe. Bei Verbindungsfehlern ist der Datenstand als
veraltet bzw. nicht verfuegbar erkennbar.

Auch das Wall-Panel verwendet die normale Keycloak-Anmeldung nach 11.9.
Ein anonymer oder gesonderter Kiosk-Zugang ist nicht Bestandteil der ersten
Umsetzung. Nach Sitzungsablauf ist eine erneute Anmeldung erforderlich;
der dauerhafte Anzeigebetrieb darf den Zugriffsschutz nicht umgehen.

### 6.5 Verlauf (Laufhistorie)

Additive Ansicht `/runs` fuer beide Rollen (O-55), Datenquelle ist
`GET /api/runs` (7.3). Laeufe neueste zuerst mit Startzeit, Ausloeser,
beteiligten Zonen, Gesamtdauer (Annahme bis Abschluss, mit Vorbereitung und
Pausen) und Ergebnis; bei allem ausser „Laeuft“ und „Abgeschlossen“ steht der
Grund in der Zeile. Aufgeklappt je Zone: geplante Dauer (keine Ist-Laufzeit),
Zustand, Grund oder Fehler und Rueckmeldung des Geraets; bei der taeglichen
Pruefung auch Zonen, die ohne Schritt ausgelassen wurden.

Ergebnisse entsprechen `state`; `accepted` und `running` heissen beide „Laeuft“,
ein `completed` ohne ausgefuehrten Schritt heisst „Entfallen“. Filter nach Zone
und Ergebnis stehen in der URL. „Abgeschlossen“ ist kein Nachweis fuer
Wasserfluss; die Seite weist darauf, auf die Aufbewahrung (30 Tage, hoechstens
500) und auf nicht erfasste Automatikstarts hin.

## 7. Unveraenderliche Backend-Schnittstelle

### 7.1 Transport und Antwortformen

REST verwendet HTTP(S), JSON und fuer JSON-Schreibpayloads
`Content-Type: application/json`. Bestehende GUI-Aufrufe sind relativ zur
aktuellen Origin. Kein GUI-Login-/Session-/Tokenprotokoll wird im Bestand
implementiert. Das ist keine Aussage ueber notwendige externe Zugriffskontrolle.
Die neue GUI ergaenzt Keycloak/OIDC gemaess 11.9 an ihrer Zugriffsschicht;
dadurch wird keine Tokenpruefung im bestehenden Backend vorausgesetzt.

Die Go-Umsetzung kann die bestehenden Aufrufe im Browser belassen oder einen
Go-seitigen Adapter/Reverse-Proxy verwenden. Dies ist eine spaetere
Integrationsentscheidung gemaess Abschnitt 11.7, keine neue Backend-API.
Ein Adapter muss Methoden, Pfade, Body-Typen, HTTP-Status und Fehlermeldungen
erhalten und darf keine Steuerungslogik, Schedulerjobs oder direkten
Datenbankzugriffe hinzufuegen.

Erfolgreiche Listen sind oft nackte Arrays, nicht `{data:[...]}`.
Schreibaktionen liefern typischerweise `{success:true,message:...}`, bei
Erstellung zusaetzlich `id`. Fehler: `{error:...}` oder
`{success:false,error:...,message?:...}`. Nicht alle Endpunkte verwenden dieselbe
Statuscode-Konvention. Kein automatisches Wiederholen von Schreibaktionen bei
Timeout: deren Wirkung kann bereits eingetreten sein.

### 7.2 Endpunktmatrix des GUI-Core

`{id}` bezeichnet die persistente Backend-ID. "Ohne" bedeutet kein Request-Body.
Antwortspalten nennen die fuer die GUI relevanten Felder, nicht zwingend alle
zusaetzlich gelieferten Felder.

| Methode und Pfad | Request | Erfolgsantwort / Verwendung |
|---|---|---|
| `GET /api/zones` | ohne | `Zone[]` |
| `POST /api/zones` | Name, Position, Steuerungsart und Ziel; siehe 5.4 | `success`, `id`, `message` |
| `PUT /api/zones/{id}/control` | `control_method`, Loxone-Ausgang oder Tasmota-Topic und Relais | `success`, `message` |
| `POST /api/tasmota/test` | `topic`, `relay` | `success`, `current_state` (`ON`/`OFF`) |
| `PUT /api/zones/{id}` | partiell: `name`, `default_duration`, `moisture_threshold`, `moisture_optimal`, `auto_water_enabled` | `success`, `message` |
| `DELETE /api/zones/{id}` | ohne | `success`, `message` |
| `POST /api/zones/{id}/start` | `{}` im Core | `success`, `message` |
| `POST /api/zones/{id}/stop` | ohne | `success`, `message` |
| `POST /api/operations/stop-all` | ohne | `success`, `message`, `zones_stopped`, `sequences_stopped` |
| `GET /api/sequences` | ohne | `Sequence[]`, `zones` bereits Array |
| `POST /api/sequences` | `name`, `zones:[{zone_id,duration}]` | `success`, `id`, `message` |
| `PUT /api/sequences/{id}` | `name`, `zones:[{zone_id,duration}]` | `success`, `message` |
| `DELETE /api/sequences/{id}` | ohne | `success`, `message` |
| `POST /api/sequences/{id}/start` | ohne | `success`, `message`, `zones` als Schrittanzahl |
| `GET /api/schedules` | ohne | `Schedule[]`, inkl. Sequenzname und Basisdauer |
| `POST /api/schedules` | `name`, `sequence_id`, `days`-String, `time`, `enabled` | `success`, `id`, `message` |
| `PUT /api/schedules/{id}` | volle Editorwerte oder nur `enabled` | `success`, `message` |
| `DELETE /api/schedules/{id}` | ohne | `success`, `message` |
| `GET /api/settings/config` | ohne | Konfigurationsobjekt, Geheimnisse entfernt |
| `POST /api/settings/config` | `weather`, `zones:[{id,name}]` | `success`, `message` |
| `POST /api/setup/test-connection` | ohne | `success`, ggf. `error` |
| `POST /api/notifications/test` | ohne | `success`, ggf. `error` (#116, nur Go-Backend) |
| `POST /api/weather/test` | `{"weather":{...}}` | `success`, `provider`, `currentTemperature`, `forecastRainMm` |
| `GET /api/settings/winter-mode` | ohne | `enabled:boolean`, `activatedAt:string\|null` |
| `POST /api/settings/winter-mode` | `enabled:boolean` | `success`, `message`, `winterMode` |
| `GET /api/settings/pause` (Go, #117) | ohne | `active:boolean`, `start`, `end:string\|null` |
| `POST /api/settings/pause` (Go, #117) | `hours` oder `end` mit optionalem `start` | `success`, `message`, `pause` |
| `DELETE /api/settings/pause` (Go, #117) | ohne | `success`, `message`, `pause` |
| `GET /api/seasonal-factors` | ohne | Array aus `month`, `factor`, ggf. `description`, `updated_at` |
| `POST /api/seasonal-factors/bulk` | `factors:number[12]` | `success`, `message` |
| `GET /api/settings/daily-check` | ohne | `enabled:boolean`, `time`, `mode`, `sequence_id:number\|null` |
| `POST /api/settings/daily-check` | `enabled`, `time`, `mode`, `sequence_id` | `success`, `message`, `config` |
| `GET /api/mqtt/status` | ohne | `enabled`, `connected`, `broker`, `baseTopic` |
| `POST /api/backup/export` | ohne | `success`, `saved_to` |
| `GET /api/weather/complete` | ohne | Komplettes Wetterobjekt |
| `GET /api/weather/current` | ohne | `current`, `history?`, `location`, `timestamp`, `provider` |
| `GET /api/weather/forecast` | ohne | `forecast`, `dailyForecast?`, `forecastHourly?`, Metadaten |
| `GET /api/weather/forecast-hourly` | ohne | `forecastHourly`, `current`, Metadaten; sonst ggf. 503 |
| `GET /api/weather/status` | ohne | Wetterregel-Status und ggf. `restriction` (BE-12) |
| `POST /api/weather/refresh` | ohne | `success`, `message`, `data` |
| `GET /api/weather/irrigation-factor` (Go, #115) | ohne | `enabled`, `factor`, `percentage`, `source`, `fallback`, `seasonFactor`, `balance` |
| `GET /api/weather/reference-evapotranspiration` (Go, #115) | ohne oder `latitude`, `longitude` | `success`, `referenceMm`, `fromYear`, `toYear` |
| `GET /api/logs?lines=N` | Query-Zahl | `success`, `source:"file"`, `logs:string[]`, `count` |
| `GET /api/config/ws-port` | ohne | `{"wsPort":3001}`; Port ist dynamisch |
| `GET /api/runs` | ohne | `success`, `runs` (BE-11, nur Go-Backend, 7.3) |
| `GET /api/runs/{id}` | ohne | `success`, `run`; unbekannt 404 (BE-11, nur Go-Backend, 7.3) |

### 7.3 Fuer die GUI relevante Lesemodelle

| Modell | Relevante Felder |
|---|---|
| Zone | `id`, `name`, `loxone_output`, `loxone_input`, `is_active`, `last_watered`, `moisture`, `default_duration`, `moisture_threshold`, `moisture_optimal`, `auto_water_enabled` |
| Sequence | `id`, `name`, `zones:[{zone_id,duration}]`, `created_at` |
| Schedule | `id`, `name`, `sequence_id`, `days:string`, `time`, `enabled` (0/1), `sequence_name`, `sequence_zones` (String/null), `total_duration` |
| Weather.current | `temperature`, `humidity`, `windSpeed`, `description`, `icon`, `code`, `condition`, `emoji` |
| Weather.forecast | `rainProbability`, `willRain`, `rainAmountNext24h`, `rainAmountForecastMm`, `daily:number[]` |
| Weather.history | `rainLast24h`, `rainLast48h`; nicht bei jedem Provider vorhanden |
| Weather.forecastHourly | parallele Arrays `time`, `temperature`, `humidity`, `windSpeed`, `precipitation`, `precipitationProbability`, `weatherCode`; optional |
| Weather.dailyForecast | Array mit `date`, `tempMin`, `tempMax`, `precipitation`, `windSpeedMax`, `weatherCode`, `emoji`; optional |
| Weather-Metadaten | `location`, `timestamp`, `provider` |

Zusaetzliche Backend-Felder tolerieren. `sequence_zones` in Zeitplaenen bleibt
ein String; `zones` in der Sequenzliste ist dagegen bereits dekodiert.
Fehlende Providerdaten nicht zu neuen Pflichtfeldern machen.

#### Additiver Go-Lesevertrag fuer Laeufe (BE-11)

`GET /api/runs` liefert `{"success":true,"runs":[...]}` mit allen aktiven
Laeufen und den neuesten maximal 500 Abschluessen der letzten 30 Tage,
nach Annahmezeit absteigend (bei Gleichstand ID). Beide Grenzen gelten
auch nach Neustart. `GET /api/runs/{id}` liefert
`{"success":true,"run":{...}}`; unbekannte/abgelaufene ID: 404,
Datenbankfehler: 500, jeweils mit `success:false` und `error`.
Leere Liste ist `[]`, kein Fehler. Node bietet diese Endpunkte nicht (404).

Sequenz- und manuelle Zeitplanstartantworten behalten ihre Felder und
erhalten im Go-Backend additiv `run_id`. Jeder Start derselben Sequenz ist
ein eigener Lauf. Der GUI-Client kann diese ID sofort zum Nachladen nutzen.
`success:true` beim Start ist nur die Annahme, kein Ausfuehrungsnachweis.

Ein Lauf enthaelt `id`, `kind`, optional `sequence_id`, `trigger_type`,
`trigger_source`, `state`, `started_at` (Annahme mit Vorbereitung),
`finished_at` (RFC3339 oder `null`), `current_zone_id`/`current_step`
(nullbasierter Index in `steps`, sonst `null`) und `steps`.
`state` ist `accepted`, `running`, `completed`, `aborted`,
`partially_failed`, `failed` oder `interrupted` (Shutdown/Neustart, keine
Fortsetzung). Die aktuelle Zone ist kein bestaetigtes offenes Ventil.
Schritte enthalten `zone_id`, `duration_seconds` (geplant),
`state` (`pending`, `running`, `done`, `failed`, `skipped`, `interrupted`,
`aborted`), `start_feedback`/`stop_feedback` (`""`, `none`, `confirmed`,
`unconfirmed`), `device_confirmed` und gegebenenfalls `error`.

`completed`/`done` sind Software-Zustaende. `device_confirmed:true` setzt
beim Schritt `done` und bestaetigtes ON und OFF voraus, beim Lauf
zusaetzlich `completed` und diese Bestaetigungen fuer jeden ausgefuehrten
Schritt (mindestens einen). Ohne Rueckkanal oder bei nur uebersprungenen
Schritten ist es `false`; auch Bestaetigungen belegen keinen Wasserfluss.
`valve_state` der Zone bleibt der getrennte Geraetezustand.
Daily-Checks erhalten ihre ID bereits vor der Wetterpruefung und speichern
soweit vorhanden `reason`/`result` (bisheriger Bericht mit uebersprungenen
Zonen); `zonesWatered` im Bericht ist kein physischer Erfolgsnachweis.

Fuer Fortschritt pollen und nach WebSocket-Reconnect `/api/runs` neu laden.
Die bestehenden `zone_update`-/`moisture_update`-Events bleiben unveraendert
und werden nicht durch diesen Snapshot ersetzt. Vollstaendige Semantik:
[BACKEND.md](BACKEND.md), "Laufstatus und Ergebnis".

## 8. Live-Daten und Aktualisierungszyklen

### 8.1 WebSocket-Vertrag

Port via `GET /api/config/ws-port` laden, dann Verbindung zum aktuellen
Hostname und gelieferten Port, Pfad `/`. Dashboard verwendet `ws` fuer HTTP und
`wss` fuer HTTPS. Der Backend-WebSocket selbst ist ein separater unverschluesselter
Server; HTTPS/WSS benoetigt entsprechende vorgeschaltete Terminierung.
Nicht ungeprueft denselben Port wie die HTTP-GUI verwenden.
Die neue GUI verbindet sich stattdessen same-origin mit `BASE_PATH/ws`; der
Viewer prueft Sitzung, Rolle und Origin und leitet an den Backend-Port weiter
(11.8, O-24, O-25).

Kein Subscribe-/Handshake-Payload, Snapshot oder Heartbeat wird durch die
Bestands-GUI definiert. Der Server broadcastet Ereignisse:

```json
{"type":"zone_update","data":{"zone_id":1,"is_active":true,"control_method":"loxone"}}
```

```json
{"type":"moisture_update","data":{"zone_id":1,"moisture":42,"zone_name":"Beet","timestamp":"2026-12-07T12:00:00.000Z"}}
```

Verbindlich relevant: `type`, `data.zone_id`, `data.is_active` bzw.
`data.moisture`. `zone_name`, `timestamp`, `source`, `control_method` und
`context` koennen je Sender fehlen oder zusaetzlich vorhanden sein.
`mqtt_status` wird im Backend ebenfalls gesendet, aber von den bestehenden
GUI-Seiten nicht ausgewertet; es hat `connected` auf oberster Ebene.
Das Go-Backend sendet zusaetzlich `zone_error` fuer fehlgeschlagene
Schaltbefehle (BE-02), auch aus Sequenzen, Zeitplaenen und Automatiken:

```json
{"type":"zone_error","data":{"zone_id":2,"zone_name":"Beet","phase":"interlock","error":"Interlock: Zone \"Rasen\" konnte nicht ausgeschaltet werden: ...","trigger_type":"schedule","trigger_source":"schedule_3","run_id":"9f2c...","run_kind":"schedule","blocking_zone_id":1,"blocking_zone_name":"Rasen","timestamp":"2026-12-09T05:00:00.000Z"}}
```

`phase` ist `start`, `stop`, `interlock` oder `device_off` (Tasmota-Geraet
hat das Ventil vor dem Ende des Schritts geschlossen, #114);
`run_id`/`run_kind` fehlen
bei Einzel- und Globalstopp, `blocking_zone_*` ausser beim Interlock.
Empfehlung: als Fehlermeldung anzeigen und die Zonenliste per REST
abgleichen; `valve_state` zeigt dort, welches Ventil unklar ist.

Bei `zone_update` Aktivstatus aktualisieren, bei `moisture_update`
Feuchtigkeit. REST bleibt fuer vollstaendige Listen notwendig.
Dashboard versucht nach Verbindungsabbruch oder fehlgeschlagener Portabfrage
nach fuenf Sekunden erneut zu verbinden.

### 8.2 Bestehende Refresh-Matrix

| Ansicht/Daten | Initial | Periodisch | Nach Aktion |
|---|---|---|---|
| Dashboard-Zonen | ja | 30 Sekunden plus WebSocket | Start/Stopp/globaler Stopp: ca. 2 Sekunden |
| Dashboard-Wetter | ja | 5 Minuten | manueller Refresh, danach komplett laden |
| Dashboard-Konfiguration | ja | mit dem Wetter (O-52) | mit dem Wetter |
| Sequenzen/Zonen fuer Editor | ja | nein | Sequenz speichern/loeschen: Sequenzen neu laden |
| Zeitplaene/Sequenzen fuer Auswahl | ja | nein | Zeitplan-CRUD/Aktivierung: Zeitplaene neu laden |
| Setup | ja | nein | aktionsbezogen, siehe Abschnitt 5 |
| MQTT/Sensoren | ja | nein | MQTT-Speichern: Status nach ca. 1 Sekunde |
| Regen-Detail | ja | nein | manuelles Aktualisieren |
| Verlauf (nur Viewer, O-55) | ja | 60 Sekunden, waehrend eines Laufs 10 Sekunden, plus WebSocket | keine |
| Logs | ja | optional 5 Sekunden | Refresh/Zeilenanzahl |
| Wall-Panel-Uhr | ja | 1 Sekunde, lokal | keine |
| Wall-Panel-Wetter/Prognose | ja | jeweils 5 Minuten | keine |
| Wall-Panel-Zonen/Zeitplaene | ja | 30 Sekunden plus Zonen-WebSocket | keine |

Diese Zyklen dienen der Verhaltensparitaet, nicht der Vorgabe einer bestimmten
Go-/JavaScript-Architektur. Beim Verlassen einer Ansicht duerfen keine mehrfachen
Timer oder WebSocket-Verbindungen aus alten Instanzen weiterlaufen.

## 9. Grenzen zwischen GUI und Bewaesserungslogik

Automatische Starts prueft das Backend: abgeschlossene Initialkonfiguration,
Wintersperre, verfuegbare Wetterdaten, prognostizierten Niederschlag und
Mindesttemperatur. Regen blockiert bei `>=` Schwellwert, Temperatur bei `<`
Mindesttemperatur.

Ohne erfolgreiche Wetterdaten seit Start bleibt Automatik gesperrt. Auch mit
alten Cachewerten wird sie gesperrt, sobald das letzte erfolgreiche Update
mindestens zwei Stunden zurueckliegt. Ein erfolgreicher Wetter-GET allein
beweist daher nicht, dass Automatik erlaubt ist.

Der bestehende, vom GUI-Core noch nicht verwendete
`GET /api/weather/status` kann bei einer bewusst uebernommenen Statusverbesserung
ohne Backend-Aenderung genutzt werden. Antwort:
`status` (`healthy|degraded|unavailable|suspended`), `provider`,
`lastSuccessfulUpdate`, `failureDurationMinutes`,
`automaticIrrigation` (`allowed|blocked|suspended`),
`weatherServiceAvailable`, `automaticIrrigationAllowed`, `lastError`.
Dieser Wetterstatus umfasst **nicht** die Wintersperre oder alle
zonenspezifischen Ausfuehrungsbedingungen.

Das Go-Backend liefert additiv `restriction` (BE-12): `reason`
(`none`, `rain`, `temperature`, `setup_incomplete`, `no_data`,
`stale_data`, `invalid_settings`, `invalid_data`), `rainForecastMm` und
`temperatureCelsius` (nur bei aktuellen Daten, sonst `null`),
`rainThresholdMm`, `forecastDays`, `minimumTemperatureCelsius`,
`staleAfter` (letztes erfolgreiches Update plus zwei Stunden) und
`outageGraceMinutes`. Die GUI darf daraus den Wettergrund anzeigen, z. B.
"Regenprognose 3 mm >= Schwelle 2 mm" oder "Wetterdaten veraltet seit
...". Sie bezeichnet ihn nicht als Gesamtaussage ueber Automatik, Zonen
oder kuenftige Laeufe und zeigt die Wintersperre aus
`GET /api/settings/winter-mode` getrennt an. Fehlt `restriction` (Node),
zeigt sie nur den bisherigen Status ohne genaueren Grund. Vertrag:
[BACKEND.md](BACKEND.md), "Gruende der Wettersperre".

Der separate feuchtigkeitsbasierte Auto-Watering-Cron laeuft alle sechs Stunden
(`0 */6 * * *`), nicht alle fuenf Minuten. Er verwendet den optimalen Zielwert
zur Laufzeitberechnung. Daily-Check ist ein eigener konfigurierbarer taeglicher
Job. Zeitplaene sind wiederum eigene Wochen-Crons.

Die Go-GUI legt keine eigenen Bewaesserungstimer an, berechnet keine
steuerungswirksame saisonale Dauer und publiziert keine direkten MQTT- oder
Loxone-Befehle. Nach Annahme einer Aktion arbeitet das Backend unabhaengig vom
offenen Browser weiter.

## 10. Bekannte Abweichungen und Portierungsentscheidungen

Die folgenden Punkte verhindern, dass Bestandsfehler als fachliche Zusicherung
in die Go-Umsetzung gelangen. Empfehlungen aendern nur die neue GUI, nicht das
Backend; ihre Uebernahme ist vor Umsetzung explizit festzuhalten. Als
Gestaltungsvorgabe gekennzeichnete Punkte sind bereits fuer die neue GUI
uebernommen. Am 2026-12-09 wurden auch alle als Empfehlung gekennzeichneten
Punkte fuer die neue GUI uebernommen (O-09); sie gelten damit ebenfalls als
Gestaltungsvorgabe. Als Backend-Grenze gekennzeichnete Punkte bleiben
Grenzen.

| Befund | Grenze bzw. Empfehlung |
|---|---|
| Sequenz-POST gilt im alten Frontend auch ohne `success:true` als Erfolg; Einzelstopp prueft die Antwort nicht | Gestaltungsvorgabe: HTTP-Status und Antwortvertrag pruefen, Fehler sichtbar machen, keine falsche Erfolgsanzeige |
| Viele Lade-/Speicherfehler landen nur in der Browserkonsole | Gestaltungsvorgabe: sichtbare Lade-, Fehler-, Leer- und veraltete Datenzustaende je Bereich |
| `moisture` und Schwellwerte werden teilweise mit Truthiness/`\|\|` ausgewertet | Empfehlung: gueltige 0 anzeigen; fehlend/null getrennt behandeln. Backend-Feuchtigkeitsentscheidung nicht in der GUI korrigieren |
| Dashboard-WebSocket aendert DOM, nicht die gecachte Zonenliste | Empfehlung: zentralen lokalen Zustand aktualisieren und nach Reconnect per REST abgleichen |
| HTTP-Erreichbarkeit wird teilweise vorschnell als "Verbunden" angezeigt | Gestaltungsvorgabe: erst nach erfolgreichem Abruf; REST-, WS-, Wetter- und MQTT-Status unterscheiden |
| Wall-Panel verwendete immer `ws://` und brach bei fehlgeschlagener Portabfrage ohne Retry ab | Im bestehenden Wall-Panel behoben: `wss:` unter HTTPS, Retry, genau eine Verbindung, Wiederaufnahme nach Ruhezustand/`pageshow` mit REST-Abgleich; getrennte Live-Verbindung wird als "Live getrennt" angezeigt. Fuer den Nachfolger Gestaltungsvorgabe nach 6.4 und 8; keine Replay-Garantie |
| Wall-Panel zerlegte `days` als CSV statt JSON-String | Im bestehenden Wall-Panel behoben: JSON-Vertrag wie Zeitplanseite, CSV nur als Rueckfall |
| Zeitplanseite sucht den naechsten Termin nur bis Tag +6 | Empfehlung: auch Tag +7 pruefen, damit ein heute bereits vergangener Wochenlauf naechste Woche erscheint |
| Bearbeiten eines deaktivierten Zeitplans sendet `enabled:1` | Empfehlung: Aktivstatus erhalten, solange nicht explizit umgeschaltet |
| Sequenzeditor sammelt Schritte beim Bearbeiten erneut nach Zonen-ID | Empfehlung: bestehende Ausfuehrungsreihenfolge erhalten; Reihenfolge ist fachlich relevant |
| Neuladen der Setup-Zonen bei Dauerwechsel kann ungespeicherte Namen verwerfen | Empfehlung: lokale Namensentwuerfe erhalten; Sofortspeichern der Dauer vom Gesamtspeichern trennen |
| OpenWeatherMap liefert keine Historie/Stunden-/Tagesdetailarrays | Backend-Grenze: Teilansichten als nicht verfuegbar darstellen, keine Nullen/Prognosen erfinden |
| Wetter-Refresh liest den Cache, Daten koennen trotz HTTP 200 veraltet sein | Empfehlung: Backend-Zeitstempel anzeigen; optional vorhandenen Wetterstatus nutzen |
| Regenanalyse/Tooltips verwechseln Index und Uhrzeit; Datenquelle ist statisch benannt | Empfehlung: `forecastHourly.time` und `provider` verwenden |
| Saisonhilfe behauptet global "0% = keine Bewaesserung" | Backend-Grenze: Sequenzen ueberspringen bei Faktor <10% oder angepasster Dauer <2 Minuten; Daily-Check-Einzelzonen behalten durch den Helper mindestens 1 Minute. Keine generelle Saison-Sperre zusichern |
| Wintersperre wird als umfassende Deaktivierung beschrieben | Backend-Grenze: verhindert neue Starts, stoppt laufende Bewaesserung nicht automatisch |
| "Vollstaendiges Backup" exportiert nur drei Datensatzgruppen | Empfehlung: korrekt "Datenexport" nennen und Umfang anzeigen |
| Hilfe/README nennen Broker-/Zuordnungsfelder, 12-Zonenlimit, andere Regenregeln und alte API-Pfade | Empfehlung: Hilfetexte aus dem belegten Core und aktuellen Backend-Vertrag neu formulieren |
| Manifest/Apple-Metadaten sind vorhanden, aber kein Service Worker/Offline-Betrieb | Backend-Grenze: keine Offline-Steuerung oder vollstaendige PWA-Funktionalitaet zusichern |

Physische Rueckmeldungen sind steuerungsmethodenabhaengig. Tasmota kann Status
spaeter per MQTT melden; Loxone aktualisiert den DB-Status
ohne gleichwertige physische Rueckmeldung. Deshalb weder REST-Erfolg noch
`zone_update` pauschal als gesicherten Ventilzustand beschreiben.

## 11. Viewer-Gestaltung und Go-Integration

### 11.1 Referenz und Geltungsbereich

Gestaltungsreferenz ist die freigegebene
[Responsive-Web-GUI-Spezifikation v0.6](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/requirements/responsive-web-gui-v0.6.md)
des Phylax Syslog Viewers, Repository-Commit
`207202ab266703f77b333c4595616691120c68a7`. Sie verweist ihrerseits auf das
TasmoFleet-Designsystem am Commit `7431709b5f6ed5a50d322b8dbaf16072b4e7607e`.
Spaetere Aenderungen an einer der Quellen gelten nicht automatisch.

Das aeltere Viewer-Design v0.2 bleibt ergaenzende Quelle, soweit v0.6 es nicht
ueberschreibt. Insbesondere ersetzt v0.6 die dort beschriebene Sidebar durch
eine obere Navigation. Die folgenden Gestaltungsvorgaben sind fuer die neue
Irrigation-GUI verbindlich; ausdrueckliche Empfehlungen und die noch offenen
Teile der Entscheidungen in 11.7 sind davon ausgenommen.

| Viewer-v0.6-Referenz | Uebernahme bzw. Grenze fuer Irrigation |
|---|---|
| S-1, S-2, S-6, S-9, L-3 | Shell, Navigation, Sprunglink und responsiver Seitenscroll nach 11.2 und 11.3; Menuepunkte werden fachlich angepasst. |
| S-8, S-10, D-18 | Design-Tokens und flexible Seitenabstaende nach 11.4; Inhaltsbreite und Akzentfarbe sind noch zu entscheiden. |
| T-1 bis T-3, A-1 bis A-5 | Touch, Themes, Kontrast und Tastaturbedienung nach 11.3 und 11.4; Viewer-Ausnahmen gelten nicht pauschal. |
| M- und R-Anforderungen | Keine Uebernahme der Syslog-Tabellen, SSE-Funktionen oder Backlog-Zusicherungen; Irrigation-Logs und WebSocket nach 6.2 und 8. |
| P- und F-Anforderungen | Viewer-spezifische Proxy-, Cookie- und Leistungswerte werden nicht unveraendert vorausgesetzt; Deployment ist Entscheidung O-04. |

Das Wall-Panel bleibt eine eigenstaendige, rein lesende Ansicht nach 6.4 mit
weitgehend bisherigem Erscheinungsbild und gezielter iPad-Optimierung;
Swagger-UI und OpenAPI bleiben separat nutzbare Dokumentation. Die fachlichen
Funktionen, Sicherheitsgrenzen und Vertraege in den Abschnitten 2 bis 10 haben
Vorrang vor Viewer-spezifischen Beispielen und Log-Funktionen.

### 11.2 App-Shell und Navigation

Die regulaeren Irrigation-Ansichten verwenden ein gemeinsames Seitengeruest:

- Obere, am Fenster haftende Leiste mit Smart-Irrigation-Kennung, Navigation und
  rechts aussen dem Benutzermenue. Ab `45rem` ist die Leiste etwa 52 CSS-px hoch;
  eine dauerhafte Sidebar ist nicht vorgesehen.
- Benutzermenue wie beim Viewer (v0.6 S-4, A-5, T-4): Schaltflaeche mit
  Initialen und Vorname; das Panel enthaelt Name und Rolle
  (`irrigation-users` bzw. `irrigation-admins`), die Darstellungsauswahl
  Hell/Dunkel/Auto (11.4), darunter die Sprachauswahl Deutsch/Englisch (11.4)
  und als letzten Eintrag „Abmelden“. Es oeffnet ohne JavaScript und schliesst
  mit Escape oder Klick ausserhalb (O-01).
- Ein Hauptbereich mit Seitentitel und den jeweils benoetigten Inhalten sowie
  eine am unteren Fensterrand feststehende Statusleiste. Die
  Leistenhintergruende reichen ueber die Fensterbreite; die Breite und
  seitlichen Abstaende des Inhalts werden einheitlich behandelt.
- Die aktuelle Seite ist erkennbar und mit `aria-current="page"` markiert.
  Ein Sprunglink zum Hauptinhalt ist das erste Tastaturziel. Oberste Seiten
  benoetigen keine kuenstlichen Breadcrumbs; bei tieferen Wegen koennen sie die
  Orientierung unterstuetzen.
- Die Statusleiste darf nur tatsaechlich verfuegbare Informationen anzeigen.
  REST-Erreichbarkeit, WebSocket, Wetter und MQTT sind getrennte Aussagen;
  ein erfolgreicher HTTP-Aufruf belegt weder Datenbankzustand noch physischen
  Ventilzustand. Unbekannte oder veraltete Informationen nicht als verbunden
  bzw. aktuell ausgeben.
- Die Statusleiste und die Kopfzeile duerfen Inhalt, fokussierte Elemente oder
  Aktionen nicht verdecken. Fuer das Wall-Panel ist keine solche Shell
  vorgeschrieben.

Alle Bereiche aus Abschnitt 2 muessen ueber Navigation oder eindeutig
erkennbare Links erreichbar sein. Da Irrigation mehr Bereiche als der Viewer
hat, sind Gruppierung und gegebenenfalls eine Unter-Navigation erforderlich,
statt die Viewer-Menuepunkte unveraendert zu kopieren. Die folgenden Gruppen
sind festgelegt (O-01):

| Hauptgruppe | Erreichbare Inhalte |
|---|---|
| Uebersicht | Dashboard, Regenvorhersage, Verlauf |
| Planung | Sequenzen, Zeitplaene |
| Einstellungen | Setup, MQTT/Sensoren |
| System | Systemlogs, Wall-Panel |
| Hilfe | Hilfe, Swagger-UI und OpenAPI-Datei |

Ab `45rem` bleibt die Hauptnavigation einzeilig, ohne seitliches Scrollen oder
Umbruch. Unter `45rem` behaelt die obere Leiste Kennung und Benutzermenue in
einer Zeile; die Navigation wandert in eine zweite, horizontal scrollbare
Zeile mit sichtbarem aktuellem Eintrag (Viewer S-6), ohne JavaScript nutzbar.
Das ist die mobile Variante der ersten Umsetzung (O-01). Ein mobiler Header
mit Navigations-Drawer entsprechend Viewer S-6a kann spaeter folgen; er darf
dann bei verfuegbarem JavaScript die Navigationszeile ersetzen, ohne
JavaScript bleibt die Zeile mit allen Zielen nutzbar.

### 11.3 Responsive Layout und Geraete

Die Breakpoints beziehen sich auf die Viewportbreite, nicht auf Geraete- oder
Browsererkennung. `rem`-Angaben entsprechen bei 16 CSS-px Grundschrift:

| Bereich | Breite | Gestaltung |
|---|---|---|
| Smartphone | unter `45rem` | Kompakter Header; Navigation wie in 11.2; Inhalte untereinander |
| Tablet | `45rem` bis unter `75rem` | Obere Navigation; Karten und Formulare passen sich der Breite an |
| Desktop | ab `75rem` | Obere Navigation; mehrspaltige Inhalte, wo sinnvoll |

Referenzgroessen sind 375 x 812, 820 x 1180, 1180 x 820, 1366 x 768 und
1920 x 1080 CSS-px. Auch Zwischenbreiten von 320 bis 1920 CSS-px muessen ohne
Layoutbruch nutzbar sein. Zielbrowser sind aktuelle Desktop-Versionen von
Chrome, Firefox und Edge sowie Safari auf iPadOS 17 oder neuer.

Auf keiner Referenzgroesse darf die gesamte Seite horizontal scrollen.
Einzelne dafuer geeignete Bereiche wie lange Logzeilen, Tabellen oder Diagramme
duerfen innerhalb ihres eigenen Containers horizontal scrollen; Inhalte und
Aktionen muessen dennoch ohne Hover erreichbar bleiben. Formulare, Dialoge,
globale Stoppfunktion und Zonenaktionen duerfen auf kleinen Ansichten nicht
abgeschnitten oder versteckt werden.

Unter `75rem` haben interaktive Elemente eine Trefflaeche von mindestens
44 x 44 CSS-px. Visuell kleinere Elemente duerfen eine groessere Trefflaeche
erhalten, ohne benachbarte Aktionen zu ueberdecken. Hover-Effekte sind auf
Geraete mit Hover-Moeglichkeit zu beschraenken. Dynamische Viewporthoehe und
Safe-Area-Abstaende sollen insbesondere auf Tablets und Telefonen beruecksichtigt
werden; fuer `min-height: 100dvh` ist ein `100vh`-Fallback vorzusehen.

Der Viewer verwendet maximal 2400 CSS-px Inhaltsbreite, abweichend von
TasmoFleet mit 1640 CSS-px, um Logzeilen mehr Raum zu geben. Irrigation hat
kaum lange Logzeilen und verwendet deshalb maximal 1640 CSS-px (O-02);
seitliche Abstaende bleiben flexibel.

### 11.4 Design-Tokens, Themes und Barrierefreiheit

Die neue GUI verwendet gemeinsame semantische Tokens fuer Flaechen, Text,
Akzent, Erfolg, Warnung, Fehler, Raender, Abstaende, Radien und Schriftgroessen.
Die folgenden neutralen Referenzwerte stammen aus dem Viewer-CSS am genannten
Commit und stimmen mit dessen TasmoFleet-v2-Grundfarben ueberein:

| Verwendung | Hell | Dunkel |
|---|---|---|
| Seitenhintergrund | `#f4f5f7` | `#0d1013` |
| Oberflaeche | `#ffffff` | `#14181c` |
| Sekundaere Oberflaeche | `#f0f2f4` | `#1a1f24` |
| Primaertext | `#13171c` | `#e4e7ea` |
| Sekundaertext | `#48535e` | `#a9b2bb` |
| Umrandung von Bedienelementen | `#808a94` | `#68737f` |

Ein blauer Akzent sowie semantische Statusfarben folgen der Viewer-Gestaltung.
Der Akzent uebernimmt die Werte des Viewer-CSS, `#3569c8` (Hell) und
`#82aaff` (Dunkel), damit beide Oberflaechen gleich aussehen (O-03); die
Kontraste werden mit der konkreten Gestaltung nach V06 nachgewiesen. Farbe
allein darf weder Zustand noch Bedeutung einer Aktion vermitteln.

Referenz fuer die Typografie sind lokal bereitgestelltes Geist und Geist Mono
mit Systemschrift-Fallback; Monospace eignet sich insbesondere fuer Logtexte
und technische Werte. Die Viewer-Grundschrift betraegt 14 CSS-px bei Zeilenhoehe
1.45, der Seitentitel 22 CSS-px. Bedienelemente, Karten und Panels orientieren
sich an Radien von 7, 10 und 12 CSS-px. Diese Werte werden zentral als Tokens
gefuehrt; Browser-Zoom und Textvergroesserung bleiben moeglich. Fuer
Schriftdateien sind ihre Lizenz- und Hinweispflichten zu beachten, siehe O-06.

Hell, Dunkel und Auto sind gleichwertige Darstellungen. Die Auswahl erfolgt
als beschriftete Dreifachauswahl; der aktive Zustand ist visuell und fuer
assistive Technik erkennbar. Auto folgt `prefers-color-scheme`, auch bei
spaeterer Aenderung der Systemeinstellung. Eine explizite Wahl wird ausschliesslich
als geraetelokale Darstellungsoption in einem Irrigation-spezifischen
`localStorage`-Schluessel gespeichert; Auto entfernt diese Wahl. Keine
Bewaesserungseinstellungen oder Geheimnisse dort ablegen. Wenn die Speicherung
nicht verfuegbar ist, bleibt die Auswahl fuer die aktuelle Ansicht nutzbar und
der fehlende dauerhafte Speicher wird kenntlich gemacht.

Das Theme wird vor der ersten sichtbaren Darstellung gesetzt, um ein Aufblitzen
des falschen Themes zu vermeiden. Eine bestehende Content-Security-Policy darf
dazu nicht abgeschwaecht werden; ein Inline-Skript braucht gegebenenfalls
Hash oder Nonce.

Weitere Gestaltungsvorgaben:

- Normaler Text erreicht in beiden Themes mindestens 4.5:1 Kontrast, grosser
  Text mindestens 3:1. Gross bedeutet mindestens 24 CSS-px normal oder
  18.66 CSS-px fett.
- Umrandungen bzw. Flaechen von Bedienelementen, allein visuell vermittelte
  Zustaende und Fokusindikatoren erreichen mindestens 3:1 zum angrenzenden
  Hintergrund. Dekorative Kartenraender und Statuspunkte, die einen sichtbaren
  Text nur wiederholen, sind keine eigenstaendigen Bedienelemente.
  Deaktivierte Bedienelemente sind von den Mindestwerten ausgenommen und
  semantisch als deaktiviert zu kennzeichnen.
- Alle interaktiven Elemente sind per Tastatur erreichbar und zeigen einen
  sichtbaren Fokus. Ein fokussiertes Element bleibt ausserhalb feststehender
  Kopf- und Statusleisten sichtbar.
- Eingaben besitzen sichtbare Beschriftungen; Fehlermeldungen sind dem Feld
  oder der Aktion zugeordnet. Informationen duerfen nicht ausschliesslich als
  Icon, Farbe, `title` oder Hover-Inhalt vorliegen.
- Dialoge sind per Tastatur bedienbar, halten den Fokus innerhalb des offenen
  modalen Dialogs und geben ihn nach dem Schliessen an den Ausloeser zurueck.
  Escape schliesst einen abbrechbaren Dialog, ohne selbst einen Schreibaufruf
  auszuloesen; bereits abgeschlossene Sofortspeicherungen werden nicht
  rueckgaengig gemacht.
- Statusaenderungen und Fehler sind fuer assistive Technik wahrnehmbar, ohne
  bei jedem unveraenderten Polling erneut angesagt zu werden.
  `prefers-reduced-motion` wird respektiert.

Die Viewer-Kontrastdokumentation nennt einzelne Ausnahmen fuer Benutzermenue
und aktives Theme-Segment. Sie sind keine pauschale Ausnahme fuer Irrigation;
eine eventuelle Uebernahme muss mit der konkreten Gestaltung geprueft werden.
Die GUI ist von Anfang an mehrsprachig und wird mit Deutsch und Englisch
ausgeliefert (O-08). Das gilt fuer Navigation, Anmeldungshinweise,
Bedienaktionen, Status- und Fehlermeldungen, die Hinweisseite ohne Rolle,
`403`-Meldungen und das Wall-Panel. Alle
Oberflaechentexte stehen in Sprachdateien mit englischen Schluesseln, nicht im
Code; fehlt eine Uebersetzung, wird der deutsche Text verwendet. Die Sprache
richtet sich nach `Accept-Language`, Standard ist Deutsch. Eine explizite Wahl
im Benutzermenue (11.2) wird wie die Darstellung geraetelokal gespeichert und
hat Vorrang. Die Dokumentsprache wird mit `lang="de"` bzw. `lang="en"`
gekennzeichnet; Datums-, Zahl- und Wochentagsformate folgen der gewaehlten
Sprache. Vom Backend gelieferte Werte und Fehlermeldungen bleiben inhaltlich
erhalten und werden nicht uebersetzt. Die Dokumentation bleibt Deutsch.

### 11.5 Komponenten und fachliche Ansichten

Seiten verwenden die gemeinsame Shell, Seitentitel, Karten bzw. Listen,
beschriftete Formulare, Statusanzeigen und bei Bedarf Bestaetigungsdialoge.
Je fachlich getrenntem Bereich gibt es hoechstens eine primaere Aktion;
sekundaere und destruktive Aktionen sind eindeutig unterscheidbar. Laden,
leere Ergebnisse, Fehler und veraltete Daten werden sichtbar dargestellt.
Ein fehlgeschlagener Schreibaufruf darf nicht als Erfolg erscheinen;
unsichere Timeouts werden nicht automatisch wiederholt.

| Ansicht | Uebertragung der Gestaltung auf den vorhandenen Core |
|---|---|
| Dashboard | Zonen und Wetter als uebersichtliche Bereiche; Zonenaktion und globaler Stopp bleiben erreichbar. Status und Grenzen aus Abschnitt 4 nicht durch Farbe allein darstellen. |
| Sequenzen | Liste und Editor im gemeinsamen Komponentenstil; Name, Schritte, Start, Bestaetigung und Loeschen gemaess 5.1. |
| Zeitplaene | Liste und Editor mit klar beschrifteten Uhrzeit-, Tages- und Aktivierungsfeldern; Vertraege und Grenzen aus 5.2 bleiben erhalten. |
| Setup | Fachlich gegliederte Formulare fuer Wetter, Zonen, Wintersperre, Saisonfaktoren, Daily-Check und Export. Getrennte Sofort- und Gesamtspeicheraktionen aus Abschnitt 5 muessen unterscheidbar bleiben. |
| MQTT/Sensoren | Verbindungszustand und vorhandene Zonenparameter anzeigen; keine zusaetzlichen Broker-, Topic- oder Steuerungsfelder erfinden. |
| Regenvorhersage | Wetterdaten und Diagramme responsiv darstellen; fehlende Stundendaten als nicht verfuegbar kennzeichnen und keine Viewer-Datenquelle voraussetzen. |
| Systemlogs | Monospace-Textansicht mit lokaler Suche, Zeilenwahl, Refresh und optionalem Auto-Refresh nach 6.2. Textmarkierungen sind keine strukturierten Syslog-Severity-Felder; Clear loescht nur die sichtbare Darstellung. |
| Hilfe und API-Dokumentation | Hilfe im GUI-Stil; Swagger-UI und OpenAPI-Datei separat verlinken, nicht als neue Bewaesserungsfunktion nachbauen. |
| Wall-Panel | Bisheriges Erscheinungsbild weitgehend erhalten, gezielt fuer das iPad optimieren; normale Keycloak-Anmeldung, weiterhin rein lesend nach 6.4. |

Bestaetigungspflichtige Aktionen aus 3.2 bleiben bestaetigungspflichtig.
Waehrend einer laufenden Aktion darf deren versehentliche Wiederholung
verhindert werden, ohne unabhaengige Stoppaktionen oder andere Bereiche
pauschal zu blockieren. Bestehende Grenzen zu Wintersperre, globalem Stopp,
asynchronem Sequenzstart und moeglichen Backend-Fehlern bleiben sichtbar.

### 11.6 Technische Grenzen der Uebernahme

Der Viewer ist eine serverseitig gerenderte Go-Anwendung mit `templ`, HTMX und
SSE und liest eine eigene Syslog-Datenbank. Irrigation uebernimmt davon die
serverseitige Darstellung mit `templ` und HTMX (O-06), nicht die
Syslog-Datenhaltung; Irrigation verwendet weiterhin die bestehenden
REST-Endpunkte und den WebSocket-Vertrag. Insbesondere sind weder ein direkter
GUI-Zugriff auf die Irrigation-Datenbank noch ein eigener
Bewaesserungs-Scheduler zulaessig.

Viewer-Zusicherungen zu SSE-Backlog, lueckenloser Wiederaufnahme, strukturierten
Severity-Feldern und serverseitiger Logsuche gelten nicht fuer Irrigation.
Die GUI darf keine Syslog-Parser, Retentionverwaltung oder Log-Loeschfunktion
als vorhandene Backend-Funktion ausgeben. Nach einem Verbindungsverlust gelten
die vorhandenen REST-/WebSocket-Regeln aus Abschnitt 8.

Go-Lesemodelle sollen optionale Werte beispielsweise mit Pointer-/Nullable-
Feldern abbilden. Fuer partielle Updates eigene Request-Typen verwenden, damit
weggelassene Felder nicht versehentlich mit Nullwerten ueberschrieben werden.
`days` braucht ausdruecklich eine zweite JSON-Dekodierung.
HTML-Ausgabe muss Daten und Logtexte escapen.

Beim gewaehlten Deployment muessen Browserzugriffe auf GUI, REST und WebSocket
zusammen funktionieren. Falls ein Unterpfad unterstuetzt wird, sind seine
oeffentlichen URLs fuer Navigation, Assets, Formulare und Weiterleitungen
zentral zu erzeugen; auch REST- und WS-Weiterleitung muessen dort erreichbar
sein. Das Backend behaelt seine Pfade und seinen separaten WS-Port. Bei HTTPS
ist eine erreichbare WSS-Terminierung fuer den unverschluesselten
Backend-WebSocket erforderlich. Externe Adressen duerfen nicht blind aus
ungeprueften Forwarded-Headern abgeleitet werden.

Ein Login vor der GUI schuetzt nicht automatisch die bestehenden direkten
Backend- und WebSocket-Zugaenge. Der festgelegte Keycloak-Zugriffsschutz nach
11.9 muss die Zugriffe ueber den Viewer erfassen. Der in Stufe 1 direkt im LAN
erreichbare Backend-REST-Port ist die befristete Ausnahme nach 11.8; die
Viewer-Rolle `syslog-viewer` ist keine Irrigation-Berechtigung. Keine neue
Layoutanforderung darf eine Aenderung der bestehenden Backend-API voraussetzen.

### 11.7 Festgelegte und offene Entscheidungen

| ID | Entscheidung | Ausgangslage / Klaerungsbedarf |
|---|---|---|
| O-01 | Navigation und mobile Shell | Festgelegt 2026-12-09: Gruppen Uebersicht, Planung, Einstellungen, System und Hilfe nach 11.2. Benutzermenue rechts oben wie im Viewer mit Darstellung, Sprache und Abmelden. Mobil zunaechst nur die horizontal scrollbare Navigationszeile (S-6); Drawer S-6a spaeter moeglich. |
| O-02 | Maximale Inhaltsbreite | Festgelegt 2026-12-09: 1640 CSS-px wie TasmoFleet (11.3); flexible seitliche Abstaende bleiben. |
| O-03 | Blaue Akzentfarbe | Festgelegt 2026-12-09: Werte des Viewer-CSS `#3569c8` (Hell) und `#82aaff` (Dunkel) fuer visuelle Gleichheit mit dem Viewer; Kontrastnachweis nach V06. |
| O-04 | Deployment, Routen und WebSocket | Festgelegt: eigenes GUI-Image `smart-irrigation-viewer` fuer `linux/amd64` und `linux/arm64` vor dem Backend, mit same-origin-Weiterleitung von REST und WebSocket (11.8). Root- oder Unterpfadbetrieb per `BASE_PATH` wie beim Viewer (11.9). Alte GUI-Links werden manuell angepasst; keine Kompatibilitaet oder Weiterleitung erforderlich. |
| O-05 | Zugriffsschutz | Festgelegt: SSO/OIDC gegen Keycloak wie beim Viewer, einschliesslich normaler Anmeldung am Wall-Panel. Sitzungen enden nach hoechstens 48 h; Abmeldung beendet auch die Keycloak-Sitzung. HTTPS und Anmelde-Ruecksprung wie beim Viewer (11.9). Rollen `irrigation-users` und `irrigation-admins` (11.10). Kein anonymer Kiosk-Zugang. |
| O-06 | Go-Stack und Wiederverwendung | Festgelegt 2026-12-09: serverseitige Darstellung mit `templ` und HTMX nach Viewer-Vorbild, Programm `cmd/viewer` im Go-Modul dieses Repositorys (Backend-Plan E-01). Smart Irrigation steht wie der Viewer unter AGPL-3.0-or-later; uebernommener Viewer-Code und -CSS erhalten einen Herkunftsvermerk, fuer Geist wird die OFL-Datei mitgeliefert. |
| O-07 | Wall-Panel | Festgelegt: bisheriges Erscheinungsbild weitgehend erhalten und fuer das iPad optimieren, eigenstaendig und rein lesend nach 6.4. Auch hier normale Keycloak-Anmeldung; keine Viewer-App-Shell erzwingen. |
| O-08 | Sprache | Festgelegt 2026-12-09 (ersetzt die Festlegung „nur Deutsch“ vom 2026-12-07): mehrsprachig von Anfang an mit Deutsch und Englisch, Sprachdateien mit englischen Schluesseln, Auswahl nach `Accept-Language` mit Standard Deutsch und Umschaltung im Benutzermenue (11.4). |
| O-09 | Frontend-Empfehlungen | Festgelegt 2026-12-09: alle Empfehlungen aus Abschnitt 10 werden uebernommen, insbesondere gueltige Nullwerte, REST-Abgleich nach Reconnect, Erhalt des Zeitplan-Aktivstatus, Erhalt der Sequenzreihenfolge, Suche bis Tag +7, Erhalt ungespeicherter Zonennamen, Wetter-Zeitstempel, Begriff „Datenexport“ und neu formulierte Hilfetexte. |
| O-10 | Direkte API-Nutzer | Festgelegt nach 11.8: Zunaechst bleibt der Backend-REST-Port (8030) ohne Anmeldung im LAN zugaenglich, aber nicht aus dem Internet. Spaeter erfolgt die Absicherung ueber Keycloak-Service-Accounts mit getrennten Rollen `irrigation-api-read` und `irrigation-api-write` (11.10); danach wird der Port nicht mehr veroeffentlicht. |
| O-11 | Dashboard-Werte fuer `irrigation-users` | Festgelegt 2026-12-09: Der Viewer liest `GET /api/settings/config` serverseitig und gibt an `irrigation-users` nur Regen-Schwellwert und Prognosehorizont weiter (4.4); die Gesamtkonfiguration bleibt Admins vorbehalten, der Backend-Vertrag bleibt unveraendert. |
| O-12 | Funktionen des Go-Backends | Festgelegt 2026-12-09: Der Viewer laeuft direkt gegen das Go-Backend. Dessen additive Funktionen gehoeren zur ersten Umsetzung: Laufstatus und Historie (`/api/runs`, BE-11), WebSocket `zone_error` (BE-02), Gruende der Wettersperre `restriction` (BE-12), gekennzeichnete Regenwahrscheinlichkeiten `dailyPeriods` (BE-09) und Zeitzonen (BE-10). Die Rueckfallregeln fuer fehlende Felder bleiben fuer den Rueckfall auf das eingefrorene Node-Backend bestehen. |
| O-13 | Alte Web-GUI auf Port 8030 | Urspruenglich als Rueckfall bis Stufe 2 vorgesehen. Entscheidung 2026-12-11: GUI, Wall-Panel sowie Swagger- und OpenAPI-Endpunkte werden bereits jetzt aus dem Backend entfernt. Der Viewer bleibt der Zugang zur Oberflaeche und Dokumentation; ein Rueckfall auf die alte GUI mit dem aktuellen Backend-Image ist nicht mehr moeglich. |
| O-14 | Image und Release | Festgelegt 2026-12-09: eigenes Image `ghcr.io/noschvie/smart-irrigation-viewer` aus diesem Repository, im selben Release-Workflow und mit derselben Datumsversion wie das Backend-Image `ghcr.io/noschvie/smart-irrigation-service` (11.8). |
| O-15 | Namen der Umgebungsvariablen | Festgelegt 2026-12-09: Die Variablen des Viewers tragen wie alle Betriebsparameter des Projekts das Praefix `IRRIGATION_`: `IRRIGATION_BASE_PATH`, `IRRIGATION_OIDC_ISSUER_URL`, `IRRIGATION_OIDC_INTERNAL_URL`, `IRRIGATION_OIDC_CLIENT_ID`, `IRRIGATION_OIDC_CLIENT_SECRET`, `IRRIGATION_OIDC_CALLBACK_URL`, `IRRIGATION_OIDC_COOKIE_SECURE`; dazu `IRRIGATION_VIEWER_LISTEN_ADDR` (Standard `:8080`), `IRRIGATION_BACKEND_URL` und `IRRIGATION_BACKEND_WS_URL`. Die in 11.9 genannten Viewer-Namen ohne Praefix bezeichnen dieselben Werte. Uebersicht: [VIEWER.md](VIEWER.md#umgebungsvariablen). |
| O-16 | Betrieb vor der Anmeldung | Festgelegt 2026-12-09: Solange die Keycloak-Anmeldung (Plan Schritt 3) nicht umgesetzt ist, gibt der Viewer keine Inhalte frei: jede Ansicht antwortet `503` mit Hinweis; nur `/healthz`, statische Dateien und die Sprachumschaltung sind erreichbar. Damit entsteht nie ein ungeschuetzter Zwischenstand. Mit Schritt 3 (#50) erledigt: anonyme Aufrufe werden seitdem zur Anmeldung umgeleitet. |
| O-17 | Zeitpunkt der Image-Veroeffentlichung | Festgelegt 2026-12-09: Das Viewer-Image wird ab Plan Schritt 2 in der CI gebaut und geprueft, aber erst mit Schritt 10 in den Release-Workflow (O-14) und als Compose-Profil `viewer` aufgenommen, damit kein Image ohne Funktion veroeffentlicht wird. |
| O-18 | Ablage der Sitzungen | Festgelegt 2026-12-09 (#50), vom Product Owner bestaetigt: Sitzungen, Access-, Refresh- und ID-Token liegen nur im Speicher des Viewers; der Browser erhaelt eine zufaellige Sitzungskennung im Cookie `irrigation_session` (`HttpOnly`, `SameSite=Lax`, `Secure` bei HTTPS, Pfad `BASE_PATH/`). Folge: Nach einem Neustart oder Update des Viewer-Containers ist eine erneute Anmeldung noetig (bei bestehender Keycloak-Sitzung ohne Passworteingabe). Es gibt nur eine Viewer-Instanz; eine gemeinsame Sitzungsablage ist nicht vorgesehen. |
| O-19 | Rollen und Token-Inhalt | Festgelegt 2026-12-09 (#50), vom Product Owner bestaetigt: Rollen werden aus dem ID-Token gelesen, `resource_access.<IRRIGATION_OIDC_CLIENT_ID>.roles`; Realm-Rollen zaehlen nicht. Der Keycloak-Mapper fuer Client-Rollen muss deshalb *Add to ID token* aktiviert haben. Angefordert werden die Scopes `openid` und `profile`. Ein Konto braucht `preferred_username` oder `name`; ohne Refresh-Token oder ohne ID-Token bei der Erneuerung entsteht bzw. bleibt keine Sitzung. Rollenaenderungen wirken mit der naechsten Token-Erneuerung (11.10). |
| O-20 | Erneuerung und Grenzen | Festgelegt 2026-12-09 (#50), vom Product Owner bestaetigt: Das Access-Token wird beim naechsten Seitenaufruf erneuert, wenn es in weniger als 30 Sekunden ablaeuft; scheitert das, ist die Sitzung beendet und der Benutzer wird zur Anmeldung geleitet. Ein Anmeldeversuch (Weg zu Keycloak und zurueck) gilt 10 Minuten; hoechstens 1024 Anmeldeversuche duerfen gleichzeitig offen sein, danach erscheint die Fehlerseite. Die 48 Stunden (11.9) zaehlen ab der Anmeldung und verlaengern sich nicht. |
| O-21 | Ruecksprung und Fehlerseite | Festgelegt 2026-12-09 (#50), vom Product Owner bestaetigt: Nach der Anmeldung kehrt der Benutzer zur urspruenglich aufgerufenen Seite unter `BASE_PATH` zurueck; nur lokale Pfade sind erlaubt, alles andere fuehrt zur Startseite. Fehlgeschlagene oder abgelaufene Anmeldeversuche enden auf `BASE_PATH/auth/error` (`401`, Deutsch/Englisch) mit „Erneut anmelden“. HTMX-Navigation erhaelt statt der Umleitung `401` mit `HX-Redirect`, damit die Anmeldung als ganze Seite laedt. |
| O-22 | Abmeldung und CSRF | Festgelegt 2026-12-09 (#50), vom Product Owner bestaetigt: Abmelden ist ein `POST` mit dem CSRF-Token der Sitzung; der Viewer loescht die Sitzung und leitet zum `end_session_endpoint` von Keycloak mit `id_token_hint`, `client_id` und `post_logout_redirect_uri` = Startseite unter `BASE_PATH` weiter. Die Content Security Policy erlaubt dafuer in `form-action` zusaetzlich den Ursprung dieses Endpunkts. Der Sprachwechsel verlangt fuer angemeldete Benutzer ebenfalls das CSRF-Token; ohne Anmeldung (Hinweis- und Fehlerseiten) bleibt er ohne Token moeglich, weil er nur ein Sprach-Cookie setzt. |
| O-23 | REST-Weiterleitung | Festgelegt 2026-12-09 (#51), vom Product Owner bestaetigt: Der Viewer leitet `BASE_PATH/api/...` mit unveraendertem Pfad und Query an `IRRIGATION_BACKEND_URL` weiter (Basis-URL ohne Pfad, Zugangsdaten, Query und Fragment). Positivliste = 7.2 einschliesslich `GET /api/weather/status` (BE-12) plus die additiven Lese-Endpunkte `GET /api/runs` und `GET /api/runs/{id}` (BE-11, 7.3, O-12) fuer beide Rollen. Reihenfolge: nicht gelistet `403`, ohne Sitzung `401` (keine Umleitung zur Anmeldung), Keycloak nicht erreichbar `503`, falsche Rolle `403`, jeder Aufruf ausser `GET` ohne CSRF-Token der Sitzung im Header `X-CSRF-Token` `403`, Backend nicht erreichbar `502`. Fehler des Viewers haben die Form der Backend-Fehler `{"success":false,"error":"..."}` mit Text in der gewaehlten Sprache. Cookies, `Authorization`, `X-CSRF-Token` und `Forwarded`/`X-Forwarded-*` gehen nicht ans Backend, `Set-Cookie` des Backends nicht an den Browser. |
| O-24 | WebSocket-Weiterleitung | Festgelegt 2026-12-09 (#51), vom Product Owner bestaetigt: Der Browser verbindet sich mit `BASE_PATH/ws` (gleiche Origin, `wss` hinter HTTPS); `GET /api/config/ws-port` wird von der neuen GUI nicht mehr verwendet. Der Viewer verlangt einen `Origin`-Header mit demselben Host und Port wie die Anfrage (sonst `403`), eine Sitzung (`401`) und eine der beiden GUI-Rollen (`403`). Je Browser-Verbindung oeffnet er eine Verbindung zu `IRRIGATION_BACKEND_WS_URL` (ohne Zugangsdaten, Query und Fragment) und reicht die Backend-Ereignisse unveraendert durch; ist das Backend nicht erreichbar, antwortet er `502`. Nachrichten des Browsers werden verworfen, weil 8.1 keine definiert. |
| O-25 | Ende offener WebSocket-Verbindungen | Festgelegt 2026-12-09 (#51), vom Product Owner bestaetigt: Beim Abmelden schliesst der Viewer die Verbindungen der Sitzung sofort mit Close-Code `1008` ("session ended"). Ablauf der 48 Stunden, gescheiterte Token-Erneuerung oder entzogene Rolle erkennt er bei der Pruefung alle 15 Sekunden (zugleich Ping gegen Leerlauf-Trennung durch Proxys) und schliesst ebenfalls mit `1008`. Beendet das Backend die Verbindung, schliesst der Viewer mit `1013` ("backend unavailable"). Die GUI laedt nach `1008` die Seite neu (Anmeldung) und verbindet sich nach `1013` oder Abbruch nach etwa 5 Sekunden neu (A23). |
| O-26 | Zeitzone der Zeitplaene im Wall-Panel | Festgelegt 2026-12-09 (#52), vom Product Owner bestaetigt: `GET /api/scheduler/timezones` (BE-10, 3.3) wird in die Positivliste des Viewers aufgenommen, nur `GET`, fuer beide Rollen. Das Wall-Panel liest Uhrzeit und Wochentage der Wochenzeitplaene in `weekly_schedules` mit den Sommer-/Winterzeitregeln des Schedulers (fehlende Uhrzeit eine Stunde spaeter, doppelte beim ersten Auftreten) und zeigt den Termin in Browserzeit mit Nennung der Zeitzone. Bei `null`, `404`, unbekannter Kennung oder Abruffehler bleibt die Zeitzone unbekannt: Anzeige der gespeicherten Uhrzeit in Browserzeit, ausdruecklich als Naeherung gekennzeichnet; die uebrigen Daten gelten dadurch nicht als veraltet. |
| O-27 | Sitzungsende im Wall-Panel | Festgelegt 2026-12-09 (#52), vom Product Owner bestaetigt: Wie die uebrigen Ansichten nach O-25 fuehrt das Wall-Panel nach Close-Code `1008` oder nach `401` einer REST-Antwort zur normalen Keycloak-Anmeldung mit Ruecksprung auf `BASE_PATH/wall-panel`; vorher werden alle Daten verborgen. Bei bestehender Keycloak-Sitzung geschieht das ohne Passworteingabe, sonst bleibt die Keycloak-Anmeldeseite stehen. Bei `403` (Rolle entzogen) bleiben die Daten verborgen und es erscheint nur der Hinweis mit „Erneut anmelden“, ohne automatische Weiterleitung. |
| O-28 | Adresse und Bedienelemente des Wall-Panels | Festgelegt 2026-12-09 (#52), vom Product Owner bestaetigt: Das Wall-Panel liegt unter `BASE_PATH/wall-panel`; die alten Formen `/wall-panel/` und `/wall-panel/index.html` entfallen ohne Weiterleitung (alte Links werden manuell angepasst). Es erscheint in der Navigationsgruppe System fuer beide Rollen und oeffnet als ganze Seite. Statt Benutzermenue hat seine Kopfzeile drei Schaltflaechen: „Zur Uebersicht“, Sprachwechsel und Abmelden; eine Darstellungswahl entfaellt, das Panel behaelt sein bisheriges helles Erscheinungsbild. Wochentag und Datum folgen der gewaehlten Sprache (abweichend vom deutschen Wochentag in 6.4). |
| O-29 | Beispielseite der Komponenten | Festgelegt 2026-12-09 (#53), vom Product Owner bestaetigt: Die gemeinsamen Komponenten (Schaltflaechen, Statusanzeigen, Eingabefelder mit Hinweis und Fehler, Dialog) erscheinen als datenfreie Vorschau unter dem Platzhalter des Dashboards, fuer beide Rollen und in beiden Sprachen. Alle Beispiel-Bedienelemente ausser dem Dialog sind deaktiviert; die Vorschau loest keine Backend-Aufrufe aus. Sie entfaellt, sobald Schritt 6 das Dashboard umsetzt. |
| O-30 | Ergaenzte Design-Tokens | Festgelegt 2026-12-09 (#53), vom Product Owner bestaetigt: Zusaetzlich zu den Werten in 11.4 gelten Statusfarben fuer Warnung (Hell `#8a5a00` auf `#fff4d6`, Dunkel `#f0c46b` auf `#342b19`) und Fehler (Hell `#a64b37` auf `#fae9e4`, Dunkel `#f0ad9a` auf `#30211d`). Erfolg ist im hellen Theme `#216b4b` statt TasmoFleet `#27835d`, weil dieser Wert auf `#eaf6ef` nur 4.2:1 erreicht. Abstaende 4, 8, 12, 16, 20 und 24 CSS-px, Radien 7 (Bedienelemente), 10 (Karten) und 12 CSS-px (Dialoge). Eingabefelder nutzen unter `75rem` 16 CSS-px Schrift, damit iOS beim Fokus nicht vergroessert. Schriftgroessen nur als Tokens und die Kontraste nach V06 prueft ein automatischer Test. |
| O-31 | Dialoge | Festgelegt 2026-12-09 (#53), vom Product Owner bestaetigt: Dialoge sind native `<dialog>`-Elemente, geoeffnet mit `showModal()`; der Browser haelt damit den Fokus im Dialog und macht den Rest der Seite inert. Escape und die Schliessen-Schaltflaeche (`form method="dialog"`) schliessen ohne Schreibaufruf; das Skript gibt den Fokus danach ausdruecklich an die ausloesende Schaltflaeche zurueck. Bestaetigungsdialoge der Fachansichten (3.2, z. B. globaler Stopp) bauen ab Schritt 6 auf dieser Komponente auf. |
| O-32 | Regenkonfiguration fuer das Dashboard | Festgelegt 2026-12-09 (#55), vom Product Owner bestaetigt 2026-12-10: Umsetzung von O-11 als Viewer-Endpunkt `GET BASE_PATH/dashboard/weather-config` fuer beide Rollen. Der Viewer liest `GET /api/settings/config` serverseitig (5 s Zeitlimit) und liefert nur `{"rainThresholdMm":…,"forecastDays":…}`; Schwellwert aus `weather.rain.thresholdMm`, sonst `weather.rainAmountThreshold`, nur endlich und nicht negativ; Prognosehorizont nur als ganze Zahl `1` bis `5` (5.3); sonst jeweils `null` und keine Regenwarnung. Fehler wie die REST-Weiterleitung (O-23) als JSON ohne Umleitung: ohne Sitzung `401`, ohne Rolle `403`, Anmeldung nicht erreichbar `503`, Backend-Fehler `502`. Abruf beim ersten Laden, nach einem Fehler erneut im naechsten Wetterzyklus. |
| O-33 | Aktualisierung des Dashboards | Festgelegt 2026-12-09 (#55), vom Product Owner bestaetigt 2026-12-10: Zonen und Wetter nach 8.2 (30 Sekunden plus WebSocket bzw. 5 Minuten, nach Aktionen etwa 2 Sekunden). Zusaetzlich zu 8.2 werden MQTT-Status und Wintersperre alle 30 Sekunden abgefragt und MQTT nach jedem `mqtt_status`-Ereignis per REST neu gelesen, weil das Ereignis nicht sagt, ob MQTT aktiviert ist. Rueckmeldungen bleiben 8 Sekunden sichtbar (Bestand etwa 3 Sekunden, 3.2). Die Seite `/rain` hat wie im Bestand keinen periodischen Abruf; sie zeigt Datenstand des Backends und Zeitpunkt der letzten Aktualisierung durch die Seite getrennt. |
| O-34 | Prognosefenster und Regenanalyse | Festgelegt 2026-12-09 (#55), vom Product Owner bestaetigt 2026-12-10: Die Werte aus `dailyPeriods` heissen „Naechste 24 h“, „24–48 h“ und „48–72 h“, darunter der Zeitraum von `start` bis `end`. Ohne `dailyPeriods` (Node-Backend) erscheinen die ersten drei Werte von `forecast.daily` als Heute/Morgen/Uebermorgen mit dem Hinweis, dass sie nicht gekennzeichnet sind und 0 % ein Platzhalter sein kann. Die Analyse der Regenvorhersage (6.1) nennt den ersten Niederschlag ueber 0,1 mm und den staerksten Wert ueber 5 mm mit der echten Uhrzeit des Eintrags statt einer Einordnung nach relativem Index; fehlende Stundenwerte zaehlen nicht als 0 und machen Summe und Analyse „unvollstaendig“. |
| O-35 | Hinweise zu Stopp und Ventilzustand | Festgelegt 2026-12-09 (#55), vom Product Owner bestaetigt 2026-12-10: Start- und Stopp-Rueckmeldungen sprechen von einem angenommenen Auftrag; `confirmed:false` erscheint als Warnung „Geraet hat nicht bestaetigt“, `423` als Sperre durch die Wintersperre. Zonen mit `valve_state: "uncertain"` erhalten die Anzeige „Ventilzustand unklar“. Der globale Stopp nennt `unconfirmed_zones` und `failed_zones`. Die Grenztexte gelten fuer beide Backends: kein garantierter Not-Aus, weil Abschaltbefehle scheitern oder unbestaetigt bleiben koennen; das Go-Backend beendet beim Einzelstopp den ganzen Ablauf (E-04) und beim globalen Stopp auch Daily-Check und Sequenzen (BE-01), das eingefrorene Node-Backend nicht unbedingt (4.2, 4.3). |
| O-36 | Compose und Hostbindungen | Festgelegt 2026-12-10 (#56), vom Product Owner bestaetigt 2026-12-10: Der Viewer steht als Profil `viewer` in der `docker-compose.yml` des Repositorys (`docker compose --profile viewer up -d`), Einstellungen in einer `.env` nach `.env.example`. Die Hostbindungen sind Variablen: `IRRIGATION_LAN_ADDR` (Port 8030), `IRRIGATION_WS_HOST_ADDR` (Backend-WebSocket 3001), `IRRIGATION_VIEWER_HOST_ADDR`/`_PORT` (Viewer, Standard `127.0.0.1:8080`). Ohne `.env` bleiben 8030 und 3001 auf allen Interfaces; die Vorlage fuer den Betrieb mit Viewer bindet 3001 nur an `127.0.0.1` und 8030 an die LAN-Adresse. Seit O-13 ist ohne Viewer-Profil keine GUI verfuegbar. Erst mit der Einfuehrung der Stufe 1 (Schritt 11) werden die Standardwerte umgestellt. |
| O-37 | Veroeffentlichung des Viewer-Images | Festgelegt 2026-12-10 (#56), vom Product Owner bestaetigt 2026-12-10: Das Viewer-Image wird ab Schritt 10 bei jedem Lauf des Release-Workflows mit denselben Tags wie das Backend-Image gepusht (`edge`, `sha-<commit>`, `development`; beim Release `YYYY.MM.DD` und `latest`; woechentlicher Neubau). Stände ohne `Dockerfile.viewer` (Release `v2026.12.09`) erhalten kein Viewer-Image. Die Release-Notizen nennen beide Images und dass Viewer und Backend mit gleicher Version zusammengehoeren. Bis zur Gesamtabnahme (Schritt 11) ist das Viewer-Image ein Vorabstand mit Platzhaltern fuer die Schritte 7 und 8. |
| O-38 | Pruefung der Viewer-Images | Festgelegt 2026-12-10 (#56), vom Product Owner bestaetigt 2026-12-10: `test/viewer/image-check.sh` startet das Image je Plattform (arm64 emuliert mit QEMU) gegen eine simulierte Keycloak-Gegenstelle und prueft Architektur, Version, Benutzer ohne Root, Startverweigerung ohne Issuer und bei falscher Callback-URL, `/healthz` im Root und unter `BASE_PATH`, Weiterleitung zur Anmeldung, Cookie-Pfad, `401` fuer anonyme REST- und WebSocket-Aufrufe und den Healthcheck. Es laeuft in der CI fuer beide Plattformen und im Release-Workflow fuer jedes gepushte Image nach der Manifestpruefung. Die Hostports von Viewer und simulierter Keycloak-Gegenstelle sind ueber `VIEWER_PORT` (Standard 8080) und `KEYCLOAK_PORT` (Standard 18081) einstellbar, damit das Skript auch auf einem Zielrechner mit belegtem Port 8080 laeuft. Eine echte Keycloak-Instanz und der HTTPS-Proxy werden in der eigenen Umgebung geprueft (VIEWER.md, „Betrieb“). |
| O-39 | Rollen und Bestaetigungen in Planung und Administration | Festgelegt 2026-12-10 (#57), vom Product Owner bestaetigt 2026-12-10: Sequenzen und Zeitplaene sehen beide Rollen; eine Sequenz starten duerfen beide Rollen (Positivliste O-23). Erstellen, Bearbeiten, Loeschen und Aktivieren/Deaktivieren bleiben `irrigation-admins` vorbehalten; `irrigation-users` erhalten diese Schaltflaechen nicht, der Viewer weist die Schreibaufrufe zusaetzlich serverseitig ab. Die Einstellungen (`/setup`) sind nur fuer Admins (11.10). Starten und Loeschen (Sequenz, Zeitplan, Zone) bestaetigt ein Dialog nach O-31 mit Name und, beim Start, Summe der Basislaufzeiten; Escape und Abbrechen senden nichts. Aktivieren/Deaktivieren und Feldwechsel speichern ohne Dialog. Die Startmeldung nennt `run_id` (BE-11) und dass der Start nur angenommen ist (A08). |
| O-40 | Sequenz- und Zeitplaneditor | Festgelegt 2026-12-10 (#57), vom Product Owner bestaetigt 2026-12-10: Wie im Bestand kommt jede Zone hoechstens einmal je Sequenz vor (5.1), Laufzeit 1 bis 60 Minuten. Die Schritte erscheinen in gespeicherter Reihenfolge, neue Schritte werden angehaengt und mit der ersten noch nicht verwendeten Zone vorbelegt; ein Umsortieren gibt es nicht (Schritt entfernen und neu anhaengen). Zeitplaene: Name optional (leer als `null`), Wochentage sortiert als JSON-String, Aktivstatus beim Bearbeiten aus dem Formular und damit erhalten (Abschnitt 10). Der naechste Termin wird nur mit bekannter Zeitzone des Zeitplaners (`weekly_schedules`, BE-10) berechnet und in dieser Zone mit ihrem Namen angezeigt; sonst „Unbekannt“. Anders als im Wall-Panel (O-26) gibt es hier keine Naeherung in Browserzeit, weil diese Ansicht zum Planen dient. |
| O-41 | Speichern im Setup | Festgelegt 2026-12-10 (#57), vom Product Owner bestaetigt 2026-12-10: Wetter speichern geht nur, wenn genau die aktuellen Formularwerte zuvor erfolgreich getestet wurden (A10); gesendet werden Wetterobjekt und die gespeicherten Zonennamen. Zonennamen werden mit eigener Schaltflaeche ueber `POST /api/settings/config` nur mit `zones` gespeichert; ohne Wetterobjekt laesst das Backend die Wettereinstellungen unveraendert, daher ist dafuer kein Wettertest noetig (Abweichung von 5.4). Ungespeicherte Namensentwuerfe bleiben beim Neuladen der Zonenliste erhalten. Das Schluesselfeld wird nie vorbelegt und nach dem Speichern geleert. Die Felder des Daily-Checks erscheinen erst bei Aktivierung, die Sequenzauswahl nur im Sequenzmodus. |
| O-42 | Neue Zonen und MQTT | Durch O-46 ersetzt (2026-12-12, #89). Bis dahin: Festgelegt 2026-12-10 (#57), vom Product Owner bestaetigt 2026-12-10; der Viewer legte nur Loxone-Zonen an. |
| O-43 | Swagger UI im Viewer | Festgelegt 2026-12-10 (#58), vom Product Owner bestaetigt 2026-12-10: Swagger UI (`swagger-ui-dist` 5.36.0, Apache-2.0, unveraendert mit Lizenz `SWAGGER-UI-LICENSE.txt`) liegt im Viewer unter `static/` und wird mit ausgeliefert, statt wie die alte GUI von `unpkg.com` geladen zu werden. Damit gilt auf `BASE_PATH/api-docs` und `BASE_PATH/docs/swagger-ui.html` dieselbe CSP wie auf allen anderen Seiten (nur `'self'`, kein `unsafe-inline`), die Seite funktioniert ohne Internetzugang und verraet keine Aufrufe an Dritte. Das Image waechst um etwa 2 MB. Eine neue Swagger-Version wird bewusst ersetzt (Datei und Versionsangabe in der Lizenzdatei). |
| O-44 | Try it out in der API-Dokumentation | Festgelegt 2026-12-10 (#58), vom Product Owner bestaetigt 2026-12-10: Swagger UI und `BASE_PATH/docs/openapi.yaml` sind nur fuer `irrigation-admins` (sonst `403`); die Hilfe verlinkt die Dokumentation nur fuer Admins. Jeder „Try it out“-Aufruf wird unabhaengig vom `servers`-Eintrag der OpenAPI-Datei (`localhost:3000`) auf `BASE_PATH/api` desselben Viewers umgeschrieben; andere Ziele werden nicht gesendet. Schreibaufrufe tragen den CSRF-Token der Sitzung. Es gelten dieselbe Positivliste und Rollenpruefung wie fuer die GUI (O-23): nicht freigegebene Endpunkte der Dokumentation liefern `403`. Wie in der alten Swagger-Seite muss „Try it out“ je Endpunkt bewusst eingeschaltet werden. |
| O-45 | OpenAPI-Datei und Hilfe | Festgelegt 2026-12-10 (#58), vom Product Owner bestaetigt 2026-12-10: Der Viewer bettet die kanonische Datei `api/openapi.yaml` ein und liefert sie unveraendert aus (6.3). Veraltete Beispiele werden nicht im Viewer korrigiert, die Seite weist auf den Vorrang der implementierten Routen hin. Die Hilfe beschreibt die tatsaechlichen Vertraege des Go-Backends statt der Bestandsbeispiele: Loxone-Schaltbefehl `/dev/sps/io/<Ausgang>/1` bzw. `/0`, MQTT-Topics unter dem Basis-Topic, Zugriff ueber `BASE_PATH/api` mit Positivliste und Port 8030 nur im LAN. Systemlogs klassifizieren wie der Bestand gross-/kleinschreibungsgenau nach den Markern aus 6.2 („Information“ oder „errors=0“ sind keine Marker). |
| O-46 | Steuerungsarten | Festgelegt 2026-12-12 (#89, #92), vom Product Owner bestaetigt 2026-12-12: Zonen mit Loxone oder Tasmota anlegen und bearbeiten; generisches MQTT entfaellt (#88). Ersetzt O-42. MQTT-Verbindung nur ueber `IRRIGATION_MQTT_*`, Status und Basis-Topic lesend. Loxone-Ausgang vorbelegt mit `IrrigationValve{hoechste ID + 1}`; das Backend vergibt die ID. |
| O-47 | Laufende Zone | Festgelegt 2026-12-12 (#89, #92), vom Product Owner bestaetigt 2026-12-12: „Steuerung bearbeiten“ ist gesperrt, solange die Zone laeuft, mit Hinweis „Zone erst stoppen“; der Viewer prueft beim Oeffnen und vor dem Speichern erneut. Das Backend bleibt unveraendert und sperrt nicht atomar gegen einen gleichzeitigen Start. |
| O-48 | Geraetetest | Festgelegt 2026-12-12 (#89, #92), vom Product Owner bestaetigt 2026-12-12: Nur Statusabfrage ueber `POST /api/tasmota/test`, kein Testschalten; Probeschalten ueber den Zonenstart im Dashboard. |
| O-49 | Berechtigung | Festgelegt 2026-12-12 (#89, #92), vom Product Owner bestaetigt 2026-12-12, Dashboard-Anzeige durch O-50 ersetzt: Steuerung anlegen, bearbeiten und Geraetetest nur fuer `irrigation-admins`; `irrigation-users` sehen die Zuordnung nicht im Dashboard, der Viewer antwortet ihnen auf die neuen Routen mit `403`. |
| O-50 | Kompakte Zonenuebersicht | Festgelegt und vom Product Owner bestaetigt 2026-12-13 (K1–K8): Viewer-seitiger Filter ohne Backend-Vertragsaenderung fuer Dashboard und Wall-Panel: `loxone` mit nicht leerem `loxone_output` oder `tasmota` mit nicht leerem `tasmota_topic` (Leerraum allein ist leer). Alle anderen Zonen werden ausgeblendet, ausser sie laufen oder ihr Ventilzustand ist unsicher. Nur Admins sehen die Anzahl ausgeblendeter Zonen und einen Link zur Zonenverwaltung; sind alle Zonen ausgeblendet, erscheint ein eigener Leertext. Die Ventilzuordnung steht ausschliesslich in der Zonenverwaltung, nicht im Dashboard oder Tooltip. Die kompakte Kachel behaelt Textstatus, Unsicherheitswarnung und Bedienung; bei deaktivierter Bodenfeuchte entfaellt deren Wert ohne Luecke. Zonenverwaltung sowie Sequenz- und Zeitplaneditor bleiben ungefiltert. |
| O-51 | Setup-Reiter Zonen | Festgelegt und vom Product Owner bestaetigt 2026-12-13 (Z1–Z7): Die vollstaendige Zonenverwaltung liegt unter „Zonen“ / „Zones“; Reihenfolge: Anlage, Zonen, Wetter, Sensoren, Bewaesserung, Daten & Wartung. Feuchteeinstellungen bleiben unter Sensoren; Wintersperre, saisonale Faktoren und Daily-Check unter Bewaesserung. Die Auswahl wird im URL-Fragment gespeichert (`#system`, `#zones`, `#weather`, `#sensors`, `#irrigation`, `#maintenance`); ohne oder bei unbekanntem Fragment wird Anlage angezeigt. Dashboard-Admins gelangen ueber `#zones` zur Verwaltung. Zonen ohne Ventil nach O-50 erhalten dort einen dezenten Statushinweis. Die Sperre nach O-47 wird bei sichtbarer Seite und sichtbarem Reiter Zonen oder offenem Steuerungsdialog alle 10 Sekunden aktualisiert. |
| O-52 | Dashboard mit Daten ausliefern | Festgelegt und vom Product Owner bestaetigt 2026-12-24 (#110, #111): Der Viewer liest beim Seitenaufruf Zonen, Wintersperre, Wetter, Regelstatus und Regenkonfiguration parallel vom Backend und liefert das Dashboard fertig aus. Er wartet hoechstens 1 Sekunde; was dann fehlt, erscheint als „Wird geladen“ und wird nachgeladen. Ein laufender Wetterabruf wird weder abgebrochen noch doppelt gestellt, weil das Backend einen Abbruch als Ausfall des Wetterdienstes wertet. Es gibt keinen Zwischenspeicher im Viewer. Aktualisierungen (Zyklen nach O-33) holt der Browser als HTML ueber `GET BASE_PATH/fragments/dashboard/zones` und `.../weather` (beide Rollen, Fehler als JSON wie O-23) und tauscht nur geaenderte Teile aus; Fokus und aufgeklappte Prognosen bleiben. Scheitern die Zonen, bleibt der letzte Stand mit Fehlermeldung stehen. Dashboard und Statusleiste verwenden eine gemeinsame WebSocket-Verbindung. Die Wintersperre ist ein feststehender Hinweis in der Zonenuebersicht und wird mit den Zonen gelesen; den MQTT-Status fragt nur noch die Services-Seite ab (aendert O-33). Uhrzeiten stehen in der Zeitzone des Viewers (`TZ`), die der des Backends entspricht. Die 24-h-Regenvorhersage (6.1) wird ebenso ausgeliefert (`.../fragments/dashboard/rain`), weiterhin ohne periodischen Abruf. |
| O-53 | Uebrige Seiten mit Anfangsdaten | Festgelegt und vom Product Owner bestaetigt 2026-12-24 (#110, #113): Sequenzen, Zeitplaene, Services und Einstellungen liefern die Backend-Antworten, die ihr Skript zuerst liest, als JSON-Block in der Seite mit. Der Viewer liest sie parallel und wartet hoechstens 1 Sekunde; was fehlt, fragt das Skript wie bisher selbst ab und zeigt dabei Ladezustand oder Fehler. Jede Antwort wird genau einmal verwendet, danach gilt wieder der Abruf ueber `/api`. Es werden nur Pfade mitgeliefert, die der Rolle der Seite auch ueber `/api` offenstehen. Logs und Hilfe zeigen keinen Zwischenzustand und bleiben unveraendert. |
| O-54 | Sollwert fuer Tasmota `PulseTime` | Festgelegt und vom Product Owner bestaetigt 2026-12-25 (#114, #119): Globale Option mit Standard 15 Minuten (A5). Eingabefeld in den Einstellungen im Reiter „Anlage“ mit eigener Speichern-Schaltflaeche, ganze Minuten von 1 bis 1080. Der Viewer zeigt keine Geraetewerte; Abweichungen stehen im Log. |
| O-55 | Laufhistorie im Viewer | Festgelegt und vom Product Owner bestaetigt 2026-12-25 (#118, E1 bis E3): Eigene Seite „Verlauf“ / „History“ unter `BASE_PATH/runs` in der Gruppe Uebersicht fuer beide Rollen (6.5); das Dashboard bleibt unveraendert. Auswertungen wie Minuten je Zone und Woche sind ein spaeteres Issue. Gezeigt werden nur vorhandene Laeufe: Zeitplaene und Feuchte-Automatik, die wegen Wetter oder Wintersperre nicht starten, legen keinen Lauf an und stehen weiter nur im Log; darauf weist die Seite hin. Die Seite kommt wie das Dashboard fertig vom Server (O-52, hoechstens 1 Sekunde Wartezeit) und holt Aenderungen ueber `GET BASE_PATH/fragments/runs`. Sie zeigt zuerst 50 Laeufe, weitere auf Knopfdruck. |
| O-56 | Pause der Automatik | D1 bis D5 vom Product Owner angenommen 2026-12-25 (#117): Manuelle Starts bleiben erlaubt, laufende Bewaesserung laeuft zu Ende, beide Rollen duerfen pausieren, genau ein Zeitraum, kein Setzen per MQTT. Hoechstdauer 10 Tage und Beenden ohne Rueckfrage vom Product Owner festgelegt 2026-12-25. Darstellung: Schaltflaeche „Automatik pausieren“ in der Zonenuebersicht mit Dialog (24, 48, 72 Stunden oder freier Zeitraum), Hinweis mit „Pause beenden“ ueber den Zonen; im Wall-Panel nur Anzeige ueber den naechsten Zeitplaenen. |
| O-57 | Benachrichtigungen einstellen | Festgelegt und vom Product Owner bestaetigt 2026-12-25 (#116, #125): Kachel im Reiter „Anlage“ mit vier Auswahlfeldern, eigener Speichern-Schaltflaeche und „Testnachricht senden“, nur fuer `irrigation-admins`. Die Kachel sagt, ob Apprise eingerichtet ist, zeigt aber weder Adresse noch Empfaenger. |
| O-58 | Wetterfaktor aus Verdunstung und Regen | Fachregeln vom Product Owner angenommen 2026-12-25 (#115): Der Wetterfaktor ersetzt den Saisonfaktor, Monate mit 0 % bleiben gesperrt, Standard aus, Obergrenze 150 % einstellbar, Zeitraum 3 Tage (1 bis 7), Rueckfall auf den Saisonfaktor mit sichtbarem Hinweis, kein Pflanzenfaktor. Vorschlag fuer die Darstellung: Einstellungen im Reiter „Bewaesserung“ unter den saisonalen Faktoren, aktueller Faktor im Dashboard bei den Wetterregeln und nur bei eingeschaltetem Wetterfaktor, Faktor je Lauf im Verlauf; nicht im Wall-Panel. |
### 11.8 Docker-Auslieferung fuer AMD64 und ARM64

Fuer die neue GUI wird ein veroeffentlichtes Docker-Image fuer
`linux/amd64` und `linux/arm64` bereitgestellt. Ein gemeinsamer Versionstag
verweist ueber ein Multi-Architecture-Manifest auf beide Plattformvarianten;
Benutzer muessen keine getrennten Architektur-Tags auswaehlen.

Beide Varianten enthalten denselben Funktionsumfang einschliesslich
Keycloak-Anmeldung und Wall-Panel. Saemtliche Laufzeitabhaengigkeiten muessen
zur Zielarchitektur passen. Ein erfolgreicher Cross-Build allein belegt noch
keinen funktionsfaehigen Container; Start und grundlegende HTTP-/OIDC-
Erreichbarkeit sind auf beiden Plattformen nachzuweisen, gegebenenfalls
emuliert. Konfiguration erfolgt zur Laufzeit; keine Keycloak-Secrets oder
umgebungsspezifischen Zugangsdaten ins Image einbauen.

Die Go-GUI wird als **eigenes Image** ausgeliefert, getrennt vom
Go-Backend-Image `ghcr.io/noschvie/smart-irrigation-service`. Gruende: OIDC
und Rollenpruefung liegen ausschliesslich in der GUI, das Backend bleibt ohne
Anmeldelogik, und die GUI wird zur einzigen extern veroeffentlichten
Zugriffsschicht. Beide Images entstehen aus diesem Repository im selben
Release-Workflow und tragen dieselbe Datumsversion (Git-Tag
`vYYYY.MM.DD[.N]`, Image-Tag ohne `v`); Viewer und Backend mit gleichem Tag
gehoeren zusammen (O-14). Der direkte Backend-REST-Zugang im LAN ist
die nachfolgend beschriebene Ausnahme in Stufe 1.

Betriebsmodell:

- Der GUI-Container ist der einzige aus dem Internet bzw. ueber den
  Reverse-Proxy veroeffentlichte Einstieg.
  Er liefert GUI und Wall-Panel aus und leitet `/api/*` sowie den WebSocket
  same-origin an das Backend weiter. Der Browser benoetigt dadurch weder den
  separaten WS-Port noch eine eigene `ws:`/`wss:`-Portauswahl.
- Der Backend-WS-Port wird nicht mehr auf dem Host veroeffentlicht; die GUI
  erreicht ihn ueber das interne Container-Netz.
- Der Backend-REST-Port bleibt nach Stufe 1 aus O-10 vorerst im LAN
  erreichbar (bisher Host-Port 8030), siehe unten.
- Die Backend-Adresse ist Laufzeitkonfiguration des GUI-Containers.
- Beide Images werden fuer `linux/amd64` und `linux/arm64` veroeffentlicht.
  Release-Hinweise der GUI nennen die kompatible Backend-Version; ein
  Beispiel-Compose mit beiden Diensten wird mitgeliefert.
- Image-Name: `ghcr.io/noschvie/smart-irrigation-viewer`.
- Das Go-Backend liefert seit O-13 keine alte Web-GUI, kein altes Wall-Panel
  und keine Swagger-/OpenAPI-Endpunkte mehr aus. Die Viewer-Gesamtabnahme
  und die Service-Account-Migration sind davon unabhaengig.

Direkte REST-Aufrufe (README-Beispiele mit Port 8030, Automationen) werden
in zwei Stufen behandelt:

1. **Erste Umsetzung:** Der Backend-REST-Port bleibt ohne Anmeldung im LAN
   zugaenglich. Er darf weder per Portweiterleitung noch ueber den
   Reverse-Proxy aus dem Internet erreichbar sein. Das ist eine bewusst
   akzeptierte Ausnahme vom Zugriffsschutz nach 11.9. Wer im LAN Zugang
   hat, kann damit die Keycloak-Anmeldung und die Rollen nach 11.10
   umgehen. Das gilt auch fuer die vom Backend weiterhin ausgelieferte alte
   GUI. Betriebsdokumentation und Beispiel-Compose weisen darauf hin.
2. **Spaeter:** Maschinenzugriffe laufen ueber Keycloak-Service-Accounts
   (Client-Credentials-Flow) durch die GUI-Zugriffsschicht. Sie erhalten
   getrennte Lese- und Schreibrechte nach 11.10. Danach wird der
   Backend-REST-Port nicht mehr auf dem Host veroeffentlicht. Die
   Zugriffsschicht ist so zu gestalten, dass die Bearer-Token-Pruefung ohne
   Umbau der Sitzungslogik ergaenzt werden kann.

Der bestehende Release-Workflow baut das Go-Backend-Image fuer beide
Plattformen. Das ist noch kein Auslieferungsnachweis fuer die neue Go-GUI;
der Workflow wird um das Viewer-Image erweitert, das entsprechend geprueft
werden muss (Start beider Plattformvarianten, HTTP-/OIDC-Erreichbarkeit,
Manifest).

### 11.9 SSO/OIDC gegen Keycloak

Die neue GUI verwendet SSO ueber OpenID Connect gegen Keycloak nach dem
Viewer-Vorbild: Authorization-Code-Flow mit vertraulichem Client und
serverseitiger Sitzung. Issuer, Client-ID, Client-Secret und externe
Callback-URL sind Laufzeitkonfiguration, keine fest eingebauten Realm- oder
Viewer-Clientwerte. Unvollstaendige oder ungueltige OIDC-Konfiguration darf
nicht stillschweigend einen ungeschuetzten Betrieb aktivieren.

Login-Callbacks muessen zur begonnenen Anmeldung gehoeren; `state`, `nonce`
und Tokenvalidierung sind zu pruefen. Sitzungs-Cookies sind `HttpOnly`,
fuer HTTPS `Secure` und mit geeigneter SameSite-Einstellung zu setzen.
Schreibende Aktionen einschliesslich Abmeldung benoetigen CSRF-Schutz.
Tokens, Client-Secrets und Sessionkennungen gehoeren weder in `localStorage`
oder `sessionStorage` noch in Anwendungslogs.

**Sitzungsdauer:** Eine GUI-Sitzung gilt hoechstens 48 Stunden ab der
Anmeldung, unabhaengig von der Aktivitaet. Das gilt auch fuer das Wall-Panel.
Kurzlebige Zugriffstoken werden innerhalb dieser Zeit serverseitig per
Refresh-Token erneuert. Schlaegt die Erneuerung fehl, endet die Sitzung
vorzeitig, etwa weil der Benutzer deaktiviert oder die Keycloak-Sitzung
beendet wurde. Die Keycloak-Sitzungseinstellungen des Realms bzw. Clients
(SSO Session Idle/Max) muessen mindestens 48 Stunden zulassen, sonst endet
die Sitzung frueher. Mit Ablauf oder Abmeldung schliesst die GUI auch offene
WebSocket-Verbindungen dieser Sitzung.

**Abmeldung:** Abmelden beendet die lokale Sitzung und wie beim Viewer die
Keycloak-Sitzung (RP-initiated Logout). Danach leitet Keycloak auf die
Startseite unter `BASE_PATH` zurueck.

**HTTPS und Anmelde-Ruecksprung** (nach dem Viewer-Vorbild,
`docs/deployment.md` und `viewer/internal/config/config.go`):

- TLS terminiert ein vorgeschalteter Reverse-Proxy, z. B. Nginx Proxy
  Manager mit *Force SSL*. Der GUI-Container spricht intern HTTP.
- Der Betrieb ist im Root oder unter einem Unterpfad moeglich: `BASE_PATH`,
  z. B. `/irrigation`, normalisiert ohne abschliessenden Schraegstrich. Der
  Proxy reicht den Pfad unveraendert durch. Alle Links, Assets, API- und
  WebSocket-Aufrufe liegen unterhalb von `BASE_PATH`.
- Laufzeitvariablen wie beim Viewer, im Betrieb mit dem Praefix `IRRIGATION_`
  (O-15, z. B. `IRRIGATION_OIDC_ISSUER_URL`, `IRRIGATION_BASE_PATH`):
  - `OIDC_ISSUER_URL`: Realm-URL aus Browsersicht;
  - optional `OIDC_INTERNAL_URL`: derselbe Realm aus dem Container erreichbar;
  - `OIDC_CLIENT_ID` und `OIDC_CLIENT_SECRET`: vertraulicher Client;
  - `OIDC_CALLBACK_URL`;
  - `OIDC_COOKIE_SECURE`: Standard `true`.
- `OIDC_CALLBACK_URL` muss eine http(s)-URL ohne Query und Fragment sein und
  auf `BASE_PATH + /auth/callback` enden. Andernfalls startet die GUI nicht
  und nennt das erwartete Ende im Log.
- Keycloak-Client:
  - *Valid redirect URIs*: `https://<host><BASE_PATH>/auth/callback`;
  - *Valid post logout redirect URIs*: `https://<host><BASE_PATH>/`;
  - *Web origins*: `https://<host>`.
- Das Sitzungs-Cookie ist auf `BASE_PATH` beschraenkt, damit Viewer und
  Irrigation auf demselben Host getrennte Sitzungen haben.
- Der Proxy muss WebSocket-Upgrades durchreichen (`Upgrade`- und
  `Connection`-Header, langes Lese-Timeout).
- `/healthz` antwortet ohne Anmeldung im Root und unter `BASE_PATH`, ohne
  fachliche Daten.
- Abweichung vom Viewer: Ohne `OIDC_ISSUER_URL` startet die GUI nicht. Ein
  Betrieb ohne Anmeldung ist nicht vorgesehen.

Auch REST-Zugriffe und der WebSocket-Verbindungsaufbau sind durch die
Zugriffsschicht zu schuetzen. Direkte Backend-Ports duerfen keine
Umgehungsmoeglichkeit darstellen; einzige befristete Ausnahme ist der nach
11.8, Stufe 1, im LAN zugaengliche Backend-REST-Port. Das bestehende Backend muss dafuer nicht
selbst OIDC implementieren; Weiterleitung und Netzfreigaben sind passend zu
gestalten. Bereits offene WebSocket-Verbindungen enden mit der Sitzung (siehe
Sitzungsdauer).

Das Wall-Panel verwendet dieselbe normale Keycloak-Anmeldung. Eine
abgelaufene Sitzung wird erkennbar und verlangt erneute Anmeldung; es gibt
keinen automatischen Wechsel auf anonymen Datenzugriff.
Die Berechtigungen regelt 11.10; die ausschliesslich lesende Viewer-Rolle
`syslog-viewer` wird nicht als Steuerungsberechtigung uebernommen.

### 11.10 Rollen und Berechtigungen

Es gibt zwei Keycloak-Rollen: `irrigation-users` und `irrigation-admins`.
Sie werden analog zum Viewer als Client-Rollen des Irrigation-Clients
ausgewertet; die Client-ID ist Laufzeitkonfiguration. `irrigation-admins`
umfasst alle Rechte von `irrigation-users`. Angemeldete Benutzer ohne eine
der beiden Rollen erhalten keinen Datenzugriff, sondern eine
Hinweisseite in der gewaehlten Sprache mit Abmeldemoeglichkeit. Rollenaenderungen wirken spaetestens
mit der naechsten Anmeldung bzw. Sitzungserneuerung.

Grundsatz der festgelegten Zuordnung:
`irrigation-users` bedienen, `irrigation-admins` konfigurieren.

| Bereich bzw. Aufruf nach 7.2 | `irrigation-users` | `irrigation-admins` |
|---|---|---|
| Dashboard, Zonen-, Sequenz- und Zeitplananzeige, Wetter, Regenvorhersage, Verlauf, Hilfe, Wall-Panel, WebSocket-Updates | ja | ja |
| Zone starten/stoppen, Sequenz starten, globaler Stopp, Automatik pausieren, `POST /api/weather/refresh` | ja | ja |
| Sequenzen und Zeitplaene anlegen, aendern, loeschen, aktivieren/deaktivieren | nein | ja |
| Setup: Verbindungs-/Wettertest, Zonenverwaltung, Wintersperre, Saisonfaktoren, Wetterfaktor, Daily-Check, `GET`/`POST /api/settings/config` | nein | ja |
| `PUT /api/zones/{id}/control`, `POST /api/tasmota/test` | nein | ja |
| MQTT-Status und Feuchtigkeitsparameter, Export | nein | ja |
| Systemlogs, Swagger-UI/OpenAPI | nein | ja |

Durchsetzung:

- Die Pruefung erfolgt serverseitig in der GUI-Zugriffsschicht pro Methode
  und Pfad. Ausgeblendete Schaltflaechen allein sind kein Schutz.
- Es gilt eine Positivliste: Backend-Endpunkte, die nicht im GUI-Core nach
  7.2 stehen, werden nicht weitergeleitet.
- Verweigerte Aufrufe liefern `403` und eine Fehlermeldung in der gewaehlten Sprache; es
  erfolgt keine Weiterleitung an das Backend.
- Navigation und Bedienelemente zeigen `irrigation-users` keine
  Admin-Funktionen an oder kennzeichnen sie eindeutig als nicht verfuegbar.
- Lesende Statusanzeigen, die das Dashboard benoetigt, bleiben fuer
  `irrigation-users` sichtbar, etwa Wintersperre oder MQTT-Status.

**Service-Accounts (Stufe 2 nach 11.8):** Fuer Maschinenzugriffe gibt es zwei
getrennte Client-Rollen. Sie werden unabhaengig voneinander vergeben; ein
Service-Account, der lesen und schreiben soll, erhaelt beide.

| Rolle | Erlaubt |
|---|---|
| `irrigation-api-read` | `GET`-Aufrufe der Positivliste nach 7.2 |
| `irrigation-api-write` | `POST`-, `PUT`- und `DELETE`-Aufrufe der Positivliste nach 7.2; ohne Leserecht |

- Service-Accounts authentisieren sich per Bearer-Token
  (`Authorization: Bearer …`); es gibt keine Cookies, daher entfaellt CSRF.
- Signatur, Aussteller, Ablauf und Zielgruppe werden geprueft. Das Token
  muss den Irrigation-Client als Zielgruppe enthalten, z. B. ueber einen
  Audience-Mapper.
- Die interaktiven Rollen `irrigation-users` und `irrigation-admins` gelten
  fuer Bearer-Zugriffe nicht. Die API-Rollen eroeffnen umgekehrt keine
  GUI-Sitzung.
- Der WebSocket gehoert nicht zum Service-Account-Umfang.
- Weitere Backend-Endpunkte ausserhalb von 7.2 werden nur nach bewusster
  Aufnahme in die Positivliste freigegeben.
- Die Rollennamen sind festgelegt, die Benennung des Service-Account-Clients
  ist Betriebssache.

## 12. Abnahmegrundlage fuer die spaetere Implementierung

Die folgende Matrix prueft Funktions- und Vertragsparitaet sowie die
uebernommenen Gestaltungsvorgaben, nicht Pixelparitaet. Empfehlungsfaelle gelten
erst nach bewusster Uebernahme gemaess Abschnitt 10. V01 bis V09 beziehen sich
auf die regulaere neue GUI; die separate Swagger-UI ist davon ausgenommen und
das Wall-Panel wird nach den gesonderten Kriterien W01 bis W03 beurteilt.

| ID | Pruefung | Erwartetes Ergebnis |
|---|---|---|
| A01 | Leere und nicht lueckenlose Zonen-/Sequenz-/Zeitplanlisten | Kein festes 12-Zonenlimit; korrekte Leerzustaende und IDs |
| A02 | Inaktive Zone starten | Genau ein POST mit `{}`; Backend-Standarddauer, keine GUI-Skalierung |
| A03 | Aktive Zone stoppen | POST zum Einzelstopp; Status nachgeladen/aktualisiert |
| A04 | Wintersperre beim Einzelstart | HTTP 423 als Sperrfehler, keine Erfolgsmeldung |
| A05 | Wetterausfall bei manuellem Einzelstart | Keine frontendseitige Wetterblockade |
| A06 | Globaler Stopp bestaetigt/abgebrochen | Nur bestaetigt Operations-Endpunkt; beide Zaehler auswerten |
| A07 | Sequenz erstellen/bearbeiten/loeschen | Array-Payload, Pflichtname, mindestens eine Zone, Liste nach Erfolg neu |
| A08 | Sequenz starten | Bestaetigung mit Basisdauer; Annahme nicht als Abschluss dargestellt |
| A09 | Zeitplan erstellen und aktivieren/deaktivieren | `days` als JSON-String; Aktivflag numerisch, Toggle partiell |
| A10 | Wetterprovider testen und Gesamtkonfiguration speichern | Aktuelle Formwerte getestet; bei Testfehler kein Konfigurations-POST |
| A11 | Vorhandener OpenWeatherMap-Key, leere neue Eingabe | `apiKeyConfigured` beachten; gespeicherten Key nicht auslesen/Loeschung behaupten |
| A12 | Zonenname und Standarddauer bearbeiten | Unterschiedliche Speicheraktionen und Payloads |
| A13 | Zone hinzufuegen/loeschen | Backend-ID uebernehmen; Loeschen nur nach Bestaetigung |
| A14 | Wintersperre umschalten | Boolean-Payload; nicht mit globalem Stopp gleichsetzen |
| A15 | Saisonwerte speichern | Exakt 12 Zahlen 0 bis 1, Januar zuerst; keine Startpayload-Skalierung |
| A16 | Daily-Check beider Modi | Modus/Pruefzeit gespeichert; aktive Sequenzpruefung benoetigt Auswahl |
| A17 | MQTT-Basis-Topic und Zonenparameter | Nur vorhandene Konfigurationsfelder; Einzelupdates fuer Sensorparameter |
| A18 | Export | Serverpfad und tatsaechlicher Umfang; kein impliziter Download/Restore |
| A19 | Regenwerte am Schwellwert bzw. Temperatur am Minimum | Regenvergleich `>=`; Temperaturvergleich `<`, unterschiedliche Einheiten |
| A20 | Open-Meteo/OpenWeatherMap und fehlende optionale Felder | Verfuegbare Daten anzeigen, unmoegliche Detailansicht als Fehler/fehlend |
| A21 | Logs laden, suchen, clear und auto-refresh | Textliste, lokale Suche/Leerung; kein Backend-Loeschen |
| A22 | WebSocket-Zonen-/Feuchtigkeitsereignisse | IDs zuordnen; optionale Zusatzfelder nicht voraussetzen |
| A23 | WebSocket-Abbruch | Dashboard-Reconnect ca. 5s; REST-Polling bleibt aktiv |
| A24 | Wall-Panel | Nur lesende Aufrufe, Uhr/KW, Prognose und Bewaesserungsstatus |
| A25 | API-/Netzwerkfehler und Timeout einer Schreibaktion | Kein blindes Retry; keine zugesicherte Ausfuehrung ohne Erfolgsvertrag |
| A26 | Viewer-Neugestaltung | Alle Core-Funktionen erreichbar, API unveraendert, kein Irrigation-Scheduler in Go |
| V01 | Shell und Navigation auf allen Referenzgroessen | Alle Core-Bereiche erreichbar, aktuelle Seite markiert, keine Sidebar; bei mindestens `45rem` Navigation einzeilig |
| V02 | Ansichten von 320 bis 1920 CSS-px Breite | Insbesondere 320, 375, 719, 720, 820, 1180, 1199, 1200, 1366 und 1920 pruefen: kein horizontaler Seitenscroll oder abgeschnittene Aktion; geeignete Inhaltscontainer duerfen separat scrollen |
| V03 | Touch-Bedienung unter `75rem` | Bei 16 CSS-px Grundschrift insbesondere 320, 375, 719, 720, 820, 1180 und 1199 CSS-px pruefen: Trefflaechen mindestens 44 x 44 CSS-px, ohne benachbarte Aktionen zu ueberdecken |
| V04 | Tastatur und Dialoge | Sprunglink zuerst erreichbar; sichtbarer Fokus, keine verdeckten Ziele; Dialogabschluss gibt Fokus zurueck, Abbrechen loest keinen Schreibaufruf aus |
| V05 | Hell, Dunkel und Auto | Auswahl sofort wirksam und bei verfuegbarem Storage nach Navigation/Neuladen erhalten; Auto folgt dem System, kein sichtbares Aufblitzen des falschen Themes |
| V06 | Kontrast in beiden Themes | Text mindestens 4.5:1 bzw. grosser Text 3:1; Bedienelementgrenzen, allein visuell vermittelte Zustaende und Fokus mindestens 3:1; deaktivierte Elemente ausgenommen |
| V07 | Status, Laden und Fehler | REST-, WS-, Wetter- und MQTT-Aussagen nicht vermischen; unbekannte/veraltete Daten und Backend-Fehler sind erkennbar, keine falsche Erfolgsmeldung |
| V08 | Responsive Fachaktionen | Zonenstart/-stopp, globaler Stopp, Editoren und bestaetigungspflichtige Aktionen sind erreichbar und behalten die Vertraege aus A02 bis A18 |
| V09 | Logdarstellung im Viewer-Stil | Vollstaendige Textzeilen erreichbar und escaped; Suche, Clear und Auto-Refresh behalten die lokalen bzw. zeitlichen Grenzen aus 6.2 |
| D01 | Veroeffentlichtes Docker-Image | Gemeinsamer Versionstag mit Manifest fuer `linux/amd64` und `linux/arm64`; Container startet auf beiden Plattformen und die GUI ist erreichbar |
| D02 | Laufzeitkonfiguration beider Plattformen | Keycloak-Konfiguration ohne Image-Neubau moeglich; keine eingebauten Secrets; gleicher Funktionsumfang |
| D03 | Getrennte Images und Backend-Zugang | GUI- und Backend-Image jeweils fuer `linux/amd64` und `linux/arm64`. Im Beispiel-Compose ist der Backend-WS-Port nicht veroeffentlicht; REST und WebSocket der GUI laufen same-origin ueber die GUI. Der Backend-REST-Port ist in Stufe 1 nur fuer das LAN vorgesehen und ausdruecklich als ungeschuetzt dokumentiert |
| S01 | Keycloak-Anmeldung und Fehlerfall | Gueltige Anmeldung erzeugt serverseitige Sitzung; ungueltiger Callback oder OIDC-Konfiguration eroeffnet keinen anonymen Zugang |
| S02 | Zugriffsschutz fuer GUI, REST und WebSocket | Unangemeldete Zugriffe ueber die GUI und direkte Backend-Umgehung sind ausgeschlossen, ausser dem in 11.8, Stufe 1, akzeptierten Backend-REST-Port im LAN; Abmeldung, CSRF und Sitzungsablauf entsprechen dem festgelegten Sitzungsmodell |
| S03 | Frontendsprachen Deutsch und Englisch | Navigation, Formulare, Status- und Fehlerrueckmeldungen, Hinweisseiten sowie Wall-Panel vollstaendig in beiden Sprachen; ohne Wahl gilt `Accept-Language`, sonst Deutsch; die Wahl im Benutzermenue bleibt nach Navigation/Neuladen erhalten; keine Oberflaechentexte ausserhalb der Sprachdateien |
| S04 | Rollen `irrigation-users` und `irrigation-admins` | Matrix aus 11.10 serverseitig durchgesetzt; Admin-Aufrufe als `irrigation-users` liefern `403` ohne Backend-Aufruf; ohne Rolle kein Datenzugriff; nicht freigegebene Backend-Endpunkte werden nicht weitergeleitet |
| S05 | Sitzungsdauer 48 h | Sitzung endet spaetestens 48 h nach Anmeldung, auch am Wall-Panel; fehlgeschlagene Token-Erneuerung beendet sie vorzeitig; offene WebSocket-Verbindungen werden geschlossen; Abmeldung beendet auch die Keycloak-Sitzung |
| S06 | HTTPS und Anmelde-Ruecksprung | Hinter TLS-Proxy im Root und unter `BASE_PATH` lauffaehig. Falsche `OIDC_CALLBACK_URL` oder fehlender Issuer verhindern den Start. Alle Aufrufe einschliesslich WebSocket bleiben unter `BASE_PATH`; das Cookie ist auf `BASE_PATH` beschraenkt; `/healthz` antwortet ohne Anmeldung |
| S07 | Service-Accounts (Stufe 2) | `irrigation-api-read` nur `GET`, `irrigation-api-write` nur schreibende Aufrufe der Positivliste; Token ohne passende Rolle oder Zielgruppe ergibt `401`/`403`; Bearer-Token eroeffnen keine GUI-Sitzung |
| W01 | Erscheinungsbild des Wall-Panels | Bisherige Gestaltung und Informationshierarchie weitgehend erhalten; keine erzwungene Viewer-App-Shell, weiterhin ausschliesslich lesende Fachaufrufe |
| W02 | Wall-Panel auf dem iPad | Safari bei 820 x 1180 und 1180 x 820 CSS-px einschliesslich Orientierungswechsel: keine Ueberlagerungen, kein horizontaler Seitenscroll, lesbare Inhalte und mindestens 44 x 44 CSS-px fuer interaktive Ziele |
| W03 | Wall-Panel nach Ruhezustand und Sitzungsablauf | Aktualisierung und Verbindung kehren ohne doppelte Timer zurueck; normale Keycloak-Anmeldung erforderlich, nach Sitzungsablauf kein anonymer Datenzugriff |
| R01 | 0% Feuchtigkeit/Schwellwert | Bei uebernommener Empfehlung als gueltige Null dargestellt |
| R02 | Wochenlauf heute bereits vergangen | Bei uebernommener Empfehlung naechster Termin an Tag +7 |
| R03 | Deaktivierten Zeitplan/abweichende Sequenzreihenfolge bearbeiten | Bei uebernommener Empfehlung Aktivstatus bzw. Reihenfolge erhalten |
| R04 | Live-Update, Reconnect, danach REST-Render | Bei uebernommener Empfehlung keine Rueckkehr zu veraltetem lokalen Status |

## 13. Quellen und Nachverfolgbarkeit

Die Bestands- und Backend-Vertraege wurden statisch aus GUI-Code und
implementierten Backend-Routen abgeleitet; sie sind kein Protokoll eines
Live-Tests mit Ventilen oder Wetterprovidern. Die Gestaltungsvorgaben beziehen
sich auf die festgehaltenen externen Viewer- und TasmoFleet-Staende.
Die historischen GUI-Quellpfade beziehen sich auf den oben genannten
Smart-Irrigation-Stand und sind in der Repository-Historie zu finden;
Zeilen beziehen sich auf diesen Stand.

| Thema | Primaere Quellen |
|---|---|
| Viewer-Gestaltung und responsive Regeln | [Viewer v0.6](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/requirements/responsive-web-gui-v0.6.md), insbesondere Abschnitte 3 bis 5 und Entscheidungen D-7 bis D-18 |
| Viewer-Basis, Tokens und Kontrast | [Viewer-Design v0.2](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/design/viewer-design-v0.2.md), [Viewer-CSS](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/viewer/internal/web/static/app.css), [Kontrastbericht](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/requirements/responsive-web-gui-v0.6-contrast-report.md) |
| TasmoFleet-Referenz und Lizenzen | [Designsystem am Referenzcommit](https://github.com/hellwand/tasmofleet/blob/7431709b5f6ed5a50d322b8dbaf16072b4e7607e/docs/spec/design-system.md), [Viewer-Lizenz](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/LICENSE), [Geist-OFL](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/viewer/internal/web/static/geist-OFL.txt), `README.md:307-322` |
| Festgelegte Auslieferung, Sprache und Wall-Panel | Produktentscheidungen vom 2026-12-07: Docker fuer AMD64/ARM64, Keycloak/OIDC, Deutsch mit Englisch als spaeterer Option, weitgehend bisheriges Wall-Panel mit iPad-Optimierung und normaler Keycloak-Anmeldung; Rollen `irrigation-users`/`irrigation-admins` und eigenes GUI-Image; Backend-REST zunaechst im LAN, spaeter Keycloak-Service-Accounts mit getrennten Lese-/Schreibrollen; Sitzungsdauer 48 h; HTTPS/Callback wie Viewer ([Viewer-Deployment](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/deployment.md), [Viewer-Konfiguration](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/viewer/internal/config/config.go)) |
| Viewer-Entscheidungen vom 2026-12-09 | O-01 bis O-03, O-06, O-08 (Deutsch und Englisch statt nur Deutsch), O-09 und O-11 bis O-14 in 11.7; Benutzermenue nach [Viewer v0.6](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/requirements/responsive-web-gui-v0.6.md) S-4, A-5 und T-4 |
| Dashboard/REST/WebSocket | `webfrontend/html/index.html:522-965` |
| Setup und Speichergrenzen | `webfrontend/html/setup.html:540-1085` |
| Sequenzen und Editor | `webfrontend/html/sequences.html:434-714` |
| Zeitplaene, `days`, naechster Termin | `webfrontend/html/schedules.html:449-690` |
| MQTT-GUI und Sensorparameter | `webfrontend/html/mqtt-config.html:143-310` |
| Logs und lokale Clear-/Suchfunktion | `webfrontend/html/logs.html:255-347` |
| Regenanalyse und Diagrammdaten | `webfrontend/html/rain-forecast.html:420-770` |
| Wall-Panel | `webfrontend/wall-panel/index.html:117-484` |
| Hilfe und Swagger-Verweis | `webfrontend/html/help.html:23-425`, `webfrontend/docs/swagger-ui.html:270-343` |
| Static-Routing, Loxone-Test, WS-Port | `src/server.js:71-132` |
| Zonen-CRUD und Einzelstart/-stopp | `src/routes/zones.js:36-193` |
| Sequenz-CRUD und asynchroner Start | `src/routes/sequences.js:16-155` |
| Zeitplan-CRUD und Basisdauer | `src/routes/schedules.js:17-143` |
| Globaler Stopp | `src/routes/operations.js:20-58` |
| Settings, Geheimnisse, Winter/Daily-Check | `src/routes/settings.js:23-159` |
| Wetter-Responseformen | `src/routes/weather.js:10-170` |
| MQTT-Vertrag | `src/routes/mqtt.js:21-61` |
| Exportumfang | `src/routes/backup.js:16-78` |
| Log-Tail und Faktoren | `src/routes/logs.js:8-47`, `src/routes/seasonal-factors.js:91-130` |
| Wettercache/-status/-restriktionen/Providermodelle | `src/services/weather.js:204-265`, `src/services/weather.js:380-542`, `src/services/weather.js:547-671` |
| Saisonale Unterschiede | `src/services/seasonal-adjustment.js:44-55`, `src/services/seasonal-adjustment.js:107-147` |
| Sequenzablauf und Backend-Timer | `src/services/sequences.js:12-130`, `src/services/zone-runner.js:12-73` |
| Auto-Watering und Daily-Check | `src/services/scheduler.js:106-197`, `src/services/daily-check.js:161-238` |
| WS-Server und Ereignisvarianten | `src/services/websocket-manager.js:10-41`, `src/services/zone-control.js:334-367`, `src/services/mqtt-message-handler.js:121-130`, `src/services/mqtt-message-handler.js:197-237` |
| ID-Vergabe, Sortierung, Winterpersistenz | `src/database/queries.js:57-59`, `src/database/queries.js:131-150`, `src/database/queries.js:269-280`, `src/database/queries.js:440-444` |
| Wetterkonfigurationsmigration | `src/config/loader.js:37-75` |
