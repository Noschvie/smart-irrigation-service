// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Routes of plan step 4: starting and stopping zones through the run
// control, and creating zones with their control target (BE-03, E-05),
// which the start and stop routes need.

const (
	msgWinterLock    = "Wintersperre aktiv"
	msgWinterLockGUI = "❄️ Bewässerung im Wintermodus deaktiviert"
	msgZoneNotFound  = "Zone nicht gefunden"
)

var webUI = control.Trigger{Type: "manual", Source: "web_ui"}

// positiveInt is toPositiveInt of the Node backend: parseInt of the value,
// or def if that is not a positive integer.
func positiveInt(v any, def int64) int64 {
	if v == nil {
		return def
	}
	n, ok := parseIntJS(jsString(v))
	if !ok || n <= 0 {
		return def
	}
	return n
}

// switchFailure answers a failed valve command with HTTP 502 (E-03).
func (s *server) switchFailure(w http.ResponseWriter, r *http.Request, err error) {
	var serr *control.SwitchError
	switch {
	case errors.Is(err, control.ErrLegacyMQTT):
		failure(w, http.StatusBadRequest, err.Error())
	case errors.As(err, &serr):
		failure(w, http.StatusBadGateway, err.Error())
	case errors.Is(err, control.ErrWinterLock):
		writeJSON(w, http.StatusLocked, map[string]any{"success": false, "error": msgWinterLock, "message": msgWinterLockGUI})
	case errors.Is(err, control.ErrZoneNotFound):
		failure(w, http.StatusBadRequest, msgZoneNotFound)
	case errors.Is(err, control.ErrAborted):
		failure(w, http.StatusConflict, "Start durch Stopp abgebrochen")
	case errors.Is(err, control.ErrStopInProgress):
		failure(w, http.StatusConflict, control.ErrStopInProgress.Error())
	case errors.Is(err, control.ErrClosed):
		failure(w, http.StatusServiceUnavailable, "Backend wird beendet")
	default:
		s.internalError(w, r, err, true)
	}
}

// withFeedback adds confirmed for devices that report their state:
// confirmed:false means the command was sent but the device did not answer
// in time (E-03).
func withFeedback(resp map[string]any, fb actuator.Feedback) map[string]any {
	if fb != actuator.NoFeedback {
		resp["confirmed"] = fb == actuator.Confirmed
	}
	return resp
}

func (s *server) startZone(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		failure(w, http.StatusBadRequest, "Ungültige Zone-ID")
		return
	}
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	ctx := r.Context()
	wm, err := s.Store.WinterMode(ctx)
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	if wm.Enabled {
		writeJSON(w, http.StatusLocked, map[string]any{"success": false, "error": msgWinterLock, "message": msgWinterLockGUI})
		return
	}
	zone, found, err := s.Store.ZoneTarget(ctx, id)
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	if !found {
		failure(w, http.StatusBadRequest, msgZoneNotFound)
		return
	}
	minutes := positiveInt(body["duration"], positiveInt(zone.DefaultMinute, 10))
	res, err := s.Control.StartZone(id, time.Duration(minutes)*time.Minute, webUI)
	if err != nil {
		s.switchFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, withFeedback(map[string]any{
		"success": true,
		"message": fmt.Sprintf("Zone %d gestartet für %d Minuten", id, minutes),
	}, res.Feedback))
}

func (s *server) stopZone(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		failure(w, http.StatusBadRequest, "Ungültige Zone-ID")
		return
	}
	res, err := s.Control.StopZone(r.Context(), id, webUI)
	if err != nil {
		s.switchFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, withFeedback(map[string]any{
		"success": true,
		"message": fmt.Sprintf("Zone %d gestoppt", id),
	}, res.Feedback))
}

// stopAllBody adds the partial results of a stop: zones whose device did
// not confirm, and zones that could not be switched off.
func stopAllBody(resp map[string]any, res control.StopAllResult) map[string]any {
	if len(res.Unconfirmed) > 0 {
		resp["unconfirmed_zones"] = res.Unconfirmed
	}
	if len(res.Failed) > 0 {
		failed := make([]map[string]any, len(res.Failed))
		for i, f := range res.Failed {
			failed[i] = map[string]any{"zone_id": f.ZoneID, "error": f.Err.Error()}
		}
		resp["failed_zones"] = failed
		resp["success"] = false
		resp["error"] = fmt.Sprintf("%d Zonen konnten nicht ausgeschaltet werden", len(res.Failed))
	}
	return resp
}

func (s *server) stopAllZones(w http.ResponseWriter, r *http.Request) {
	res, err := s.Control.StopAll(r.Context(), webUI)
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	body := stopAllBody(map[string]any{
		"success": true,
		"message": fmt.Sprintf("%d Zonen gestoppt", res.ZonesStopped),
	}, res)
	if len(res.Failed) > 0 {
		body["zones_stopped"] = res.ZonesStopped
		writeJSON(w, http.StatusBadGateway, body)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *server) stopAll(w http.ResponseWriter, r *http.Request) {
	res, err := s.Control.StopAll(r.Context(), control.Trigger{Type: "manual", Source: "web_ui_stop_all"})
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	body := stopAllBody(map[string]any{
		"success":           true,
		"message":           fmt.Sprintf("%d Zonen und %d Sequenzen gestoppt", res.ZonesStopped, res.RunsStopped),
		"zones_stopped":     res.ZonesStopped,
		"sequences_stopped": res.RunsStopped,
	}, res)
	status := http.StatusOK
	if len(res.Failed) > 0 {
		status = http.StatusBadGateway
	}
	writeJSON(w, status, body)
}

// errBadField is a request field of the wrong type.
type errBadField string

func (e errBadField) Error() string { return string(e) }

// optString reads a text field: missing gives nil, null an empty string,
// numbers their text like the Node backend stores them.
func optString(body map[string]any, key string) (*string, error) {
	v, ok := body[key]
	if !ok {
		return nil, nil
	}
	switch x := v.(type) {
	case nil:
		s := ""
		return &s, nil
	case string:
		return &x, nil
	case float64:
		s := jsString(x)
		return &s, nil
	}
	return nil, errBadField(key + " muss eine Zeichenkette sein")
}

// optInt reads an integer field (number or numeric text).
func optInt(body map[string]any, key string) (*int64, error) {
	v, ok := body[key]
	if !ok || v == nil {
		return nil, nil
	}
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			n := int64(x)
			return &n, nil
		}
	case string:
		if n, ok := parseIntJS(x); ok {
			return &n, nil
		}
	}
	return nil, errBadField(key + " muss eine ganze Zahl sein")
}

func optBool(body map[string]any, key string) *bool {
	v, ok := body[key]
	if !ok {
		return nil
	}
	b := truthy(v)
	return &b
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	}
	return true
}

// zoneControl reads the control fields of a request. control_method counts
// only if it is a non-empty text, as in the Node backend.
func zoneControl(body map[string]any) (store.ZoneControl, error) {
	var c store.ZoneControl
	var err error
	if m, ok := body["control_method"].(string); ok && m != "" {
		c.Method = &m
	} else if v, ok := body["control_method"]; ok && v != nil && v != "" {
		return c, errBadField("control_method muss eine Zeichenkette sein")
	}
	for _, f := range []struct {
		key string
		dst **string
	}{
		{"loxone_output", &c.LoxoneOutput},
		{"tasmota_topic", &c.TasmotaTopic},
	} {
		if *f.dst, err = optString(body, f.key); err != nil {
			return c, err
		}
	}
	if c.TasmotaRelay, err = optInt(body, "tasmota_relay"); err != nil {
		return c, err
	}
	return c, nil
}

// zoneWriteError answers validation errors with 400, a missing zone with
// 404 and other errors with 500.
func (s *server) zoneWriteError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *store.ValidationError
	var ferr errBadField
	switch {
	case errors.As(err, &verr), errors.As(err, &ferr):
		errorOnly(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrNotFound):
		errorOnly(w, http.StatusNotFound, msgZoneNotFound)
	default:
		s.internalError(w, r, err, false)
	}
}

// createZone creates a zone with its control method and target in one
// step (BE-03). Without control_method the request is rejected (E-05).
func (s *server) createZone(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	nz := store.NewZone{}
	name, err := optString(body, "name")
	if err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	if name != nil {
		nz.Name = *name
	}
	if v, ok := body["position"]; ok && truthy(v) {
		nz.Position = v
		if _, isNum := v.(float64); isNum {
			nz.Position = toSQLInt(v)
		} else if _, isStr := v.(string); !isStr {
			s.zoneWriteError(w, r, errBadField("position muss eine Zahl oder Zeichenkette sein"))
			return
		}
	}
	if nz.LoxoneInput, err = optString(body, "loxone_input"); err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	if nz.DefaultMins, err = optInt(body, "default_duration"); err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	if nz.DefaultMins != nil && *nz.DefaultMins <= 0 {
		s.zoneWriteError(w, r, errBadField("default_duration muss größer als 0 sein"))
		return
	}
	if nz.Control, err = zoneControl(body); err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	id, err := s.Store.CreateZone(r.Context(), nz)
	if err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	s.Logger.Info("zone created", "zone", id, "method", *nz.Control.Method)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "id": id, "message": "Zone hinzugefügt"})
}

func toSQLInt(v any) any {
	if f, ok := v.(float64); ok && f == float64(int64(f)) {
		return int64(f)
	}
	return v
}

// deleteZone switches an open zone off before deleting it, so no valve is
// left without a zone that could stop it. If switching off fails, the zone
// is kept; an unconfirmed OFF does not prevent the deletion.
func (s *server) deleteZone(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIntJS(r.PathValue("id"))
	if !ok {
		errorOnly(w, http.StatusNotFound, msgZoneNotFound)
		return
	}
	for _, open := range s.Control.OpenZones() {
		if open == id {
			if _, err := s.Control.StopZone(r.Context(), id, control.Trigger{Type: "manual", Source: "zone_deleted"}); err != nil {
				s.switchFailure(w, r, err)
				return
			}
		}
	}
	if err := s.Store.DeleteZone(r.Context(), id); err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	s.Control.Forget(id)
	s.Logger.Info("zone deleted", "zone", id)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Zone gelöscht"})
}

func (s *server) updateZoneControl(w http.ResponseWriter, r *http.Request) {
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
	c, err := zoneControl(body)
	if err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	if err := s.Store.UpdateZoneControl(r.Context(), id, c); err != nil {
		s.zoneWriteError(w, r, err)
		return
	}
	resp := map[string]any{"success": true, "message": "Steuerung aktualisiert"}
	if c.Method != nil {
		resp["control_method"] = *c.Method
	}
	s.Logger.Info("zone control updated", "zone", id)
	writeJSON(w, http.StatusOK, resp)
}
