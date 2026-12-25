// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package appconfig

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

const (
	settingsVersionKey = "app.schema_version"
	settingsVersion    = "1"
)

var settingKeys = []string{
	"app.initialized",
	"app.moisture.enabled",
	"app.tasmota.pulse_time_minutes",
	"app.evapotranspiration.enabled",
	"app.evapotranspiration.days",
	"app.evapotranspiration.reference_mm",
	"app.evapotranspiration.max_percent",
	"app.notifications.valve_failure",
	"app.notifications.weather_outage",
	"app.notifications.run_interrupted",
	"app.notifications.daily_check",
	"app.weather.provider",
	"app.weather.api_key",
	"app.weather.latitude",
	"app.weather.longitude",
	"app.weather.rain_threshold_mm",
	"app.weather.forecast_days",
	"app.weather.minimum_celsius",
}

// Settings returns the persistent application configuration as key/value
// entries. Device connection settings are intentionally excluded.
func (c Config) Settings() map[string]string {
	return map[string]string{
		"app.initialized":                     strconv.FormatBool(c.Initialized),
		"app.moisture.enabled":                strconv.FormatBool(c.MoistureEnabled),
		"app.tasmota.pulse_time_minutes":      strconv.Itoa(c.PulseTimeMinutes),
		"app.evapotranspiration.enabled":      strconv.FormatBool(c.Evapotranspiration.Enabled),
		"app.evapotranspiration.days":         strconv.Itoa(c.Evapotranspiration.Days),
		"app.evapotranspiration.reference_mm": strconv.FormatFloat(c.Evapotranspiration.ReferenceMm, 'g', -1, 64),
		"app.evapotranspiration.max_percent":  strconv.Itoa(c.Evapotranspiration.MaxPercent),
		"app.weather.provider":                c.Weather.Provider,
		"app.weather.api_key":                 c.Weather.APIKey,
		"app.weather.latitude":                strconv.FormatFloat(c.Weather.Location.Latitude, 'g', -1, 64),
		"app.weather.longitude":               strconv.FormatFloat(c.Weather.Location.Longitude, 'g', -1, 64),
		"app.weather.rain_threshold_mm":       strconv.FormatFloat(c.Weather.Rain.ThresholdMm, 'g', -1, 64),
		"app.weather.forecast_days":           strconv.FormatFloat(c.Weather.Rain.ForecastDays, 'g', -1, 64),
		"app.weather.minimum_celsius":         strconv.FormatFloat(c.Weather.Temperature.MinimumCelsius, 'g', -1, 64),
		settingsVersionKey:                    settingsVersion,
		"app.notifications.valve_failure":     strconv.FormatBool(c.Notifications.ValveFailure),
		"app.notifications.weather_outage":    strconv.FormatBool(c.Notifications.WeatherOutage),
		"app.notifications.run_interrupted":   strconv.FormatBool(c.Notifications.RunInterrupted),
		"app.notifications.daily_check":       strconv.FormatBool(c.Notifications.DailyCheck),
	}
}

// FromSettings validates and constructs persistent application settings.
func FromSettings(values map[string]string) (Config, error) {
	for key := range values {
		if key != settingsVersionKey && !contains(settingKeys, key) {
			return Config{}, fmt.Errorf("unknown application setting %q", key)
		}
	}
	if version := values[settingsVersionKey]; version != "" && version != settingsVersion {
		return Config{}, fmt.Errorf("unsupported application settings version %q", version)
	}
	for _, key := range settingKeys {
		// Added later; older databases and backups lack them.
		if key == "app.moisture.enabled" || key == "app.tasmota.pulse_time_minutes" ||
			strings.HasPrefix(key, "app.evapotranspiration.") || strings.HasPrefix(key, "app.notifications.") {
			continue
		}
		if _, ok := values[key]; !ok {
			return Config{}, fmt.Errorf("missing application setting %q", key)
		}
	}
	initialized, err := strconv.ParseBool(values["app.initialized"])
	if err != nil {
		return Config{}, errors.New("app.initialized: invalid boolean")
	}
	number := func(key string, fallback float64) (float64, error) {
		v := values[key]
		if v == "" {
			return fallback, nil
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, fmt.Errorf("%s: invalid number", key)
		}
		return n, nil
	}
	cfg := Default()
	cfg.Initialized = initialized
	if value, ok := values["app.moisture.enabled"]; ok {
		cfg.MoistureEnabled, err = strconv.ParseBool(value)
		if err != nil {
			return Config{}, errors.New("app.moisture.enabled: invalid boolean")
		}
	}
	if value, ok := values["app.tasmota.pulse_time_minutes"]; ok {
		cfg.PulseTimeMinutes, err = strconv.Atoi(value)
		if err != nil || !ValidPulseTimeMinutes(float64(cfg.PulseTimeMinutes)) {
			return Config{}, fmt.Errorf("app.tasmota.pulse_time_minutes: must be 1 to %d", MaxPulseTimeMinutes)
		}
	}
	et := &cfg.Evapotranspiration
	if value, ok := values["app.evapotranspiration.enabled"]; ok {
		if et.Enabled, err = strconv.ParseBool(value); err != nil {
			return Config{}, errors.New("app.evapotranspiration.enabled: invalid boolean")
		}
	}
	if value, ok := values["app.evapotranspiration.days"]; ok {
		if et.Days, err = strconv.Atoi(value); err != nil {
			return Config{}, errors.New("app.evapotranspiration.days: invalid integer")
		}
	}
	if et.ReferenceMm, err = number("app.evapotranspiration.reference_mm", DefaultReferenceMm); err != nil {
		return Config{}, err
	}
	if value, ok := values["app.evapotranspiration.max_percent"]; ok {
		if et.MaxPercent, err = strconv.Atoi(value); err != nil {
			return Config{}, errors.New("app.evapotranspiration.max_percent: invalid integer")
		}
	}
	if err := et.Validate(); err != nil {
		return Config{}, fmt.Errorf("app.evapotranspiration: %w", err)
	}
	for key, target := range map[string]*bool{
		"app.notifications.valve_failure":   &cfg.Notifications.ValveFailure,
		"app.notifications.weather_outage":  &cfg.Notifications.WeatherOutage,
		"app.notifications.run_interrupted": &cfg.Notifications.RunInterrupted,
		"app.notifications.daily_check":     &cfg.Notifications.DailyCheck,
	} {
		if value, ok := values[key]; ok {
			if *target, err = strconv.ParseBool(value); err != nil {
				return Config{}, fmt.Errorf("%s: invalid boolean", key)
			}
		}
	}
	if provider := values["app.weather.provider"]; provider != "" {
		cfg.Weather.Provider = provider
	}
	cfg.Weather.APIKey = values["app.weather.api_key"]
	if cfg.Weather.Location.Latitude, err = number("app.weather.latitude", DefaultLatitude); err != nil {
		return Config{}, err
	}
	if cfg.Weather.Location.Longitude, err = number("app.weather.longitude", DefaultLongitude); err != nil {
		return Config{}, err
	}
	if cfg.Weather.Rain.ThresholdMm, err = number("app.weather.rain_threshold_mm", DefaultRainMm); err != nil {
		return Config{}, err
	}
	if cfg.Weather.Rain.ForecastDays, err = number("app.weather.forecast_days", DefaultForecastDays); err != nil {
		return Config{}, err
	}
	if cfg.Weather.Temperature.MinimumCelsius, err = number("app.weather.minimum_celsius", DefaultMinimumCelsius); err != nil {
		return Config{}, err
	}
	if cfg.Weather.Provider != "open-meteo" && cfg.Weather.Provider != "openweathermap" {
		return Config{}, errors.New("app.weather.provider: invalid provider")
	}
	if cfg.Weather.Location.Latitude < -90 || cfg.Weather.Location.Latitude > 90 ||
		cfg.Weather.Location.Longitude < -180 || cfg.Weather.Location.Longitude > 180 ||
		cfg.Weather.Rain.ThresholdMm < 0 || cfg.Weather.Rain.ForecastDays < 1 ||
		cfg.Weather.Rain.ForecastDays > 5 || cfg.Weather.Rain.ForecastDays != math.Trunc(cfg.Weather.Rain.ForecastDays) {
		return Config{}, errors.New("application weather settings are outside allowed ranges")
	}
	return cfg, nil
}

// ValidPulseTimeMinutes reports whether m is an allowed expected PulseTime.
func ValidPulseTimeMinutes(m float64) bool {
	return m == math.Trunc(m) && m >= 1 && m <= MaxPulseTimeMinutes
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// LoadDatabase loads settings from SQLite, migrating the legacy JSON file once
// when the database has no application settings yet.
func LoadDatabase(ctx context.Context, db *store.Store, legacyPath string) (*Store, LoadResult, error) {
	values, err := db.AppConfig(ctx)
	if err != nil {
		return nil, LoadResult{}, fmt.Errorf("read application settings: %w", err)
	}
	var (
		cfg Config
		res LoadResult
	)
	switch values[settingsVersionKey] {
	case settingsVersion:
		cfg, err = FromSettings(values)
		if err != nil {
			return nil, res, fmt.Errorf("application settings: %w", err)
		}
	case "":
		if len(values) != 0 {
			return nil, res, errors.New("application settings exist without a schema version")
		}
		cfg = Default()
		if legacyPath != "" {
			data, readErr := os.ReadFile(legacyPath)
			if readErr == nil {
				legacy, _, removed, parseErr := Parse(data)
				if parseErr != nil {
					return nil, res, fmt.Errorf("legacy configuration %s: %w", legacyPath, parseErr)
				}
				cfg.Initialized = legacy.Initialized
				cfg.Weather = legacy.Weather
				res.Migrated = true
				res.DeviceSettingsRemoved = removed
			} else if !errors.Is(readErr, os.ErrNotExist) {
				return nil, res, fmt.Errorf("read legacy configuration %s: %w", legacyPath, readErr)
			}
		}
		if err := db.SaveAppConfig(ctx, cfg.Settings()); err != nil {
			return nil, res, fmt.Errorf("migrate application settings to database: %w", err)
		}
	default:
		return nil, res, fmt.Errorf("unsupported application settings version %q", values[settingsVersionKey])
	}
	if legacyPath != "" {
		if err := os.Remove(legacyPath); err == nil {
			res.LegacyFileRemoved = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, res, fmt.Errorf("remove migrated legacy configuration %s: %w", legacyPath, err)
		}
	}
	return &Store{db: db, cfg: cfg}, res, nil
}

// Replace publishes settings after a database transaction has committed while
// preserving the runtime-only device settings.
func (s *Store) Replace(cfg Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg.Loxone = s.cfg.Loxone
	cfg.MQTT = s.cfg.MQTT
	s.cfg = cfg.Clone()
}

// ReplaceFromSettings updates the in-memory copy after an import commits.
func (s *Store) ReplaceFromSettings(values map[string]string) error {
	cfg, err := FromSettings(values)
	if err != nil {
		return err
	}
	s.Replace(cfg)
	return nil
}

// UpdateInTx saves application values and related database changes together.
func (s *Store) UpdateInTx(ctx context.Context, update func(*Config) error, related func(*store.Tx) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg.Clone()
	if err := update(&next); err != nil {
		return s.cfg.Clone(), err
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if related != nil {
			if err := related(tx); err != nil {
				return err
			}
		}
		return tx.SetAppConfig(ctx, next.Settings())
	})
	if err != nil {
		return s.cfg.Clone(), fmt.Errorf("%w: %v", ErrWrite, err)
	}
	s.cfg = next
	return next.Clone(), nil
}

// ExportSettings returns only the persistent values included in a backup.
func (s *Store) ExportSettings() map[string]string {
	values := s.Get().Settings()
	delete(values, settingsVersionKey)
	return values
}
