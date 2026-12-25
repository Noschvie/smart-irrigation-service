# 🌱 Smart Irrigation Service

Web-based irrigation control for Loxone, Tasmota and MQTT with weather control and automatic scheduling.

The backend is written in Go (`cmd/irrigationd`) and published as a multi-arch
container image (`linux/amd64`, `linux/arm64`). The web interface and wall
panel are served separately by the authenticated Go viewer. The former Node.js backend
is available in the repository history, not built or shipped from this branch.
See [docs/BACKEND.md](docs/BACKEND.md).

![License](https://img.shields.io/badge/license-AGPL--3.0--or--later-blue)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8)

## Features

- 🎛️ **12+ irrigation zones** individually controllable
- 📱 **Modern web app** with iOS-inspired design (PWA capable)
- 🔌 **Loxone integration** via REST API
- 🌦️ **Weather-based control** with rain forecast (Open-Meteo/OpenWeatherMap)
- 📊 **MQTT support** for soil moisture sensors
- ⏰ **Scheduling system** for automatic irrigation
- 🔄 **Irrigation sequences** - control multiple zones in a sequence
- ⛔ **Safe stop system** - stop all zones AND running sequences immediately
- ❄️ **Winter lock** for frost protection
- 📈 **Live logs** and statistics
- 🔒 **Secure configuration** with example templates

## Requirements

- Docker with Compose
- Keycloak and an HTTPS reverse proxy for the web viewer (see [docs/VIEWER.md](docs/VIEWER.md))
- Loxone Miniserver (Gen1/Gen2/Go), Tasmota devices or a generic MQTT broker

## Quick Installation

### 1. Prepare the installation

```bash
mkdir -p volumes/data volumes/config
```

Configure Loxone and optional MQTT settings in `.env`. Weather provider,
location and watering restrictions are configured later in the authenticated
viewer. New installations do not need a `config.json`.

### 2. Start the service

```bash
sudo chown -R 1000:1000 volumes/data volumes/config   # USER_ID:GROUP_ID, default 1000
cp .env.example .env
# Configure Keycloak, HTTPS callback and host bindings in .env first.
docker compose --profile viewer up -d
```

The viewer profile starts both the backend and the viewer. Without the profile,
only the backend API runs; the backend no longer serves a GUI. To pin a release, set
`IRRIGATION_IMAGE_TAG` in a `.env` next to it, e.g.
`IRRIGATION_IMAGE_TAG=2026.12.09`. Releases are date versions
(`vYYYY.MM.DD`), see [docs/RELEASE.md](docs/RELEASE.md). Operating parameters
are environment variables `IRRIGATION_*`, see
[docs/BACKEND.md](docs/BACKEND.md).

### 3. Initialize Database

The database will be created automatically on first start.

### 4. Run Setup Wizard

Open `BASE_PATH/setup` through the configured HTTPS reverse proxy and sign in
to the viewer as an administrator.

Configure:
- Test the Loxone connection (configure its host and credentials in `.env`)
- Select and successfully test a weather provider and configure weather restrictions (required for automatic irrigation)
- Name zones and assign valves
- Set the default watering duration per zone
- Optional: Configure MQTT broker in `.env`; the Setup page shows connection status and base topic.

The Weather Service is required for automatic irrigation. If weather data has not yet been received after startup, or has been unavailable for two hours, scheduled and moisture-based automatic watering is suspended. Manual watering remains independent of weather restrictions; the winter lock still blocks all watering.

Existing `config.json` settings are migrated once into SQLite on first startup.
The legacy file is removed only after the database migration succeeds. Legacy
`lat`/`lon` become `location.latitude`/`location.longitude`, and
`rainAmountThreshold` is retained as `rain.thresholdMm` because the scheduler
interpreted it as millimeters of forecast precipitation over the next 24
hours. The old `rainThreshold` setting was a rain-probability percentage and
is not reused as a millimeter threshold. `initialized` is migrated as well.

Loxone and MQTT connection settings are supplied only through the
`IRRIGATION_LOXONE_*` and `IRRIGATION_MQTT_*` variables in `.env`; they are no
longer read from application settings or included in backups. Set the
environment variables before starting the service; the Setup page displays
device status but does not edit these settings.

## Loxone Configuration

### Create Virtual User

1. Open Loxone Config
2. **Users → New User**
3. Name: `irrigation_app`
4. Rights: **Visualization, Web, Change values**
5. Set password
6. **Load into Miniserver (F6)**

### Virtual Outputs (Valves)

Create virtual outputs in Loxone Config:

- `IrrigationValve1` to `IrrigationValve12`
- Type: **Virtual Output**
- Usage: Irrigation valve zone X

### Virtual Inputs (Sensors, optional)

For soil moisture sensors:

- `IrrigationMoisture1` to `IrrigationMoisture12`
- Type: **Virtual Input (Analog)**
- Unit: **%**
- Range: **0-100**

## Usage

After configuring the HTTPS reverse proxy, access the viewer at its configured
URL. Port 8030 is the unauthenticated backend API, not a web interface; restrict
it to the LAN and never expose it to the Internet.

### Main Pages

- **Home:** `/` - Overview of all zones
- **Setup:** `/setup` - Configuration & zone management
- **Planning:** `/sequences` and `/schedules`
- **Rain forecast:** `/rain` - 24-hour forecast
- **Logs:** `/logs` - Live system logs
- **Wall panel:** `/wall-panel` - Read-only display
- **Help:** `/help` - Usage and API documentation

These paths are relative to the viewer's configured `BASE_PATH`.

### Main Functions

**Control zone manually:**
- Use a toggle switch in a web app
- Standard duration is loaded from DB
- Or enter custom duration

**Create schedules:**
- Automatic irrigation at specific times
- Select weekdays
- Multiple time windows possible

**Activate winter lock:**
- In Setup → Winter lock
- Blocks all irrigation
- Protection against frost damage

## API Documentation

Complete REST API documentation is available in [API.md](docs/API.md).

The layout-independent functional specification for the Go web GUI is
available in [Web GUI specification](docs/WEB-GUI-SPEZIFIKATION.md). It preserves
the existing backend interface.

### Quick Start

**Start zone:**
```bash
curl -X POST http://localhost:8030/api/zones/1/start -H "Content-Type: application/json" -d '{"duration": 15}'
```

**Stop all zones and sequences:**
```bash
curl -X POST http://localhost:8030/api/operations/stop-all
```

**Get all zones:**
```bash
curl http://localhost:8030/api/zones
```

**Get weather forecast:**
```bash
curl http://localhost:8030/api/weather/forecast
```

### Interactive Documentation

- **Swagger UI:** `BASE_PATH/api-docs` on the viewer
- **OpenAPI Spec:** `BASE_PATH/docs/openapi.yaml` on the viewer

Both require the administrator role; neither is served on the backend port.

👉 **[Full API Documentation →](docs/API.md)**

## MQTT Integration

### Configuration

Set `IRRIGATION_MQTT_ENABLED=true`, the broker URL and optional credentials
through the `IRRIGATION_MQTT_*` variables in `.env`. The viewer's Setup page
shows the connection status and the base topic.

### Topics

`irrigation` is the default base topic (`IRRIGATION_MQTT_BASE_TOPIC`); `1` is an
example zone id.

**Status updates (sent by the backend, retained):**

```
irrigation/status/system                     # Online/Offline (also the last will)
irrigation/status/zone/1                     # ON/OFF
irrigation/status/winter-mode                # active/inactive
irrigation/status/pause                      # active/inactive
irrigation/status/daily-check                # result of the daily check (JSON)
irrigation/detail/zone/1                     # last start: trigger, duration, ... (JSON)
irrigation/detail/pause                      # active, start, end (JSON)
irrigation/detail/daily-check/timestamp      # also zones-watered, zones-skipped, reason
irrigation/detail/system/version             # backend version
irrigation/detail/system/uptime              # time of the last connect (Unix time in ms)
```

**Commands (received):**

```
irrigation/command/zone/1                    # start (10 minutes) or stop
```

**Soil moisture (received, unless moisture is disabled in the setup):**

```
irrigation/moisture/zone/1                   # 0-100
tele/<device>/SENSOR                         # Tasmota JSON with a top-level "Moisture" value
```

Tasmota valves are switched with `cmnd/<device>/POWER<n>` and report their state
on `stat/<device>/POWER<n>`. Details: [docs/BACKEND.md](docs/BACKEND.md).

## 💡 LED Ring Status Display (IrrigationLEDStatus.be)

Optional visual status display for 12 irrigation valves using **WS2812B LED ring** on a Tasmota-capable board (Berry Script).

### Hardware

- **Microcontroller:** Tasmota-capable board
- **LED Strip:** WS2812B, 12 LEDs (GPIO WS2812, Pin 0)
- **Valves:** 12 channels, controlled via separate Tasmota device

### Behavior

| State | LED Display |
|---|---|
| MQTT not connected | All 12 LEDs **red** |
| At least 1 valve active | Active valves **green**, inactive **off** |
| All valves closed | **Idle animation** (yellow running light) |

**Idle Animation:** One LED lights yellow for 1 second, then 10 seconds pause — cyclically through all 12 LEDs.

### Installation

Upload `IrrigationLEDStatus.be` file to Tasmota file system and include in `autoexec.be`:

```berry
load("IrrigationLEDStatus.be")
```

On startup, all 12 MQTT topics (`stat/<device>/POWER1`–`POWER12`) are automatically subscribed and respond to `ON`/`OFF` messages.

---

## Tasmota Berry Controller Files

The Berry scripts in `Tasmota/controller/` run on the Tasmota device and provide support for the irrigation controller's I2C peripherals:

- **`autoexec.be`** — runs at Tasmota startup and loads `ads1115data.be` and `pcf8575.be`.
- **`pcf8575.be`** — initializes a PCF8575 I2C GPIO expander at address `0x24`, provides `switchOn()`/`switchOff()` output control, and initializes its outputs from the device's current power states.
- **`ads1115data.be`** — reads ADS1115 events, converts the first two analog inputs using a 4–20 mA calibration, and publishes their calculated percentages to `tele/tasmota_5E7444/Analog`. MQTT commands for `Power15` and `Power16` switch these analog inputs on or off.
- **`mcp23x.dat`** — Tasmota GPIO template configuration for the `MCP23017 GardenControl` device; this is a configuration file, not a Berry script.

Upload the required files to the Tasmota device's file system and ensure the corresponding `load(...)` lines in `autoexec.be` are enabled. The ADS1115 script uses the MQTT topic/device name `tasmota_5E7444`; adjust it to match your Tasmota device before use.

---

## Troubleshooting

### Loxone connection failed

1. Check user in Loxone Config
2. Verify permissions (Visualization, Web, Change values)
3. **Load into Miniserver (F6)**
4. Wait 30 seconds
5. Re-enter credentials in setup
6. Test connection

### MQTT not working

1. Check broker address (Format: `mqtt://IP:1883`)
2. Verify username/password
3. Check firewall rules
4. Check broker logs

## Backup & Updates

Backups include zones, sequences, schedules, and application settings,
including the weather API key. Keep exported files protected; the service
creates them with owner-only permissions. Loxone and MQTT environment
variables, logs, and other database tables are not part of the backup.
Importing an older backup without application settings leaves current settings
unchanged.

### Perform update

## Security Notes

- Change default admin password
- Use secure Loxone credentials
- Enable HTTPS for remote access
- Regular backups recommended
- VPN recommended for external access

## Development & Contribution

### Repository Structure

```
cmd/irrigationd/      Go backend (entry point, wiring)
cmd/viewer/           Web GUI (Smart Irrigation Viewer: docs/VIEWER.md)
internal/viewer/      Packages of the viewer (config, i18n, auth, web)
internal/             Go packages (api, control, scheduler, weather, mqtt, store, ...)
api/                  Canonical OpenAPI specification and Go embed package
config/               Example configuration
test/conformance/     API conformance tests for the Go backend
test/devicesim/       Device simulator (Loxone, Tasmota, MQTT, weather services)
tools/                Database anonymisation and probe-run tools
deploy/probe/         Probe-run setup
docs/                 Plans, specifications and operations (German)
Tasmota/              Berry scripts for the Tasmota controller
```

### Contribution

1. Fork repository
2. Create feature branch
3. Test changes
4. Create pull request

## Support

- **GitHub Issues:** https://github.com/Noschvie/smart-irrigation-service/issues
- **Documentation:** See `BASE_PATH/help` in the viewer

## Changelog

See [CHANGELOG.md](./CHANGELOG.md) for detailed history of all versions and features.

## License

Copyright (c) 2026 Noschvie

Smart Irrigation Service is licensed under the GNU Affero General Public
License v3.0 or later (`AGPL-3.0-or-later`), see [LICENSE](./LICENSE).

Releases up to 3.0.0 (Node.js backend) were published under the MIT License,
"Copyright (c) 2025 LB Community"; those releases stay under MIT.

## Credits

Developed by Noschvie

**Special Thanks:**
- Loxone Community
- Open-Meteo API
- All Beta Testers

---

**Happy Gardening! 🌱💧**

-----

## 🐳 Docker Installation

### Quick Start with Docker Compose
```bash
# Clone repository
git clone https://github.com/Noschvie/smart-irrigation-service.git
cd smart-irrigation-service

# Configure .env, Keycloak and the HTTPS reverse proxy as in docs/VIEWER.md,
# then start the backend and viewer.
docker compose --profile viewer up -d
```

Web interface: the configured HTTPS reverse-proxy URL for the viewer. The
backend at port 8030 serves the API only.

### Volumes

`docker-compose.yml` runs the Go backend ([docs/BACKEND.md](docs/BACKEND.md)):

- `./volumes/data` -> `/data` - SQLite database, exports in `exports/`
- `./volumes/config` -> `/config` - temporary source for one-time migration
  from an existing `config.json`; the service removes that file after import

Logs go to stdout as JSON, errors to stderr (`docker compose logs` shows both). The migration and former fallback
procedure are documented historically in [docs/UMSTELLUNG.md](docs/UMSTELLUNG.md).

-----
