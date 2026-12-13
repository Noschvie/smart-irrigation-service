# Release und Wartung

Arbeitszweig ist `development`; `main` erhaelt nur Releases (E-13). Images
entstehen nur in GitHub Actions und erst nach bestandenen
API-Konformitaetstests.

## Images (`.github/workflows/release.yml`)

Der Workflow baut zwei Images aus demselben Commit mit denselben Tags:
`ghcr.io/noschvie/smart-irrigation-service` (Go-Backend, `Dockerfile`) und
`ghcr.io/noschvie/smart-irrigation-viewer` (Web-GUI, `Dockerfile.viewer`,
[VIEWER.md](VIEWER.md#betrieb)). Viewer und Backend mit gleichem Tag gehoeren
zusammen; die Release-Notizen nennen beide. Staende ohne `Dockerfile.viewer`
(Release `v2026.12.09`) erhalten kein Viewer-Image. Die Tabelle nennt die
Tags am Beispiel des Backend-Images; fuer den Viewer gelten dieselben.

| Ausloeser | Images in `ghcr.io/noschvie/smart-irrigation-service` |
|---|---|
| Push auf `development` | `edge`, `sha-<commit>`, `development` |
| manueller Lauf mit `version` = `vYYYY.MM.DD` (z. B. `v2026.12.09`) | `YYYY.MM.DD` (ohne `v`, z. B. `2026.12.09`), `latest`; vorher CHANGELOG-Commit auf `development`, dazu Tag `vYYYY.MM.DD`, `main` per Fast-Forward auf den Stand, GitHub-Release mit generierten Notizen |
| woechentlich (Montag) oder manueller Lauf ohne `version` | Neubau von `edge` und des neuesten Release-Tags (gleicher Tag, neuer Digest) |
| Pull Request, der `release.yml`, `Dockerfile`, `Dockerfile.viewer` oder `test/viewer/image-check.sh` aendert | Probelauf ohne Push |

Jeder Lauf ausser dem Probelauf eines Pull Requests fuehrt zuerst
`conformance.yml` (Go-Pruefungen und API-Konformitaetstests) fuer den zu
bauenden Stand aus. Danach wird das Image fuer `linux/amd64` und `linux/arm64`
gebaut, gepusht und geprueft. Pull Requests testet `conformance.yml` selbst;
ein Push auf `development` startet die Tests nur ueber diesen Workflow, nicht
ein zweites Mal direkt.

Laufzeit: Die zeitabhaengigen Tests (`TestTiming*`) laufen als vier parallele
Jobs mit je eigener Testumgebung. Pushes auf `development` und Probelaeufe
bauen die Images mit dem Layer-Cache von GitHub Actions (`type=gha`, wie in
phylax-syslog-service); Releases und der woechentliche Neubau bauen ohne Cache
und frischen ihn auf. Basis-Images werden immer neu gezogen. Ein neuer Push auf
einen Pull Request bricht den laufenden Lauf des vorigen Commits ab.

Das Image enthaelt das Go-Backend (`cmd/irrigationd`,
[GO-BACKEND.md](GO-BACKEND.md)) aus dem `Dockerfile`. Node-Images werden von
GitHub nicht mehr gebaut oder veroeffentlicht. Release-Tags
aus der Zeit vor dem Go-Backend werden beim woechentlichen Lauf nicht neu
gebaut. Bis zum Abschluss der Portierung (Plan 4) ist das Go-Image nicht fuer
den Betrieb gedacht; `edge` und ein Release `vYYYY.MM.DD` zeigen den jeweiligen
Stand der Portierung.

Geprueft wird jedes gepushte Image: beide Architekturen im Manifest, Version,
Benutzer- und Gruppen-ID 1000 und ein Start mit read-only Root-Dateisystem und leerem
Volume, nach dem `GET /api/health` antwortet.

Das Viewer-Image wird nach dem Push auf beiden Plattformen (arm64 emuliert)
mit `test/viewer/image-check.sh` gestartet und gegen eine simulierte
Keycloak-Gegenstelle geprueft (Version, Benutzer ohne Root, Konfigurationsfehler,
`/healthz`, Anmeldeweiterleitung, `401` ohne Anmeldung, Healthcheck).
Nach dem ersten Push das ghcr-Paket `smart-irrigation-viewer` einmalig auf
*Public* stellen.

Release erstellen: Actions → Release → Run workflow, Branch `development`,
Version eintragen (z. B. `v2026.12.09`). Der Lauf bricht vor dem Bauen ab,
wenn die Version kein gueltiges Datum im Format `vYYYY.MM.DD` oder
`vYYYY.MM.DD.N` ist, der Tag schon existiert oder `main` kein Vorgaenger von
`development` ist. `main` wird nie per Force-Push geaendert.

### CHANGELOG

Neue Eintraege kommen waehrend der Entwicklung unter `## [Unreleased]`. Beim
Release fuehrt der Workflow `scripts/update-changelog-for-release.js` aus
(uebernommen aus phylax-syslog-service, angepasst an die Ueberschriften
`## [...]` dieses CHANGELOGs):

1. Unter `## [Unreleased]` entsteht die Ueberschrift
   `## [vYYYY.MM.DD] - YYYY-MM-DD`; der bisherige Inhalt von `Unreleased`
   gehoert damit zum Release, `Unreleased` ist wieder leer. Bei
   `vYYYY.MM.DD.N` steht das Datum ohne Folgenummer, die Version mit.
2. Der Workflow committet das als `chore: update CHANGELOG.md for <version>`
   direkt auf `development` (ohne Force; schlaegt fehl, wenn `development`
   sich inzwischen bewegt hat). Getestet, gebaut, getaggt und nach `main`
   gebracht wird genau dieser Commit.
3. Scheitern danach Tests oder Bau, bleibt der CHANGELOG-Commit stehen. Ein
   erneuter Lauf mit derselben Version erkennt die vorhandene Ueberschrift
   und macht ohne weiteren Commit weiter.

Lokal ausprobieren: `node scripts/update-changelog-for-release.js v2026.12.09`
(aendert `CHANGELOG.md`, danach mit `git checkout CHANGELOG.md` verwerfen).

Voraussetzung: Ein Schutz von `development` muss Pushes von
`github-actions[bot]` zulassen. Der Push mit `GITHUB_TOKEN` startet keinen
weiteren Workflow, ein `edge`-Image entsteht fuer diesen Commit also erst
beim naechsten Push oder woechentlichen Lauf.

## Versionsschema

Wie in `phylax-syslog-service` sind Versionen Daten (festgelegt 2026-12-09,
loest das geplante SemVer `v4.0.0` ab):

| Fall | Version | Beispiel |
|---|---|---|
| erstes Release eines Tages | `vYYYY.MM.DD` | `v2026.12.09` |
| weiteres Release am selben Tag | `vYYYY.MM.DD.N`, N ab 1 | `v2026.12.09.1`, `v2026.12.09.2` |

| Wo | mit oder ohne `v` | Beispiel |
|---|---|---|
| Git-Tag, GitHub-Release, CHANGELOG-Ueberschrift | mit `v` | `v2026.12.09` |
| Image-Tag, `org.opencontainers.image.version`, `irrigationd version` (per `-ldflags -X main.version`) | ohne `v` | `ghcr.io/noschvie/smart-irrigation-service:2026.12.09` |

- Wie in `phylax-syslog-service` und `semantic-knx-gateway` (dort per
  `docker/metadata-action` `type=match`, Gruppe ohne `v`; festgelegt
  2026-12-09). Ausserhalb von Releases meldet das Binary `edge-<commit>`,
  `pr-<commit>` oder lokal `dev`.
- Das Datum ist das Datum des Releases (UTC des Workflow-Laufs genuegt; der
  Workflow prueft nur, dass es ein gueltiges Kalenderdatum ist).
- Die Versionen sind kein SemVer (fuehrende Nullen, optional vierter Teil).
  Nichts im Repository wertet sie als SemVer aus: der Workflow prueft sie mit
  einem eigenen Ausdruck, das neueste Release findet
  `git tag --sort=-v:refname`, das Datum, Tagesfolge und zweistellige
  Folgenummern richtig ordnet (`v2026.12.09.10` nach `v2026.12.09.2`).
  Docker-Tags erlauben die Zeichen ohne Einschraenkung; `docker/metadata-action`
  mit `type=semver` wuerde sie ablehnen und wird hier nicht verwendet.

## Image-Name

Seit der Umbenennung des Repositorys in `smart-irrigation-service`
(2026-12-09) heisst das Image `ghcr.io/noschvie/smart-irrigation-service`.
GitHub benennt Container-Pakete beim Umbenennen nicht mit um: das alte Paket
`ghcr.io/noschvie/loxberry-smart-irrigation` bleibt mit seinen bisherigen
Images bestehen, erhaelt aber keine neuen mehr und kann nach der Umstellung
aller Installationen geloescht werden. Das neue Paket entsteht beim ersten
Push des Workflows; seine Sichtbarkeit (oeffentlich/privat) und die
Verknuepfung mit dem Repository sind danach in den Paket-Einstellungen zu
pruefen.

## Wartung

- `.github/dependabot.yml`: woechentlich Go-Module, Actions und Basis-Images
  (`Dockerfile`, `Dockerfile.viewer`, `test/devicesim/Dockerfile`), monatlich Mosquitto der
  Testumgebung und die Python-Pakete der OpenAPI-Pruefung. Alle Pull Requests
  gehen nach `development`. Die Viewer-Tests und das Release-Skript nutzen
  Node.js ohne npm-Abhaengigkeiten.
- `.github/workflows/maintenance.yml` (Montag): prueft, dass `go.mod` und das
  golang-Build-Image dieselbe, aktuelle Go-Minor-Version nutzen, und fuehrt
  `govulncheck` aus. Ein fehlgeschlagener Lauf ist die Benachrichtigung.

## Abgeloeste Workflows

`docker-publish.yml` (Images ohne Tests) und `ci.yml` (Jest-Tests des
eingefrorenen Node-Backends, dauerhaft rot) sind entfernt. Pruefungen fuer
Pull Requests laufen ueber `conformance.yml`, fuer Pushes auf `development`
ueber `release.yml`, das `conformance.yml` aufruft.
