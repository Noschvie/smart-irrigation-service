# API Documentation

Complete REST API documentation for Smart Irrigation System.

## Base URL

```
http://localhost:8030/api
```

## Endpoints Overview

### Soil moisture

`GET /settings/config` returns `moisture.enabled` (default `true`).
`POST /settings/config` accepts `{"moisture":{"enabled":false}}` without
changing the weather or zone settings. When disabled, zone responses retain
their moisture fields but report `moisture_status: "disabled"`, and
`POST /mqtt/test` returns HTTP 409. Existing measurements and zone thresholds
remain stored and can still be updated. The daily check uses seasonally
adjusted default durations without moisture decisions; weather and winter
restrictions remain in effect.

### Tasmota PulseTime

`GET /settings/config` returns `tasmota.pulseTimeMinutes` (default `15`), the
PulseTime the Tasmota relays are expected to be set to.
`POST /settings/config` accepts `{"tasmota":{"pulseTimeMinutes":15}}`, a whole
number from 1 to 1080, without changing the other settings. The backend reads
the devices daily at 3 a.m. and after a start and logs deviations; it never
changes them (see `BACKEND.md`, "Tasmota `PulseTime` pruefen").

### Weather factor

`GET /settings/config` returns `evapotranspiration` with `enabled` (default
`false`), `days` (1 to 7, default `3`), `referenceMm` (0.5 to 15, default `5`)
and `maxPercent` (100 to 200, default `150`). `POST /settings/config` accepts
the object with all four fields without changing the other settings. When
enabled, evapotranspiration minus rain of the last days replaces the seasonal
factor for sequences, schedules and the daily check; months below 10 % stay
locked and the seasonal factor remains the fallback (see `BACKEND.md`,
"Wetterfaktor"). Runs report the factor used as `factor`.

### Notifications (Apprise)

`GET /settings/config` returns `notifications` with the selected events
(`valveFailure`, `weatherOutage`, `runInterrupted`, default `true`, and
`dailyCheck`, default `false`) and `configured`, which tells whether
`IRRIGATION_APPRISE_URL` is set. `POST /settings/config` accepts any of the
four events, e.g. `{"notifications":{"dailyCheck":true}}`.
`POST /notifications/test` sends a test message (see `BACKEND.md`,
"Benachrichtigung ueber Apprise").

### Zone Management
- `POST /zones/:id/start` - Start zone
- `POST /zones/:id/stop` - Stop zone
- `GET /zones` - List all zones
- `GET /zones/:id` - Get zone details

### Operations
- `POST /operations/stop-all` - Stop all zones and sequences

### Weather
- `GET /weather/status` - Weather Service health and automatic-irrigation status
- `GET /weather/current` - Current weather
- `GET /weather/forecast` - Weather forecast
- `POST /weather/test` - Test the provider and location submitted as `{ "weather": { ... } }`
- `GET /weather/forecast-hourly` - Hourly forecast
- `GET /weather/complete` - Complete weather data
- `POST /weather/refresh` - Manually update weather
- `POST /weather/clear-cache` - Clear cache
- `GET /weather/irrigation-factor` - Factor that currently scales the durations, with the water balance (Go backend)
- `GET /weather/reference-evapotranspiration` - Suggested reference value, June to August of the last five summers (Go backend)

`GET /weather/status` reports `healthy`, `degraded`, `unavailable`, or `suspended`, the last successful update, outage duration, and whether automatic irrigation is allowed. Automatic watering uses cached valid data during outages shorter than two hours; after two hours without a successful update, it is suspended. Manual watering is not subject to rain or temperature restrictions. The Go backend additionally returns `restriction` with a stable `reason` (`none`, `rain`, `temperature`, `setup_incomplete`, `no_data`, `stale_data`, `invalid_settings`, `invalid_data`), the checked values, the configured thresholds, `staleAfter` and `outageGraceMinutes` (BE-12). It covers the weather rules only; the winter mode is reported separately by `GET /settings/winter-mode`.

### Winter Mode
- `GET /winter-mode` - Get status
- `POST /winter-mode/enable` - Enable
- `POST /winter-mode/disable` - Disable

### Pause of the Automation (Go backend)
- `GET /settings/pause` - Get the pause: `active`, `start`, `end` (null without a pause)
- `POST /settings/pause` - Set the pause: `{"hours": 24}` or `{"start": "2027-08-03T06:00", "end": "2027-08-10T06:00"}`, at most 10 days (`start` optional; times without an offset are in the time zone of the backend)
- `DELETE /settings/pause` - End or discard the pause

During the pause schedules, the daily check and the moisture automation do not start; manual starts and irrigation in progress are not affected.

### Schedules
- `GET /schedules` - List all schedules
- `GET /schedules/:id` - Get schedule details
- `POST /schedules/:id/run` - Manually run schedule
- `POST /schedules` - Create schedule
- `PUT /schedules/:id` - Update schedule
- `DELETE /schedules/:id` - Delete schedule

### Scheduler Timezones (Go backend, BE-10)

`GET /scheduler/timezones` is an additive, read-only endpoint:

```json
{
  "success": true,
  "weekly_schedules": "Europe/Vienna",
  "daily_check": "Europe/Vienna"
}
```

The two fields independently report the scheduler's effective IANA time zones,
including when schedules or the daily check are disabled. An unknown or
unresolvable identifier is explicitly `null`, never omitted or replaced with a
browser/server zone or an offset. `success` confirms only retrieval of metadata.
Clients must treat an unavailable endpoint as unavailable metadata, not assume
a time zone.

The Go backend already uses `IRRIGATION_TIMEZONE` for both fields (E-08,
default `Europe/Vienna`). This endpoint does not change that configuration or
the existing DST rules: in Vienna a missing 02:30 becomes 03:30 and a repeated
02:30 is due only at its first occurrence. See [BACKEND.md](BACKEND.md).
An IANA identifier describes summer and winter offsets; a current offset alone
cannot describe a future date.

Clients must interpret schedule times and weekdays in `weekly_schedules` and
daily-check times in `daily_check`, not implicitly in browser local time.
Any derived display is only a **planned check/trigger**, never a confirmed
irrigation run. Weather, winter lock, seasonal factors, missing execution and
errors can prevent watering. No next-run timestamp or execution status is
returned. Existing schedule and daily-check responses remain unchanged.

### Backup
- `POST /backup/export` - Export data
- `POST /backup/import` - Import data

### Seasonal Factors
- `GET /seasonal-factors` - Get all factors
- `GET /seasonal-factors/current` - Get current month
- `PUT /seasonal-factors/:month` - Change individual month
- `POST /seasonal-factors/bulk` - Bulk update

---

## Detailed Endpoints

### Zone Control

#### Start Zone (with default duration)
```bash
curl -X POST http://localhost:8030/api/zones/1/start
```

#### Start Zone (with custom duration)
```bash
curl -X POST http://localhost:8030/api/zones/1/start \
  -H "Content-Type: application/json" \
  -d '{"duration": 15}'
```

**Parameters:**
- `duration` (optional): Watering duration in minutes

**Response:**
```json
{
  "success": true,
  "zone_id": 1,
  "duration": 15,
  "message": "Zone 1 started"
}
```

#### Stop Zone
```bash
curl -X POST http://localhost:8030/api/zones/1/stop
```

**Response:**
```json
{
  "success": true,
  "zone_id": 1,
  "message": "Zone 1 stopped"
}
```

#### Get All Zones
```bash
curl http://localhost:8030/api/zones
```

**Response:**
```json
[
  {
    "id": 1,
    "name": "Front Garden",
    "state": "off",
    "duration": 15,
    "remaining_time": 0
  },
  {
    "id": 2,
    "name": "Back Lawn",
    "state": "on",
    "duration": 20,
    "remaining_time": 12
  }
]
```

#### Get Zone Details
```bash
curl http://localhost:8030/api/zones/1
```

**Response:**
```json
{
  "id": 1,
  "name": "Front Garden",
  "state": "off",
  "duration": 15,
  "remaining_time": 0,
  "moisture": 45,
  "priority": "high"
}
```

---

### Operations

#### Stop All (Zones + Sequences)
```bash
curl -X POST http://localhost:8030/api/operations/stop-all
```

Stops all active zones immediately AND stops all running sequences.

**Response:**
```json
{
  "success": true,
  "message": "3 zones and 1 sequences stopped",
  "zones_stopped": 3,
  "sequences_stopped": 1
}
```

---

### Weather

#### Weather Service Status
```bash
curl http://localhost:8030/api/weather/status
```

Returns `healthy`, `degraded`, `unavailable`, or `suspended`, plus the provider, last successful update, failure duration, and automatic-irrigation availability (`allowed`, `blocked` by rain/temperature restrictions, or `suspended` because setup or weather data is unavailable).

#### Get Current Weather
```bash
curl http://localhost:8030/api/weather/current
```

**Response:**
```json
{
  "temperature": 22.5,
  "humidity": 65,
  "condition": "Partly Cloudy",
  "windSpeed": 12,
  "rainfall": 0,
  "timestamp": "2026-07-03T14:30:00Z"
}
```

#### Get Weather Forecast
```bash
curl http://localhost:8030/api/weather/forecast
```

**Response Structure:**
```json
{
  "forecast": [
    {
      "date": "2026-07-04",
      "rainProbability": 30,
      "condition": "☀️"
    },
    {
      "date": "2026-07-05",
      "rainProbability": 60,
      "condition": "🌧️"
    }
  ],
  "dailyForecast": [
    {
      "date": "2026-07-04",
      "tempMin": 18,
      "tempMax": 28,
      "precipitation": 0,
      "windSpeedMax": 15,
      "weatherCode": 0,
      "emoji": "☀️"
    }
  ],
  "forecastHourly": {
    "time": ["2026-07-03T15:00", "2026-07-03T16:00"],
    "temperature": [22, 23],
    "humidity": [60, 58],
    "precipitation": [0, 0],
    "precipitationProbability": [10, 15],
    "weatherCode": [1, 1],
    "windSpeed": [10, 12]
  }
}
```

#### Get Hourly Forecast (Detailed)
```bash
curl http://localhost:8030/api/weather/forecast-hourly
```

Detailed hourly data for the next 24 hours (rain forecast page).

#### Get Complete Weather Data
```bash
curl http://localhost:8030/api/weather/complete
```

All available weather information combined.

#### Manually Update Weather
```bash
curl -X POST http://localhost:8030/api/weather/refresh
```

**Response:**
```json
{
  "success": true,
  "message": "Weather data updated",
  "timestamp": "2026-07-03T14:35:00Z"
}
```

#### Clear Weather Cache
```bash
curl -X POST http://localhost:8030/api/weather/clear-cache
```

**Response:**
```json
{
  "success": true,
  "message": "Cache cleared"
}
```

---

### Winter Mode

#### Get Winter Mode Status
```bash
curl http://localhost:8030/api/winter-mode
```

**Response:**
```json
{
  "enabled": false,
  "message": "Winter mode disabled"
}
```

#### Enable Winter Mode
```bash
curl -X POST http://localhost:8030/api/winter-mode/enable
```

**Response:**
```json
{
  "success": true,
  "message": "Winter mode enabled"
}
```

#### Disable Winter Mode
```bash
curl -X POST http://localhost:8030/api/winter-mode/disable
```

**Response:**
```json
{
  "success": true,
  "message": "Winter mode disabled"
}
```

---

### Schedules

#### Get All Schedules
```bash
curl http://localhost:8030/api/schedules
```

**Response:**
```json
[
  {
    "id": 1,
    "name": "Morning Watering",
    "sequence_id": 1,
    "days": [1, 3, 5],
    "time": "06:00",
    "enabled": 1,
    "duration": 20
  },
  {
    "id": 2,
    "name": "Evening Watering",
    "sequence_id": 2,
    "days": [2, 4, 6],
    "time": "18:00",
    "enabled": 1,
    "duration": 25
  }
]
```

#### Get Individual Schedule
```bash
curl http://localhost:8030/api/schedules/1
```

**Response:**
```json
{
  "id": 1,
  "name": "Morning Watering",
  "sequence_id": 1,
  "days": [1, 3, 5],
  "time": "06:00",
  "enabled": 1,
  "duration": 20
}
```

#### Manually Run Schedule
```bash
curl -X POST http://localhost:8030/api/schedules/1/run
```

**Response:**
```json
{
  "success": true,
  "schedule_id": 1,
  "message": "Schedule started"
}
```

#### Create New Schedule
```bash
curl -X POST http://localhost:8030/api/schedules \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Morning Watering",
    "sequence_id": 1,
    "days": "[1,3,5]",
    "time": "06:00"
  }'
```

**Parameters:**
- `name` (required): Schedule name
- `sequence_id` (required): ID of sequence to run
- `days` (required): JSON array of weekdays (1-7, Monday-Sunday)
- `time` (required): Time in HH:MM format

**Response:**
```json
{
  "success": true,
  "schedule_id": 3,
  "message": "Schedule created"
}
```

#### Update Schedule
```bash
curl -X PUT http://localhost:8030/api/schedules/1 \
  -H "Content-Type: application/json" \
  -d '{"enabled": 0}'
```

**Response:**
```json
{
  "success": true,
  "message": "Schedule updated"
}
```

#### Delete Schedule
```bash
curl -X DELETE http://localhost:8030/api/schedules/1
```

**Response:**
```json
{
  "success": true,
  "message": "Schedule deleted"
}
```

---

### Backup

#### Export Data
```bash
curl -X POST "http://localhost:8030/api/backup/export?download=1" -o backup.json
```

Exports zones, sequences, and schedules.

**Response (JSON):**
```json
{
  "zones": [...],
  "sequences": [...],
  "schedules": [...]
}
```

#### Import Data
```bash
curl -X POST http://localhost:8030/api/backup/import \
  -H "Content-Type: application/json" \
  -d @backup.json
```

**Response:**
```json
{
  "success": true,
  "message": "Data imported successfully"
}
```

---

### Seasonal Factors

#### Get All Seasonal Factors
```bash
curl http://localhost:8030/api/seasonal-factors
```

**Response:**
```json
[
  { "month": 1, "factor": 0.60 },
  { "month": 2, "factor": 0.70 },
  { "month": 3, "factor": 0.80 },
  { "month": 4, "factor": 0.90 },
  { "month": 5, "factor": 1.00 },
  { "month": 6, "factor": 1.00 },
  { "month": 7, "factor": 1.00 },
  { "month": 8, "factor": 1.00 },
  { "month": 9, "factor": 0.90 },
  { "month": 10, "factor": 0.80 },
  { "month": 11, "factor": 0.70 },
  { "month": 12, "factor": 0.60 }
]
```

#### Get Current Month Factor
```bash
curl http://localhost:8030/api/seasonal-factors/current
```

**Response:**
```json
{
  "month": 7,
  "monthName": "July",
  "factor": 1.00
}
```

#### Change Individual Month
```bash
curl -X PUT http://localhost:8030/api/seasonal-factors/7 \
  -H "Content-Type: application/json" \
  -d '{"factor": 0.85}'
```

**Parameters:**
- `factor` (required): Factor value (0.0 - 2.0)

**Response:**
```json
{
  "success": true,
  "month": 7,
  "factor": 0.85,
  "message": "Seasonal factor updated"
}
```

#### Bulk Update All Months
```bash
curl -X POST http://localhost:8030/api/seasonal-factors/bulk \
  -H "Content-Type: application/json" \
  -d '{
    "factors": [0.6, 0.7, 0.8, 0.9, 1.0, 1.0, 1.0, 1.0, 0.9, 0.8, 0.7, 0.6]
  }'
```

**Parameters:**
- `factors` (required): Array of 12 factors (Jan-Dec)

**Response:**
```json
{
  "success": true,
  "message": "All seasonal factors updated"
}
```

---

## Error Responses

All endpoints return consistent error responses:

### 400 Bad Request
```json
{
  "success": false,
  "error": "Invalid parameters",
  "details": "Duration must be a positive number"
}
```

### 404 Not Found
```json
{
  "success": false,
  "error": "Resource not found",
  "details": "Zone 99 does not exist"
}
```

### 500 Server Error
```json
{
  "success": false,
  "error": "Internal server error",
  "details": "Database connection failed"
}
```

---

## Rate Limiting

Currently, no rate limiting is implemented. Reserved for future versions.

---

## Authentication

Currently, no authentication is required. For production use, consider implementing:
- API Key authentication
- JWT tokens
- OAuth 2.0

---

## WebSocket Events

Real-time updates via WebSocket connection:

```javascript
const ws = new WebSocket('ws://localhost:8030');

ws.onmessage = (event) => {
  const data = JSON.parse(event.data);
  
  if (data.type === 'zone_status_changed') {
    console.log(`Zone ${data.zone_id} is now ${data.state}`);
  }
};
```

### Event Types
- `zone_status_changed` - Zone status updated
- `weather_updated` - Weather data updated
- `schedule_executed` - Schedule executed
- `sequence_started` - Sequence started
- `sequence_completed` - Sequence completed

---

## Examples

### Starting a Zone

```bash
# Start zone with 15 minute duration
curl -X POST http://localhost:8030/api/zones/1/start \
  -H "Content-Type: application/json" \
  -d '{"duration": 15}'
```

### Stopping All Zones and Sequences

```bash
# Stop all active zones and running sequences
curl -X POST http://localhost:8030/api/operations/stop-all
```

### Getting Zone Status

```bash
# Get all zones
curl http://localhost:8030/api/zones

# Get specific zone details
curl http://localhost:8030/api/zones/1
```

### Weather Management

```bash
# Get current weather
curl http://localhost:8030/api/weather/current

# Get forecast data
curl http://localhost:8030/api/weather/forecast

# Manually refresh weather
curl -X POST http://localhost:8030/api/weather/refresh
```

### Schedule Management

```bash
# List all schedules
curl http://localhost:8030/api/schedules

# Create new schedule
curl -X POST http://localhost:8030/api/schedules \
  -H "Content-Type: application/json" \
  -d '{
    "name": "Morning Watering",
    "sequence_id": 1,
    "days": "[1,3,5]",
    "time": "06:00"
  }'

# Run schedule immediately
curl -X POST http://localhost:8030/api/schedules/1/run

# Update schedule
curl -X PUT http://localhost:8030/api/schedules/1 \
  -H "Content-Type: application/json" \
  -d '{"enabled": 0}'

# Delete schedule
curl -X DELETE http://localhost:8030/api/schedules/1
```

### Seasonal Factors

```bash
# Get all seasonal factors
curl http://localhost:8030/api/seasonal-factors

# Get current month factor
curl http://localhost:8030/api/seasonal-factors/current

# Update single month
curl -X PUT http://localhost:8030/api/seasonal-factors/7 \
  -H "Content-Type: application/json" \
  -d '{"factor": 0.85}'

# Bulk update all months
curl -X POST http://localhost:8030/api/seasonal-factors/bulk \
  -H "Content-Type: application/json" \
  -d '{"factors": [0.6, 0.7, 0.8, 0.9, 1.0, 1.0, 1.0, 1.0, 0.9, 0.8, 0.7, 0.6]}'
```

### Backup Operations

```bash
# Export backup
curl -X POST "http://localhost:8030/api/backup/export?download=1" -o backup.json

# Import backup
curl -X POST http://localhost:8030/api/backup/import \
  -H "Content-Type: application/json" \
  -d @backup.json
```

---

## OpenAPI/Swagger

Interactive API documentation is available to administrators through the
viewer, not the backend: Swagger UI at `BASE_PATH/api-docs` (also
`BASE_PATH/docs/swagger-ui.html`) and the OpenAPI specification at
`BASE_PATH/docs/openapi.yaml`. See [VIEWER.md](VIEWER.md).
