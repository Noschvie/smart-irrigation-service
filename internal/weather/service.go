// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package weather

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

// Durations of the Node backend.
const (
	// CacheTTL: a fetch within this time answers from the cache.
	CacheTTL = 20 * time.Minute
	// OutageGrace: without a successful update for this long the
	// automations are suspended.
	OutageGrace = 2 * time.Hour
)

// LogWriter stores every successful update (table weather_log).
type LogWriter interface {
	WriteWeatherLog(ctx context.Context, temperature, humidity, rainProbability, windSpeed float64, description string) error
}

// Service fetches and caches the weather. The zero value is not usable;
// set Config.
type Service struct {
	// Config returns the current application settings.
	Config func() appconfig.Config
	Log    LogWriter // nil: no weather_log
	Client *http.Client
	Logger *slog.Logger
	Now    func() time.Time
	// Location is the time zone of the backend (E-08): today of the daily
	// forecast and the hourly times if the answer has no time zone.
	Location *time.Location
	// Base URLs of the providers; tests point them to a fake server.
	OpenMeteoURL, OpenMeteoArchiveURL, OpenWeatherMapURL, NominatimURL string

	mu               sync.Mutex
	cache            *Data
	cacheTime        time.Time
	lastSuccess      time.Time // zero: none since start
	failureSince     time.Time // zero: no failure
	lastError        string
	suspensionLogged bool
	outageLogged     bool
	geo              map[string]geoEntry
}

// NewService returns a service with the public provider URLs.
func NewService(cfg func() appconfig.Config) *Service {
	return &Service{
		Config:              cfg,
		OpenMeteoURL:        "https://api.open-meteo.com",
		OpenMeteoArchiveURL: "https://archive-api.open-meteo.com",
		OpenWeatherMapURL:   "https://api.openweathermap.org",
		NominatimURL:        "https://nominatim.openstreetmap.org",
	}
}

func (s *Service) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return http.DefaultClient
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) location() *time.Location {
	if s.Location != nil {
		return s.Location
	}
	return time.UTC
}

// isoTime formats like JavaScript Date.toISOString.
func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// forecastDays: the configured days if a whole number above 0, at most 5;
// else 1 (getForecastDays of the Node backend).
func forecastDays(d float64) int {
	if d > 0 && d == math.Trunc(d) {
		return int(min(d, 5))
	}
	return 1
}

func validCoordinates(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

func (s *Service) fetch(ctx context.Context, w appconfig.Weather) (*Data, error) {
	st := Settings{Provider: w.Provider, APIKey: w.APIKey, Latitude: w.Location.Latitude,
		Longitude: w.Location.Longitude, ForecastDays: forecastDays(w.Rain.ForecastDays)}
	if st.Provider == "" {
		st.Provider = OpenMeteo
	}
	var d *Data
	var err error
	switch st.Provider {
	case OpenMeteo:
		d, err = s.fetchOpenMeteo(ctx, st)
	case OpenWeatherMap:
		d, err = s.fetchOpenWeatherMap(ctx, st)
	default:
		return nil, fmt.Errorf("Unbekannter Wetter-Provider: %s", st.Provider)
	}
	if err != nil {
		return nil, err
	}
	if math.IsNaN(d.Current.Temperature) || math.IsInf(d.Current.Temperature, 0) {
		return nil, errors.New("Ungültige Wetterantwort: aktuelle Temperatur fehlt")
	}
	return d, nil
}

// Fetch returns the weather: from the cache if it is younger than
// CacheTTL, else from the provider. On an error it returns the last
// cached data, which may be nil, and records the failure.
func (s *Service) Fetch(ctx context.Context) *Data {
	now := s.now()
	s.mu.Lock()
	if s.cache != nil && now.Sub(s.cacheTime) < CacheTTL {
		d := s.cache
		s.mu.Unlock()
		return d
	}
	s.mu.Unlock()

	cfg := s.Config().Weather
	var d *Data
	err := func() error {
		if !validCoordinates(cfg.Location.Latitude, cfg.Location.Longitude) {
			return errors.New("Wetterstandort ist ungültig")
		}
		var err error
		d, err = s.fetch(ctx, cfg)
		return err
	}()

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		if s.failureSince.IsZero() {
			s.failureSince = now
		}
		s.lastError = err.Error()
		s.logger().Error("weather service error", "error", err)
		return s.cache
	}
	if s.Log != nil {
		if lerr := s.Log.WriteWeatherLog(ctx, d.Current.Temperature, d.Current.Humidity,
			d.Forecast.RainProbability, d.Current.WindSpeed, d.Current.Description); lerr != nil {
			s.logger().Error("weather log not written", "error", lerr)
		}
	}
	recovered := !s.failureSince.IsZero()
	s.cache, s.cacheTime, s.lastSuccess = d, s.now(), s.now()
	s.failureSince, s.lastError = time.Time{}, ""
	s.suspensionLogged, s.outageLogged = false, false
	if recovered {
		s.logger().Info("weather service available again")
	} else {
		s.logger().Info("weather update successful")
	}
	return d
}

// ClearCache forgets the cached data and the failure state.
func (s *Service) ClearCache() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache, s.cacheTime, s.lastSuccess, s.failureSince = nil, time.Time{}, time.Time{}, time.Time{}
	s.lastError = ""
	s.suspensionLogged, s.outageLogged = false, false
}

// Restriction is the result of the weather rules.
type Restriction struct {
	Allowed bool
	// Reason if not allowed: invalid (settings), invalid_data, rain or
	// temperature.
	Reason         string
	RainMm         float64
	ThresholdMm    float64
	Temperature    float64
	MinimumCelsius float64
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// validRules reports whether the rain and temperature settings are usable.
func validRules(w appconfig.Weather) bool {
	threshold, days, minimum := w.Rain.ThresholdMm, w.Rain.ForecastDays, w.Temperature.MinimumCelsius
	return finite(threshold) && threshold >= 0 && days == math.Trunc(days) && days >= 1 && days <= 5 && finite(minimum)
}

// Evaluate applies the rules: rain in the forecast >= threshold or a
// temperature below the minimum blocks watering.
func Evaluate(w appconfig.Weather, d *Data) Restriction {
	threshold, minimum := w.Rain.ThresholdMm, w.Temperature.MinimumCelsius
	rain := d.Forecast.RainAmountForecastMm
	if !validRules(w) {
		return Restriction{Reason: "invalid"}
	}
	if !finite(rain) || !finite(d.Current.Temperature) {
		return Restriction{Reason: "invalid_data"}
	}
	if rain >= threshold {
		return Restriction{Reason: "rain", RainMm: rain, ThresholdMm: threshold}
	}
	if d.Current.Temperature < minimum {
		return Restriction{Reason: "temperature", Temperature: d.Current.Temperature, MinimumCelsius: minimum}
	}
	return Restriction{Allowed: true}
}

// Status is the answer of GET /api/weather/status.
type Status struct {
	Status                     string  `json:"status"`
	Provider                   string  `json:"provider"`
	LastSuccessfulUpdate       *string `json:"lastSuccessfulUpdate"`
	FailureDurationMinutes     int64   `json:"failureDurationMinutes"`
	AutomaticIrrigation        string  `json:"automaticIrrigation"`
	WeatherServiceAvailable    bool    `json:"weatherServiceAvailable"`
	AutomaticIrrigationAllowed bool    `json:"automaticIrrigationAllowed"`
	LastError                  *string `json:"lastError"`
	// Restriction is additive (BE-12): why the weather allows, blocks or
	// suspends the automations.
	Restriction StatusRestriction `json:"restriction"`
}

// Reasons of StatusRestriction (BE-12). The values are stable API.
const (
	ReasonNone            = "none"             // automaticIrrigation allowed
	ReasonRain            = "rain"             // blocked
	ReasonTemperature     = "temperature"      // blocked
	ReasonSetupIncomplete = "setup_incomplete" // suspended
	ReasonNoData          = "no_data"          // suspended
	ReasonStaleData       = "stale_data"       // suspended
	ReasonInvalidSettings = "invalid_settings" // suspended
	ReasonInvalidData     = "invalid_data"     // suspended
)

// StatusRestriction is the structured reason of the weather decision. It
// covers only the weather rules: not the winter mode, not the conditions of
// a single zone and not the outcome of a future run.
type StatusRestriction struct {
	Reason string `json:"reason"`
	// Values of the cached data; null unless the data are current.
	RainForecastMm     *float64 `json:"rainForecastMm"`
	TemperatureCelsius *float64 `json:"temperatureCelsius"`
	// Configured rules; null if not a finite number.
	RainThresholdMm           *float64 `json:"rainThresholdMm"`
	ForecastDays              *float64 `json:"forecastDays"`
	MinimumTemperatureCelsius *float64 `json:"minimumTemperatureCelsius"`
	// StaleAfter: from this time on without a newer successful update the
	// data count as stale (last success + OutageGrace); null without one.
	StaleAfter         *string `json:"staleAfter"`
	OutageGraceMinutes int64   `json:"outageGraceMinutes"`
}

func finitePtr(f float64) *float64 {
	if !finite(f) {
		return nil
	}
	return &f
}

// Status returns the state of the weather service as the Node backend
// reports it.
func (s *Service) Status() Status {
	cfg := s.Config()
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var failure time.Duration
	switch {
	case s.lastSuccess.IsZero() && !s.failureSince.IsZero():
		failure = now.Sub(s.failureSince)
	case !s.lastSuccess.IsZero() && s.lastError != "":
		failure = now.Sub(s.lastSuccess)
	}
	minutes := max(0, int64(failure/time.Minute))
	available := cfg.Initialized && s.cache != nil && !s.lastSuccess.IsZero() && now.Sub(s.lastSuccess) < OutageGrace
	var r Restriction
	if available {
		r = Evaluate(cfg.Weather, s.cache)
	}
	st := Status{
		Provider:                   cfg.Weather.Provider,
		FailureDurationMinutes:     minutes,
		WeatherServiceAvailable:    available,
		AutomaticIrrigationAllowed: available && r.Allowed,
		AutomaticIrrigation:        "suspended",
	}
	if st.Provider == "" {
		st.Provider = OpenMeteo
	}
	switch {
	case !cfg.Initialized:
		st.Status = "unavailable"
	case s.lastSuccess.IsZero():
		st.Status = "unavailable"
		if !s.failureSince.IsZero() && now.Sub(s.failureSince) >= OutageGrace {
			st.Status = "suspended"
		}
	case now.Sub(s.lastSuccess) >= OutageGrace:
		st.Status = "suspended"
	case s.lastError != "":
		st.Status = "degraded"
	default:
		st.Status = "healthy"
	}
	switch {
	case available && r.Allowed:
		st.AutomaticIrrigation = "allowed"
	case available && (r.Reason == "rain" || r.Reason == "temperature"):
		st.AutomaticIrrigation = "blocked"
	}
	rs := StatusRestriction{
		RainThresholdMm:           finitePtr(cfg.Weather.Rain.ThresholdMm),
		ForecastDays:              finitePtr(cfg.Weather.Rain.ForecastDays),
		MinimumTemperatureCelsius: finitePtr(cfg.Weather.Temperature.MinimumCelsius),
		OutageGraceMinutes:        int64(OutageGrace / time.Minute),
	}
	switch {
	case !cfg.Initialized:
		rs.Reason = ReasonSetupIncomplete
	case s.cache == nil || s.lastSuccess.IsZero():
		rs.Reason = ReasonNoData
	case !available:
		rs.Reason = ReasonStaleData
	default:
		rs.Reason = map[string]string{"": ReasonNone, "invalid": ReasonInvalidSettings, "invalid_data": ReasonInvalidData,
			"rain": ReasonRain, "temperature": ReasonTemperature}[r.Reason]
	}
	if available {
		rs.RainForecastMm = finitePtr(s.cache.Forecast.RainAmountForecastMm)
		rs.TemperatureCelsius = finitePtr(s.cache.Current.Temperature)
	}
	if !s.lastSuccess.IsZero() {
		v := isoTime(s.lastSuccess)
		st.LastSuccessfulUpdate = &v
		until := isoTime(s.lastSuccess.Add(OutageGrace))
		rs.StaleAfter = &until
	}
	st.Restriction = rs
	if s.lastError != "" {
		v := s.lastError
		st.LastError = &v
	}
	if minutes >= 120 && !s.outageLogged {
		s.logger().Error("automatic irrigation suspended: weather service outage exceeded the 2-hour safety limit",
			"duration", fmt.Sprintf("%dh %dm", minutes/60, minutes%60))
		s.outageLogged = true
	}
	return st
}

// SkipReason is the reason of the automations for not watering because of
// the weather (Node: shouldSkipWateringDueToWeather).
const SkipReason = "Automatische Bewässerung wegen Wetterbedingungen oder fehlender Wetterdaten übersprungen"

// Check fetches the weather if needed and tells whether the automations
// must not water: setup not completed, no current weather data (two-hour
// limit), invalid rules, rain or frost. detail explains why.
func (s *Service) Check(ctx context.Context) (skip bool, detail string) {
	cfg := s.Config()
	d := s.Fetch(ctx)
	st := s.Status()
	log := s.logger()
	if !cfg.Initialized {
		log.Error("automatic irrigation suspended: setup has not been completed")
		return true, "Einrichtung nicht abgeschlossen"
	}
	if d == nil || !st.WeatherServiceAvailable {
		s.mu.Lock()
		logged := s.suspensionLogged
		s.suspensionLogged = true
		s.mu.Unlock()
		if !logged {
			log.Error("automatic irrigation suspended: no current weather data",
				"failure_minutes", st.FailureDurationMinutes)
		}
		return true, "Keine aktuellen Wetterdaten"
	}
	r := Evaluate(cfg.Weather, d)
	switch r.Reason {
	case "invalid", "invalid_data":
		log.Error("automatic irrigation suspended: weather restrictions are not configured with valid values")
		return true, "Wetterregeln ungültig konfiguriert"
	case "rain":
		log.Info("automatic irrigation skipped: rain forecast", "rain_mm", r.RainMm, "threshold_mm", r.ThresholdMm)
		return true, fmt.Sprintf("Regenprognose %s mm >= Schwelle %s mm", jsNumber(r.RainMm), jsNumber(r.ThresholdMm))
	case "temperature":
		log.Info("automatic irrigation skipped: temperature below minimum", "temperature", r.Temperature, "minimum", r.MinimumCelsius)
		return true, fmt.Sprintf("Temperatur %s °C < Minimum %s °C", jsNumber(r.Temperature), jsNumber(r.MinimumCelsius))
	}
	log.Info("automatic irrigation allowed")
	return false, ""
}

// Test fetches the weather with settings that are not saved (POST
// /api/weather/test). w is the decoded "weather" object of the request;
// apiKey, if empty, comes from the saved settings of the same provider.
// It neither caches nor writes weather_log.
func (s *Service) Test(ctx context.Context, w map[string]any) (*Data, error) {
	provider := str(w["provider"])
	if provider == "" {
		provider = OpenMeteo
	}
	loc, _ := w["location"].(map[string]any)
	lat := firstNumber(loc["latitude"], w["lat"])
	lon := firstNumber(loc["longitude"], w["lon"])
	if !validCoordinates(lat, lon) {
		return nil, errors.New("Ungültige Koordinaten")
	}
	rain, _ := w["rain"].(map[string]any)
	temp, _ := w["temperature"].(map[string]any)
	days, threshold, minimum := toNumber(rain["forecastDays"]), toNumber(rain["thresholdMm"]), toNumber(temp["minimumCelsius"])
	if math.IsNaN(days) || days != math.Trunc(days) || days < 1 || days > 5 ||
		math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 ||
		math.IsNaN(minimum) || math.IsInf(minimum, 0) {
		return nil, errors.New("Regen- und Temperatureinstellungen sind ungültig")
	}
	apiKey := str(w["apiKey"])
	if saved := s.Config().Weather; apiKey == "" && provider == saved.Provider {
		apiKey = saved.APIKey
	}
	return s.fetch(ctx, appconfig.Weather{Provider: provider, APIKey: apiKey,
		Location: appconfig.Location{Latitude: lat, Longitude: lon}, Rain: appconfig.Rain{ForecastDays: days}})
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// toNumber is JavaScript Number() for decoded JSON values; NaN if the value
// is no number.
func toNumber(v any) float64 {
	switch x := v.(type) {
	case nil:
		return math.NaN() // undefined; JSON null is rare here and treated alike
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		if strings.TrimSpace(x) == "" {
			return 0
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return math.NaN()
}

// firstNumber is Number(a ?? b ?? ...).
func firstNumber(vals ...any) float64 {
	for _, v := range vals {
		if v != nil {
			return toNumber(v)
		}
	}
	return math.NaN()
}
