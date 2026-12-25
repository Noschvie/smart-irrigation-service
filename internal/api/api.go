// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package api serves the REST API of the backend under /api with the paths,
// fields, status codes and error forms of the API specification (GUI
// specification sections 7 and 8, api/openapi.yaml). Routes
// follow the Node backend; wanted deviations are listed in
// test/conformance/deviations.go.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/logbuf"
	"github.com/Noschvie/smart-irrigation-service/internal/notify"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

// MQTT is the MQTT connection as far as the API needs it (package mqtt).
type MQTT interface {
	// Connected reports whether the broker connection is up.
	Connected() bool
	// Apply restarts the connection with the saved settings, or stops it
	// if MQTT is disabled.
	Apply(ctx context.Context, cfg appconfig.MQTT) error
	// WinterMode publishes the retained winter lock status.
	WinterMode(ctx context.Context, enabled bool)
	// BaseTopic is the base topic of the status topics.
	BaseTopic() string
	// Publish sends a message (actuator.ErrNotConnected without
	// connection).
	Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
	// QueryTasmota asks the relays of the zones for their state.
	QueryTasmota(ctx context.Context, zones []actuator.Zone)
}

// NoMQTT is never connected.
type NoMQTT struct{}

// Connected is always false.
func (NoMQTT) Connected() bool { return false }

// Apply does nothing.
func (NoMQTT) Apply(context.Context, appconfig.MQTT) error { return nil }

// WinterMode does nothing.
func (NoMQTT) WinterMode(context.Context, bool) {}

// BaseTopic is the default base topic.
func (NoMQTT) BaseTopic() string { return appconfig.DefaultBaseTopic }

// Publish fails: not connected.
func (NoMQTT) Publish(context.Context, string, []byte, byte, bool) error {
	return actuator.ErrNotConnected
}

// QueryTasmota does nothing.
func (NoMQTT) QueryTasmota(context.Context, []actuator.Zone) {}

// Options of the API handler.
type Options struct {
	Logger *slog.Logger
	Store  *store.Store
	Config *appconfig.Store
	Logs   *logbuf.Ring
	MQTT   MQTT
	// Control is the run control; without it the routes that switch
	// valves or create zones are not served.
	Control *control.Controller
	// Irrigation starts sequences; it is created from Store, Control and
	// Location if nil.
	Irrigation *irrigation.Service
	// MoistureMaxAge: older moisture measurements are stale (BE-05).
	MoistureMaxAge time.Duration
	// OnSchedulesChanged is called after a schedule or the daily check
	// settings changed (scheduler reload, plan 5.6).
	OnSchedulesChanged func()
	OnMoistureChanged  func()
	// OnPauseChanged is called after the pause was set or removed (#117).
	OnPauseChanged func()
	// Weather serves /api/weather; without it those routes are not
	// served.
	Weather  *weather.Service
	WSPort   int
	Location *time.Location // time zone of the current month (E-08)
	// ScheduleLocation and DailyCheckLocation are the locations actually
	// used by the scheduler (BE-10). Nil means unknown, not Location or
	// the HTTP server's local time zone.
	ScheduleLocation   *time.Location
	DailyCheckLocation *time.Location
	// MaxRequestBytes limits request bodies.
	MaxRequestBytes int64
	// TasmotaFeedback delivers device answers to POST /api/tasmota/test;
	// TasmotaTimeout is its wait (0: actuator.TasmotaTimeout).
	TasmotaFeedback *actuator.FeedbackHub
	TasmotaTimeout  time.Duration
	// Loxone checks the Miniserver access (POST /api/setup/test-connection);
	// nil: built from Config.
	Loxone *actuator.Loxone
	// Notifier sends the test notification; nil: notifications are off.
	Notifier *notify.Notifier
	// ExportDir receives the files of POST /api/backup/export.
	ExportDir string
	// DatabaseReset serves POST /api/database/reset; off it answers 404 as
	// the Node backend in production.
	DatabaseReset bool
	// Now returns the current time; tests set it.
	Now func() time.Time
}

type server struct {
	Options
}

// NewHandler returns the handler of the API.
func NewHandler(o Options) http.Handler {
	if o.MQTT == nil {
		o.MQTT = NoMQTT{}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Location == nil {
		o.Location = time.UTC
	}
	if o.MoistureMaxAge <= 0 {
		o.MoistureMaxAge = irrigation.DefaultMoistureMaxAge
	}
	if o.Irrigation == nil && o.Control != nil {
		o.Irrigation = &irrigation.Service{Store: o.Store, Runner: o.Control, Location: o.Location, Now: o.Now, Logger: o.Logger}
	}
	if o.Irrigation != nil && o.Config != nil && o.Irrigation.MoistureEnabled == nil {
		o.Irrigation.MoistureEnabled = func() bool { return o.Config.Get().MoistureEnabled }
	}
	if o.MaxRequestBytes <= 0 {
		o.MaxRequestBytes = 10 << 20
	}
	if o.TasmotaFeedback == nil {
		o.TasmotaFeedback = actuator.NewFeedbackHub()
	}
	if o.ExportDir == "" {
		o.ExportDir = "exports"
	}
	s := &server{Options: o}
	mux := http.NewServeMux()
	s.routes(mux)
	return s.middleware(mux)
}

func (s *server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/config/ws-port", s.wsPort)
	mux.HandleFunc("GET /api/scheduler/timezones", s.schedulerTimezones)
	mux.HandleFunc("GET /api/logs", s.logs)

	mux.HandleFunc("GET /api/zones", s.zones)
	mux.HandleFunc("GET /api/zones/{id}", s.zone)
	mux.HandleFunc("PUT /api/zones/{id}", s.updateZone)
	mux.HandleFunc("GET /api/sequences", s.sequences)
	mux.HandleFunc("POST /api/sequences", s.createSequence)
	mux.HandleFunc("PUT /api/sequences/{id}", s.updateSequence)
	mux.HandleFunc("DELETE /api/sequences/{id}", s.deleteSequence)
	mux.HandleFunc("GET /api/schedules", s.schedules)
	mux.HandleFunc("GET /api/schedules/{id}", s.schedule)
	mux.HandleFunc("POST /api/schedules", s.createSchedule)
	mux.HandleFunc("PUT /api/schedules/{id}", s.updateSchedule)
	mux.HandleFunc("DELETE /api/schedules/{id}", s.deleteSchedule)
	mux.HandleFunc("GET /api/history", s.history)
	mux.HandleFunc("GET /api/runs", s.runs)
	mux.HandleFunc("GET /api/runs/{id}", s.runs)
	mux.HandleFunc("GET /api/database/schema", s.databaseSchema)
	if s.DatabaseReset {
		mux.HandleFunc("POST /api/database/reset", s.databaseReset)
	}
	mux.HandleFunc("POST /api/backup/export", s.backupExport)
	mux.HandleFunc("POST /api/backup/import", s.backupImport)
	mux.HandleFunc("GET /api/zones/control-stats", s.zoneControlStats)
	mux.HandleFunc("POST /api/setup/test-connection", s.setupTestConnection)

	mux.HandleFunc("POST /api/notifications/test", s.notificationTest)
	mux.HandleFunc("GET /api/settings/config", s.getSettingsConfig)
	mux.HandleFunc("POST /api/settings/config", s.postSettingsConfig)
	mux.HandleFunc("GET /api/settings/winter-mode", s.getWinterMode)
	mux.HandleFunc("POST /api/settings/winter-mode", s.postWinterMode)
	mux.HandleFunc("GET /api/settings/pause", s.getPause)
	mux.HandleFunc("POST /api/settings/pause", s.postPause)
	mux.HandleFunc("DELETE /api/settings/pause", s.deletePause)
	mux.HandleFunc("GET /api/settings/daily-check", s.getDailyCheck)
	mux.HandleFunc("POST /api/settings/daily-check", s.postDailyCheck)
	mux.HandleFunc("GET /api/settings/control-methods", s.controlMethods)

	mux.HandleFunc("GET /api/mqtt/status", s.mqttStatus)
	mux.HandleFunc("POST /api/mqtt/config", s.mqttConfig)
	mux.HandleFunc("POST /api/mqtt/test", s.mqttTest)
	mux.HandleFunc("POST /api/mqtt/clear-retained", s.mqttClearRetained)
	mux.HandleFunc("POST /api/tasmota/test", s.tasmotaTest)
	mux.HandleFunc("POST /api/tasmota/query-all", s.tasmotaQueryAll)

	if s.Control != nil {
		mux.HandleFunc("POST /api/zones", s.createZone)
		mux.HandleFunc("DELETE /api/zones/{id}", s.deleteZone)
		mux.HandleFunc("PUT /api/zones/{id}/control", s.updateZoneControl)
		mux.HandleFunc("POST /api/zones/{id}/start", s.startZone)
		mux.HandleFunc("POST /api/zones/{id}/stop", s.stopZone)
		mux.HandleFunc("POST /api/zones/stopall", s.stopAllZones)
		mux.HandleFunc("POST /api/operations/stop-all", s.stopAll)
		mux.HandleFunc("POST /api/sequences/{id}/start", s.startSequence)
		mux.HandleFunc("POST /api/schedules/{id}/run", s.runSchedule)
	}

	if s.Weather != nil {
		mux.HandleFunc("GET /api/weather/status", s.weatherStatus)
		mux.HandleFunc("POST /api/weather/test", s.weatherTest)
		mux.HandleFunc("GET /api/weather/current", s.weatherCurrent)
		mux.HandleFunc("GET /api/weather/forecast", s.weatherForecast)
		mux.HandleFunc("GET /api/weather/forecast-hourly", s.weatherForecastHourly)
		mux.HandleFunc("GET /api/weather/complete", s.weatherComplete)
		mux.HandleFunc("GET /api/weather/irrigation-factor", s.irrigationFactor)
		mux.HandleFunc("GET /api/weather/reference-evapotranspiration", s.referenceEvapotranspiration)
		mux.HandleFunc("POST /api/weather/refresh", s.weatherRefresh)
		mux.HandleFunc("POST /api/weather/clear-cache", s.weatherClearCache)
	}

	mux.HandleFunc("GET /api/seasonal-factors", s.seasonalFactors)
	mux.HandleFunc("GET /api/seasonal-factors/current", s.seasonalFactorCurrent)
	mux.HandleFunc("PUT /api/seasonal-factors/{month}", s.putSeasonalFactor)
	mux.HandleFunc("POST /api/seasonal-factors/bulk", s.seasonalFactorsBulk)

	// Unknown API paths answer 404 for every method (Express), not 405.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
}

// middleware recovers from panics, limits request bodies and logs every
// request at debug level.
func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				s.Logger.Error("request panicked", "method", r.Method, "path", r.URL.Path, "panic", fmt.Sprint(p))
				if !rw.wrote {
					writeJSON(rw, http.StatusInternalServerError, map[string]any{"success": false, "error": "Interner Fehler"})
				}
			}
			s.Logger.Debug("request", "method", r.Method, "path", r.URL.Path, "status", rw.status,
				"duration_ms", time.Since(start).Milliseconds())
		}()
		setCommonHeaders(rw.Header())
		if r.Method == http.MethodOptions {
			preflight(rw, r)
			return
		}
		r.Body = http.MaxBytesReader(rw, r.Body, s.MaxRequestBytes)
		next.ServeHTTP(rw, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status = code
		w.wrote = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(b)
}

// writeJSON writes v like Express res.json: application/json in UTF-8,
// without HTML escaping.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// errorOnly is the error form {"error": "..."} of most routes.
func errorOnly(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// failure is the error form {"success": false, "error": "..."}.
func failure(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"success": false, "error": msg})
}

// internalError logs err and answers 500 with the error form of the route.
// The message is the error text, as in the Node backend.
func (s *server) internalError(w http.ResponseWriter, r *http.Request, err error, withSuccess bool) {
	s.Logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	if withSuccess {
		failure(w, http.StatusInternalServerError, err.Error())
	} else {
		errorOnly(w, http.StatusInternalServerError, err.Error())
	}
}

// errBadJSON is a request body that is not JSON.
var errBadJSON = errors.New("Ungültiges JSON im Request-Body")

// readBody decodes a JSON object body like express.json(): a body without
// JSON content type or an empty body is an empty object.
func readBody(r *http.Request) (map[string]any, int, error) {
	body := map[string]any{}
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "application/json" && !strings.HasSuffix(ct, "+json") {
		return body, 0, nil
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, http.StatusRequestEntityTooLarge, errors.New("Request-Body zu groß")
		}
		return nil, http.StatusBadRequest, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return body, 0, nil
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, http.StatusBadRequest, errBadJSON
	}
	if m, ok := v.(map[string]any); ok {
		return m, 0, nil
	}
	// Express accepts arrays as body; no route of this API expects one.
	return body, 0, nil
}

// parseIntJS is JavaScript parseInt(s, 10): optional whitespace and sign,
// then the leading digits; false if there are none.
func parseIntJS(s string) (int64, bool) {
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	var n int64
	digits := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		if n > (math.MaxInt64-9)/10 {
			return 0, false
		}
		n = n*10 + int64(c-'0')
		digits++
	}
	if digits == 0 {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

// roundJS is JavaScript Math.round: halves round towards +Inf.
func roundJS(x float64) float64 {
	return math.Floor(x + 0.5)
}

// jsString formats a decoded JSON value like a JavaScript template literal.
func jsString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e21 {
			return fmt.Sprintf("%.0f", x)
		}
		return fmt.Sprint(x)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			if e != nil {
				parts[i] = jsString(e)
			}
		}
		return strings.Join(parts, ",")
	default:
		return "[object Object]"
	}
}
