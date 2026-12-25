// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package appconfig

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

const legacyConfig = `{
  "initialized": true,
  "setup_complete": true,
  "loxone": { "host": "lox:80", "username": "u", "password": "legacy-secret" },
  "weather": {
    "provider": "openweathermap",
    "apiKey": "weather-secret",
    "location": { "latitude": 48.2, "longitude": 16.37 },
    "rain": { "thresholdMm": 3, "forecastDays": 2 },
    "temperature": { "minimumCelsius": 4 }
  },
  "mqtt": { "enabled": true, "password": "mqtt-secret" }
}`

func openDB(t *testing.T) (*store.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "irrigation.db")
	db, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func TestLoadDatabaseMigratesLegacyFileOnce(t *testing.T) {
	db, _ := openDB(t)
	legacyPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(legacyPath, []byte(legacyConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, result, err := LoadDatabase(context.Background(), db, legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Get()
	if !result.Migrated || !result.DeviceSettingsRemoved || !result.LegacyFileRemoved {
		t.Errorf("migration result %+v", result)
	}
	if got.Weather.APIKey != "weather-secret" || got.Weather.Rain.ThresholdMm != 3 ||
		got.Weather.Location.Latitude != 48.2 || !got.Initialized {
		t.Errorf("migrated config %+v", got)
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Errorf("legacy config file still exists: %v", err)
	}
	values, err := db.AppConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values["app.weather.api_key"] != "weather-secret" || values["app.initialized"] != "true" ||
		values["app.schema_version"] != settingsVersion || strings.Contains(strings.Join(mapValues(values), " "), "legacy-secret") {
		t.Errorf("database settings %+v", values)
	}
	if got.Loxone.Host != "" || got.MQTT.Enabled {
		t.Errorf("device settings should not migrate from JSON: %+v", got)
	}

	// A stale file at the migration path cannot override the database after
	// migration; it is removed without being loaded.
	if err := os.WriteFile(legacyPath, []byte(`{"initialized":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded, result, err := LoadDatabase(context.Background(), db, legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if result.Migrated || reloaded.Get().Weather.APIKey != "weather-secret" {
		t.Errorf("database settings were not authoritative: result=%+v config=%+v", result, reloaded.Get())
	}
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Errorf("stale config file was not removed: %v", err)
	}
}

func TestLoadDatabaseDefaultsWithoutLegacyFile(t *testing.T) {
	db, _ := openDB(t)
	cfg, result, err := LoadDatabase(context.Background(), db, filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}

	if result.Migrated || cfg.Get().Initialized || cfg.Get().Weather.Provider != DefaultProvider {
		t.Errorf("defaults %+v, result %+v", cfg.Get(), result)
	}
	reloaded, _, err := LoadDatabase(context.Background(), db, "")
	if err != nil || reloaded.Get().Weather.Location.Latitude != DefaultLatitude {
		t.Errorf("database defaults %+v, %v", reloaded, err)
	}
}

func TestMoistureSettingCompatibility(t *testing.T) {
	values := Default().Settings()
	delete(values, "app.moisture.enabled")
	cfg, err := FromSettings(values)
	if err != nil || !cfg.MoistureEnabled {
		t.Fatalf("old settings: %+v, %v", cfg, err)
	}
	values["app.moisture.enabled"] = "false"
	cfg, err = FromSettings(values)
	if err != nil || cfg.MoistureEnabled || cfg.Settings()["app.moisture.enabled"] != "false" {
		t.Fatalf("disabled setting: %+v, %v", cfg, err)
	}
	values["app.moisture.enabled"] = "invalid"
	if _, err := FromSettings(values); err == nil {
		t.Fatal("invalid setting accepted")
	}
}

func TestPulseTimeSettingCompatibility(t *testing.T) {
	const key = "app.tasmota.pulse_time_minutes"
	values := Default().Settings()
	if values[key] != "15" {
		t.Fatalf("default %q, want 15", values[key])
	}
	delete(values, key) // databases and backups of older versions
	if cfg, err := FromSettings(values); err != nil || cfg.PulseTimeMinutes != DefaultPulseTimeMinutes {
		t.Fatalf("old settings: %+v, %v", cfg, err)
	}
	for _, v := range []string{"1", "20", "1080"} {
		values[key] = v
		if cfg, err := FromSettings(values); err != nil || cfg.Settings()[key] != v {
			t.Errorf("%s: %+v, %v", v, cfg, err)
		}
	}
	for _, v := range []string{"", "0", "-1", "1081", "1.5", "x"} {
		values[key] = v
		if _, err := FromSettings(values); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}

func TestUpdatePersistsKeyValuesAndKeepsRuntimeSettingsOut(t *testing.T) {
	db, _ := openDB(t)
	cfg, _, err := LoadDatabase(context.Background(), db, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetRuntimeSettings(Loxone{Host: "lox", Username: "user", Password: "password"},
		MQTT{Enabled: true, Broker: "mqtt://broker", Username: "user", Password: "mqtt-secret", BaseTopic: "garden"})
	if _, err := cfg.Update(func(c *Config) error {
		c.Initialized = true
		c.Weather.Provider = "openweathermap"
		c.Weather.APIKey = "owm-key"
		c.Weather.Rain.ThresholdMm = 5
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	values, err := db.AppConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if values["app.initialized"] != "true" || values["app.weather.api_key"] != "owm-key" ||
		values["app.weather.rain_threshold_mm"] != "5" || values["app.schema_version"] != settingsVersion {
		t.Errorf("stored settings %+v", values)
	}
	for key, value := range values {
		if strings.Contains(key, "loxone") || strings.Contains(key, "mqtt") ||
			strings.Contains(value, "mqtt-secret") || strings.Contains(value, "password") {
			t.Errorf("runtime secret persisted in %s=%q", key, value)
		}
	}
	reloaded, _, err := LoadDatabase(context.Background(), db, "")
	if err != nil || reloaded.Get().Weather.APIKey != "owm-key" || reloaded.Get().Weather.Rain.ThresholdMm != 5 {
		t.Errorf("reloaded config %+v, %v", reloaded, err)
	}
}

func TestFromSettingsRejectsInvalidValues(t *testing.T) {
	valid := Default().Settings()
	valid["app.weather.provider"] = "not-a-provider"
	if _, err := FromSettings(valid); err == nil {
		t.Fatal("invalid provider accepted")
	}
	valid = Default().Settings()
	valid["app.weather.latitude"] = "NaN"
	if _, err := FromSettings(valid); err == nil {
		t.Fatal("NaN latitude accepted")
	}
	valid = Default().Settings()
	valid["app.mqtt.password"] = "secret"
	if _, err := FromSettings(valid); err == nil {
		t.Fatal("unknown device setting accepted")
	}
}

func TestParseLegacyWeather(t *testing.T) {
	cfg, migrated, removed, err := Parse([]byte(`{"weather":{"lat":47.1,"lon":15.4,"rainAmountThreshold":5}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !migrated || removed || cfg.Weather.Location.Latitude != 47.1 ||
		cfg.Weather.Location.Longitude != 15.4 || cfg.Weather.Rain.ThresholdMm != 5 {
		t.Errorf("legacy parse %+v migrated=%v removed=%v", cfg, migrated, removed)
	}
}

func mapValues(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func TestEvapotranspirationSettings(t *testing.T) {
	keys := []string{"enabled", "days", "reference_mm", "max_percent"}
	values := Default().Settings()
	for _, key := range keys { // databases and backups of older versions
		delete(values, "app.evapotranspiration."+key)
	}
	want := Evapotranspiration{Days: 3, ReferenceMm: 5, MaxPercent: 150}
	if cfg, err := FromSettings(values); err != nil || cfg.Evapotranspiration != want {
		t.Fatalf("old settings: %+v, %v", cfg.Evapotranspiration, err)
	}
	c := Default()
	c.Evapotranspiration = Evapotranspiration{Enabled: true, Days: 7, ReferenceMm: 4.7, MaxPercent: 200}
	if cfg, err := FromSettings(c.Settings()); err != nil || cfg.Evapotranspiration != c.Evapotranspiration {
		t.Fatalf("round trip: %+v, %v", cfg.Evapotranspiration, err)
	}
	for key, invalid := range map[string][]string{"enabled": {"maybe"}, "days": {"0", "8", "x"},
		"reference_mm": {"0", "16", "NaN"}, "max_percent": {"99", "201", "x"}} {
		for _, v := range invalid {
			values := Default().Settings()
			values["app.evapotranspiration."+key] = v
			if _, err := FromSettings(values); err == nil {
				t.Errorf("%s: %q accepted", key, v)
			}
		}
	}
}

func TestNotificationSettingsCompatibility(t *testing.T) {
	values := Default().Settings()
	want := Notifications{ValveFailure: true, WeatherOutage: true, RunInterrupted: true}
	keys := []string{"app.notifications.valve_failure", "app.notifications.weather_outage",
		"app.notifications.run_interrupted", "app.notifications.daily_check"}
	for _, key := range keys { // databases and backups of older versions
		delete(values, key)
	}
	if cfg, err := FromSettings(values); err != nil || cfg.Notifications != want {
		t.Fatalf("old settings: %+v, %v", cfg.Notifications, err)
	}
	c := Default()
	c.Notifications = Notifications{DailyCheck: true}
	if cfg, err := FromSettings(c.Settings()); err != nil || cfg.Notifications != c.Notifications {
		t.Fatalf("round trip: %+v, %v", cfg.Notifications, err)
	}
	for _, key := range keys {
		values = Default().Settings()
		values[key] = "maybe"
		if _, err := FromSettings(values); err == nil {
			t.Errorf("%s: invalid value accepted", key)
		}
	}
}
