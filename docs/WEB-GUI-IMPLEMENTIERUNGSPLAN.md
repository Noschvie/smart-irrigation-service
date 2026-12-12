# Implementierungsplan fuer den Smart-Irrigation-Viewer

## 1. Ziel und Geltungsbereich

Dieser Plan ordnet die Umsetzung der neuen Go-Web-GUI in abgrenzbare Schritte.
Die [Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md) bleibt fuer Funktionen,
Schnittstellen, Gestaltung und Abnahme massgeblich. Dieser Plan fuehrt keine
neuen Backend-Funktionen ein und ersetzt keine dort noch offene Entscheidung.

Das Go-Backend (`cmd/irrigationd`, Image
`ghcr.io/noschvie/smart-irrigation-service`) bleibt fuer Bewaesserung,
Datenbank, Zeitplaene, MQTT und Wetter zustaendig; der Viewer laeuft direkt
dagegen. Das fruehere Node-Backend ist nur noch in der Repository-Historie.
Der neue Viewer (`cmd/viewer`) wird als eigenes Docker-Image
`ghcr.io/noschvie/smart-irrigation-viewer` fuer `linux/amd64` und
`linux/arm64` ausgeliefert, im selben Release-Workflow und mit derselben
Datumsversion wie das Backend. Die GUI ist von Anfang an deutsch und
englisch, Standard ist Deutsch; das eigenstaendige Wall-Panel behaelt sein
Erscheinungsbild weitgehend und wird fuer das iPad optimiert.

```text
Browser -- HTTPS --> Reverse-Proxy --> Smart-Irrigation-Viewer
                                         |-- OIDC --> Keycloak
                                         |-- REST und WebSocket --> Backend

LAN-Automation ------------- Port 8030 --------------------------> Backend-REST
```

In **Stufe 1** bleiben direkte REST-Aufrufe auf Port 8030 ohne Anmeldung im
LAN erreichbar. Das ist eine bewusste Ausnahme: Wer den Port erreicht, kann
Keycloak und GUI-Rollen umgehen. Port 8030 darf nicht aus dem Internet
erreichbar sein. In **Stufe 2** werden die Maschinenzugriffe auf geschuetzte
Service-Accounts umgestellt und der direkte Backend-Port wird geschlossen.
Alte GUI-Links werden manuell angepasst; Weiterleitungen sind nicht vorgesehen.
Die alte GUI wurde gemaess aktualisiertem O-13 bereits entfernt; das Backend
auf Port 8030 bietet keine Oberflaeche und keine Dokumentationsendpunkte mehr.
Die Gesamtabnahme und die Service-Account-Migration bleiben offen.

## 2. Spezifikationen und Gestaltungsreferenzen

| Dokument | Verwendung |
|---|---|
| [Smart-Irrigation Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md) | Verbindliche Irrigation-Funktionen, Backend-Vertraege, Entscheidungen und Abnahmekriterien. |
| [Backend-Issue-Vorschlaege](BACKEND-ISSUES-WEB-GUI.md) | Bekannte Backend-Grenzen und separat zu entscheidende Verbesserungen; keine Voraussetzung fuer eine stillschweigende Backend-Aenderung. |
| [Backend-Implementierungsplan](BACKEND-IMPLEMENTIERUNGSPLAN.md) | Portierung des Backends nach Go; die fruehere Node-Version liegt in der Repository-Historie. |
| [Responsive-Web-GUI-Spezifikation v0.6 des Syslog Viewers](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/requirements/responsive-web-gui-v0.6.md) | Referenz fuer Shell, Navigation, responsive Verhalten, Themes und Barrierefreiheit. Die konkrete Uebernahme und ihre Grenzen stehen in [Irrigation-Spezifikation 11.1](WEB-GUI-SPEZIFIKATION.md#111-referenz-und-geltungsbereich). |
| [Viewer-Design v0.2](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/design/viewer-design-v0.2.md), [Viewer-CSS](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/viewer/internal/web/static/app.css) und [Kontrastbericht](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/requirements/responsive-web-gui-v0.6-contrast-report.md) | Ergaenzende Gestaltungs-, Token- und Kontrastreferenzen; v0.6 hat gegenueber aelteren Vorgaben Vorrang. Kontrastausnahmen gelten nicht pauschal fuer Irrigation. |
| [TasmoFleet-Designsystem](https://github.com/hellwand/tasmofleet/blob/7431709b5f6ed5a50d322b8dbaf16072b4e7607e/docs/spec/design-system.md) | Weitere Referenz fuer semantische Tokens und Gestaltung; Abweichungen zur Viewer-Referenz sind in der Irrigation-Spezifikation benannt. |
| [Viewer-Deployment](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/docs/deployment.md) und [Viewer-OIDC-Konfiguration](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/viewer/internal/config/config.go) | Vorbild fuer HTTPS, Reverse-Proxy, `BASE_PATH`, Keycloak und Callback; Irrigation-spezifische Abweichungen stehen in Abschnitt 11.9 der GUI-Spezifikation. |
| [Viewer-Lizenz](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/LICENSE) und [Geist-OFL](https://github.com/Noschvie/phylax-syslog-service/blob/207202ab266703f77b333c4595616691120c68a7/viewer/internal/web/static/geist-OFL.txt) | Lizenz- und Hinweispflichten vor Wiederverwendung von Code, CSS und Schriften pruefen. |

Die externen Referenzen sind auf die in der GUI-Spezifikation genannten
Commits festgelegt. Syslog-Funktionen, Datenhaltung und Architektur werden
nicht automatisch uebernommen. Bei fachlichen Fragen und Backend-Vertraegen
hat die Irrigation-Spezifikation Vorrang.

## 3. Reihenfolge und Abhaengigkeiten

| Schritt | Ergebnis | Voraussetzung |
|---|---|---|
| 1 | Offene Entscheidungen und Berechtigungsgrenzen klaeren (erledigt 2026-12-09) | GUI-Spezifikation |
| 2 | Separates Go-Grundgeruest und Testumgebung (abgeschlossen 2026-12-09, #48, [VIEWER.md](VIEWER.md)) | 1 |
| 3 | Keycloak-Sitzungen und GUI-Rollen (abgeschlossen 2026-12-09, #50, [VIEWER.md](VIEWER.md#anmeldung-und-sitzungen)) | 2 |
| 4 | Geschuetzte REST- und WebSocket-Anbindung (abgeschlossen 2026-12-09, #51, [VIEWER.md](VIEWER.md#backend-anbindung)) | 2, 3 |
| 5 | Gemeinsames Design und UI-Grundkomponenten (abgeschlossen 2026-12-10, vom Product Owner abgenommen, #53, [VIEWER.md](VIEWER.md#design-und-komponenten)) | 1, 2 |
| 6 | Dashboard und Wetter (abgeschlossen 2026-12-10, vom Product Owner abgenommen, #55, [VIEWER.md](VIEWER.md#dashboard-und-wetter)) | 4, 5 |
| 7 | Planung und Administration (abgeschlossen 2026-12-10, vom Product Owner abgenommen, #57, [VIEWER.md](VIEWER.md#planung-und-administration)) | 4, 5 |
| 8 | Logs, Hilfe und API-Dokumentation (abgeschlossen 2026-12-10, vom Product Owner abgenommen, #58, [VIEWER.md](VIEWER.md#logs-hilfe-und-api-dokumentation)) | 4, 5 |
| 9 | Wall-Panel im neuen Viewer (abgeschlossen 2026-12-10, vom Product Owner abgenommen, #52, [VIEWER.md](VIEWER.md#wall-panel)) | 3, 4 |
| 10 | Images, Compose und Deployment (in Arbeit, #56, [VIEWER.md](VIEWER.md#betrieb)) | 2 bis 4; endgueltiger Release nach 6 bis 9 |
| 11 | Gesamtabnahme und Einfuehrung von Stufe 1 | 1 bis 10 |
| 12 | Service-Accounts und Schliessen von Port 8030 | Stufe 1 und Migration der Maschinenzugriffe |

Designarbeit in Schritt 5 kann nach dem Grundgeruest parallel zur
Authentifizierung und Backend-Anbindung laufen. Die fachlichen Ansichten
koennen nach ihren jeweiligen Grundlagen parallel entstehen. Docker-Builds
koennen frueh vorbereitet werden; eine Freigabe erfolgt erst nach der
Gesamtabnahme.

## 4. Umsetzungsschritte

### 4.1 Entscheidungen und Spezifikationsluecken klaeren

Erledigt am 2026-12-09. Alle Entscheidungen O-01 bis O-14 sind in
[Abschnitt 11.7 der GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen)
festgehalten:

- Navigation mit den Gruppen aus 11.2, Benutzermenue rechts oben mit
  Darstellung, Sprache und Abmelden, mobil zunaechst die scrollbare
  Navigationszeile (O-01); maximale Inhaltsbreite 1640 CSS-px (O-02);
  Akzent `#3569c8`/`#82aaff` (O-03).
- `templ` und HTMX nach Viewer-Vorbild; die Lizenzfrage entfaellt, weil
  Smart Irrigation wie der Viewer unter AGPL-3.0-or-later steht (O-06).
- Mehrsprachigkeit von Anfang an mit Deutsch und Englisch (O-08).
- Alle Empfehlungen aus Abschnitt 10 uebernommen (O-09).
- Dashboard-Werte fuer `irrigation-users`: Der Viewer gibt aus der
  Konfiguration serverseitig nur Regen-Schwellwert und Prognosehorizont
  weiter (O-11).
- Additive Funktionen des Go-Backends (BE-02, BE-09 bis BE-12) gehoeren zur
  ersten Umsetzung (O-12); alte GUI inzwischen entfernt (O-13);
  Viewer-Image im gemeinsamen Release (O-14).

**Fertig, wenn:** Die fuer das Grundgeruest und den jeweiligen UI-Schritt
noetigen Entscheidungen dokumentiert und offene Folgeentscheidungen erkennbar
sind.

**Referenzen:** [Entscheidungen 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen),
[Dashboard 4.4](WEB-GUI-SPEZIFIKATION.md#44-wetteruebersicht),
[Rollen 11.10](WEB-GUI-SPEZIFIKATION.md#1110-rollen-und-berechtigungen).

### 4.2 Go-Viewer und Testgrundlage anlegen

- Eigenes Go-Projekt mit Startpunkt, Konfigurationsvalidierung,
  strukturiertem Fehlerverhalten und eingebundenen GUI-Assets anlegen.
- Routen und Asset-URLs zentral fuer Root und `BASE_PATH` erzeugen;
  `/healthz` im Root und unter dem Unterpfad ohne fachliche Daten anbieten.
- Automatisierte Go-Tests und CI ergaenzen; Backend und dessen bestehende
  Tests bleiben eigenstaendig. Fuer Entwicklung und Tests Backend und
  OIDC-Gegenstelle isoliert simulieren koennen.

**Fertig, wenn:** Das Grundgeruest separat startet, Konfigurationsfehler
meldet und Healthcheck sowie Routen im Root und Unterpfad testbar sind.

**Stand: Abgeschlossen am 2026-12-09.** Das Grundgeruest `cmd/viewer` ist in
[VIEWER.md](VIEWER.md) beschrieben. Die Go-Tests pruefen Konfiguration,
Healthcheck, Routen und Assets im Root und unter `/irrigation`. Der CI-Job
`viewer-image` baut das Image fuer `linux/amd64` und `linux/arm64` und prueft
Konfigurationsfehler, Start, Healthcheck sowie die gesperrte Ansicht ohne
Anmeldung; `viewer-templ` stellt sicher, dass die generierten Templates aktuell
sind. Festlegungen dabei (die ersten drei vom Product Owner
am 2026-12-09 bestaetigt, festgehalten als O-15 bis O-17 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen)):

- O-15: Umgebungsvariablen tragen das Projektpraefix: `IRRIGATION_BASE_PATH`,
  `IRRIGATION_OIDC_*` statt `BASE_PATH`/`OIDC_*` des Syslog Viewers, Port
  `IRRIGATION_VIEWER_LISTEN_ADDR` (Standard `:8080`).
- O-16: Bis zur Anmeldung in Schritt 3 gibt der Viewer keine Inhalte frei (jede
  Ansicht `503` mit Hinweis), damit nie ein ungeschuetzter Betrieb entsteht.
- Shell mit Benutzermenue, Darstellung und Sprache sowie die Ausblendung
  der Admin-Seiten fuer `irrigation-users` sind schon im Grundgeruest, damit
  i18n und Rollen von Anfang an mitgetestet werden.
- O-17: Image `Dockerfile.viewer` wird in der CI gebaut und geprueft, aber
  erst in Schritt 10 veroeffentlicht (Release-Workflow, Compose-Profil).
- Simulierte Keycloak-Gegenstelle mit Schritt 3 (#50, in den OIDC-Tests),
  simuliertes Backend mit Schritt 4; die Handler-Tests ersetzen die
  Anmeldung weiterhin durch eine feste Identitaet.

**Referenzen:** [Technische Grenzen 11.6](WEB-GUI-SPEZIFIKATION.md#116-technische-grenzen-der-uebernahme),
[HTTPS und Callback 11.9](WEB-GUI-SPEZIFIKATION.md#119-ssooidc-gegen-keycloak).

### 4.3 Keycloak, Sitzungen und GUI-Rollen

**Stand: abgeschlossen 2026-12-09 (#50).** Festlegungen O-18 bis O-22, vom Product Owner am
2026-12-09 bestaetigt, in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen),
Details und Keycloak-Einrichtung in
[VIEWER.md](VIEWER.md#anmeldung-und-sitzungen).

- OIDC Authorization Code mit vertraulichem Client, Callback-Pruefung,
  `state`, `nonce`, Tokenvalidierung und serverseitiger Sitzung umsetzen.
  Fehlende oder ungueltige OIDC-Konfiguration darf die GUI nicht ungeschuetzt
  starten.
- `irrigation-users` und `irrigation-admins` gemaess Rollenmatrix auswerten;
  ohne passende Rolle keinen fachlichen Zugriff gewaehren.
- Sitzungen auf maximal 48 Stunden ab Anmeldung begrenzen, Token bei Bedarf
  serverseitig erneuern und bei fehlgeschlagener Erneuerung beenden.
  Abmeldung beendet die lokale und die Keycloak-Sitzung.
- Sichere Cookies und CSRF-Schutz fuer schreibende Aktionen und Abmeldung
  vorsehen; Geheimnisse nicht im Browser-Storage oder in Logs ablegen.
- Ablauf, Abmeldung und Rollenwechsel mit kontrollierbarer Testzeit pruefen;
  bestehende WebSocket-Verbindungen muessen bei Sitzungsende geschlossen werden.

**Umgesetzt (#50):** Authorization-Code-Flow mit vertraulichem Client,
Discovery beim Start, `state`, `nonce`, PKCE (S256) und geprueftem ID-Token
(Signatur, Issuer, Audience). Sitzungen und Tokens bleiben im Speicher des
Viewers, enden spaetestens 48 Stunden nach der Anmeldung und erneuern das
Access-Token serverseitig; eine fehlgeschlagene Erneuerung beendet die
Sitzung. Rollenlose Konten erhalten nur die Hinweisseite mit Abmelden.
Abmelden und Sprachwechsel angemeldeter Benutzer sind CSRF-geschuetzt, die
Abmeldung beendet auch die Keycloak-Sitzung (RP-initiated Logout).

**Geprueft:** Die Unit-Tests mit simulierter Keycloak-Gegenstelle und
steuerbarer Uhr decken Anmeldung, Rollenwechsel bei Token-Erneuerung, CSRF,
RP-Logout, Callback-Fehler (falscher `state`, falsche `nonce`), fehlgeschlagene
Erneuerung und das absolute 48-Stunden-Limit ab; die CI startet das Image
gegen eine Discovery-Attrappe und erwartet fuer anonyme Aufrufe die
Weiterleitung zur Anmeldung. Das Schliessen offener WebSocket-Verbindungen
bei Sitzungsende und die Durchsetzung fuer REST und WebSocket folgen mit
Schritt 4 (#51). S01, S04 und S05 werden insgesamt in Schritt 11 abgenommen.

**Referenzen:** [SSO/OIDC 11.9](WEB-GUI-SPEZIFIKATION.md#119-ssooidc-gegen-keycloak),
[Rollen 11.10](WEB-GUI-SPEZIFIKATION.md#1110-rollen-und-berechtigungen),
[Abnahme 12](WEB-GUI-SPEZIFIKATION.md#12-abnahmegrundlage-fuer-die-spaetere-implementierung).

### 4.4 REST- und WebSocket-Anbindung

**Stand: abgeschlossen 2026-12-09 (#51).** Festlegungen O-23 bis O-25, vom Product Owner am 2026-12-09 bestaetigt, in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen),
Einzelheiten in [VIEWER.md](VIEWER.md#backend-anbindung). REST unter
`BASE_PATH/api/` und WebSocket unter `BASE_PATH/ws` werden nur mit Sitzung,
passender Rolle und (fuer Schreibzugriffe) CSRF-Token bzw. (fuer den
WebSocket) gleicher Origin weitergeleitet; offene WebSocket-Verbindungen
enden mit der Sitzung.

- Backend-REST ueber den Viewer unter derselben Origin anbinden.
  Die Positivliste aus Abschnitt 7.2 und die Berechtigungen je Methode und
  Pfad serverseitig durchsetzen; verweigerte Aufrufe nicht weiterleiten.
- Anfrage- und Antwortvertraege erhalten: nackte Arrays, optionale Felder,
  `null` gegenueber `0`, JSON-String `days` und `success: false` beachten.
  Unsichere Schreibaktionen nach Timeout nicht automatisch wiederholen.
- WebSocket unter derselben Origin hinter HTTPS/WSS weiterleiten.
  Anmeldung, Rolle und Origin beim Verbindungsaufbau pruefen; bei Ablauf
  oder Abmeldung auch bereits offene Verbindungen schliessen.
- Zonen- und Feuchtigkeitsereignisse, Verbindungsfehler, Reconnect und
  REST-Abgleich abdecken. Der Browser benoetigt keinen direkten Backend-WS-Port.

**Fertig, wenn:** Erlaubte GUI-Aufrufe funktionieren, nicht erlaubte oder
anonyme Aufrufe das Backend nicht erreichen und die geschuetzte
WebSocket-Weiterleitung funktioniert. Die Darstellung und Wiederaufnahme der
Live-Daten werden mit Dashboard und Wall-Panel sowie in Schritt 11 abgenommen.

**Geprueft:** Unit-Tests mit simulierten REST- und WebSocket-Gegenstellen
decken Positivliste, Rollen, CSRF, Header-Filter, Origin, lokalisierte
Fehler sowie das Schliessen bei Abmeldung, Ablauf, Rollenverlust,
Backend- und Browser-Abbruch ab; die CI erwartet im Image `401` fuer anonyme
REST- und WebSocket-Aufrufe. Zonen- und Feuchtigkeitsereignisse in der
Oberflaeche, Reconnect und REST-Abgleich (A22, A23) werden mit Dashboard und
Wall-Panel (Schritte 6 und 9) umgesetzt und in Schritt 11 abgenommen.

**Referenzen:** [Backend-Vertrag 7](WEB-GUI-SPEZIFIKATION.md#7-unveraenderliche-backend-schnittstelle),
[Endpunktmatrix 7.2](WEB-GUI-SPEZIFIKATION.md#72-endpunktmatrix-des-gui-core),
[Live-Daten 8](WEB-GUI-SPEZIFIKATION.md#8-live-daten-und-aktualisierungszyklen).

### 4.5 Gemeinsames Design und Komponenten

- App-Shell mit oberer Navigation, Statusleiste und Sprunglink sowie
  wiederverwendbare Karten, Formulare, Statusanzeigen und Dialoge umsetzen.
- Responsive Regeln, Touch-Ziele, Tastaturbedienung, Fokus und Kontraste
  nach GUI-Spezifikation pruefen. Hell, Dunkel und Auto ohne Theme-Aufblitzen
  anbieten.
- Benutzermenue rechts oben mit Darstellungs- und Sprachauswahl sowie
  Abmelden nach Viewer-Vorbild umsetzen.
- Mehrsprachigkeit einrichten: alle Oberflaechentexte in Sprachdateien mit
  englischen Schluesseln, Deutsch und Englisch vollstaendig, Auswahl nach
  `Accept-Language` mit Standard Deutsch; ein Test erkennt fehlende
  Uebersetzungen und Texte ausserhalb der Sprachdateien.

**Fertig, wenn:** Eine Beispielseite auf den Referenzgroessen und mit beiden
Themes bedienbar ist und die Grundlagen von V01 bis V06 sowie S03 pruefbar
sind. Die Abnahme aller fachlichen Ansichten folgt in Schritt 11.

**Umgesetzt (#53):** Wiederverwendbare `templ`-Komponenten fuer Schaltflaechen
(primaer, sekundaer, kritisch), Statusanzeigen, Karten, beschriftete
Eingabefelder mit zugeordnetem Hinweis und Fehler sowie modale Dialoge
(`internal/viewer/web/components.templ`). Eine datenfreie Komponentenvorschau
auf dem Dashboard-Platzhalter diente als Beispielseite (O-29) und loeste keine
Backend-Aufrufe aus; sie wurde mit der Umsetzung von Schritt 6 durch das
Dashboard ersetzt. Neue Tokens fuer Warnung, Abstaende, Radien und
16-px-Eingaben auf Touch-Geraeten (O-30); Dialoge geben den Fokus an den
Ausloeser zurueck (O-31). Alle Texte liegen auf Deutsch und Englisch vor.

**Geprueft:** Komponententests (Markup, Beschriftung, `aria-describedby`,
`aria-invalid`, Dialog ohne Schreibaufruf), CSS-Tests fuer Schriftgroessen nur
aus Tokens, Kontraste beider Themes nach V06 und Touch-Ziele nach V03 sowie
Node-Tests fuer Oeffnen und Fokus-Rueckgabe der Dialoge. Die visuelle
Pruefung der Fachansichten auf den Referenzgroessen und in beiden Themes hat
der Product Owner am 2026-12-10 abgenommen; die Gesamtabnahme folgt in
Schritt 11.

**Stand: abgeschlossen 2026-12-10 (#53), vom Product Owner abgenommen.**

**Referenzen:** [App-Shell 11.2](WEB-GUI-SPEZIFIKATION.md#112-app-shell-und-navigation),
[Responsive Layout 11.3](WEB-GUI-SPEZIFIKATION.md#113-responsive-layout-und-geraete),
[Design und Barrierefreiheit 11.4](WEB-GUI-SPEZIFIKATION.md#114-design-tokens-themes-und-barrierefreiheit),
Viewer- und TasmoFleet-Referenzen in Abschnitt 2 dieses Plans.

### 4.6 Dashboard und Wetter

- Alle gelieferten Zonen anzeigen und manuelles Starten/Stoppen sowie den
  bestaetigungspflichtigen globalen Stopp anbinden.
- Wetteruebersicht und 24h-Regenvorhersage inklusive Lade-, Fehler- und
  veralteter Datenzustaende umsetzen; fehlende Providerdaten nicht erfinden.
- Zonen und Wetter nach der Refresh-Matrix aktualisieren. REST-,
  WebSocket-, Wetter- und MQTT-Status getrennt darstellen. Den Wettergrund
  aus `restriction` von `GET /api/weather/status` (BE-12) nur als Aussage
  ueber die Wetterregeln zeigen, die Wintersperre getrennt.
- Backend-Grenzen sichtbar halten: Ein Start ist keine physische
  Ventilbestaetigung, der globale Stopp kein garantierter Not-Aus.

**Fertig, wenn:** A01 bis A06, A19 und A20 sowie die zugehoerigen Live-,
Fehler- und Responsive-Kriterien fuer diese Ansichten erfuellt sind.

**Umgesetzt (#55):** Dashboard mit allen gelieferten Zonen, manuellem
Start/Stopp (genau ein `POST`, CSRF, keine Wiederholung), Kennzeichnung
unklarer Ventile (`valve_state`, BE-02), Geraetebestaetigung (`confirmed`),
Wintersperre (`423`) und bestaetigungspflichtigem globalem Stopp mit
Auswertung von `zones_stopped`, `sequences_stopped`, `unconfirmed_zones` und
`failed_zones`. Getrennte REST-, WebSocket-, Wetter-, MQTT- und
Wintersperrenanzeigen; Regelstatus aus `restriction` (BE-12) nur fuer die
Wetterregeln. Wetteruebersicht mit manuellem Aktualisieren, Regenwarnung
(`>=`), ein-/ausblendbarer 24-h-Uebersicht und Prognosefenstern aus
`dailyPeriods` (BE-09) bzw. gekennzeichnetem Rueckfall auf `forecast.daily`.
Regen-Detail `/rain` mit aktuellen Werten, Stundentabelle, Analyse mit echten
Uhrzeiten und `503` als fehlende Stundendaten. Der geschuetzte
Viewer-Endpunkt `BASE_PATH/dashboard/weather-config` gibt beiden Rollen nur
Regen-Schwellwert und Prognosehorizont aus der Konfiguration frei und
antwortet bei Fehlern wie die REST-Weiterleitung. Aktualisierung nach 8.2,
Reconnect nach 5 Sekunden mit REST-Abgleich. Festlegungen O-32 bis O-35
(Spezifikation 11.7, vom Product Owner bestaetigt).

**Geprueft:** Handler-Tests fuer Ansichten, Rollen, Unterpfad,
Konfigurationsfilter und JSON-Fehler; Node-Tests fuer Dashboard und
Regenvorhersage (A01 bis A06, A19, A20, A22, A23, A25 soweit ohne Browser
pruefbar). Die visuelle Pruefung auf den Referenzgroessen und in beiden
Themes hat der Product Owner am 2026-12-10 abgenommen; die Gesamtabnahme
folgt in Schritt 11.

**Stand: abgeschlossen 2026-12-10 (#55), vom Product Owner abgenommen.**

**Referenzen:** [Dashboard 4](WEB-GUI-SPEZIFIKATION.md#4-dashboard-und-manuelle-steuerung),
[Regenvorhersage 6.1](WEB-GUI-SPEZIFIKATION.md#61-24h-regenvorhersage),
[Backend-Issues BE-01 und BE-02](BACKEND-ISSUES-WEB-GUI.md).

### 4.7 Planung und Administration

- Sequenzen mit gespeicherter Schrittfolge, Basislaufzeiten, Erstellen,
  Bearbeiten, Bestaetigung vor Start und Loeschen umsetzen. Schreibaktionen
  bleiben serverseitig auf `irrigation-admins` begrenzt; beide GUI-Rollen
  duerfen Sequenzen starten.
- Zeitplaene mit Sequenzauswahl, JSON-String-Wochentagen, Aktivierung und
  berechnetem naechstem Termin umsetzen. Die Zeitzone stammt ausschliesslich
  aus `GET /api/scheduler/timezones`; bei unbekannter Zeitzone wird kein
  Termin behauptet.
- Setup fuer Wettertest und -speicherung, lesenden Loxone-Host samt
  Verbindungstest, Zonenverwaltung, Wintersperre, saisonale Faktoren,
  Daily-Check, MQTT-/Feuchtigkeitseinstellungen und Datenexport umsetzen.
- API-Schreibaktionen mit CSRF, Admin-Positivliste und den jeweils getrennten
  Backend-Vertraegen ausfuehren. Konfigurationsgeheimnisse nicht in
  Ansichten oder Browser-Storage spiegeln.

**Stand: abgeschlossen 2026-12-10 (#57), vom Product Owner abgenommen.** Sequenzen und Zeitplaene sind unter
`/sequences` und `/schedules` bedienbar, die Einstellungen unter `/setup`
umfassen die oben genannten Bereiche ([VIEWER.md](VIEWER.md#planung-und-administration)).
Bestaetigungen nutzen den Dialog nach O-31; Backend-Fehler werden angezeigt,
die GUI fuehrt keine eigenen Bewaesserungszyklen aus. Festlegungen O-39 bis
O-42 (Rollen und Bestaetigungen, Editoren, Speichern im Setup, neue Zonen und
MQTT) sind vom Product Owner bestaetigt (2026-12-10). Automatisiert geprueft: gerenderte Ansichten in beiden Sprachen, Rollen,
Root-/Unterpfadbetrieb, Uebersetzungsschluessel und die Anfragevertraege A07
bis A18 (`test/viewer/planning.test.js`, `test/viewer/setup.test.js`, CI-Job
„Viewer wall panel tests“). Bedienung gegen ein echtes Backend und visuelle
Pruefung hat der Product Owner am 2026-12-10 abgenommen; die Gesamtabnahme
folgt in Schritt 11.

Erweiterung 2026-12-12 (#89, #92): Ventilsteuerung im Viewer nach O-46 bis
O-49 (Loxone und Tasmota anlegen und bearbeiten, Geraetetest als
Statusabfrage, Sperre bei laufender Zone, nur `irrigation-admins`); O-46
ersetzt O-42. Abnahme durch den Product Owner an der Testanlage mit vier
Tasmota-Ventilen steht aus.

**Fertig, wenn:** A07 bis A18 einschliesslich Berechtigungen, Bestaetigungen
und Backend-Fehlerfaellen erfuellt sind.

**Referenzen:** [Konfiguration und Verwaltung 5](WEB-GUI-SPEZIFIKATION.md#5-konfiguration-und-verwaltung),
[Rollen 11.10](WEB-GUI-SPEZIFIKATION.md#1110-rollen-und-berechtigungen),
[Backend-Issue-Vorschlaege](BACKEND-ISSUES-WEB-GUI.md).

### 4.8 Logs, Hilfe und API-Dokumentation

- Systemlogs mit Zeilenanzahl, lokaler Suche, Refresh und optionalem
  Auto-Refresh umsetzen. Clear leert nur die Anzeige; Logtexte escapen.
- Hilfetexte und API-Verweise an die tatsaechlichen Vertraege und Grenzen
  anpassen.
- Swagger-UI und OpenAPI fuer Admins separat anbieten; `BASE_PATH`,
  Rollenpruefung und CSRF-Schutz auch bei interaktiven API-Aufrufen beachten.
  Nicht freigegebene Backend-Endpunkte bleiben gesperrt.

**Fertig, wenn:** A21 und V09 erfuellt sind und API-Dokumentation nur mit
Admin-Berechtigung nutzbar ist.

**Stand: abgeschlossen 2026-12-10 (#58), vom Product Owner abgenommen.** Systemlogs mit Zeilenwahl 50/100/200/500,
lokaler Suche, manuellem und optionalem 5-Sekunden-Refresh sowie rein
darstellungsbezogenem Leeren; Logtexte werden als Text gerendert und wie im
Bestand gross-/kleinschreibungsgenau nach den Markern aus 6.2 klassifiziert.
Hilfe auf Deutsch und Englisch mit den Vertraegen des Go-Backends. Swagger UI
liegt im Viewer (keine fremde Herkunft, normale CSP) und ist wie die
OpenAPI-Datei nur fuer Admins erreichbar; „Try it out“ laeuft unter
`BASE_PATH/api` mit CSRF-Token und Positivliste. Festlegungen O-43 bis O-45
(Swagger lokal, Try it out, OpenAPI-Kopie und Hilfe) vom Product Owner
bestaetigt (2026-12-10). Seit #91 entfaellt die Kopie: Der Viewer bettet
die kanonische Datei `api/openapi.yaml` ein. Automatisiert geprueft:
Handler-, Rollen-, Sprach-, Root-/Unterpfad-, CSP- und Browser-Tests
(`test/viewer/logs.test.js`, `test/viewer/swagger.test.js`). Visuelle
Pruefung und Bedienung gegen ein echtes Backend hat der Product Owner am
2026-12-10 abgenommen; die Gesamtabnahme folgt in Schritt 11.

**Referenzen:** [Systemlogs 6.2](WEB-GUI-SPEZIFIKATION.md#62-systemlogs),
[Hilfe und API-Dokumentation 6.3](WEB-GUI-SPEZIFIKATION.md#63-hilfe-und-interaktive-api-dokumentation).

### 4.9 Wall-Panel integrieren

**Stand: abgeschlossen 2026-12-10 (#52), vom Product Owner abgenommen.** Festlegungen O-26 bis O-28, vom Product Owner am 2026-12-09 bestaetigt, in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen),
Einzelheiten in [VIEWER.md](VIEWER.md#wall-panel). Die eigenstaendige
Ansicht ist unter `BASE_PATH/wall-panel` integriert und automatisch
getestet (Go-Handler, Sprachen, Rollen; Skript mit `node --test` fuer
Wiederaufnahme, Sitzungsende und Zeitplaene). `GET /api/scheduler/timezones`
ist fuer den Viewer freigegeben; naechste Zeitplaene werden in der
Zeitzone des Zeitplaners berechnet. Die Abnahme W02 in Safari auf einem
echten iPad und W03 im Dauerbetrieb hat der Product Owner am 2026-12-10
bestaetigt.

- Bestehendes Erscheinungsbild und rein lesenden Umfang erhalten;
  normale Keycloak-Anmeldung und die bestehenden GUI-Rollen verwenden.
- REST und WebSocket auf den geschuetzten Viewer-Einstieg und `BASE_PATH`
  umstellen, statt den Backend-WS-Port direkt im Browser zu verwenden.
- Dynamische Viewporthoehe, Safe Areas, Orientierung und Touch auf dem iPad
  beruecksichtigen. Nach Ruhezustand REST-Daten abgleichen und eine
  unterbrochene Verbindung ohne doppelte Timer oder Verbindungen erneuern.
- Sitzungsablauf und veraltete oder nicht verfuegbare Daten sichtbar machen;
  kein anonymer Kiosk-Fallback.

**Fertig, wenn:** A24 und W01 bis W03 einschliesslich Safari auf iPadOS bei
820 x 1180 und 1180 x 820 CSS-px erfuellt sind.

**Referenzen:** [Wall-Panel 6.4](WEB-GUI-SPEZIFIKATION.md#64-wall-panel),
[Refresh-Matrix 8.2](WEB-GUI-SPEZIFIKATION.md#82-bestehende-refresh-matrix),
[Abnahme 12](WEB-GUI-SPEZIFIKATION.md#12-abnahmegrundlage-fuer-die-spaetere-implementierung).

### 4.10 Images und Deployment

- Eigenes Viewer-Image und Publish-Pipeline fuer `linux/amd64` und
  `linux/arm64` erstellen; ein Versionstag verweist auf beide Varianten.
  Dazu den bestehenden Release-Workflow um das Viewer-Image erweitern, mit
  derselben Datumsversion wie das Backend-Image.
- Beide Plattformvarianten starten und grundlegende HTTP-/OIDC-Erreichbarkeit
  pruefen, gegebenenfalls mit QEMU; nach dem Push das Manifest pruefen.
  Secrets und umgebungsspezifische Zugangsdaten bleiben ausserhalb des Images.
- Compose-Beispiel mit Viewer und Backend bereitstellen. Backend-REST und
  WebSocket sind intern erreichbar, der Backend-WS-Port wird nicht auf dem
  Host veroeffentlicht.
- Port 8030 in Stufe 1 auf das LAN begrenzen: passende Hostbindung und
  Netzwerk-/Firewallregeln konfigurieren und die Erreichbarkeit aus LAN und
  von ausserhalb pruefen. Eine reine Compose-Portfreigabe auf allen
  Interfaces belegt keine LAN-Begrenzung.
- HTTPS-Proxy mit WebSocket-Upgrade, Root-/Unterpfadbetrieb,
  Callback-URLs, Keycloak-Client und Rollen dokumentieren.

**Fertig, wenn:** D01 bis D03 und S06 fuer die neue GUI nachgewiesen sind und
die Betriebsdokumentation die ungeschuetzte LAN-Ausnahme klar benennt.

**Stand (#56):** Der Release-Workflow baut und veroeffentlicht
`ghcr.io/noschvie/smart-irrigation-viewer` fuer beide Plattformen mit den Tags
des Backend-Images und prueft jedes gepushte Image auf beiden Plattformen
(`test/viewer/image-check.sh`, D01, D02, S06 gegen eine simulierte
Keycloak-Gegenstelle); die Release-Notizen nennen beide Images. Die
`docker-compose.yml` enthaelt das Profil `viewer`, die Hostbindungen sind
ueber `.env` einstellbar (`.env.example`, D03); die CI prueft das
Compose-Beispiel. Betriebsdokumentation mit LAN-Ausnahme, Firewall,
HTTPS-Proxy, Root-/Unterpfad, Callback und Keycloak-Client:
[VIEWER.md](VIEWER.md#betrieb). Festlegungen O-36, O-37 und O-38 (Umfang der
Image-Pruefung) vom Product Owner bestaetigt 2026-12-10; die Image-Pruefung lief
beim Product Owner auf einem Raspberry Pi 4 (arm64) mit `edge` erfolgreich, die
Ports sind ueber `VIEWER_PORT` und `KEYCLOAK_PORT` einstellbar. Die
LAN-Begrenzung hat der Product Owner am 2026-12-10 in der eigenen Umgebung
geprueft (Checkliste in VIEWER.md). Offen bis zum Abschluss: Paket des
Viewer-Images auf *Public* stellen und der Nachweis des HTTPS-Betriebs hinter
dem Reverse-Proxy in der eigenen Umgebung.

**Referenzen:** [Docker und Betriebsmodell 11.8](WEB-GUI-SPEZIFIKATION.md#118-docker-auslieferung-fuer-amd64-und-arm64),
[HTTPS und Callback 11.9](WEB-GUI-SPEZIFIKATION.md#119-ssooidc-gegen-keycloak),
Viewer-Deployment in Abschnitt 2 dieses Plans.

### 4.11 Gesamtabnahme und Einfuehrung

- Kriterien A01 bis A26, V01 bis V09, D01 bis D03, S01 bis S06 und W01 bis W03
  aus Abschnitt 12 der GUI-Spezifikation abdecken. R01 bis R04 gelten ebenfalls,
  weil alle Empfehlungen uebernommen sind (O-09).
- Das Zusammenspiel mit einem echten Keycloak und dem Go-Backend
  pruefen: Rollen, Logout, abgelaufene Sitzung, HTTPS, Unterpfad, REST und
  WebSocket. Ablauf der 48 Stunden automatisiert mit kontrollierbarer Zeit
  pruefen, nicht durch zweitaegiges Warten.
- Layout, Tastatur, Kontrast und Touch auf den spezifizierten Groessen sowie
  das Wall-Panel auf Safari/iPad pruefen. Browser-Emulation allein ist kein
  Nachweis fuer das Verhalten nach iPad-Ruhezustand.
- Steuerungs- und Fehlertests gegen simulierte Geraete bzw. eine isolierte
  Testumgebung ausfuehren; reale Bewaesserung nicht unbeabsichtigt ausloesen.
- Rollout und Rueckfall dokumentieren, vorhandene Backend-Daten und
  -Konfiguration erhalten und alte GUI-Links manuell umstellen.

**Fertig, wenn:** Die Abnahmekriterien fuer Stufe 1 erfuellt, verbleibende
Backend-Grenzen dokumentiert und Viewer sowie Backend gemeinsam betriebsbereit
sind. Die direkte LAN-API auf Port 8030 bleibt dabei bewusst ungeschuetzt.

**Referenzen:** [Abnahme 12](WEB-GUI-SPEZIFIKATION.md#12-abnahmegrundlage-fuer-die-spaetere-implementierung),
[Backend-Issue-Vorschlaege](BACKEND-ISSUES-WEB-GUI.md).

### 4.12 Spaetere Stufe: Service-Accounts und API-Migration

- Bestehende Automationen und ihre verwendeten Endpunkte erfassen. Die
  Positivliste aus Abschnitt 7.2 deckt den GUI-Core ab; weitere benoetigte
  Backend-Endpunkte nur nach ausdruecklicher Entscheidung aufnehmen.
- Keycloak-Service-Accounts per Client-Credentials-Flow anbinden.
  `irrigation-api-read` erlaubt freigegebene `GET`-Aufrufe,
  `irrigation-api-write` freigegebene `POST`-, `PUT`- und `DELETE`-Aufrufe.
  Fuer beide Rechte sind beide Rollen erforderlich.
- Bearer-Token einschliesslich Signatur, Aussteller, Ablauf, Zielgruppe und
  Rolle pruefen. API-Rollen eroeffnen weder GUI-Sitzung noch WebSocket-Zugriff.
- Automationen schrittweise auf den geschuetzten Viewer-Einstieg umstellen,
  Rechte und Fehlerfaelle pruefen und danach die direkte Host-Freigabe von
  Port 8030 entfernen.

**Fertig, wenn:** S07 erfuellt ist, benoetigte Automationen erfolgreich ueber
Service-Accounts laufen und der Backend-REST-Port nicht mehr direkt auf dem
Host veroeffentlicht ist.

**Referenzen:** [Stufenmodell 11.8](WEB-GUI-SPEZIFIKATION.md#118-docker-auslieferung-fuer-amd64-und-arm64),
[Service-Account-Rollen 11.10](WEB-GUI-SPEZIFIKATION.md#1110-rollen-und-berechtigungen),
[Abnahme 12](WEB-GUI-SPEZIFIKATION.md#12-abnahmegrundlage-fuer-die-spaetere-implementierung).

## 5. Uebergangsrisiken

- Die bisherige Compose-Konfiguration veroeffentlicht Backend-REST und
  WebSocket auf dem Host. Die LAN-Begrenzung fuer 8030 und das Schliessen
  des direkten WS-Ports muessen beim Deployment ausdruecklich umgesetzt werden.
- Die alte GUI ist vor der Gesamtabnahme entfernt (O-13); ohne eingerichteten
  Viewer gibt es keine Oberflaeche. Ein Rueckfall auf die alte GUI erfordert
  eine bewusst geplante Rueckkehr zu einer frueheren Version.
- Die Viewer-Anmeldung schuetzt den weiterhin direkt erreichbaren LAN-Port
  nicht. Diese Ausnahme endet erst nach Migration der Service-Accounts.
- Backend-Issues, insbesondere BE-01 und BE-02, werden durch ein neues
  Frontend nicht automatisch behoben. Die GUI darf keine weitergehenden
  Sicherheits- oder Ausfuehrungsgarantien behaupten.
