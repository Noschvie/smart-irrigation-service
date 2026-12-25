// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/logbuf"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// --- system ---

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Ping(r.Context()); err != nil {
		s.Logger.Error("health check: database", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"success": false, "status": "unhealthy", "error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"message":        "API is healthy",
		"status":         "healthy",
		"mqtt_connected": s.MQTT.Connected(),
		"timestamp":      s.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})
}

func (s *server) wsPort(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"wsPort": s.WSPort})
}

// logs returns the newest log lines from the ring buffer (plan 3.1). source
// stays "file" for existing clients.
func (s *server) logs(w http.ResponseWriter, r *http.Request) {
	n := logbuf.DefaultLines // parseInt of an invalid value: all lines
	if v := r.URL.Query().Get("lines"); v != "" {
		if p, ok := parseIntJS(v); ok {
			n = int(max(min(p, logbuf.DefaultLines), 0))
		}
	} else {
		n = 100
	}
	lines := s.Logs.Last(n)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"source":  "file",
		"logs":    lines,
		"count":   len(lines),
	})
}

// --- zones, sequences, schedules, history ---

func (s *server) zones(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Zones(r.Context())
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	valves := s.valveStates()
	for i := range rows {
		s.withMoistureStatus(&rows[i])
		withValveState(&rows[i], valves)
	}
	writeJSON(w, http.StatusOK, rows)
}

// valveStates returns the valve states of the run control; nil without
// one.
func (s *server) valveStates() map[int64]string {
	if s.Control == nil {
		return nil
	}
	return s.Control.ValveStates()
}

// withValveState adds valve_state (on, off, uncertain): what the run
// control knows about the valve, unlike is_active, the stored state
// (BE-02). An uncertain valve blocks every other start until it is known
// to be off.
func withValveState(row *store.Row, valves map[int64]string) {
	v, _ := row.Get("id")
	id, _ := v.(int64)
	state, ok := valves[id]
	if !ok {
		state = control.ValveOff
	}
	row.Set("valve_state", state)
}

func (s *server) zone(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusBadRequest, "ID muss eine Zahl sein")
		return
	}
	row, found, err := s.Store.Zone(r.Context(), id)
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	if !found {
		errorOnly(w, http.StatusNotFound, "Zone nicht gefunden")
		return
	}
	s.withMoistureStatus(&row)
	withValveState(&row, s.valveStates())
	writeJSON(w, http.StatusOK, row)
}

// sequences returns the sequences with zones as JSON array (stored as a
// string).
func (s *server) sequences(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Sequences(r.Context())
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	for i := range rows {
		v, _ := rows[i].Get("zones")
		str, _ := v.(string)
		var steps any
		if err := json.Unmarshal([]byte(str), &steps); err != nil {
			s.internalError(w, r, fmt.Errorf("sequence zones: %w", err), false)
			return
		}
		rows[i].Set("zones", steps)
	}
	writeJSON(w, http.StatusOK, rows)
}

// sequenceDuration is the sum of the step durations of a sequence_zones
// string; 0 if it is not a JSON array.
func sequenceDuration(v any) any {
	str, ok := v.(string)
	if !ok {
		return 0
	}
	var steps []any
	if json.Unmarshal([]byte(str), &steps) != nil {
		return 0
	}
	sum := 0.0
	for _, st := range steps {
		if m, ok := st.(map[string]any); ok {
			if d, ok := m["duration"].(float64); ok {
				sum += d
			}
		}
	}
	return sum
}

func (s *server) schedules(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Schedules(r.Context())
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	for i := range rows {
		v, _ := rows[i].Get("sequence_zones")
		rows[i].Set("total_duration", sequenceDuration(v))
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *server) schedule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusBadRequest, "ID muss eine Zahl sein")
		return
	}
	row, found, err := s.Store.Schedule(r.Context(), id)
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	if !found {
		errorOnly(w, http.StatusNotFound, "Zeitplan nicht gefunden")
		return
	}
	v, _ := row.Get("sequence_zones")
	row.Set("total_duration", sequenceDuration(v))
	writeJSON(w, http.StatusOK, row)
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, ok := parseIntJS(q.Get("limit"))
	if !ok || limit == 0 {
		limit = 100
	}
	rows, err := s.Store.History(r.Context(), limit, q.Get("zone_id"))
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

type schemaColumn struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Default    *string `json:"default"`
	NotNull    bool    `json:"not_null"`
	PrimaryKey bool    `json:"primary_key"`
}

type schemaTable struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Columns []schemaColumn `json:"columns"`
}

func (s *server) databaseSchema(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Schema(r.Context())
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	tables := []*schemaTable{}
	byName := map[string]*schemaTable{}
	for _, row := range rows {
		t := byName[row.Table]
		if t == nil {
			t = &schemaTable{Name: row.Table, Type: row.Type, Columns: []schemaColumn{}}
			byName[row.Table] = t
			tables = append(tables, t)
		}
		if row.Column.Valid {
			c := schemaColumn{
				Name:       row.Column.String,
				Type:       row.ColumnType.String,
				NotNull:    row.NotNull.Int64 == 1,
				PrimaryKey: row.PK.Int64 == 1,
			}
			if row.Default.Valid {
				c.Default = &row.Default.String
			}
			t.Columns = append(t.Columns, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "tables": tables})
}

// --- settings ---

// publicConfig is the configuration without secrets (GUI specification
// 7.2): no Loxone or MQTT credentials, no weather API key.
func (s *server) publicConfig(c appconfig.Config) map[string]any {
	out := map[string]any{}
	for k, v := range c.Extra {
		out[k] = v
	}
	out["initialized"] = c.Initialized
	out["loxone"] = map[string]any{"host": c.Loxone.Host, "configured": c.Loxone.Host != ""}
	out["weather"] = map[string]any{
		"provider":         c.Weather.Provider,
		"location":         c.Weather.Location,
		"rain":             c.Weather.Rain,
		"temperature":      c.Weather.Temperature,
		"apiKeyConfigured": c.Weather.APIKey != "",
	}
	out["mqtt"] = map[string]any{
		"enabled":   c.MQTT.Enabled,
		"broker":    c.MQTT.Broker,
		"baseTopic": c.MQTT.BaseTopic,
		"connected": s.MQTT.Connected(),
	}
	out["moisture"] = map[string]any{"enabled": c.MoistureEnabled}
	out["tasmota"] = map[string]any{"pulseTimeMinutes": c.PulseTimeMinutes}
	out["evapotranspiration"] = c.Evapotranspiration
	out["notifications"] = map[string]any{
		"configured":     s.Notifier.Configured(),
		"valveFailure":   c.Notifications.ValveFailure,
		"weatherOutage":  c.Notifications.WeatherOutage,
		"runInterrupted": c.Notifications.RunInterrupted,
		"dailyCheck":     c.Notifications.DailyCheck,
	}
	return out
}

func (s *server) getSettingsConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.publicConfig(s.Config.Get()))
}

// msgConfigNotSaved is the error of a failed configuration write; it holds
// no details of the file or its content (BE-07).
const msgConfigNotSaved = "Konfiguration konnte nicht in der Datenbank gespeichert werden"

// postSettingsConfig saves weather settings and zone names. Device settings
// are runtime-only and cannot be changed through this endpoint.
func (s *server) postSettingsConfig(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	if _, ok := body["loxone"]; ok {
		failure(w, http.StatusConflict, "Loxone-Einstellungen werden über Umgebungsvariablen verwaltet; Backend nach Änderung neu starten")
		return
	}
	var moisture *bool
	if raw, present := body["moisture"]; present {
		m, ok := raw.(map[string]any)
		if !ok {
			failure(w, http.StatusBadRequest, "moisture.enabled muss ein Boolean sein")
			return
		}
		enabled, ok := m["enabled"].(bool)
		if !ok {
			failure(w, http.StatusBadRequest, "moisture.enabled muss ein Boolean sein")
			return
		}
		moisture = &enabled
	}
	pulseTime := 0 // 0: not sent
	if raw, present := body["tasmota"]; present {
		m, _ := raw.(map[string]any)
		minutes, ok := m["pulseTimeMinutes"].(float64)
		if !ok || !appconfig.ValidPulseTimeMinutes(minutes) {
			failure(w, http.StatusBadRequest, fmt.Sprintf("tasmota.pulseTimeMinutes muss eine ganze Zahl von 1 bis %d sein", appconfig.MaxPulseTimeMinutes))
			return
		}
		pulseTime = int(minutes)
	}
	var et *appconfig.Evapotranspiration
	if raw, present := body["evapotranspiration"]; present {
		e, err := parseEvapotranspiration(raw)
		if err != nil {
			failure(w, http.StatusBadRequest, "evapotranspiration: "+err.Error())
			return
		}
		et = &e
	}
	var events map[string]bool
	if raw, present := body["notifications"]; present {
		var ok bool
		if events, ok = notificationEvents(raw); !ok {
			failure(w, http.StatusBadRequest, "notifications erwartet Booleans für valveFailure, weatherOutage, runInterrupted oder dailyCheck")
			return
		}
	}
	// Saving only these options does not complete the setup.
	optionsOnly := len(body) > 0
	for key := range body {
		optionsOnly = optionsOnly && (key == "moisture" || key == "tasmota" || key == "evapotranspiration" || key == "notifications")
	}
	var zones []store.ZoneName
	if list, ok := body["zones"].([]any); ok {
		for _, e := range list {
			m, _ := e.(map[string]any)
			zones = append(zones, store.ZoneName{ID: m["id"], Name: m["name"]})
		}
	}
	moistureChanged := false
	update := func(c *appconfig.Config) error {
		if moisture != nil {
			moistureChanged = c.MoistureEnabled != *moisture
			c.MoistureEnabled = *moisture
		}
		if wm, ok := body["weather"].(map[string]any); ok {
			submitted := map[string]any{}
			for k, v := range wm {
				submitted[k] = v
			}
			// Without a new key the stored key of the same provider stays.
			if !appconfig.Truthy(submitted["apiKey"]) && submitted["provider"] == c.Weather.Provider {
				submitted["apiKey"] = c.Weather.APIKey
			}
			c.Weather = appconfig.NormalizeWeather(submitted)
		}
		if pulseTime != 0 {
			c.PulseTimeMinutes = pulseTime
		}
		if et != nil {
			c.Evapotranspiration = *et
		}
		for name, target := range map[string]*bool{
			"valveFailure":   &c.Notifications.ValveFailure,
			"weatherOutage":  &c.Notifications.WeatherOutage,
			"runInterrupted": &c.Notifications.RunInterrupted,
			"dailyCheck":     &c.Notifications.DailyCheck,
		} {
			if on, sent := events[name]; sent {
				*target = on
			}
		}
		if !optionsOnly {
			c.Initialized = true
		}
		return nil
	}
	_, err = s.Config.UpdateInTx(r.Context(), update, func(tx *store.Tx) error {
		return tx.UpdateZoneNames(r.Context(), zones)
	})
	if err != nil {
		s.Logger.Error("configuration transaction failed", "error", err)
		failure(w, http.StatusInternalServerError, msgConfigNotSaved)
		return
	}
	if moistureChanged && s.OnMoistureChanged != nil {
		s.OnMoistureChanged()
	}
	s.Logger.Info("configuration saved", "zones", len(zones))
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Konfiguration gespeichert"})
}

func (s *server) getWinterMode(w http.ResponseWriter, r *http.Request) {
	wm, err := s.Store.WinterMode(r.Context())
	if err != nil {
		s.Logger.Error("winter mode", "error", err)
		failure(w, http.StatusInternalServerError, "Wintersperre konnte nicht geladen werden")
		return
	}
	writeJSON(w, http.StatusOK, wm)
}

func (s *server) postWinterMode(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	enabled, ok := body["enabled"].(bool)
	if !ok {
		failure(w, http.StatusBadRequest, "enabled muss ein Boolean sein")
		return
	}
	if err := s.Store.SetWinterMode(r.Context(), enabled, s.Now()); err != nil {
		s.Logger.Error("winter mode not saved", "error", err)
		failure(w, http.StatusInternalServerError, "Wintersperre konnte nicht gespeichert werden")
		return
	}
	wm, err := s.Store.WinterMode(r.Context())
	if err != nil {
		s.Logger.Error("winter mode", "error", err)
		failure(w, http.StatusInternalServerError, "Wintersperre konnte nicht gespeichert werden")
		return
	}
	s.MQTT.WinterMode(r.Context(), enabled)
	msg := "🌱 Wintersperre deaktiviert"
	if enabled {
		msg = "❄️ Wintersperre aktiviert"
	}
	s.Logger.Info("winter mode changed", "enabled", enabled)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": msg, "winterMode": wm})
}

func (s *server) getDailyCheck(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.Settings(r.Context(), "daily_check_%")
	if err != nil {
		errorOnly(w, http.StatusInternalServerError, err.Error())
		return
	}
	get := func(k string) string { return rows["daily_check_"+k].String }
	out := map[string]any{
		"enabled":     get("enabled") == "1",
		"time":        orDefault(get("time"), "04:00"),
		"mode":        orDefault(get("mode"), "zones"),
		"sequence_id": nil,
	}
	if id, ok := parseIntJS(get("sequence_id")); ok && get("sequence_id") != "" {
		out["sequence_id"] = id
	}
	writeJSON(w, http.StatusOK, out)
}

// postDailyCheck stores the daily check settings in one transaction and
// reschedules the daily check.
func (s *server) postDailyCheck(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	enabled := "0"
	if appconfig.Truthy(body["enabled"]) {
		enabled = "1"
	}
	value := func(v any, def string) any {
		if !appconfig.Truthy(v) {
			return def
		}
		return jsString(v)
	}
	var seq any
	if appconfig.Truthy(body["sequence_id"]) {
		seq = jsString(body["sequence_id"])
	}
	err = s.Store.SetSettings(r.Context(), [][2]any{
		{"daily_check_enabled", enabled},
		{"daily_check_time", value(body["time"], "04:00")},
		{"daily_check_mode", value(body["mode"], "zones")},
		{"daily_check_sequence_id", seq},
	})
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	// The response echoes the fields of the request.
	cfg := map[string]any{}
	for _, k := range []string{"enabled", "time", "mode", "sequence_id"} {
		if v, ok := body[k]; ok {
			cfg[k] = v
		}
	}
	s.Logger.Info("daily check settings saved")
	s.schedulesChanged()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Einstellungen gespeichert", "config": cfg})
}

func (s *server) controlMethods(w http.ResponseWriter, r *http.Request) {
	type method struct {
		Value        string `json:"value"`
		Label        string `json:"label"`
		RequiresMQTT bool   `json:"requires_mqtt"`
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"methods": []method{
			{"loxone", "Loxone Miniserver", false},
			{"tasmota", "Tasmota (MQTT)", true},
		},
		"mqtt_connected": s.MQTT.Connected(),
		"mqtt_enabled":   s.Config.Get().MQTT.Enabled,
	})
}

// --- MQTT settings ---

func (s *server) mqttStatus(w http.ResponseWriter, r *http.Request) {
	c := s.Config.Get().MQTT
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":   c.Enabled,
		"connected": s.MQTT.Connected(),
		"broker":    c.Broker,
		"baseTopic": c.BaseTopic,
	})
}

// mqttConfig rejects runtime changes because MQTT settings are supplied by
// environment variables and require a process restart to take effect.
func (s *server) mqttConfig(w http.ResponseWriter, r *http.Request) {
	failure(w, http.StatusConflict, "MQTT-Einstellungen werden über Umgebungsvariablen verwaltet; Backend nach Änderung neu starten")
}

// --- seasonal factors ---

var monthNames = [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni",
	"Juli", "August", "September", "Oktober", "November", "Dezember"}

func (s *server) seasonalFactors(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Store.SeasonalFactors(r.Context())
	if err != nil {
		errorOnly(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *server) seasonalFactorCurrent(w http.ResponseWriter, r *http.Request) {
	month := int(s.Now().In(s.Location).Month())
	f, err := s.Store.SeasonalFactor(r.Context(), month)
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	out := map[string]any{"month": month, "month_name": monthNames[month-1], "factor": nil, "percentage": 0}
	if f != nil {
		out["factor"] = *f
		out["percentage"] = roundJS(*f * 100)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) putSeasonalFactor(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	month, ok := parseIntJS(r.PathValue("month"))
	if !ok || month < 1 || month > 12 {
		errorOnly(w, http.StatusBadRequest, "Ungültiger Monat (1-12 erwartet)")
		return
	}
	factor, ok := body["factor"].(float64)
	if !ok || factor < 0 || factor > 1.0 {
		errorOnly(w, http.StatusBadRequest, "Ungültiger Faktor (0.0-1.0 erwartet)")
		return
	}
	if err := s.Store.SetSeasonalFactor(r.Context(), int(month), factor); err != nil {
		s.Logger.Error("seasonal factor not saved", "month", month, "error", err)
		errorOnly(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Logger.Info("seasonal factor saved", "month", month, "factor", factor)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "month": month, "factor": factor, "percentage": roundJS(factor * 100),
	})
}

// seasonalFactorsBulk validates all twelve factors first and saves them in
// one transaction (BE-08).
func (s *server) seasonalFactorsBulk(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	list, ok := body["factors"].([]any)
	if !ok || len(list) != 12 {
		errorOnly(w, http.StatusBadRequest, "12 Faktoren erwartet")
		return
	}
	var factors [12]float64
	for i, v := range list {
		f, ok := v.(float64)
		if !ok || f < 0 || f > 1.0 {
			errorOnly(w, http.StatusBadRequest,
				"Ungültiger Faktor für Monat "+strconv.Itoa(i+1)+": "+jsString(v)+" (0.0-1.0 erwartet)")
			return
		}
		factors[i] = f
	}
	if err := s.Store.SetSeasonalFactors(r.Context(), factors); err != nil {
		s.internalError(w, r, err, false)
		return
	}
	s.Logger.Info("seasonal factors saved")
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Alle Faktoren aktualisiert"})
}

// --- helpers ---

func str(v any) string {
	s, _ := v.(string)
	return s
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
