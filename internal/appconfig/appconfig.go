// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package appconfig holds application settings persisted in the database.
// Loxone and MQTT values are runtime settings supplied by environment
// variables and are never stored in the application configuration table.
package appconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"sync"

	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Defaults of the Node backend (src/config/loader.js, constants.js).
const (
	DefaultProvider       = "open-meteo"
	DefaultLatitude       = 48.70
	DefaultLongitude      = 16.65
	DefaultRainMm         = 2
	DefaultForecastDays   = 1
	DefaultMinimumCelsius = 5
	DefaultBaseTopic      = "irrigation"
	// DefaultPulseTimeMinutes is the expected PulseTime of the Tasmota
	// relays (#114, A5); it must be within 1..MaxPulseTimeMinutes, the
	// longest time a device can hold (64800 s).
	DefaultPulseTimeMinutes = 15
	MaxPulseTimeMinutes     = 1080

	// Evapotranspiration (#115).
	DefaultEvapotranspirationDays = 3
	MaxEvapotranspirationDays     = 7
	DefaultReferenceMm            = 5
	MinReferenceMm                = 0.5
	MaxReferenceMm                = 15
	DefaultMaxPercent             = 150
	LowestMaxPercent              = 100
	HighestMaxPercent             = 200
)

// Loxone is the access to the Loxone Miniserver.
type Loxone struct {
	Host     string `json:"host"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// SetRuntimeSettings installs device connection settings from the process
// environment without writing them to the application configuration file.
func (s *Store) SetRuntimeSettings(loxone Loxone, mqtt MQTT) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Loxone = loxone
	s.cfg.MQTT = mqtt
}

// Location of the weather forecast.
type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Rain is the rain lock: watering pauses from ThresholdMm in the forecast.
type Rain struct {
	ThresholdMm  float64 `json:"thresholdMm"`
	ForecastDays float64 `json:"forecastDays"`
}

// Temperature is the frost lock.
type Temperature struct {
	MinimumCelsius float64 `json:"minimumCelsius"`
}

// Weather holds the weather provider settings.
type Weather struct {
	Provider    string      `json:"provider"`
	APIKey      string      `json:"apiKey"`
	Location    Location    `json:"location"`
	Rain        Rain        `json:"rain"`
	Temperature Temperature `json:"temperature"`
}

// MQTT holds the broker connection.
type MQTT struct {
	Enabled   bool   `json:"enabled"`
	Broker    string `json:"broker"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	BaseTopic string `json:"baseTopic"`
}

// Evapotranspiration configures the weather factor of the durations (#115):
// evapotranspiration minus rain of the last Days times 24 hours, related to
// ReferenceMm per day. Enabled, it replaces the seasonal factor.
type Evapotranspiration struct {
	Enabled     bool    `json:"enabled"`
	Days        int     `json:"days"`
	ReferenceMm float64 `json:"referenceMm"`
	MaxPercent  int     `json:"maxPercent"`
}

// Validate checks the allowed ranges.
func (e Evapotranspiration) Validate() error {
	switch {
	case e.Days < 1 || e.Days > MaxEvapotranspirationDays:
		return fmt.Errorf("days muss eine ganze Zahl von 1 bis %d sein", MaxEvapotranspirationDays)
	case !(e.ReferenceMm >= MinReferenceMm && e.ReferenceMm <= MaxReferenceMm):
		return fmt.Errorf("referenceMm muss zwischen %v und %v liegen", MinReferenceMm, MaxReferenceMm)
	case e.MaxPercent < LowestMaxPercent || e.MaxPercent > HighestMaxPercent:
		return fmt.Errorf("maxPercent muss eine ganze Zahl von %d bis %d sein", LowestMaxPercent, HighestMaxPercent)
	}
	return nil
}

// Notifications selects the events that are sent through Apprise (#116).
type Notifications struct {
	ValveFailure   bool `json:"valveFailure"`
	WeatherOutage  bool `json:"weatherOutage"`
	RunInterrupted bool `json:"runInterrupted"`
	DailyCheck     bool `json:"dailyCheck"`
}

// Config is the application and runtime configuration.
type Config struct {
	Initialized     bool
	MoistureEnabled bool
	// PulseTimeMinutes is the PulseTime the Tasmota relays should be set to.
	PulseTimeMinutes   int
	Evapotranspiration Evapotranspiration
	Notifications      Notifications
	Loxone             Loxone
	Weather            Weather
	MQTT               MQTT
	// Extra keeps other top-level keys of the file (e.g. setup_complete)
	// unchanged.
	Extra map[string]json.RawMessage
}

// Default returns the configuration of a new installation.
func Default() Config {
	return Config{
		MoistureEnabled:  true,
		PulseTimeMinutes: DefaultPulseTimeMinutes,
		Notifications:    Notifications{ValveFailure: true, WeatherOutage: true, RunInterrupted: true},
		Evapotranspiration: Evapotranspiration{Days: DefaultEvapotranspirationDays,
			ReferenceMm: DefaultReferenceMm, MaxPercent: DefaultMaxPercent},
		Weather: NormalizeWeather(nil),
		MQTT:    MQTT{BaseTopic: DefaultBaseTopic},
	}
}

// Clone returns a deep copy.
func (c Config) Clone() Config {
	c.Extra = maps.Clone(c.Extra)
	return c
}

// Parse reads the file content. rewrite reports legacy values that require
// the caller to write the file back; deviceSettingsRemoved identifies
// discarded file-based Loxone or MQTT settings.
func Parse(data []byte) (cfg Config, rewrite, deviceSettingsRemoved bool, err error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, false, false, err
	}
	if raw == nil {
		return Config{}, false, false, errors.New("configuration is not a JSON object")
	}
	cfg = Default()
	cfg.Extra = map[string]json.RawMessage{}
	for k, v := range raw {
		var val any
		if err := json.Unmarshal(v, &val); err != nil {
			return Config{}, false, false, fmt.Errorf("%s: %w", k, err)
		}
		switch k {
		case "initialized":
			cfg.Initialized = Truthy(val)
		case "loxone":
			// Remove credentials from installations migrating from the old
			// file-based device configuration.
			rewrite = true
			deviceSettingsRemoved = true
		case "weather":
			m, _ := val.(map[string]any)
			cfg.Weather = NormalizeWeather(m)
			rewrite = rewrite || isLegacyWeather(m)
		case "mqtt":
			rewrite = true
			deviceSettingsRemoved = true
		default:
			cfg.Extra[k] = v
		}
	}
	return cfg, rewrite, deviceSettingsRemoved, nil
}

// isLegacyWeather is the check of the Node loader for the old weather
// format.
func isLegacyWeather(w map[string]any) bool {
	if w == nil {
		return false
	}
	for _, k := range []string{"lat", "lon", "rainThreshold", "rainAmountThreshold", "enabled"} {
		if _, ok := w[k]; ok {
			return true
		}
	}
	return !Truthy(w["location"])
}

// NormalizeWeather builds the weather settings from a decoded JSON object,
// with defaults and the conversion of the old keys (lat, lon,
// rainAmountThreshold), as normalizeWeatherConfig of the Node backend.
func NormalizeWeather(w map[string]any) Weather {
	out := Weather{
		Provider:    DefaultProvider,
		Location:    Location{DefaultLatitude, DefaultLongitude},
		Rain:        Rain{DefaultRainMm, DefaultForecastDays},
		Temperature: Temperature{DefaultMinimumCelsius},
	}
	if w == nil {
		return out
	}
	if p := str(w["provider"]); p != "" {
		out.Provider = p
	}
	out.APIKey = str(w["apiKey"])
	loc, _ := w["location"].(map[string]any)
	out.Location.Latitude = firstNumber(out.Location.Latitude, loc["latitude"], w["lat"])
	out.Location.Longitude = firstNumber(out.Location.Longitude, loc["longitude"], w["lon"])
	rain, _ := w["rain"].(map[string]any)
	out.Rain.ThresholdMm = firstNumber(out.Rain.ThresholdMm, rain["thresholdMm"], w["rainAmountThreshold"])
	out.Rain.ForecastDays = firstNumber(out.Rain.ForecastDays, rain["forecastDays"])
	temp, _ := w["temperature"].(map[string]any)
	out.Temperature.MinimumCelsius = firstNumber(out.Temperature.MinimumCelsius, temp["minimumCelsius"])
	return out
}

// firstNumber returns the first value that is a number (or a numeric
// string), else def.
func firstNumber(def float64, vals ...any) float64 {
	for _, v := range vals {
		switch x := v.(type) {
		case float64:
			return x
		case string:
			if f, err := strconv.ParseFloat(x, 64); err == nil {
				return f
			}
		}
	}
	return def
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// Truthy is JavaScript truthiness for decoded JSON values.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	default:
		return true
	}
}

// Store holds the current configuration loaded from SQLite.
type Store struct {
	mu  sync.Mutex
	db  *store.Store
	cfg Config
}

// LoadResult reports legacy file migration performed at startup.
type LoadResult struct {
	Migrated              bool
	DeviceSettingsRemoved bool
	LegacyFileRemoved     bool
}

// Get returns a copy of the configuration.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Clone()
}

// ErrWrite marks a failed settings write.
var ErrWrite = errors.New("application settings not saved")

// Update changes settings in SQLite before publishing the new in-memory copy.
func (s *Store) Update(fn func(*Config) error) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg.Clone()
	if err := fn(&next); err != nil {
		return s.cfg.Clone(), err
	}
	if err := s.db.SaveAppConfig(context.Background(), next.Settings()); err != nil {
		return s.cfg.Clone(), fmt.Errorf("%w: %v", ErrWrite, err)
	}
	s.cfg = next
	return next.Clone(), nil
}
