# API-Konformitaetstests

Die Black-Box-Suite prueft die REST- und WebSocket-Schnittstellen des
Go-Backends gegen die OpenAPI-Spezifikation und simulierte Geraete. Das
fruehere Node-Backend, seine Vergleichslaeufe und der Umstellungstest liegen
nur noch in der Repository-Historie (Stand vor der Stilllegung: `2968276`).

## Umgebung

`env/compose.yaml` startet Mosquitto, den Geraetesimulator
([`../devicesim`](../devicesim)) und das Go-Backend aus `Dockerfile`.
Loxone, Tasmota, MQTT und die Wetterdienste werden simuliert; das Backend
vertraut der Test-CA ueber `SSL_CERT_FILE`. Eine reale Bewaesserung kann
dadurch nicht ausgeloest werden. Die Konfiguration `env/config.json` wird
bei jedem Start frisch kopiert; Loxone und MQTT werden in `env/compose.yaml`
ueber Umgebungsvariablen fuer die simulierten Dienste konfiguriert.
Der Fehlerfall einer getrennten MQTT-Verbindung wird im Unit-Test
`TestZoneStartMQTTNotConnected` (`internal/api`) mit dem echten Tasmota-Aktor
geprueft.

```sh
docker compose -f test/conformance/env/compose.yaml up -d --build --wait
IRRIGATION_TEST_URL=http://127.0.0.1:13000 \
IRRIGATION_TEST_WS_URL=ws://127.0.0.1:13001 \
IRRIGATION_TEST_DEVICESIM_URL=http://127.0.0.1:18080 \
IRRIGATION_TEST_RECORD_DIR=/tmp/records \
  go test -count=1 -v ./test/conformance/

python3 -m venv .venv
.venv/bin/pip install -r test/openapi/requirements.txt
.venv/bin/python test/openapi/check.py --records /tmp/records --require-all
docker compose -f test/conformance/env/compose.yaml down -v
```

`env/compose.go.yaml` bleibt als Kompatibilitaets-Overlay fuer bestehende
Aufrufe und Release-Pruefungen erhalten; das Basis-Compose startet bereits
das Go-Backend.

| Variable | Bedeutung |
|---|---|
| `IRRIGATION_TEST_URL` | Backend-URL; ohne sie werden die Tests uebersprungen |
| `IRRIGATION_TEST_WS_URL` | WebSocket-URL |
| `IRRIGATION_TEST_DEVICESIM_URL` | Steuer-API des Simulators |
| `IRRIGATION_TEST_BACKEND` | `go` (Standard); andere Werte werden abgelehnt |
| `IRRIGATION_TEST_TIMING` | `1` aktiviert die zeitabhaengigen Tests |
| `IRRIGATION_TEST_DATASET` | `bestand` aktiviert die Tests mit Bestandsdatenbank |
| `IRRIGATION_TEST_RECORD_DIR` | Antwortaufzeichnungen als `<dir>/go.jsonl` |
| `IRRIGATION_CONFORMANCE_GO_IMAGE` | fertiges Backend-Image statt Compose-Build |

Die Tests laufen nacheinander auf einer gemeinsamen Instanz und raeumen
ihre Daten auf. CI prueft ausserdem Antworten gegen OpenAPI und fuehrt
zeitabhaengige Tests in einem eigenen Job aus.

## Anonymisierte Bestandsdatenbank

`env/testdata/bestand.db` ist eine anonymisierte Kopie einer bestehenden
Installation. Das Overlay bindet sie als Vorlage ein; das Backend arbeitet
auf einer Kopie. Die uebrigen Tests erwarten eine leere Datenbank und laufen
getrennt:

```sh
docker compose -f test/conformance/env/compose.yaml \
  -f test/conformance/env/compose.go-bestand.yaml up -d --build --wait --force-recreate backend
IRRIGATION_TEST_URL=http://127.0.0.1:13000 \
IRRIGATION_TEST_DATASET=bestand \
  go test -count=1 -v -run 'TestBestand' ./test/conformance/
```

## Zeitabhaengige Tests

`TestTiming*` prueft Zeitplaene, Daily-Check und Globalstopp auf der
Backend-Uhr. Die Tests warten echte Minuten und veraendern Einstellungen;
sie werden deshalb getrennt ausgefuehrt. Die CI startet jeden der vier Tests
in einem eigenen Job mit eigener Testumgebung, parallel:

```sh
IRRIGATION_TEST_URL=http://127.0.0.1:13000 \
IRRIGATION_TEST_DEVICESIM_URL=http://127.0.0.1:18080 \
IRRIGATION_TEST_TIMING=1 \
  go test -count=1 -timeout 15m -v -run 'TestTiming' ./test/conformance/
```

## OpenAPI

[`../openapi/check.py`](../openapi/check.py) validiert
`webfrontend/docs/openapi.yaml` und die aufgezeichneten Antworten.
`--require-all` verlangt mindestens eine Aufzeichnung jeder fuer Go
dokumentierten Operation. Undokumentierte Aufrufe und bekannte Abweichungen
werden gesondert ausgewiesen; neue Abweichungen lassen die Pruefung
fehlschlagen. Die historischen Node-Abweichungen in `deviations.go` bleiben
als Referenz erhalten, werden fuer das Go-Backend aber nicht aktiviert.
