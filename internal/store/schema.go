// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

// schemaV1 is the schema of the Node backend (src/database/init.js),
// statement for statement. Every statement is idempotent, so it can run on
// an empty database and on the database of an existing installation.
const schemaV1 = `
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT UNIQUE NOT NULL,
    password TEXT NOT NULL,
    role TEXT DEFAULT 'user',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS zones (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    position INTEGER,
    valve TEXT,
    loxone_output TEXT,
    loxone_input TEXT,
    tasmota_topic TEXT,
    tasmota_relay INTEGER DEFAULT 1,
    mqtt_control_topic TEXT,
    mqtt_payload_format TEXT DEFAULT 'text',
    mqtt_retain INTEGER DEFAULT 0,
    control_method TEXT DEFAULT 'tasmota',
    enabled INTEGER DEFAULT 1,
    priority INTEGER DEFAULT 5,
    default_duration INTEGER DEFAULT 10,
    moisture INTEGER DEFAULT 0,
    moisture_threshold INTEGER DEFAULT 30,
    moisture_optimal INTEGER DEFAULT 60,
    auto_water_enabled INTEGER DEFAULT 0,
    is_active INTEGER DEFAULT 0,
    last_watered DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS config (
    key TEXT PRIMARY KEY,
    value TEXT,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS sequences (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    zones TEXT NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS schedules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT,
    sequence_id INTEGER,
    zone_id INTEGER,
    days TEXT NOT NULL,
    days_of_week TEXT,
    time TEXT NOT NULL,
    duration INTEGER,
    enabled INTEGER DEFAULT 1,
    smart_mode INTEGER DEFAULT 0,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (sequence_id) REFERENCES sequences(id) ON DELETE CASCADE,
    FOREIGN KEY (zone_id) REFERENCES zones(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS history (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    zone_id INTEGER,
    zone_name TEXT,
    action TEXT,
    trigger_type TEXT,
    trigger_source TEXT,
    control_method TEXT,
    duration INTEGER,
    start_time DATETIME,
    end_time DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (zone_id) REFERENCES zones(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS weather_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    temperature REAL,
    humidity INTEGER,
    rain_probability INTEGER,
    wind_speed REAL,
    description TEXT,
    timestamp DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS winter_mode (
    id INTEGER PRIMARY KEY DEFAULT 1,
    enabled INTEGER DEFAULT 0,
    activated_at DATETIME,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    CHECK (id = 1)
);

CREATE TABLE IF NOT EXISTS seasonal_factors (
    month INTEGER PRIMARY KEY CHECK(month >= 1 AND month <= 12),
    factor REAL DEFAULT 1.0 CHECK(factor >= 0.0 AND factor <= 1.0),
    description TEXT,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_zones_tasmota ON zones(tasmota_topic);
CREATE INDEX IF NOT EXISTS idx_zones_control ON zones(control_method);
CREATE INDEX IF NOT EXISTS idx_zones_active ON zones(is_active);
CREATE INDEX IF NOT EXISTS idx_history_zone ON history(zone_id, created_at);

CREATE VIEW IF NOT EXISTS v_zone_overview AS
SELECT
    z.id,
    z.name,
    z.control_method,
    CASE z.control_method
        WHEN 'loxone' THEN z.loxone_output
        WHEN 'tasmota' THEN z.tasmota_topic || ' (POWER' || z.tasmota_relay || ')'
        WHEN 'mqtt' THEN z.mqtt_control_topic
        ELSE 'unknown'
    END as control_target,
    z.enabled,
    z.is_active,
    z.moisture,
    z.moisture_threshold,
    z.last_watered
FROM zones z
ORDER BY z.position, z.id;

CREATE VIEW IF NOT EXISTS v_history_summary AS
SELECT
    h.zone_name,
    h.control_method,
    COUNT(*) as watering_count,
    SUM(h.duration) as total_minutes,
    MAX(h.end_time) as last_watering,
    AVG(h.duration) as avg_duration
FROM history h
WHERE h.action = 'start'
GROUP BY h.zone_id, h.zone_name, h.control_method
ORDER BY watering_count DESC;
`

// migrations are applied in order; PRAGMA user_version holds the number of
// applied migrations. The Node backend ignores user_version, so it keeps
// working on a database migrated here as long as a migration only adds
// (plan 5.3: readable by the Node backend until it is retired).
var migrations = []string{
	schemaV1,
	// 2 (BE-05): time of the last moisture measurement. NULL means no
	// measurement received: existing values (0 of new zones) have no known
	// origin and are not taken as measurements.
	`ALTER TABLE zones ADD COLUMN moisture_updated_at TEXT`,
	// 3 (BE-11): independent of zone/sequence lifetime, so deletion does
	// not erase the diagnostic history of a run.
	`CREATE TABLE irrigation_runs (
		id TEXT PRIMARY KEY,
		finished_at INTEGER,
		snapshot TEXT NOT NULL
	);
	CREATE INDEX idx_irrigation_runs_finished ON irrigation_runs(finished_at);`,
	// 4 (#117): the pause of the automations, Unix seconds.
	`CREATE TABLE automation_pause (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		starts_at INTEGER NOT NULL,
		ends_at INTEGER NOT NULL
	)`,
}

// defaultSeasonalFactors are the factors the Node backend seeds into an empty
// seasonal_factors table.
var defaultSeasonalFactors = []struct {
	Month       int
	Factor      float64
	Description string
}{
	{1, 0, "Januar - Winter"},
	{2, 0, "Februar - Winter"},
	{3, 0, "März - Frühling"},
	{4, 0.6, "April - Frühling"},
	{5, 0.8, "Mai - Frühling/Sommer"},
	{6, 0.9, "Juni - Sommer"},
	{7, 1.0, "Juli - Sommer"},
	{8, 1.0, "August - Sommer"},
	{9, 0.9, "September - Herbst"},
	{10, 0.7, "Oktober - Herbst"},
	{11, 0, "November - Herbst/Winter"},
	{12, 0, "Dezember - Winter"},
}

// defaultZoneCount is the number of Tasmota zones the Node backend creates
// in an empty zones table (MAX_NUM_ZONES).
const defaultZoneCount = 12
