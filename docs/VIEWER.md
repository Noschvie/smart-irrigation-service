# Smart Irrigation Viewer (`cmd/viewer`)

Der Viewer ist die neue Web-GUI von Smart Irrigation. Er laeuft als eigener
Container vor dem Go-Backend, meldet Benutzer ueber Keycloak an und rendert
die Seiten serverseitig mit `templ` und HTMX nach dem Vorbild des Phylax
Syslog Viewers. Fachliche Vorgaben: [Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md),
Reihenfolge: [Implementierungsplan](WEB-GUI-IMPLEMENTIERUNGSPLAN.md).

## Stand

Umgesetzt sind **Schritt 2 (Grundgeruest), Schritt 3 (Keycloak-Anmeldung,
Sitzungen und Rollen), Schritt 4 (geschuetzte REST- und
WebSocket-Anbindung, #51)** sowie **Schritt 5 (Design und Komponenten, #53),
Schritt 6 (Dashboard und Wetter, #55), Schritt 7 (Planung und
Administration, #57), Schritt 8 (Logs, Hilfe und API-Dokumentation, #58) und
Schritt 9 (Wall-Panel, #52, einschliesslich iPad)**, alle vom Product Owner
am 2026-12-10 abgenommen:

- Programm `cmd/viewer` mit `version` und `healthcheck`, JSON-Log auf stdout,
  Meldungen ab `ERROR` auf stderr (#95).
- Konfiguration nur ueber Umgebungsvariablen `IRRIGATION_*`; der Viewer prueft
  alle Werte beim Start und nennt jede fehlerhafte Variable im Log. Ohne
  Keycloak-Konfiguration startet er nicht (Spezifikation 11.9).
- Routen im Root und unter `IRRIGATION_BASE_PATH`; alle Links, Formulare und
  Assets werden zentral mit dem Unterpfad erzeugt. `/healthz` antwortet ohne
  Anmeldung im Root und unter dem Unterpfad, nur mit Status und Version.
- App-Shell mit den Navigationsgruppen aus 11.2 (Uebersicht, Planung,
  Einstellungen, System, Hilfe), zweiter Zeile mit den Seiten der aktuellen
  Gruppe, Benutzermenue rechts oben (Name und Rolle, Darstellung
  Hell/Dunkel/Auto, Sprache, Abmelden) und Statusleiste. Der Seiteninhalt
  bleibt ohne aeusseren Scrollbalken per Maus, Tastatur und Touch scrollbar;
  die Benutzerkachel bleibt bei HTMX-Seitenwechseln erhalten.
- Deutsch und Englisch von Anfang an: Sprachdateien
  `internal/viewer/i18n/locales/de.json` und `en.json` mit englischen
  Schluesseln. Auswahl: gespeicherte Wahl aus dem Benutzermenue (Cookie
  `irrigation_lang`), sonst `Accept-Language`, sonst Deutsch. Ein Test
  stellt sicher, dass beide Dateien dieselben Schluessel haben.
- Rollen `irrigation-users` und `irrigation-admins` (11.10) als Grundlage:
  Admin-Seiten (Setup, Systemlogs, API-Dokumentation) sind
  fuer `irrigation-users` ausgeblendet und liefern `403`; ohne eine der
  beiden Rollen gibt es nur eine Hinweisseite.
- REST und WebSocket des Backends laufen same-origin ueber den Viewer
  (`BASE_PATH/api/...` und `BASE_PATH/ws`), nur mit Sitzung und GUI-Rolle;
  Einzelheiten unter [Backend-Anbindung](#backend-anbindung).
- Keycloak Authorization-Code-Flow mit vertraulichem Client, `state`,
  `nonce`, PKCE, Signatur-/Issuer-/Audience-Pruefung und Client-Rollen aus
  `resource_access`. Ohne Sitzung werden geschuetzte Seiten zur Anmeldung
  umgeleitet; Konten ohne GUI-Rolle sehen keinen fachlichen Inhalt.
- `HttpOnly`, `SameSite=Lax` Sitzungscookies (bei HTTPS `Secure`), die nur
  eine zufaellige Sitzungskennung ohne inhaltliche Bedeutung tragen (keine
  Benutzer- oder Token-Daten), und ausschliesslich serverseitig gehaltene
  Tokens. Sitzungen laufen unabhaengig
  von Aktivitaet nach 48 Stunden ab; Access-Tokens werden bei Bedarf
  serverseitig erneuert, fehlgeschlagene Erneuerung beendet die Sitzung.
  Abmelden loescht die lokale Sitzung und leitet zum Keycloak-End-Session-
  Endpunkt zurueck. Logout und authentifizierter Sprachwechsel pruefen CSRF.
- OIDC Discovery wird beim Start geprueft. `IRRIGATION_OIDC_INTERNAL_URL`
  kann fuer Discovery, Token-Austausch und JWKS-Zugriff auf dieselbe Realm-URL
  im Container umschreiben; der externe Issuer bleibt fuer die Tokenpruefung
  massgeblich.
- Eingebettete Assets (CSS, Skripte, HTMX 2.0.11, Geist-Schriften mit
  OFL-Datei), strenge Content Security Policy.
- Image `ghcr.io/noschvie/smart-irrigation-viewer` aus `Dockerfile.viewer`
  (distroless, ohne Root, ohne beschreibbares Dateisystem), veroeffentlicht
  im Release-Workflow fuer `linux/amd64` und `linux/arm64` mit denselben Tags
  wie das Backend-Image (Schritt 10); Compose-Profil `viewer`. Einzelheiten
  unter [Betrieb](#betrieb).

Das Dashboard unter `BASE_PATH/` zeigt Zonensteuerung, Wetterregeln und
Regenvorhersage; `BASE_PATH/services` zeigt getrennte Systemstatus und
`BASE_PATH/rain` enthaelt die
stuendliche Regenvorhersage mit manueller Aktualisierung. Einzelheiten unter
[Dashboard und Wetter](#dashboard-und-wetter). `BASE_PATH/runs` zeigt die
[Laufhistorie](#verlauf-laufhistorie) (#118). Planung und Administration
sind unter `BASE_PATH/sequences`, `BASE_PATH/schedules` und `BASE_PATH/setup`
umgesetzt ([Planung und Administration](#planung-und-administration)). Logs,
Hilfe und API-Dokumentation sind unter
[Logs, Hilfe und API-Dokumentation](#logs-hilfe-und-api-dokumentation)
umgesetzt. Das Wall-Panel ist als eigenstaendige, angemeldete und rein lesende Ansicht
unter `BASE_PATH/wall-panel` integriert und auf einem echten iPad vom
Product Owner abgenommen (2026-12-10).

Schritt 10 (Images und Deployment) ist umgesetzt; die LAN-Begrenzung hat der
Product Owner am 2026-12-10 in der eigenen Umgebung geprueft (Checkliste unter
[Betrieb](#betrieb)). Offen ist noch der Nachweis des Betriebs hinter dem
HTTPS-Proxy. Bis zur Gesamtabnahme (Schritt 11) ist das Image ein
Vorabstand.

## Umgebungsvariablen

| Variable | Standard | Bedeutung |
|---|---|---|
| `IRRIGATION_VIEWER_LISTEN_ADDR` | `:8080` | HTTP-Adresse im Container |
| `IRRIGATION_BASE_PATH` | leer (Root) | Unterpfad hinter dem Reverse-Proxy, z. B. `/irrigation` |
| `IRRIGATION_BACKEND_URL` | `http://smart-irrigation:3000` | REST des Go-Backends aus Sicht des Containers |
| `IRRIGATION_BACKEND_WS_URL` | `ws://smart-irrigation:3001` | WebSocket des Go-Backends |
| `IRRIGATION_LOG_LEVEL` | `info` | `debug`, `info`, `warn` oder `error` |
| `IRRIGATION_SHUTDOWN_TIMEOUT` | `10s` | Zeit fuer das geordnete Beenden (1s bis 5m) |
| `IRRIGATION_OIDC_ISSUER_URL` | **Pflicht** | Realm-URL aus Browsersicht |
| `IRRIGATION_OIDC_INTERNAL_URL` | leer | derselbe Realm aus dem Container erreichbar |
| `IRRIGATION_OIDC_CLIENT_ID` | `smart-irrigation` | vertraulicher Client; seine Client-Rollen gelten |
| `IRRIGATION_OIDC_CLIENT_SECRET` | **Pflicht** | Client-Secret |
| `IRRIGATION_OIDC_CALLBACK_URL` | **Pflicht** | muss auf `<BASE_PATH>/auth/callback` enden, ohne Query und Fragment |
| `IRRIGATION_OIDC_COOKIE_SECURE` | `true` | Cookies nur ueber HTTPS |

Die Namen entsprechen den Variablen des Syslog Viewers (`BASE_PATH`,
`OIDC_*`), tragen aber wie alle Betriebsparameter des Projekts das Praefix
`IRRIGATION_` (Entscheidung O-15 in Spezifikation 11.7). Die REST-Backend-URL
muss eine Basis-URL ohne Zugangsdaten, Pfad, Query oder Fragment sein; die
WebSocket-URL darf einen Pfad haben, aber keine Zugangsdaten, Query oder
Fragment (O-23).

## Anmeldung und Sitzungen

Ablauf (Schritt 3, vom Product Owner am 2026-12-09 bestaetigte Festlegungen O-18 bis O-22 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen)):

1. Ein Aufruf ohne Sitzung wird nach `BASE_PATH/auth/login?return=<Seite>`
   umgeleitet, von dort zu Keycloak (Authorization Code mit `state`, `nonce`
   und PKCE S256). HTMX-Navigation erhaelt stattdessen `401` mit
   `HX-Redirect`, damit die Anmeldung als ganze Seite laedt.
2. Keycloak leitet zurueck auf `BASE_PATH/auth/callback`. Der Viewer prueft
   `state` (auch gegen ein kurzlebiges Cookie des Browsers), tauscht den Code
   mit dem Client-Secret, prueft Signatur, Issuer, Audience und `nonce` des
   ID-Tokens und legt erst dann die Sitzung an. Danach geht es zurueck zur
   urspruenglichen Seite (nur lokale Pfade, sonst Startseite).
3. Bei jedem Seitenaufruf sucht der Viewer die Sitzung. Laeuft das
   Access-Token in weniger als 30 Sekunden ab, erneuert er es per
   Refresh-Token und uebernimmt die Rollen aus dem neuen ID-Token.
   Scheitert die Erneuerung, ist die Sitzung beendet.
4. Abmelden (`POST BASE_PATH/auth/logout` mit CSRF-Token) loescht die
   Sitzung und leitet ueber den `end_session_endpoint` von Keycloak auf die
   Startseite zurueck.

Festlegungen im Ueberblick:

| Punkt | Festlegung | Folge im Betrieb |
|---|---|---|
| Ablage (O-18) | Sitzungen und Tokens nur im Speicher; Cookie `irrigation_session` enthaelt eine Zufallskennung (`HttpOnly`, `SameSite=Lax`, `Secure` bei HTTPS, Pfad `BASE_PATH/`) | Neustart oder Update des Containers verlangt erneute Anmeldung; mit bestehender Keycloak-Sitzung geschieht das ohne Passworteingabe |
| Dauer | hoechstens 48 Stunden ab Anmeldung, unabhaengig von Aktivitaet | danach Weiterleitung zur Anmeldung, auch am Wall-Panel |
| Rollen (O-19) | nur Client-Rollen `resource_access.<CLIENT_ID>.roles` aus dem ID-Token; Scopes `openid profile` | Mapper fuer Client-Rollen braucht *Add to ID token*; Rollenaenderung wirkt mit der naechsten Erneuerung |
| Erneuerung (O-20) | 30 Sekunden vor Ablauf des Access-Tokens, beim naechsten Seitenaufruf; ohne Refresh-Token oder neues ID-Token endet die Sitzung | Keycloak darf die Sitzung nicht frueher beenden (siehe unten) |
| Anmeldeversuch (O-20) | gilt 10 Minuten; hoechstens 1024 gleichzeitig offen | danach Fehlerseite mit "Erneut anmelden" |
| Fehlerseite (O-21) | `BASE_PATH/auth/error`, Status `401`, Deutsch/Englisch | keine Details im Browser; Keycloak-Fehler stehen im Keycloak-Log |
| CSRF (O-22) | Token je Sitzung, Pflicht fuer Abmelden und fuer den Sprachwechsel angemeldeter Benutzer | REST-Schreibaufrufe senden dasselbe Token als `X-CSRF-Token` (O-23) |
| CSP (O-22) | `form-action 'self'` plus Ursprung des `end_session_endpoint` | Browser lassen die Abmelde-Weiterleitung zu Keycloak zu |

Keycloak-Client einrichten (Realm aus `IRRIGATION_OIDC_ISSUER_URL`):

- *Client authentication* an (vertraulicher Client), Standard-Flow an,
  Client-ID = `IRRIGATION_OIDC_CLIENT_ID` (Standard `smart-irrigation`).
- *Valid redirect URIs*: `https://<host><BASE_PATH>/auth/callback`;
  *Valid post logout redirect URIs*: `https://<host><BASE_PATH>/`;
  *Web origins*: `https://<host>`.
- Client-Rollen `irrigation-users` und `irrigation-admins` anlegen und
  vergeben; im Client-Scope `roles` beim Mapper *client roles* die Option
  *Add to ID token* einschalten.
- *SSO Session Idle* und *SSO Session Max* (Realm oder Client) auf mindestens
  48 Stunden setzen, sonst endet die Sitzung mit der ersten gescheiterten
  Erneuerung frueher.
- Ist Keycloak aus dem Container unter einer anderen Adresse erreichbar als
  aus dem Browser, `IRRIGATION_OIDC_INTERNAL_URL` setzen: Discovery,
  Token-Austausch und Schluesselabruf gehen dann dorthin, geprueft wird
  weiterhin gegen den externen Issuer.

## Backend-Anbindung

Schritt 4 (#51), vom Product Owner am 2026-12-09 bestaetigte Festlegungen O-23 bis O-25 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen).
Der Browser spricht nur mit dem Viewer; die Backend-Ports muss er nicht
kennen.

**REST (`BASE_PATH/api/...`)** wird an `IRRIGATION_BACKEND_URL` mit
unveraendertem Pfad und Query weitergeleitet, wenn alle Pruefungen bestehen:

1. Methode und Pfad stehen in der Positivliste: GUI-Core nach
   [7.2](WEB-GUI-SPEZIFIKATION.md#72-endpunktmatrix-des-gui-core) einschliesslich
   `GET /api/weather/status` (BE-12) sowie `GET /api/runs` und
   `GET /api/runs/{id}` (BE-11, 7.3), `GET /api/scheduler/timezones`
   (BE-10, O-26), `/api/settings/pause` (#117, O-56),
   `GET /api/weather/irrigation-factor` und, nur fuer Admins,
   `GET /api/weather/reference-evapotranspiration` (beide #115). IDs
   muessen positive Dezimalzahlen ohne fuehrende Null sein, kodierte Schraegstriche werden abgelehnt. Sonst `403`.
2. Eine Sitzung besteht, sonst `401` (keine Umleitung zur Anmeldung, die GUI
   laedt dann die Seite neu). Ist Keycloak nicht erreichbar: `503`.
3. Die Rolle passt nach 11.10: `irrigation-users` lesen und bedienen
   (Zonen starten/stoppen, Sequenz starten, globaler Stopp, Automatik
   pausieren, Wetter aktualisieren, Status von Wintersperre und MQTT lesen);
   Konfiguration, Setup, Logs und Export nur `irrigation-admins`. Sonst `403`.
4. Jeder Aufruf ausser `GET` traegt das CSRF-Token der Sitzung im Header
   `X-CSRF-Token`, sonst `403`.

Abgelehnte Aufrufe erreichen das Backend nicht. Fehler des Viewers haben die
Form der Backend-Fehler, `{"success":false,"error":"..."}`, mit dem Text in
der Sprache der Anfrage. Ist das Backend nicht erreichbar: `502`. Cookies,
`Authorization`, `X-CSRF-Token` und `X-Forwarded-*`/`Forwarded` werden nicht
ans Backend weitergegeben; `Set-Cookie` des Backends erreicht den Browser
nicht; alle Antworten tragen `Cache-Control: no-store`. Es gibt keine
automatische Wiederholung.

**WebSocket (`BASE_PATH/ws`)** verbindet sich je Browser-Verbindung mit
`IRRIGATION_BACKEND_WS_URL` und reicht die Ereignisse des Backends
(`zone_update`, `moisture_update`, `mqtt_status`, `zone_error`) unveraendert
weiter. Beim Verbindungsaufbau prueft der Viewer:

- `Origin` muss gesetzt sein und denselben Host (mit Port) haben wie die
  Anfrage, sonst `403`. Der Reverse-Proxy muss den `Host`-Header
  durchreichen (bei Nginx Proxy Manager Standard).
- Sitzung und GUI-Rolle wie bei REST (`401`, `403`, `503`); beide Rollen
  duerfen Live-Daten empfangen.
- Ist das Backend nicht erreichbar, antwortet der Viewer `502`, bevor die
  Verbindung zum Browser entsteht.

Nachrichten des Browsers sind im Vertrag nicht vorgesehen (8.1) und werden
verworfen. Der Viewer beendet die Verbindung so:

| Anlass | Wann | Close-Code |
|---|---|---|
| Abmelden | sofort | `1008` "session ended" |
| 48 Stunden abgelaufen, Erneuerung gescheitert, Rolle entzogen | bei der naechsten Pruefung, spaetestens nach 15 Sekunden | `1008` "session ended" |
| Backend beendet die Verbindung (z. B. Neustart) | sofort | `1013` "backend unavailable" |
| Browser schliesst | sofort | Backend-Verbindung wird geschlossen |

Die Pruefung alle 15 Sekunden sendet zugleich einen Ping, damit
Reverse-Proxys die Verbindung nicht wegen Leerlaufs trennen. Nach `1008`
laedt die GUI die Seite neu und gelangt so zur Anmeldung; nach `1013` oder
einem Abbruch verbindet sie sich nach etwa 5 Sekunden neu und gleicht per
REST ab (A23, Umsetzung mit Dashboard und Wall-Panel).

`GET /api/config/ws-port` bleibt in der Positivliste (7.2), liefert aber den
internen Backend-Port; die neue GUI benoetigt ihn nicht.

## Wall-Panel

Schritt 9 (#52), vom Product Owner am 2026-12-09 bestaetigte Festlegungen O-26 bis O-28 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen),
Gestaltung nach [6.4](WEB-GUI-SPEZIFIKATION.md#64-wall-panel).

- Adresse `BASE_PATH/wall-panel` (ohne die alten Formen `/wall-panel/` und
  `/wall-panel/index.html`, keine Weiterleitung). Beide GUI-Rollen; ohne
  Sitzung Umleitung zur Keycloak-Anmeldung, ohne Rolle `403`. Kein
  anonymer Kiosk-Zugang.
- Eigenes Erscheinungsbild des bisherigen Wall-Panels ohne App-Shell
  (`wallpanel.templ`, `static/wall-panel.css`, `static/wall-panel.js`).
  Statt des Benutzermenues hat die Kopfzeile drei Schaltflaechen: zur
  Uebersicht, Sprache (Deutsch/Englisch) und Abmelden. Alle Texte kommen
  aus den Sprachdateien (`wall.*`); Datum und Wochentag folgen der Sprache.
- Rein lesend: `GET /api/weather/current`, `/api/weather/forecast`,
  `/api/zones`, `/api/schedules`, `/api/scheduler/timezones`,
  `/api/settings/pause` ueber den
  Viewer sowie der WebSocket `BASE_PATH/ws` (`zone_update`,
  `moisture_update`, `zone_error`). Aktualisierung nach
  [8.2](WEB-GUI-SPEZIFIKATION.md#82-bestehende-refresh-matrix): Uhr jede
  Sekunde, Wetter und Prognose alle 5 Minuten, Zonen und Zeitplaene alle
  30 Sekunden und nach jedem Verbindungsaufbau.
- Das Wall-Panel verwendet denselben Zonenfilter wie das Dashboard (O-50),
  bevor es die ersten neun sichtbaren Zonen auswaehlt.
- Naechste Zeitplaene (O-26): Liefert das Go-Backend die Zeitzone der
  Wochenzeitplaene, rechnet das Panel Uhrzeit und Wochentage in dieser Zone
  (Sommer-/Winterzeit wie der Scheduler: fehlende Uhrzeit eine Stunde
  spaeter, doppelte beim ersten Auftreten) und zeigt den Termin in
  Browserzeit mit dem Hinweis auf die Zeitzone. Bei `null`, `404`
  (Node-Backend) oder Fehler bleibt die Anzeige eine als Naeherung
  gekennzeichnete Browserzeit; der Ausfall dieses Abrufs macht die
  uebrigen Daten nicht veraltet.
- Pause (#117, O-56): Ueber den naechsten Zeitplaenen steht „Pause bis …“
  oder „Pause geplant: …“ in der Zeitzone des Schedulers. Ist die Pause nicht
  abrufbar, fehlt nur dieser Hinweis.
- Ruhezustand und Verbindung: Bei `visibilitychange`, `pageshow` aus dem
  Browsercache und `online` gleicht das Panel die REST-Daten ab und baut
  genau eine neue WebSocket-Verbindung auf; die Intervalle werden nur
  einmal angelegt. Laufende Abrufe werden nicht doppelt gestartet. Nach
  Abbruch oder `1013` verbindet es sich nach 5 Sekunden neu und zeigt
  bis dahin „Live getrennt“. Fehlgeschlagene Abrufe kennzeichnen den
  Datenstand als veraltet bzw. nicht verfuegbar.
- Sitzungsende (O-27): Close-Code `1008` oder `401` einer REST-Antwort
  verbergen alle Daten und fuehren zur normalen Keycloak-Anmeldung mit
  Ruecksprung auf das Wall-Panel (bei bestehender Keycloak-Sitzung ohne
  Passworteingabe). Bei `403` (Rolle entzogen) bleiben die Daten verborgen
  und es erscheint nur der Hinweis mit „Erneut anmelden“.
- iPad: `100dvh`, Safe Areas, kein haftender Hover auf Touch-Geraeten,
  Schaltflaechen mindestens 44 x 44 CSS-px. Die Abnahme W02 in Safari auf
  iPadOS bei 820 x 1180 und 1180 x 820 CSS-px hat der Product Owner am
  2026-12-10 bestaetigt.

## Design und Komponenten

Gemeinsame Bausteine fuer alle Fachansichten (Plan Schritt 5, Spezifikation
11.4 und 11.5). Die Ansichten der Schritte 6 bis 8 verwenden diese
Komponenten statt eigenes Markup, damit Aussehen, Fokus, Trefflaechen und
Beschriftung ueberall gleich sind.

| Komponente (`components.templ`) | Verwendung |
|---|---|
| `Button(ButtonSpec)` | Varianten `ButtonPrimary`, `ButtonSecondary`, `ButtonDanger`; standardmaessig `type="button"`, `Submit` fuer Formulare, `Attrs` fuer `hx-*` oder `DialogTrigger`. Hoechstens eine primaere Aktion je Bereich (11.5). |
| `StatusBadge(kind, text)` | `StatusGood`, `StatusWarning`, `StatusBad`, `StatusNeutral`; der Zustand steht immer auch als Text da. |
| `Card(title, text)` | Umrandeter Bereich mit Ueberschrift und optionalem Einleitungstext, Inhalt als Kinder. |
| `TextField(FieldSpec)` | Sichtbare Beschriftung, Hinweis und Fehler ueber `aria-describedby` zugeordnet; ein Fehler setzt `aria-invalid`. |
| `Dialog(DialogSpec)` | Natives `<dialog>` mit Titel, Inhalt als Kinder und Schliessen-Schaltflaeche; oeffnet ueber eine Schaltflaeche mit `DialogTrigger(id)`. |

Festlegungen (Spezifikation 11.7, vom Product Owner bestaetigt):

- **Beispielseite (O-29):** Eine datenfreie Vorschau aller Komponenten stand
  bis Schritt 6 unter dem Dashboard-Platzhalter, fuer beide Rollen und
  Sprachen; die Beispiele waren deaktiviert (ausser dem Dialog) und riefen
  das Backend nicht auf. Mit Schritt 6 (#55) ist sie entfallen; die
  visuelle Pruefung der Komponenten erfolgt seitdem am Dashboard und an der
  Regenvorhersage.
- **Tokens (O-30):** Statusfarben Erfolg, Warnung und Fehler mit Flaeche und
  Rand fuer beide Themes, Abstaende `--space-1` bis `--space-6` (4 bis 24 px),
  Radien `--radius-control` (7 px), `--radius` (10 px) und `--radius-dialog`
  (12 px). Unter `75rem` sind Bedienelemente mindestens 44 px hoch und breit
  und Eingaben nutzen 16 px Schrift (kein Zoom unter iOS).
- **Dialoge (O-31):** `showModal()` haelt den Fokus im Dialog; Escape und
  Schliessen loesen keinen Schreibaufruf aus; `app.js` gibt den Fokus an die
  ausloesende Schaltflaeche zurueck.

Automatisch geprueft: Markup und Zuordnungen der Komponenten
(`components_test.go`), Schriftgroessen nur aus `--fs-*`-Tokens, Kontraste
beider Themes nach V06 und Touch-Regeln nach V03 (`css_test.go`) sowie Oeffnen
und Fokus-Rueckgabe der Dialoge (`test/viewer/app.test.js`). Die visuelle
Pruefung auf den Referenzgroessen und in beiden Themes hat der Product Owner
am 2026-12-10 abgenommen; die Gesamtabnahme folgt in Schritt 11.

## Dashboard und Wetter

Plan Schritt 6 (#55); Festlegungen O-32 bis O-35 (Spezifikation 11.7, vom
Product Owner bestaetigt). Das Dashboard (`/`) zeigt Zonen mit Ventil in der
Reihenfolge des Backends mit Name, Aktivstatus, letzter Bewaesserung (relativ),
Bodenfeuchtigkeit und manuellem Start oder Stopp, dazu
den globalen Stopp mit Bestaetigungsdialog. Unter System > Services stehen
die getrennten Statusanzeigen fuer REST, Live-Verbindung (WebSocket),
Wetterdienst, MQTT und Wintersperre (V07). Die Statusleiste zeigt den
WebSocket-Verbindungszustand auf allen normalen Viewer-Seiten.

- **Zonenfilter und Kachel (O-50):** Ein Ventil liegt bei `loxone` mit
  nicht leerem `loxone_output` oder `tasmota` mit nicht leerem
  `tasmota_topic` vor; Leerraum allein zaehlt als leer. Andere Zonen werden
  ausgeblendet, ausser sie laufen oder der Ventilzustand ist unsicher. Admins
  sehen die Anzahl ausgeblendeter Zonen mit Link nach `BASE_PATH/setup#zones`;
  ohne sichtbare Zonen erscheint ein eigener Leertext. Die Ventilzuordnung
  steht nur in der Zonenverwaltung, die wie die Planungseditoren alle Zonen
  behaelt. Unsichere Zonen bieten Stopp an, auch bei inaktivem Status; bei
  ungueltigem oder fehlendem Ziel kann das Backend den Stopp ablehnen.
  Letzte Bewaesserung und Feuchte sind in der kompakten Kachel fuer
  Screenreader beschriftet; deaktivierte Feuchte entfaellt.
- **Pause der Automatik (#117, O-56):** „Automatik pausieren“ oeffnet einen
  Dialog mit 24, 48 und 72 Stunden sowie freiem Zeitraum, fuer beide Rollen.
  Eine laufende oder geplante Pause steht als Hinweis ueber den Zonen, mit
  „Pause beenden“ bzw. „Pause verwerfen“. Freie Zeiten gehen ohne Offset an
  das Backend und gelten in dessen Zeitzone. Fehler erscheinen im Dialog.
- **Start und Stopp:** Start ist genau ein `POST /api/zones/{id}/start` mit
  `{}` (Backend-Standarddauer), Stopp ein `POST .../stop` ohne Body, jeweils
  mit CSRF-Header und ohne automatische Wiederholung. Die Rueckmeldung nennt
  den angenommenen Auftrag, keine Ausfuehrung; liefert das Backend
  `confirmed`, wird die Geraetebestaetigung bzw. ihr Ausbleiben genannt. HTTP
  `423` erscheint als Sperre durch die Wintersperre. Ventile mit
  `valve_state: "uncertain"` (BE-02) sind auf der Zonenkarte gekennzeichnet;
  `zone_error`-Ereignisse erscheinen als Fehler mit REST-Abgleich.
- **Globaler Stopp:** nur nach Bestaetigung im Dialog (O-31)
  `POST /api/operations/stop-all`; die Rueckmeldung wertet `zones_stopped`,
  `sequences_stopped`, `unconfirmed_zones` und bei `502` `failed_zones` aus.
  Der Dialog nennt die Grenzen: kein garantierter Not-Aus (O-35).
- **Wetter:** aktuelle Werte, Standort, Provider, Regen der letzten 24/48 h,
  Datenstand des Backends und der Regelstatus aus `restriction` von
  `GET /api/weather/status` (BE-12), ausdruecklich nur fuer die Wetterregeln,
  getrennt von der Wintersperre. Der Regelstatus bleibt sichtbar, wenn
  `GET /api/weather/complete` scheitert. Regenwarnung bei
  `rainAmountForecastMm >= Schwellwert` (Rueckfall `rainAmountNext24h`), mit
  einer Nachkommastelle und dem Prognosehorizont.
- **Bewaesserungsfaktor (#115, O-58):** Nur bei eingeschaltetem Wetterfaktor
  steht in der Karte der Wetterregeln der aktuelle Faktor mit Verdunstung,
  Regen und Referenzwert (`GET /api/weather/irrigation-factor`). Gilt
  stattdessen der Saisonfaktor, steht dort der Grund.
- **Prognosefenster:** `forecast.dailyPeriods` (BE-09) als rollierende
  Fenster "Naechste 24 h", "24–48 h", "48–72 h" mit Zeitraum; fehlende Werte
  "Keine Angabe", nie 0 %; Fenster unter 24 Stunden als unvollstaendig. Ohne
  `dailyPeriods` (Node-Backend) erscheinen die ersten drei Werte von
  `forecast.daily` als Heute/Morgen/Uebermorgen mit dem Hinweis, dass sie
  nicht gekennzeichnet sind (O-34).
- **24-h-Uebersicht:** ein- und ausblendbar (`<details>`), erste 24 Werte von
  `forecastHourly.precipitation` mit Uhrzeit, Summe und Einstufung nach 4.4;
  fehlende Stundenwerte bleiben "—" und die Summe gilt als unvollstaendig.
- **Manuelles Aktualisieren:** `POST /api/weather/refresh`, danach
  `GET /api/weather/complete`. Die Oberflaeche verspricht keinen neuen
  Providerabruf, weil das Backend aus dem Cache antworten kann.

Die Regenkonfiguration liest der Viewer serverseitig aus
`GET /api/settings/config` (Admin-Endpunkt); `BASE_PATH/dashboard/weather-config`
gibt beiden Rollen nur `rainThresholdMm`, `forecastDays` und den globalen
Schalter `moistureEnabled` weiter, ohne Provider- oder Zugangsdaten
(O-11, O-32). Die Hilfe verwendet denselben Endpunkt fuer den MQTT-Hinweis.

**Auslieferung und Aktualisierung (8.2, O-33, O-52):** Die Seite kommt mit
Zonen, Wintersperre und Wetter vom Server. Der Viewer liest das Backend dafuer
parallel und ohne Zwischenspeicher und wartet hoechstens 1 Sekunde; was fehlt,
erscheint als "Wird geladen" und wird nachgeladen. Der Wetterabruf laeuft
dabei weiter (gemeinsam fuer alle Seiten), weil das Backend einen Abbruch als
Ausfall des Wetterdienstes wertet. Die Darstellung liegt allein in
`dashboard.templ`; `dashboard.js` holt dieselben Abschnitte ueber
`BASE_PATH/fragments/dashboard/zones` bzw. `.../weather` und ersetzt nur
Elemente mit `data-part`, deren Inhalt sich geaendert hat. Zonen,
Wintersperre und Pause: alle 30 Sekunden, nach Aktionen sofort und nach etwa 2 Sekunden,
bei `zone_update`, `moisture_update` und `zone_error` sowie nach Verbindungsauf-
und -abbau. Wetter: alle 5 Minuten. Scheitert der Abruf der Zonen, bleibt der
letzte Stand mit Fehlermeldung stehen. Uhrzeiten stehen in der Zeitzone des
Viewers (`TZ`, im Image `Europe/Vienna`); sie muss der des Backends
entsprechen.

Live-Ereignisse kommen ueber die seitenuebergreifende WebSocket-Verbindung der
Statusleiste (`services.js`, Ereignis `viewer:live`), die beim Seitenwechsel
bestehen bleibt. Nach Verbindungsabbruch oder Close-Code `1013` verbindet sie
sich nach 5 Sekunden neu; nach `1008` oder `401` fuehrt die Seite zur Anmeldung
(O-25). Beim Verlassen des Dashboards (HTMX-Navigation) enden dessen Timer; nach
Ruhezustand oder Tab-Wechsel werden Verbindung und Daten erneuert.
Die Services-Seite fragt REST, Wetter, MQTT und Wintersperre alle 30 Sekunden
ab; MQTT wird auch nach `mqtt_status` aktualisiert.

Die Seite `/rain` (6.1) kommt ebenso fertig vom Server, aus denselben Daten wie
das Dashboard (`GET /api/weather/complete`). Auf Knopfdruck folgen
`POST /api/weather/refresh` und das Fragment `BASE_PATH/fragments/dashboard/rain`,
ohne periodischen Abruf; der Knopf ist waehrenddessen gesperrt. Sie zeigt Standort,
Provider, Datenstand, aktuelle Temperatur, Luftfeuchtigkeit und Wind, die
Summe der ersten 24 Werte, eine Tabelle mit Niederschlag, Wahrscheinlichkeit,
Temperatur, Luftfeuchtigkeit und Wind je Stunde sowie den Zeitpunkt der
letzten Aktualisierung durch die Seite. Die Analyse nennt Summe, Einstufung,
den ersten Niederschlag ueber 0,1 mm und bei mehr als 5 mm den staerksten
Wert, jeweils mit der echten Uhrzeit des Eintrags statt eines relativen
Index. Fehlende Stundenwerte (z. B. OpenWeatherMap) erscheinen als "keine
stuendlichen Daten", nicht als leere Prognose.

Automatisch geprueft: Handler-Tests fuer beide Ansichten, Rollen,
Unterpfad und den Konfigurationsfilter einschliesslich JSON-Fehlern ohne
Backend-Aufruf (`dashboard_test.go`); Darstellung von Zonen, Wintersperre,
Regenwarnung, Prognosefenstern und fehlenden Werten sowie langsames oder
fehlendes Backend (`dashboard_render_test.go`); Browser-Tests mit Node fuer den
Austausch geaenderter Teile, Fokus, Live-Ereignisse, Start/Stopp mit CSRF,
Wintersperre, globalen Stopp mit Teilergebnissen und Wetter-Refresh
(`test/viewer/dashboard.test.js`). Die visuelle
Pruefung auf den Referenzgroessen und in beiden Themes hat der Product Owner
am 2026-12-10 abgenommen; die Gesamtabnahme folgt in Schritt 11.

## Verlauf (Laufhistorie)

Seite `BASE_PATH/runs` fuer beide Rollen (#118, O-55,
[Spezifikation 6.5](WEB-GUI-SPEZIFIKATION.md#65-verlauf-laufhistorie)).
Quelle ist `GET /api/runs` (BE-11); die Namen kommen aus `GET /api/zones`,
`/api/sequences` und `/api/schedules`. Fehlen sie oder wurde etwas geloescht,
steht dort die Nummer.

- **Ergebnis:** Zustand des Backends. Ein `completed` ohne ausgefuehrten
  Schritt (z. B. taegliche Pruefung bei Wintersperre oder Regen) heisst
  „Entfallen“. Meldet das Backend nur, dass Schritte fehlgeschlagen sind, und
  haben diese denselben Grund, steht dieser Grund in der Zeile.
- **Faktor (#115):** Die Details nennen den Faktor der Dauer und ob er aus
  Wetter oder Saison stammt, bei einem Rueckfall auch den Grund.
- **Gruende:** Das Backend liefert deutsche Texte. `runs_view.go` uebersetzt
  die bekannten; unbekannte, etwa Netzwerkfehler, erscheinen unveraendert. Ein
  Test prueft, dass die uebersetzten Texte im Backend noch vorkommen. Entfiel
  die taegliche Pruefung wegen Wetter oder Pause, steht statt des allgemeinen
  Texts der konkrete Grund mit Werten aus `result.weather` und
  `result.pausedUntil`, z. B. „Regen erwartet: 8,4 mm in 2 Tagen, Schwelle
  5 mm“. Aeltere Laeufe ohne diese Angaben behalten den allgemeinen Text.
- **Filter:** `?zone=<ID>&result=<Ergebnis>&limit=<Anzahl>`; unbekannte Werte
  werden ignoriert. Die Zonenauswahl enthaelt auch geloeschte Zonen, die in der
  Historie noch vorkommen, und ist nach Namen sortiert, Zahlen nach ihrem Wert
  („Zone 2“ vor „Zone 10“).
- **Aktualisierung:** `runs.js` holt `BASE_PATH/fragments/runs` alle 60 Sekunden,
  waehrend eines Laufs alle 10 Sekunden, sowie bei `zone_update`, `zone_error`
  und Verbindungsauf- und -abbau, und ersetzt nur geaenderte Laeufe.
  Aufgeklappte Einzelheiten und Fokus bleiben. Bei einem Fehler bleibt der
  letzte Stand mit Meldung stehen; im Hintergrund ruht der Abruf.
- **Grenzen:** 30 Tage, hoechstens 500 abgeschlossene Laeufe; nur geplante
  Dauer je Zone; Zeitplaene und Feuchte-Automatik, die wegen Wetter,
  Wintersperre oder Pause nicht starten, stehen nur im Log.

**Geprueft:** Darstellung aller Ausloeser und Ergebnisse, Filter, Rollen,
Unterpfad und fehlende Daten (`runs_test.go`); Aktualisierung, Filter in der
URL und Sitzungsende (`test/viewer/runs.test.js`).

## Planung und Administration

Schritt 7 des Implementierungsplans (#57). Festlegungen O-39 bis O-42 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen)
(vom Product Owner bestaetigt 2026-12-10). Die Ventilsteuerung (#89, #92)
folgt O-46 bis O-49 (vom Product Owner bestaetigt 2026-12-12); O-46 ersetzt
O-42.

- **Sequenzen** (`BASE_PATH/sequences`, 5.1): Schritte in gespeicherter
  Reihenfolge mit Zonenname (unbekannte Zone als „Zone {id}“), Schrittanzahl
  und Summe der Basislaufzeiten. Beide Rollen starten eine Sequenz nach einem
  Bestaetigungsdialog; die Meldung nennt `run_id` und dass der Start nur
  angenommen ist. Admins erstellen, bearbeiten und loeschen. Jede Zone kommt
  hoechstens einmal vor, Laufzeit 1 bis 60 Minuten; die Reihenfolge ist die
  Ausfuehrungsreihenfolge.
- **Zeitplaene** (`BASE_PATH/schedules`, 5.2): Uhrzeit, Wochentage,
  Sequenzname, Summe der Basislaufzeiten und Aktivstatus. Admins erstellen,
  bearbeiten, aktivieren/deaktivieren (partielles `PUT` mit `enabled` 0/1)
  und loeschen. `days` geht als JSON-String (`"[1,3,5]"`), der Aktivstatus
  bleibt beim Bearbeiten erhalten. Der naechste Termin steht nur mit
  bekannter Zeitzone des Zeitplaners (`GET /api/scheduler/timezones`) da,
  sonst „Unbekannt“. Zeitplaene werden hier nicht manuell gestartet.
- **Einstellungen** (`BASE_PATH/setup`, nur Admins, 5.3 bis 5.9):
  Wetter testen und erst nach erfolgreichem Test derselben Werte speichern;
  leerer API-Schluessel behaelt den gespeicherten (das Backend liefert ihn
  nie aus, das Feld wird nie vorbelegt). Loxone-Host nur lesend mit
  Verbindungstest. Zonennamen mit eigener Schaltflaeche (nur `zones`),
  Standarddauer sofort per `PUT`, Loxone- oder Tasmota-Zonen anlegen und
  Steuerung im Dialog bearbeiten (bei laufender Zone gesperrt). Tasmota-Topic
  ohne `/`, `+`, `#`, Relais 1 bis 32; „Geraet pruefen“ fragt nur den Status
  ab und schaltet nicht. Loeschen nach Bestaetigung. Dashboard-Zonenkarten
  zeigen die Zuordnung auch fuer Benutzer ohne Admin-Rolle.
  Wintersperre sofort (kein globaler Stopp),
  zwoelf saisonale Faktoren in Prozent, Daily-Check in beiden Modi,
  MQTT-Status und Basis-Topic nur lesend (`IRRIGATION_MQTT_*`), Feuchte-Schwellen
  und Automatik je Feld, Datenexport mit Serverpfad (kein Download, kein
  Import).

  Im Reiter „Sensoren“ schaltet die globale Bodenfeuchteoption
  (standardmaessig aktiviert) Sensorfunktionen ein oder aus. Bei deaktivierter
  Option verschwinden Bodenfeuchte und zugehoerige Einstellungen im Dashboard,
  Wall-Panel, in der Einrichtung und aus dem MQTT-Hinweis der Hilfe.
  Gespeicherte Messwerte und Zoneneinstellungen bleiben erhalten.

  Im Reiter „Anlage“ steht der Sollwert fuer `PulseTime` der Tasmota-Relais
  in Minuten (1 bis 1080, Standard 15, O-54). Er ist nur der Vergleichswert
  der taeglichen Pruefung im Backend; der Viewer stellt nichts am Geraet ein.
  Abweichungen stehen im Log.

  Im Reiter „Bewaesserung“ stehen unter den saisonalen Faktoren die
  Einstellungen des Wetterfaktors (#115, O-58): ein/aus, Zeitraum,
  Referenzwert und Obergrenze, gemeinsam gespeichert. „Referenzwert
  vorschlagen“ traegt den Vorschlag fuer den gespeicherten Standort nur in
  das Feld ein. Darunter steht der aktuelle Wert mit den gespeicherten
  Einstellungen, auch bei ausgeschaltetem Wetterfaktor.

  Ebenfalls im Reiter „Anlage“ steht die Auswahl der Benachrichtigungen
  (#116, O-57): Ventilfehler, Wetterausfall, unterbrochener Lauf und
  Daily-Check. „Testnachricht senden“ ist nur aktiv, wenn im Backend
  `IRRIGATION_APPRISE_URL` gesetzt ist. Die Empfaenger zeigt und aendert der
  Viewer nicht; sie stehen nur in Apprise.

Alle Schreibaufrufe laufen mit CSRF-Token ueber die Positivliste des Viewers
(Admin-Pfade serverseitig gesperrt fuer `irrigation-users`); Fehler des
Backends werden angezeigt, nichts wird automatisch wiederholt. Bestaetigungen
nutzen den nativen Dialog nach O-31 (`static/confirm-dialog.js`).
Die Zonenverwaltung liegt im Reiter „Zonen“ und kennzeichnet Zonen ohne
Ventilzuordnung mit „Kein Ventil“. Die Feuchteeinstellungen bleiben unter
„Sensoren“, Wintersperre, saisonale Faktoren und Daily-Check unter
„Bewaesserung“. Die Reiterfolge ist Anlage, Zonen, Wetter, Sensoren,
Bewaesserung, Daten & Wartung. Die Reiterwahl steht im URL-Fragment
(z. B. `#zones`); ohne oder mit unbekanntem Fragment ist „Anlage“ gewaehlt
(O-51).
Solange der Reiter „Zonen“ sichtbar oder
der Steuerungsdialog offen ist, aktualisiert der Viewer die Sperre laufender
Zonen alle 10 Sekunden; ein fehlgeschlagener Abruf sperrt die Schaltflaechen
und wird einmal gemeldet. Bekannte Backend-Meldungen zu Steuerung und
Geraetetest (z. B. „MQTT nicht verbunden“, „Timeout - Keine Antwort“,
ungueltiges Topic oder Relais) erscheinen in der Sprache der GUI; ein Test
haelt die Zuordnung mit den Texten des Go-Backends gleich.
Der Viewer prueft die Zonensperre vor dem Speichern erneut; da das Backend
die Aenderung nicht atomar mit einem gleichzeitigen Zonenstart sperrt, ist
dies keine Absicherung gegen konkurrierende API-Aufrufe.
Eine aktive MQTT-Altzone kann wegen O-47 nicht im Viewer umgestellt werden;
hierzu muss die Backend-API gemaess #88 verwendet und die Zone danach
gestoppt werden.
Die Planungsseiten werden beim direkten Aufruf und nach HTMX-Navigation
initialisiert; wiederholte Navigationsereignisse starten keine doppelten
Ladevorgaenge.

**Geprueft:** Handler-Tests fuer beide Sprachen, Rollen (keine
Erstellen-Schaltflaeche fuer `irrigation-users`), Unterpfad, Dialoge und
doppelte Attribute; Node-Tests fuer die Anfragevertraege A07 bis A18
(`test/viewer/planning.test.js`, `test/viewer/setup.test.js`). Die visuelle
Pruefung und die Bedienung gegen ein echtes Backend hat der Product Owner am
2026-12-10 abgenommen; die Gesamtabnahme folgt in Schritt 11.

**Anfangsdaten (O-53):** Sequenzen, Zeitplaene, Services und Einstellungen
enthalten die ersten Backend-Antworten als JSON (`initial.go`, Element
`#initial-data`). Die Skripte lesen sie ueber `initial-data.js` je einmal und
fragen nur Fehlendes ab; der Viewer wartet darauf hoechstens 1 Sekunde. Alle
Seitenskripte werden einmal im Kopf der Seite geladen und richten jede per HTMX
eingesetzte Seite selbst ein. Skripte im Seiteninhalt liefen bei jedem Wechsel
erneut und scheiterten an doppelten Deklarationen.

## Logs, Hilfe und API-Dokumentation

Schritt 8 des Implementierungsplans (#58). Festlegungen O-43 bis O-45 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen)
(vom Product Owner bestaetigt 2026-12-10).

Systemlogs (`BASE_PATH/logs`, nur Admins) laden `GET /api/logs?lines=N` mit
50, 100, 200 oder 500 Zeilen (Vorgabe 100). Die Suche filtert lokal und ohne
Backend-Aufruf nur den geladenen Ausschnitt; Auto-Refresh ist anfangs aus und
laedt bei Aktivierung alle fuenf Sekunden, beim Verlassen der Seite endet der
Timer. „Ansicht leeren“ veraendert weder Backend-Logs noch den lokalen Cache;
erneutes Filtern oder Aktualisieren zeigt die Zeilen wieder. Die Zeilen
bleiben in Backend-Reihenfolge, werden als Text gerendert (kein HTML) und wie
im Bestand gross-/kleinschreibungsgenau nach den Markern aus Spezifikation
6.2 klassifiziert. Nach Sitzungsende (`401`) fuehrt die Seite zur Anmeldung.

Die Hilfe (`BASE_PATH/help`, beide Rollen) deckt Funktionsuebersicht, Loxone,
MQTT, API-Nutzung, Automatik und Fehlerbehebung auf Deutsch und Englisch ab
und beschreibt die Vertraege des Go-Backends (Loxone-Schaltbefehl, MQTT-Topics
unter dem Basis-Topic, Zugriff ueber `BASE_PATH/api` mit Positivliste, Port
8030 nur im LAN). Den Link zur API-Dokumentation sehen nur Admins.

Swagger UI (`BASE_PATH/api-docs`, alternativ `BASE_PATH/docs/swagger-ui.html`)
und die OpenAPI-Datei (`BASE_PATH/docs/openapi.yaml`) sind Admins
vorbehalten (`403` sonst). Swagger UI 5.36.0 liegt im Viewer
(`static/swagger-ui-bundle.js`, `static/swagger-ui.css`, Lizenz
`static/SWAGGER-UI-LICENSE.txt`); es wird nichts von fremden Servern geladen
und die normale CSP (`'self'`) gilt auch hier (O-43). Der Viewer bettet die
kanonische Datei `api/openapi.yaml` ein und liefert sie unveraendert aus
(O-45). Das Backend liefert die Datei nicht aus. Ihre
Beispiele koennen veraltet sein, die tatsaechlichen
Backend-Routen und die Viewer-Positivliste haben Vorrang.

„Try it out“ geht unabhaengig vom `servers`-Eintrag der Datei immer an
`BASE_PATH/api` desselben Viewers, Schreibaufrufe tragen den CSRF-Token; es
gelten Positivliste und Rollenpruefung der GUI (O-44). Nicht freigegebene
Endpunkte liefern deshalb `403`, auch wenn die Dokumentation sie beschreibt.

Swagger UI aktualisieren: `npm pack swagger-ui-dist@<Version>`, daraus
`swagger-ui-bundle.js` und `swagger-ui.css` unveraendert nach
`internal/viewer/web/static/` kopieren und Versionsangabe sowie Lizenztexte
(`LICENSE`, `NOTICE`, `swagger-ui-bundle.js.LICENSE.txt`) in
`SWAGGER-UI-LICENSE.txt` erneuern.

Automatisierte Pruefungen: Handler-Tests fuer Sprachen, Admin-Rollen, Root-
und Unterpfad, CSP ohne fremde Herkunft, lokale Swagger-Dateien, den
geschuetzten OpenAPI-Abruf und die unveraenderte Auslieferung der
eingebetteten Datei `api/openapi.yaml`;
`test/viewer/logs.test.js` fuer Laden, Reihenfolge, Marker (auch
Gross-/Kleinschreibung), lokales Filtern, Leeren und den optionalen Timer;
`test/viewer/swagger.test.js` fuer den Abruf der OpenAPI-Datei, das Laden des
Bundles aus `BASE_PATH/static` und die Umleitung von „Try it out“ mit CSRF.
Im Browser geprueft (Chrome, 2026-12-10): Swagger UI laedt unter der strikten
CSP ohne Konsolenfehler und ohne fremde Anfragen, auch nach Navigation aus
einer anderen Seite; GET und POST ueber „Try it out“ gehen durch den Viewer.
Die visuelle Pruefung (hell und dunkel) und die Bedienung gegen ein echtes
Backend hat der Product Owner am 2026-12-10 abgenommen.

## Betrieb

Schritt 10 des Plans (Images, Compose und Deployment). Festlegungen O-36 bis
O-38 in [Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen);
O-36 (Compose und Hostbindungen), O-37 (Veroeffentlichung) und O-38 (Umfang
der Image-Pruefung) vom Product Owner bestaetigt 2026-12-10.

### Images

| Image | Inhalt |
|---|---|
| `ghcr.io/noschvie/smart-irrigation-service` | Go-Backend (`Dockerfile`) |
| `ghcr.io/noschvie/smart-irrigation-viewer` | Viewer (`Dockerfile.viewer`) |

Beide entstehen im Release-Workflow aus demselben Commit, jeweils als ein
Manifest fuer `linux/amd64` und `linux/arm64`, und tragen dieselben Tags
([RELEASE.md](RELEASE.md)): `edge`, `sha-<commit>` und `development` bei jedem
Push auf `development`, `YYYY.MM.DD` (ohne `v`) und `latest` beim Release.
**Viewer und Backend mit gleichem Tag gehoeren zusammen** (O-14); die
Release-Notizen nennen beide Images. Im Betrieb den Digest aus der
Zusammenfassung des Workflow-Laufs pinnen oder beide Dienste ueber
`IRRIGATION_IMAGE_TAG` auf dieselbe Version setzen.

Jedes gepushte Viewer-Image wird auf beiden Plattformen gestartet (arm64
emuliert mit QEMU) und mit `test/viewer/image-check.sh` geprueft:
Architektur, Version, Benutzer `1000:1000` (ohne Root, #97), kein Start ohne Keycloak-Issuer
oder mit einer Callback-URL ausserhalb von `BASE_PATH`, Start mit
read-only Dateisystem gegen eine simulierte Keycloak-Gegenstelle,
`/healthz` im Root und unter `BASE_PATH`, Weiterleitung anonymer Aufrufe ueber
`BASE_PATH/auth/login` zum Keycloak-Anmeldeendpunkt, Cookie auf `BASE_PATH`
begrenzt, `401` fuer anonyme REST- und WebSocket-Aufrufe und eingebauter
Healthcheck `healthy`. Dasselbe Skript laeuft in der CI fuer jeden Pull
Request (Job "Viewer image"). Das Image enthaelt keine Konfiguration und
keine Secrets; alles kommt zur Laufzeit aus `IRRIGATION_*`.

Das Skript laesst sich auch auf dem Zielrechner ausfuehren (etwa auf einem
Raspberry Pi mit arm64). Der Container laeuft dabei im Host-Netz und braucht
zwei freie Hostports, die per Umgebungsvariable einstellbar sind:

| Variable | Standard | Bedeutung |
|---|---|---|
| `VIEWER_PORT` | `8080` | Port des Viewers; das Skript setzt dafuer `IRRIGATION_VIEWER_LISTEN_ADDR=:VIEWER_PORT` im Container und passt Callback-URL und Pruefungen an |
| `KEYCLOAK_PORT` | `18081` | Port der simulierten Keycloak-Gegenstelle (`test/viewer/keycloak_mock.py PORT`) |

```sh
docker pull ghcr.io/noschvie/smart-irrigation-viewer:edge
VIEWER_PORT=8090 test/viewer/image-check.sh \
  ghcr.io/noschvie/smart-irrigation-viewer:edge linux/arm64 <version>
```

`<version>` ist die Ausgabe von `docker run --rm IMAGE version`. Es reicht
nicht, nur die URLs im Skript zu aendern: Der Viewer lauscht im Host-Netz auf
`IRRIGATION_VIEWER_LISTEN_ADDR`, und ein schon belegter Port laesst den Start
scheitern. Die CI prueft arm64 mit den Ports 8090 und 18082, amd64 mit den
Standardwerten.

Nach dem ersten Push ist das neue ghcr-Paket `smart-irrigation-viewer` privat.
Der Product Owner stellt es einmalig unter *Package settings* auf *Public*
(wie `smart-irrigation-service`), damit es ohne Anmeldung geladen werden
kann.

### Compose

Die [`docker-compose.yml`](../docker-compose.yml) des Repositorys enthaelt
den Viewer als Profil `viewer` (O-17, O-36). Ohne Profil startet wie bisher nur
das Backend.

```sh
cp .env.example .env    # Werte eintragen; .env nie einchecken
docker compose --profile viewer pull
docker compose --profile viewer up -d
```

| Variable in `.env` | Standard | Bedeutung |
|---|---|---|
| `IRRIGATION_IMAGE_TAG` | `latest` | Tag beider Images (gleiche Version) |
| `USER_ID`, `GROUP_ID` | `1000` | Benutzer und Gruppe beider Container (#97); `volumes/data` und `volumes/config` muessen ihnen gehoeren |
| `IRRIGATION_LAN_ADDR` | `0.0.0.0` | Hostadresse fuer Port 8030 (REST, **ohne Anmeldung**); auf die LAN-Adresse des Hosts setzen |
| `IRRIGATION_WS_HOST_ADDR` | `0.0.0.0` | Hostadresse fuer den Backend-WebSocket 3001; mit Viewer `127.0.0.1` |
| `IRRIGATION_VIEWER_HOST_ADDR` | `127.0.0.1` | Hostadresse des Viewers fuer den Reverse-Proxy |
| `IRRIGATION_VIEWER_HOST_PORT` | `8080` | Hostport des Viewers |
| `IRRIGATION_BASE_PATH`, `IRRIGATION_OIDC_*` | siehe [Umgebungsvariablen](#umgebungsvariablen) | werden an den Viewer durchgereicht |
| `IRRIGATION_VIEWER_LOG_LEVEL` | `info` | `IRRIGATION_LOG_LEVEL` des Viewers |

Der Viewer erreicht REST (`http://smart-irrigation:3000`) und WebSocket
(`ws://smart-irrigation:3001`) des Backends im Container-Netz
`irrigation-network`; der Browser spricht nur mit dem Viewer (same origin).
Ohne Viewer-Profil ist nur die API erreichbar, keine Oberflaeche.
Die Vorlage `.env.example` zeigt den Betrieb mit Viewer:
WebSocket-Port nur auf dem Host selbst (aus dem Netz nicht erreichbar,
Abnahme D03), Port 8030 nur auf der LAN-Adresse, Viewer nur fuer einen Proxy
auf demselben Host. Laeuft der Proxy auf einem anderen Rechner,
`IRRIGATION_VIEWER_HOST_ADDR` auf die LAN-Adresse setzen und den Port per
Firewall auf den Proxy beschraenken.

Das Backend liefert keine alte GUI oder altes Wall-Panel mehr aus. Bestehende
Links muessen auf die Viewer-Routen umgestellt werden; das Wall-Panel liegt
unter `BASE_PATH/wall-panel`.

### Logs an den phylax-syslog-service

Der Viewer schreibt sein Log als JSON auf stdout und Meldungen ab `ERROR` auf
stderr, wie das Backend (#95); der Syslog-Treiber sendet sie als `err` (3),
alles andere als `info` (6). Den
Docker-Syslog-Treiber setzt eine `docker-compose.override.yml` neben der
Compose-Datei, mit dem Servicenamen `smart-irrigation-viewer` (Backend:
`smart-irrigation`), der zugleich Containername und Tag ist:

```yaml
services:
  smart-irrigation-viewer:
    logging:
      driver: syslog
      options:
        syslog-address: "udp://<host-des-phylax-syslog-service>:514"
        syslog-format: rfc5424
        tag: smart-irrigation-viewer
```

`syslog-address` ist die IP-Adresse oder der Hostname des Rechners mit dem
phylax-syslog-service, kein Compose-Servicename. Vollstaendiges Beispiel fuer
beide Dienste, die Alternative `daemon.json` und der Hinweis zur Severity
(nur Fehler als `err`): [Backend-Plan 3.1](BACKEND-IMPLEMENTIERUNGSPLAN.md#31-logging-ueber-den-phylax-syslog-service).

### Ungeschuetzter LAN-Zugang (Stufe 1)

**Port 8030 hat keine Anmeldung.** Die REST-API umgeht dort
Keycloak und Rollen; das ist die bewusst akzeptierte Ausnahme der Stufe 1
(Spezifikation 11.8, O-10, O-13). Sie endet erst mit Schritt 12
(Service-Accounts). Bis dahin gilt:

- Port 8030 nie per Portweiterleitung des Routers und nie ueber den
  Reverse-Proxy veroeffentlichen.
- `IRRIGATION_LAN_ADDR` auf die LAN-Adresse setzen. Die Bindung allein
  begrenzt nur das Interface. Hat der Host eine oeffentliche Adresse oder
  ein Interface in einem fremden Netz, zusaetzlich in der Kette
  `DOCKER-USER` filtern (Docker umgeht `ufw` fuer veroeffentlichte Ports),
  z. B. nur das LAN `192.168.1.0/24` zulassen:

  ```sh
  iptables -I DOCKER-USER -p tcp -m conntrack --ctorigdstport 8030 --ctdir ORIGINAL ! -s 192.168.1.0/24 -j DROP
  ```

Nachweis (Checkliste, in der eigenen Umgebung; vom Product Owner am
2026-12-10 durchgefuehrt, Ergebnis in Ordnung; Punkt 3 mit `https://` erst
zusammen mit dem HTTPS-Nachweis):

1. `ss -tlnp | grep -E ':(8030|3001|8080)\b'` zeigt 8030 nur auf der
   LAN-Adresse, 3001 und 8080 nur auf `127.0.0.1` (bzw. 8080 auf der
   Adresse fuer den Proxy).
2. Aus dem LAN: `curl -fsS http://<LAN-Adresse>:8030/api/health` antwortet;
   `curl http://<LAN-Adresse>:3001` scheitert.
3. Von ausserhalb (z. B. Mobilfunk): `http://<oeffentliche Adresse>:8030`
   und `:3001` sind nicht erreichbar; `https://<host><BASE_PATH>/api/zones`
   liefert ohne Anmeldung `401`.

### HTTPS-Proxy

TLS endet am Reverse-Proxy (z. B. Nginx Proxy Manager mit *Force SSL*), der
Viewer spricht intern HTTP auf Port 8080 (Spezifikation 11.9, wie beim Syslog
Viewer).

- **WebSocket:** Der Proxy muss Upgrades durchreichen (`Upgrade`- und
  `Connection`-Header) und darf ruhende Verbindungen nicht nach 60 Sekunden
  trennen. Nginx Proxy Manager: *Websockets Support* einschalten und unter
  *Advanced* `proxy_read_timeout 1h;` und `proxy_send_timeout 1h;` setzen.
- **Root-Betrieb:** eigener Host, z. B. `https://irrigation.example.org/`,
  `IRRIGATION_BASE_PATH` leer, Callback
  `https://irrigation.example.org/auth/callback`.
- **Unterpfad:** z. B. `https://home.example.org/irrigation/` mit
  `IRRIGATION_BASE_PATH=/irrigation` und Callback
  `https://home.example.org/irrigation/auth/callback`. Der Proxy reicht den
  Pfad **unveraendert** durch (kein Abschneiden von `/irrigation`); in Nginx
  Proxy Manager als *Custom Location* `/irrigation` mit Ziel
  `http://<host>:8080` ohne Pfad. Alle Links, Assets, API- und
  WebSocket-Aufrufe und das Sitzungscookie bleiben unter dem Unterpfad.
- **Callback:** `IRRIGATION_OIDC_CALLBACK_URL` muss auf
  `<BASE_PATH>/auth/callback` enden, sonst startet der Viewer nicht und nennt
  das erwartete Ende im Log. `IRRIGATION_OIDC_COOKIE_SECURE` bleibt `true`.
- **Keycloak-Client und Rollen:** wie unter
  [Anmeldung und Sitzungen](#anmeldung-und-sitzungen) beschrieben
  (*Valid redirect URIs* `https://<host><BASE_PATH>/auth/callback`,
  *Valid post logout redirect URIs* `https://<host><BASE_PATH>/`,
  *Web origins* `https://<host>`, Client-Rollen `irrigation-users` und
  `irrigation-admins` im ID-Token, Sitzungsdauer mindestens 48 Stunden).
- **Pruefung:** `https://<host><BASE_PATH>/healthz` antwortet ohne Anmeldung
  mit Status und Version; `https://<host><BASE_PATH>/` leitet zu Keycloak.

## Entwicklung

```sh
go generate ./internal/viewer/...   # templ-Dateien neu erzeugen (Ergebnis einchecken)
go test ./cmd/viewer ./internal/viewer/...
node --test test/viewer/*.test.js
go build -o viewer ./cmd/viewer

IRRIGATION_OIDC_ISSUER_URL=https://keycloak.example.org/realms/home \
IRRIGATION_OIDC_CLIENT_SECRET=secret \
IRRIGATION_OIDC_CALLBACK_URL=http://localhost:8080/auth/callback \
IRRIGATION_OIDC_COOKIE_SECURE=false ./viewer
```

Die Handler-Tests ersetzen die Anmeldung durch eine feste Identitaet
(`auth.Authenticator`) und pruefen Shell, Rollen, Sprache und Routen im Root
und unter `/irrigation`. Die OIDC-Tests verwenden eine simulierte
Keycloak-Gegenstelle. Die Tests der Backend-Anbindung verwenden simulierte
REST- und WebSocket-Gegenstellen und pruefen Positivliste, Rollen, CSRF,
Header-Filter, Origin, Fehlertexte und das Schliessen bei Sitzungsende,
Backend-Abbruch und Browser-Abbruch. Die CI prueft im Image zusaetzlich, dass
anonyme REST- und WebSocket-Aufrufe `401` erhalten.

## Aufbau

| Pfad | Inhalt |
|---|---|
| `cmd/viewer` | Startpunkt, Healthcheck, geordnetes Beenden |
| `internal/viewer/config` | Umgebungsvariablen und ihre Pruefung |
| `internal/viewer/auth` | OIDC Authorization-Code-Flow, serverseitige Sitzungen, CSRF, Identitaet und GUI-Rollen |
| `internal/viewer/i18n` | Sprachdateien und Sprachauswahl |
| `internal/viewer/web` | Routen, Unterpfad, Shell-Templates, Fachansichten (`dashboard.templ`), gemeinsame Komponenten (`components.templ`), statische Dateien, REST-Weiterleitung (`api.go`) und WebSocket-Weiterleitung (`ws.go`) |

## Herkunft

Shell, CSS-Tokens, Benutzermenue, Darstellungsumschaltung und
Unterpfad-Behandlung stammen aus dem Phylax Syslog Viewer
(`github.com/Noschvie/phylax-syslog-service`, `viewer/`,
AGPL-3.0-or-later) und tragen dort einen Herkunftsvermerk. Die Geist-Schriften
stehen unter der SIL Open Font License (`static/geist-OFL.txt`), HTMX unter
0BSD (`static/HTMX-LICENSE.txt`).
