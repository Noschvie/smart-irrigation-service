// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Routes of plan step 5: zone settings, sequences and schedules (BE-03,
// BE-05, BE-06). Paths, messages and error forms follow the Node backend;
// requests it stored without checking are validated here (E-10: broken
// routes are ported with their intended behaviour).

const (
	msgSequenceNotFound = "Sequenz nicht gefunden"
	msgScheduleNotFound = "Zeitplan nicht gefunden"
)

func (s *server) schedulerTimezones(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		Success         bool    `json:"success"`
		WeeklySchedules *string `json:"weekly_schedules"`
		DailyCheck      *string `json:"daily_check"`
	}{
		Success:         true,
		WeeklySchedules: schedulerTimezone(s.ScheduleLocation),
		DailyCheck:      schedulerTimezone(s.DailyCheckLocation),
	})
}

// schedulerTimezone never guesses an IANA identifier from a local zone
// abbreviation or a UTC offset, neither of which describes DST rules.
func schedulerTimezone(loc *time.Location) *string {
	if loc == nil {
		return nil
	}
	name := loc.String()
	if name == "" || name == "Local" {
		return nil
	}
	if _, err := time.LoadLocation(name); err != nil {
		return nil
	}
	return &name
}

// withMoistureStatus adds moisture_status to a zone row (BE-05): valid,
// missing, stale or invalid. moisture stays as stored for old clients.
func (s *server) withMoistureStatus(row *store.Row) {
	if !s.Config.Get().MoistureEnabled {
		row.Set("moisture_status", string(irrigation.MoistureDisabled))
		return
	}
	var value *int64
	if v, ok := row.Get("moisture"); ok {
		if n, ok := v.(int64); ok {
			value = &n
		}
	}
	var at *time.Time
	if v, ok := row.Get("moisture_updated_at"); ok {
		if str, ok := v.(string); ok {
			if t, err := time.Parse(time.RFC3339, str); err == nil {
				at = &t
			}
		}
	}
	row.Set("moisture_status", string(irrigation.Moisture(value, at, s.Now(), s.MoistureMaxAge)))
}

// updateZone changes name, thresholds, automation flag and default
// duration of a zone. 0 is a valid threshold (BE-05).
func (s *server) updateZone(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusNotFound, msgZoneNotFound)
		return
	}
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	var zs store.ZoneSettings
	if v, ok := body["name"]; ok && v != nil {
		name, isStr := v.(string)
		if !isStr {
			s.zoneWriteError(w, r, errBadField("name muss eine Zeichenkette sein"))
			return
		}
		zs.Name = &name
	}
	for _, f := range []struct {
		key string
		dst **int64
	}{
		{"moisture_threshold", &zs.MoistureThreshold},
		{"moisture_optimal", &zs.MoistureOptimal},
		{"default_duration", &zs.DefaultDuration},
	} {
		if *f.dst, err = optInt(body, f.key); err != nil {
			s.zoneWriteError(w, r, err)
			return
		}
	}
	zs.AutoWaterEnabled = optBool(body, "auto_water_enabled")
	if err := s.Store.UpdateZoneSettings(r.Context(), id, zs); err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Einstellungen gespeichert"})
}

// sequenceBody reads name and steps of a sequence request. Steps are
// objects with integer zone_id and duration (minutes).
func sequenceBody(body map[string]any) (string, []store.SequenceStep, error) {
	name, _ := body["name"].(string)
	raw, _ := body["zones"].([]any)
	if name == "" || len(raw) == 0 {
		return "", nil, errBadField("Name und Zonen erforderlich")
	}
	steps := make([]store.SequenceStep, 0, len(raw))
	for _, v := range raw {
		m, ok := v.(map[string]any)
		if !ok {
			return "", nil, errBadField("Ungültige Zonen-Daten")
		}
		z, okZ := m["zone_id"].(float64)
		d, okD := m["duration"].(float64)
		if !okZ || !okD || z != float64(int64(z)) || d != float64(int64(d)) {
			return "", nil, errBadField("Ungültige Zonen-Daten")
		}
		steps = append(steps, store.SequenceStep{ZoneID: int64(z), Duration: int64(d)})
	}
	return name, steps, nil
}

func isValidation(err error) bool {
	var verr *store.ValidationError
	var ferr errBadField
	return errors.As(err, &verr) || errors.As(err, &ferr)
}

func (s *server) createSequence(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	name, steps, err := sequenceBody(body)
	if err == nil {
		var id int64
		if id, err = s.Store.CreateSequence(r.Context(), name, steps); err == nil {
			s.Logger.Info("sequence created", "sequence", id, "steps", len(steps))
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "id": id, "message": "Sequenz erstellt"})
			return
		}
	}
	if isValidation(err) {
		errorOnly(w, http.StatusBadRequest, err.Error())
		return
	}
	s.internalError(w, r, err, false)
}

func (s *server) updateSequence(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	name, steps, err := sequenceBody(body)
	if err == nil {
		id, ok := parseIntJS(r.PathValue("id"))
		if !ok {
			failure(w, http.StatusNotFound, msgSequenceNotFound)
			return
		}
		if err = s.Store.UpdateSequence(r.Context(), id, name, steps); err == nil {
			s.Logger.Info("sequence updated", "sequence", id, "steps", len(steps))
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Sequenz aktualisiert"})
			return
		}
	}
	switch {
	case isValidation(err):
		failure(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrNotFound):
		failure(w, http.StatusNotFound, msgSequenceNotFound)
	default:
		s.internalError(w, r, err, true)
	}
}

func (s *server) deleteSequence(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusNotFound, msgSequenceNotFound)
		return
	}
	switch err := s.Store.DeleteSequence(r.Context(), id); {
	case errors.Is(err, store.ErrNotFound):
		errorOnly(w, http.StatusNotFound, msgSequenceNotFound)
	case err != nil:
		s.internalError(w, r, err, false)
	default:
		s.Logger.Info("sequence deleted", "sequence", id)
		s.schedulesChanged()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Sequenz gelöscht"})
	}
}

// startFailure answers an error of starting a sequence.
func (s *server) startFailure(w http.ResponseWriter, r *http.Request, err error, notFound string) {
	switch {
	case errors.Is(err, irrigation.ErrSequenceNotFound):
		failure(w, http.StatusNotFound, notFound)
	case errors.Is(err, control.ErrInvalidRun), isValidation(err):
		failure(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, control.ErrClosed):
		failure(w, http.StatusServiceUnavailable, "Backend wird beendet")
	case errors.Is(err, control.ErrStopInProgress), errors.Is(err, control.ErrAborted):
		failure(w, http.StatusConflict, err.Error())
	default:
		s.internalError(w, r, err, true)
	}
}

// startSequence starts a sequence in the background, as the Node backend
// does; the answer does not wait for the first zone.
func (s *server) startSequence(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		failure(w, http.StatusNotFound, msgSequenceNotFound)
		return
	}
	run, err := s.Irrigation.StartSequence(r.Context(), id, control.Trigger{Type: "sequence", Source: "manual_start"})
	if err != nil {
		s.startFailure(w, r, err, msgSequenceNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": fmt.Sprintf("Sequenz \"%s\" gestartet", run.Sequence.Name),
		"zones":   len(run.Sequence.Steps),
		"run_id":  run.RunID,
	})
}

// scheduleBody reads the fields of a schedule request. days is a JSON
// array inside a string as the GUI sends it; a plain array is accepted and
// stored the same way. enabled is a flag (true/false or 0/1).
func scheduleBody(body map[string]any) (store.ScheduleFields, error) {
	var f store.ScheduleFields
	if v, ok := body["name"]; ok {
		f.NameSet = true
		switch x := v.(type) {
		case nil:
		case string:
			f.Name = &x
		default:
			return f, errBadField("name muss eine Zeichenkette sein")
		}
	}
	if v, ok := body["sequence_id"]; ok && v != nil {
		n, err := optInt(body, "sequence_id")
		if err != nil {
			return f, err
		}
		f.SequenceID = n
	}
	if v, ok := body["days"]; ok && v != nil {
		switch x := v.(type) {
		case string:
			f.Days = &x
		case []any:
			b, _ := json.Marshal(x)
			str := string(b)
			f.Days = &str
		default:
			return f, errBadField("days muss ein JSON-Array mit Wochentagen 0 bis 6 sein, z. B. \"[1,3,5]\"")
		}
	}
	if v, ok := body["time"]; ok && v != nil {
		str, isStr := v.(string)
		if !isStr {
			return f, errBadField("time muss eine Uhrzeit HH:MM sein")
		}
		f.Time = &str
	}
	if v, ok := body["enabled"]; ok && v != nil {
		switch x := v.(type) {
		case bool:
			f.Enabled = &x
		case float64:
			if x != 0 && x != 1 {
				return f, errBadField("enabled muss true/false oder 0/1 sein")
			}
			b := x == 1
			f.Enabled = &b
		default:
			return f, errBadField("enabled muss true/false oder 0/1 sein")
		}
	}
	return f, nil
}

// schedulesChanged tells the scheduler (plan 5.6) to reload.
func (s *server) schedulesChanged() {
	if s.OnSchedulesChanged != nil {
		s.OnSchedulesChanged()
	}
}

func (s *server) createSchedule(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	// Required like in the Node backend: sequence_id, days and time.
	if !truthy(body["sequence_id"]) || !truthy(body["days"]) || !truthy(body["time"]) {
		errorOnly(w, http.StatusBadRequest, "Fehlende Daten")
		return
	}
	f, err := scheduleBody(body)
	if err == nil {
		var id int64
		if id, err = s.Store.CreateSchedule(r.Context(), f); err == nil {
			s.Logger.Info("schedule created", "schedule", id)
			s.schedulesChanged()
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "id": id, "message": "Zeitplan erstellt"})
			return
		}
	}
	if isValidation(err) {
		errorOnly(w, http.StatusBadRequest, err.Error())
		return
	}
	s.internalError(w, r, err, false)
}

func (s *server) updateSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusNotFound, msgScheduleNotFound)
		return
	}
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	f, err := scheduleBody(body)
	if err == nil {
		if err = s.Store.UpdateSchedule(r.Context(), id, f); err == nil {
			s.Logger.Info("schedule updated", "schedule", id)
			s.schedulesChanged()
			writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Zeitplan aktualisiert"})
			return
		}
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		errorOnly(w, http.StatusNotFound, msgScheduleNotFound)
	case isValidation(err):
		errorOnly(w, http.StatusBadRequest, err.Error())
	default:
		s.internalError(w, r, err, false)
	}
}

func (s *server) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusNotFound, msgScheduleNotFound)
		return
	}
	switch err := s.Store.DeleteSchedule(r.Context(), id); {
	case errors.Is(err, store.ErrNotFound):
		errorOnly(w, http.StatusNotFound, msgScheduleNotFound)
	case err != nil:
		s.internalError(w, r, err, false)
	default:
		s.Logger.Info("schedule deleted", "schedule", id)
		s.schedulesChanged()
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Zeitplan gelöscht"})
	}
}

// runSchedule starts the sequence of a schedule now, as a manual run.
func (s *server) runSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		failure(w, http.StatusBadRequest, "Ungültige Zeitplan-ID")
		return
	}
	seqID, name, found, err := s.Store.ScheduleSequence(r.Context(), id)
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	if !found {
		failure(w, http.StatusNotFound, msgScheduleNotFound)
		return
	}
	run, err := s.Irrigation.StartSequence(r.Context(), seqID,
		control.Trigger{Type: "manual", Source: fmt.Sprintf("schedule_%d_manual", id)})
	if err != nil {
		s.startFailure(w, r, err, "Zugehörige Sequenz nicht gefunden")
		return
	}
	if name == "" {
		name = fmt.Sprintf("#%d", id)
	}
	var total int64
	for _, st := range run.Sequence.Steps {
		total += st.Duration
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"message":        fmt.Sprintf("Zeitplan \"%s\" gestartet", name),
		"sequence":       run.Sequence.Name,
		"zones_count":    len(run.Sequence.Steps),
		"total_duration": total,
		"run_id":         run.RunID,
	})
}
