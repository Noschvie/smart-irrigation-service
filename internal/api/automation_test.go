// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"fmt"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
)

func TestZoneUpdate(t *testing.T) {
	e := newEnvWith(t, actuatortest.New())
	id := e.createLoxoneZone("VI_1")
	path := fmt.Sprintf("/api/zones/%d", id)

	o := expect(t, e.do("PUT", path, map[string]any{
		"name": "Beet", "moisture_threshold": 0, "moisture_optimal": "55", "auto_water_enabled": true, "default_duration": 7,
	}), 200).object(t)
	if o["success"] != true || o["message"] != "Einstellungen gespeichert" {
		t.Fatalf("update: %v", o)
	}
	z := expect(t, e.do("GET", path, nil), 200).object(t)
	if z["name"] != "Beet" || z["moisture_threshold"] != 0.0 || z["moisture_optimal"] != 55.0 ||
		z["auto_water_enabled"] != 1.0 || z["default_duration"] != 7.0 {
		t.Errorf("zone %v", z)
	}
	// Partial update keeps the other fields.
	expect(t, e.do("PUT", path, map[string]any{"auto_water_enabled": 0}), 200)
	if z := expect(t, e.do("GET", path, nil), 200).object(t); z["name"] != "Beet" || z["auto_water_enabled"] != 0.0 {
		t.Errorf("after partial update %v", z)
	}
	for _, body := range []map[string]any{
		{}, {"name": 5}, {"name": ""}, {"default_duration": 0}, {"moisture_threshold": 101},
		{"moisture_threshold": 70}, {"moisture_optimal": "abc"},
	} {
		o := expect(t, e.do("PUT", path, body), 400).object(t)
		if _, ok := o["error"].(string); !ok || o["success"] != nil {
			t.Errorf("body %v: %v", body, o)
		}
	}
	o = expect(t, e.do("PUT", "/api/zones/999", map[string]any{"name": "x"}), 404).object(t)
	if o["error"] != "Zone nicht gefunden" {
		t.Errorf("unknown zone %v", o)
	}
}

func TestMoistureStatus(t *testing.T) {
	e := newEnvWith(t, actuatortest.New())
	id := e.createLoxoneZone("VI_1")
	// New zone: moisture 0 for old clients, but no measurement (BE-05).
	z := expect(t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 200).object(t)
	if z["moisture"] != 0.0 || z["moisture_updated_at"] != nil || z["moisture_status"] != "missing" {
		t.Errorf("new zone %v", z)
	}

	// env.Now is 2026-07-31 22:30 UTC.
	exec(t, e, fmt.Sprintf(`UPDATE zones SET moisture = 0, moisture_updated_at = '2026-07-31T22:00:00Z' WHERE id = %d`, id))
	exec(t, e, `UPDATE zones SET moisture = 40, moisture_updated_at = '2026-07-29T22:00:00Z' WHERE id = 1`)
	exec(t, e, `UPDATE zones SET moisture = 140, moisture_updated_at = '2026-07-31T22:00:00Z' WHERE id = 2`)
	byID := map[float64]map[string]any{}
	for _, z := range expect(t, e.do("GET", "/api/zones", nil), 200).array(t) {
		byID[z["id"].(float64)] = z
	}
	for zid, want := range map[float64]string{float64(id): "valid", 1: "stale", 2: "invalid", 3: "missing"} {
		if got := byID[zid]["moisture_status"]; got != want {
			t.Errorf("zone %v: moisture_status %v, want %s", zid, got, want)
		}
	}
}

func TestGlobalMoistureSetting(t *testing.T) {
	e := newEnvWith(t, actuatortest.New())
	id := e.createLoxoneZone("VI_1")
	path := fmt.Sprintf("/api/zones/%d", id)
	exec(t, e, fmt.Sprintf(`UPDATE zones SET moisture = 42, moisture_updated_at = '2026-07-31T22:00:00Z' WHERE id = %d`, id))
	cfg := expect(t, e.do("GET", "/api/settings/config", nil), 200).object(t)
	if cfg["moisture"].(map[string]any)["enabled"] != true {
		t.Fatalf("default: %v", cfg)
	}
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": false}}), 200)
	z := expect(t, e.do("GET", path, nil), 200).object(t)
	if z["moisture"] != 42.0 || z["moisture_status"] != "disabled" || z["moisture_updated_at"] == nil {
		t.Fatalf("disabled zone: %v", z)
	}
	expect(t, e.do("POST", "/api/mqtt/test", map[string]any{"sensor": "ct", "value": 42}), 409)
	expect(t, e.do("PUT", path, map[string]any{"moisture_threshold": 20}), 200)
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": "false"}}), 400)
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": true}}), 200)
	z = expect(t, e.do("GET", path, nil), 200).object(t)
	if z["moisture"] != 42.0 || z["moisture_status"] != "valid" || z["moisture_threshold"] != 20.0 {
		t.Fatalf("re-enabled zone: %v", z)
	}
}

func TestSequenceRoutes(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	a, b := e.createLoxoneZone("VI_1"), e.createLoxoneZone("VI_2")

	o := expect(t, e.do("POST", "/api/sequences", map[string]any{
		"name": "Morgen", "zones": []any{map[string]any{"zone_id": b, "duration": 3}, map[string]any{"zone_id": a, "duration": 1}},
	}), 200).object(t)
	if o["success"] != true || o["message"] != "Sequenz erstellt" {
		t.Fatalf("create %v", o)
	}
	id := int64(o["id"].(float64))
	seqs := expect(t, e.do("GET", "/api/sequences", nil), 200).array(t)
	steps := seqs[0]["zones"].([]any)
	if len(steps) != 2 || steps[0].(map[string]any)["zone_id"] != float64(b) {
		t.Fatalf("steps %v, order of the request kept", steps)
	}

	for _, body := range []map[string]any{
		{}, {"name": "x"}, {"name": "x", "zones": []any{}}, {"zones": []any{map[string]any{"zone_id": a, "duration": 1}}},
		{"name": "x", "zones": []any{map[string]any{"zone_id": a, "duration": 0}}},
		{"name": "x", "zones": []any{map[string]any{"zone_id": a, "duration": 1.5}}},
		{"name": "x", "zones": []any{map[string]any{"zone_id": 999, "duration": 1}}},
		{"name": "x", "zones": []any{5}},
	} {
		o := expect(t, e.do("POST", "/api/sequences", body), 400).object(t)
		if _, ok := o["error"].(string); !ok || o["success"] != nil {
			t.Errorf("create %v: %v", body, o)
		}
	}
	o = expect(t, e.do("PUT", "/api/sequences/999999", map[string]any{"name": "x"}), 400).object(t)
	if o["success"] != false {
		t.Errorf("update without zones %v", o)
	}
	o = expect(t, e.do("PUT", "/api/sequences/999999", map[string]any{"name": "x", "zones": []any{map[string]any{"zone_id": a, "duration": 1}}}), 404).object(t)
	if o["success"] != false || o["error"] != "Sequenz nicht gefunden" {
		t.Errorf("update unknown %v", o)
	}
	o = expect(t, e.do("PUT", fmt.Sprintf("/api/sequences/%d", id), map[string]any{
		"name": "Abend", "zones": []any{map[string]any{"zone_id": a, "duration": 2}, map[string]any{"zone_id": b, "duration": 1}},
	}), 200).object(t)
	if o["success"] != true || o["message"] != "Sequenz aktualisiert" {
		t.Fatalf("update %v", o)
	}

	// Start: August, factor 100 %; the 1-minute step is skipped (E-07).
	o = expect(t, e.do("POST", fmt.Sprintf("/api/sequences/%d/start", id), nil), 200).object(t)
	if o["success"] != true || o["message"] != `Sequenz "Abend" gestartet` || o["zones"] != 2.0 {
		t.Fatalf("start %v", o)
	}
	if calls, err := act.WaitCalls(1, 5*time.Second); err != nil || calls[0].String() != fmt.Sprintf("%d:ON", a) {
		t.Fatalf("calls %v %v", calls, err)
	}
	o = expect(t, e.do("POST", "/api/sequences/999999/start", nil), 404).object(t)
	if o["success"] != false || o["error"] != "Sequenz nicht gefunden" {
		t.Errorf("start unknown %v", o)
	}
	expect(t, e.do("POST", "/api/operations/stop-all", nil), 200)

	o = expect(t, e.do("DELETE", fmt.Sprintf("/api/sequences/%d", id), nil), 200).object(t)
	if o["success"] != true || o["message"] != "Sequenz gelöscht" {
		t.Errorf("delete %v", o)
	}
	o = expect(t, e.do("DELETE", fmt.Sprintf("/api/sequences/%d", id), nil), 404).object(t)
	if o["error"] != "Sequenz nicht gefunden" || o["success"] != nil {
		t.Errorf("delete again %v", o)
	}
}

func TestScheduleRoutes(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	a := e.createLoxoneZone("VI_1")
	seq := int64(expect(t, e.do("POST", "/api/sequences", map[string]any{
		"name": "S", "zones": []any{map[string]any{"zone_id": a, "duration": 4}, map[string]any{"zone_id": a, "duration": 2}},
	}), 200).object(t)["id"].(float64))

	o := expect(t, e.do("POST", "/api/schedules", map[string]any{
		"name": "Früh", "sequence_id": seq, "days": "[1,3,5]", "time": "05:30", "enabled": true,
	}), 200).object(t)
	if o["success"] != true || o["message"] != "Zeitplan erstellt" {
		t.Fatalf("create %v", o)
	}
	id := int64(o["id"].(float64))
	s := expect(t, e.do("GET", fmt.Sprintf("/api/schedules/%d", id), nil), 200).object(t)
	if s["enabled"] != 1.0 || s["days"] != "[1,3,5]" || s["total_duration"] != 6.0 || s["name"] != "Früh" {
		t.Errorf("schedule %v", s)
	}
	// days as array is stored as JSON string; enabled 0.
	o = expect(t, e.do("POST", "/api/schedules", map[string]any{"sequence_id": seq, "days": []any{0, 6}, "time": "21:15", "enabled": 0}), 200).object(t)
	s = expect(t, e.do("GET", fmt.Sprintf("/api/schedules/%v", o["id"]), nil), 200).object(t)
	if s["days"] != "[0,6]" || s["enabled"] != 0.0 || s["name"] != nil {
		t.Errorf("schedule %v", s)
	}

	for _, body := range []map[string]any{
		{}, {"sequence_id": seq, "days": "[1]"},
		{"sequence_id": seq, "days": "[8]", "time": "05:00"},
		{"sequence_id": seq, "days": "[1]", "time": "25:00"},
		{"sequence_id": 999, "days": "[1]", "time": "05:00"},
		{"sequence_id": seq, "days": "[1]", "time": "05:00", "enabled": "yes"},
	} {
		o := expect(t, e.do("POST", "/api/schedules", body), 400).object(t)
		if _, ok := o["error"].(string); !ok || o["success"] != nil {
			t.Errorf("create %v: %v", body, o)
		}
	}

	expect(t, e.do("PUT", fmt.Sprintf("/api/schedules/%d", id), map[string]any{"enabled": 0}), 200)
	s = expect(t, e.do("GET", fmt.Sprintf("/api/schedules/%d", id), nil), 200).object(t)
	if s["enabled"] != 0.0 || s["time"] != "05:30" {
		t.Errorf("after toggle %v", s)
	}
	expect(t, e.do("PUT", fmt.Sprintf("/api/schedules/%d", id), map[string]any{"time": "5:30"}), 400)
	expect(t, e.do("PUT", fmt.Sprintf("/api/schedules/%d", id), map[string]any{}), 400)
	o = expect(t, e.do("PUT", "/api/schedules/999999", map[string]any{"enabled": 0}), 404).object(t)
	if o["error"] != "Zeitplan nicht gefunden" {
		t.Errorf("update unknown %v", o)
	}

	o = expect(t, e.do("POST", fmt.Sprintf("/api/schedules/%d/run", id), nil), 200).object(t)
	if o["success"] != true || o["message"] != `Zeitplan "Früh" gestartet` || o["sequence"] != "S" ||
		o["zones_count"] != 2.0 || o["total_duration"] != 6.0 {
		t.Errorf("run %v", o)
	}
	if calls, err := act.WaitCalls(1, 5*time.Second); err != nil || calls[0].String() != fmt.Sprintf("%d:ON", a) {
		t.Fatalf("calls %v %v", calls, err)
	}
	expect(t, e.do("POST", "/api/operations/stop-all", nil), 200)
	o = expect(t, e.do("POST", "/api/schedules/999999/run", nil), 404).object(t)
	if o["success"] != false || o["error"] != "Zeitplan nicht gefunden" {
		t.Errorf("run unknown %v", o)
	}
	expect(t, e.do("POST", "/api/schedules/abc/run", nil), 400)

	o = expect(t, e.do("DELETE", fmt.Sprintf("/api/schedules/%d", id), nil), 200).object(t)
	if o["success"] != true || o["message"] != "Zeitplan gelöscht" {
		t.Errorf("delete %v", o)
	}
	expect(t, e.do("DELETE", fmt.Sprintf("/api/schedules/%d", id), nil), 404)
}
