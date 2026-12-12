// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

func TestLegacyMQTTZone(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_legacy")
	raw, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE zones SET control_method = 'mqtt', mqtt_control_topic = 'old/topic', mqtt_payload_format = 'json', mqtt_retain = 1 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/zones/%d", id)
	o := expect(t, e.do("POST", path+"/start", nil), 400).object(t)
	if o["error"] != "Steuerungsart mqtt wird nicht mehr unterstützt" || len(act.Calls()) != 0 {
		t.Fatalf("legacy start: %v, commands: %v", o, act.Calls())
	}
	runID, err := e.opts.Control.StartRun(control.RunSpec{
		Kind: control.KindSequence, Steps: []control.Step{{ZoneID: id, Duration: time.Minute}},
		Start: control.Trigger{Type: "sequence", Source: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := e.opts.Control.Wait(t.Context(), runID)
	if err != nil || st.Steps[0].State != control.StepSkipped || st.Steps[0].Error != control.ErrLegacyMQTT.Error() {
		t.Fatalf("run: %+v, %v", st, err)
	}
	history, err := e.db.History(t.Context(), 10, "")
	if err != nil || len(history) != 1 {
		t.Fatalf("history: %v, %v", history, err)
	}
	if action, _ := history[0].Get("action"); action != "skipped" {
		t.Fatalf("history action: %v", action)
	}
	if source, _ := history[0].Get("trigger_source"); !strings.Contains(fmt.Sprint(source), control.ErrLegacyMQTT.Error()) {
		t.Fatalf("history reason: %v", source)
	}
	other := e.createLoxoneZone("VI_next")
	for _, kind := range []control.Kind{control.KindSequence, control.KindSchedule} {
		runID, err := e.opts.Control.StartRun(control.RunSpec{
			Kind: kind, Steps: []control.Step{{ZoneID: id, Duration: time.Minute}, {ZoneID: other, Duration: time.Millisecond}},
			Start: control.Trigger{Type: string(kind), Source: "test"},
		})
		if err != nil {
			t.Fatal(err)
		}
		st, err := e.opts.Control.Wait(t.Context(), runID)
		if err != nil || st.Steps[0].State != control.StepSkipped || st.Steps[1].State != control.StepDone {
			t.Fatalf("%s run: %+v, %v", kind, st, err)
		}
	}
	runID, err = e.opts.Control.StartRun(control.RunSpec{
		Kind: control.KindSchedule, Steps: []control.Step{{ZoneID: id, Skip: "Saisonfaktor zu niedrig"}},
		Start: control.Trigger{Type: "schedule", Source: "seasonal"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.opts.Control.Wait(t.Context(), runID); err != nil {
		t.Fatal(err)
	}
	var skipped int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM history WHERE zone_id = ? AND action = 'skipped'`, id).Scan(&skipped); err != nil || skipped != 4 {
		t.Fatalf("skipped history count %d: %v", skipped, err)
	}
	expect(t, e.do("PUT", path+"/control", map[string]any{
		"control_method": "loxone", "loxone_output": "VI_new",
		"mqtt_control_topic": 123, "mqtt_payload_format": map[string]any{}, "mqtt_retain": false,
	}), 200)
	if e.zoneField(id, "mqtt_control_topic") != "old/topic" || e.zoneField(id, "mqtt_payload_format") != "json" || e.zoneField(id, "mqtt_retain") != 1.0 {
		t.Fatal("legacy MQTT fields were changed")
	}
	expect(t, e.do("POST", path+"/start", nil), 200)
}

// A legacy MQTT zone stored as active (e.g. by the Node backend) is
// uncertain after the start and blocks other starts (interlock). It cannot
// be switched off with its old target; after the change to loxone it can,
// and starts work again.
func TestLegacyMQTTActiveValveAfterRestart(t *testing.T) {
	fake := actuatortest.New()
	e := newEnvWith(t, actuator.Set{store.MethodLoxone: fake})
	legacyA := e.createLoxoneZone("VI_a")
	legacyB := e.createLoxoneZone("VI_b")
	other := e.createLoxoneZone("VI_other")
	raw, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE zones SET control_method = 'mqtt', mqtt_control_topic = 'old/topic', is_active = 1 WHERE id IN (?, ?)`, legacyA, legacyB); err != nil {
		t.Fatal(err)
	}
	if err := e.opts.Control.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", other), nil), 502)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", legacyA), nil), 502)
	if e.zoneField(legacyA, "valve_state") != "uncertain" {
		t.Fatal("legacy valve not uncertain")
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("commands with a legacy target: %v", calls)
	}

	for id, out := range map[int64]string{legacyA: "VI_a", legacyB: "VI_b"} {
		expect(t, e.do("PUT", fmt.Sprintf("/api/zones/%d/control", id), map[string]any{
			"control_method": "loxone", "loxone_output": out,
		}), 200)
	}
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", legacyA), nil), 200)
	o := expect(t, e.do("POST", "/api/operations/stop-all", nil), 200).object(t)
	if o["success"] != true {
		t.Fatalf("stop-all: %v", o)
	}
	want := []actuatortest.Call{{Zone: legacyA, On: false}, {Zone: legacyB, On: false}}
	if calls := fake.Calls(); len(calls) != 2 || calls[0] != want[0] || calls[1] != want[1] {
		t.Fatalf("calls %v, want %v", calls, want)
	}
	for _, id := range []int64{legacyA, legacyB} {
		if e.zoneField(id, "is_active") != 0.0 || e.zoneField(id, "valve_state") != "off" {
			t.Fatalf("zone %d still active or uncertain", id)
		}
	}
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", other), nil), 200)
}

// A Tasmota start while MQTT is disconnected sends nothing: 502, the zone
// stays inactive (BE-02, E-03).
func TestZoneStartMQTTNotConnected(t *testing.T) {
	mqtt := &fakeMQTT{}
	e := newEnvWith(t, actuator.Set{store.MethodTasmota: &actuator.Tasmota{Pub: mqtt, Feedback: actuator.NewFeedbackHub()}})
	o := expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "Tasmota zone", "position": 900, "control_method": "tasmota",
		"tasmota_topic": "garden", "tasmota_relay": 1,
	}), 200).object(t)
	id := int64(o["id"].(float64))
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), map[string]any{"duration": 1}), 502).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("failed start: %v", o)
	}
	if e.zoneField(id, "is_active") != 0.0 || e.zoneField(id, "valve_state") != "off" {
		t.Fatal("zone or valve state changed after an unsent MQTT command")
	}
	if len(mqtt.messages()) != 0 {
		t.Fatal("unexpected MQTT message")
	}
}

func TestZoneCreateIgnoresLegacyMQTTFields(t *testing.T) {
	e := newEnvWith(t, actuatortest.New())
	o := expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "new", "control_method": "loxone", "loxone_output": "VI",
		"mqtt_control_topic": []any{"ignored"}, "mqtt_payload_format": map[string]any{}, "mqtt_retain": true,
	}), 200).object(t)
	z := expect(t, e.do("GET", fmt.Sprintf("/api/zones/%v", o["id"]), nil), 200).object(t)
	if z["mqtt_control_topic"] != nil || z["mqtt_payload_format"] != "text" || z["mqtt_retain"] != 0.0 {
		t.Fatalf("legacy fields changed: %v", z)
	}
}

func TestLegacyMQTTStartDoesNotInterlockOtherZone(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	active := e.createLoxoneZone("VI_active")
	legacy := e.createLoxoneZone("VI_legacy")
	raw, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE zones SET control_method = 'mqtt' WHERE id = ?`, legacy); err != nil {
		t.Fatal(err)
	}
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", active), nil), 200)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", legacy), nil), 400)
	calls := act.Calls()
	if len(calls) != 1 || calls[0] != (actuatortest.Call{Zone: active, On: true}) {
		t.Fatalf("unexpected interlock commands: %v", calls)
	}
}

func (e *env) createLoxoneZone(out string) int64 {
	e.t.Helper()
	o := expect(e.t, e.do("POST", "/api/zones", map[string]any{
		"name": "Zone " + out, "position": 900, "control_method": "loxone", "loxone_output": out,
	}), 200).object(e.t)
	if o["success"] != true || o["message"] != "Zone hinzugefügt" {
		e.t.Fatalf("create: %v", o)
	}
	return int64(o["id"].(float64))
}

func (e *env) zoneField(id int64, field string) any {
	e.t.Helper()
	return expect(e.t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 200).object(e.t)[field]
}

func TestZoneStartStop(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")

	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), map[string]any{"duration": 3}), 200).object(t)
	if o["success"] != true || o["message"] != fmt.Sprintf("Zone %d gestartet für 3 Minuten", id) {
		t.Fatalf("start: %v", o)
	}
	if _, ok := o["confirmed"]; ok {
		t.Errorf("confirmed for a device without feedback: %v", o)
	}
	if e.zoneField(id, "is_active") != 1.0 {
		t.Fatal("zone not active")
	}
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 200).object(t)
	if o["success"] != true || o["message"] != fmt.Sprintf("Zone %d gestoppt", id) {
		t.Fatalf("stop: %v", o)
	}
	if e.zoneField(id, "is_active") != 0.0 {
		t.Fatal("zone still active")
	}
	if _, ok := e.zoneField(id, "last_watered").(string); !ok {
		t.Fatal("last_watered not set")
	}
}

func TestZoneStartDefaultsAndErrors(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	for _, body := range []any{map[string]any{}, map[string]any{"duration": "abc"}, map[string]any{"duration": -2}, nil} {
		o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), body), 200).object(t)
		if o["message"] != fmt.Sprintf("Zone %d gestartet für 10 Minuten", id) {
			t.Errorf("body %v: %v, want default duration", body, o)
		}
	}
	expect(t, e.do("POST", "/api/zones/abc/start", nil), 400)
	o := expect(t, e.do("POST", "/api/zones/999/start", nil), 400).object(t)
	if o["success"] != false || o["error"] != "Zone nicht gefunden" {
		t.Errorf("unknown zone: %v", o)
	}
	expect(t, e.do("POST", "/api/zones/999/stop", nil), 400)
	expect(t, e.do("POST", "/api/zones/abc/stop", nil), 400)

	e.do("POST", "/api/settings/winter-mode", map[string]any{"enabled": true})
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 423).object(t)
	if o["success"] != false || o["error"] != "Wintersperre aktiv" || o["message"] == nil {
		t.Errorf("winter lock: %v", o)
	}
}

func TestZoneStartFailure(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	act.Fail(actuatortest.Key{Zone: id, On: true}, errors.New("Loxone: HTTP 500"))
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 502).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("failed start: %v", o)
	}
	if e.zoneField(id, "is_active") != 0.0 {
		t.Fatal("zone active after failed start (BE-02)")
	}
	act.Fail(actuatortest.Key{Zone: id, On: true}, nil)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	act.Fail(actuatortest.Key{Zone: id, On: false}, errors.New("Loxone: HTTP 500"))
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 502)
}

func TestZoneStartUnconfirmed(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	act.SetFeedback(actuatortest.Key{Zone: id, On: true}, actuator.Unconfirmed)
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200).object(t)
	if o["success"] != true || o["confirmed"] != false {
		t.Fatalf("unconfirmed start: %v (E-03)", o)
	}
	act.SetFeedback(actuatortest.Key{Zone: id, On: false}, actuator.Confirmed)
	o = expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 200).object(t)
	if o["confirmed"] != true {
		t.Fatalf("confirmed stop: %v", o)
	}
}

func TestStopAllRoutes(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	o := expect(t, e.do("POST", "/api/operations/stop-all", nil), 200).object(t)
	if o["success"] != true || o["zones_stopped"] != 1.0 || o["sequences_stopped"] != 0.0 ||
		o["message"] != "1 Zonen und 0 Sequenzen gestoppt" {
		t.Fatalf("stop-all: %v", o)
	}
	o = expect(t, e.do("POST", "/api/operations/stop-all", nil), 200).object(t)
	if o["zones_stopped"] != 0.0 {
		t.Fatalf("second stop-all: %v", o)
	}

	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	o = expect(t, e.do("POST", "/api/zones/stopall", nil), 200).object(t)
	if o["success"] != true || o["message"] != "1 Zonen gestoppt" {
		t.Fatalf("stopall: %v", o)
	}

	// Partial failure: reported with 502 and the zone (BE-01).
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	act.Fail(actuatortest.Key{Zone: id, On: false}, errors.New("Loxone: HTTP 500"))
	o = expect(t, e.do("POST", "/api/operations/stop-all", nil), 502).object(t)
	failed, _ := o["failed_zones"].([]any)
	if o["success"] != false || o["error"] == nil || len(failed) != 1 || o["zones_stopped"] != 0.0 {
		t.Fatalf("partial stop-all: %v", o)
	}
	expect(t, e.do("POST", "/api/zones/stopall", nil), 502)
	act.Fail(actuatortest.Key{Zone: id, On: false}, nil)
	expect(t, e.do("POST", "/api/zones/stopall", nil), 200)
}

func TestZoneCreate(t *testing.T) {
	e := newEnvWith(t, actuatortest.New())
	bad := []map[string]any{
		{},
		{"name": "x"}, // E-05
		{"name": "x", "control_method": "loxone"},
		{"name": "x", "control_method": "tasmota"},
		{"name": "x", "control_method": "tasmota", "tasmota_topic": "a/b"},
		{"name": "x", "control_method": "tasmota", "tasmota_topic": "a", "tasmota_relay": 0},
		{"name": "x", "control_method": "mqtt"},
		{"name": "x", "control_method": "mqtt", "mqtt_control_topic": "a", "mqtt_payload_format": "xml"},
		{"name": "x", "control_method": "zigbee"},
		{"name": "", "control_method": "loxone", "loxone_output": "VI"},
		{"name": true, "control_method": "loxone", "loxone_output": "VI"},
		{"name": "x", "control_method": "loxone", "loxone_output": "VI", "default_duration": 0},
	}
	for _, body := range bad {
		o := expect(t, e.do("POST", "/api/zones", body), 400).object(t)
		if _, ok := o["error"].(string); !ok {
			t.Errorf("%v: %v", body, o)
		}
	}
	o := expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "Beet", "control_method": "tasmota", "tasmota_topic": "garden", "tasmota_relay": 3,
	}), 200).object(t)
	id := int64(o["id"].(float64))
	z := expect(t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 200).object(t)
	if z["control_method"] != "tasmota" || z["tasmota_topic"] != "garden" || z["tasmota_relay"] != 3.0 ||
		z["position"] != "unbekannt" || z["is_active"] != 0.0 {
		t.Fatalf("zone %v", z)
	}
	expect(t, e.do("POST", "/api/zones", map[string]any{
		"name": "Hecke", "control_method": "mqtt", "mqtt_control_topic": "garden/hedge", "mqtt_payload_format": "json",
	}), 400)
}

func TestZoneControlUpdateAndDelete(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	path := fmt.Sprintf("/api/zones/%d/control", id)
	expect(t, e.do("PUT", path, map[string]any{
		"control_method": "mqtt", "mqtt_control_topic": "ct/valve", "mqtt_payload_format": "binary",
	}), 400)
	// Switching to Tasmota without a topic would leave a zone that cannot
	// be switched (BE-03).
	expect(t, e.do("PUT", path, map[string]any{"control_method": "tasmota"}), 400)
	expect(t, e.do("PUT", path, map[string]any{}), 400)
	expect(t, e.do("PUT", "/api/zones/999/control", map[string]any{"loxone_output": "x"}), 404)
	if e.zoneField(id, "control_method") != "loxone" {
		t.Fatal("rejected update changed the zone")
	}

	// Deleting an open zone switches it off first.
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), nil), 200)
	expect(t, e.do("DELETE", fmt.Sprintf("/api/zones/%d", id), nil), 200)
	if calls := act.Calls(); calls[len(calls)-1] != (actuatortest.Call{Zone: id, On: false}) {
		t.Fatalf("commands %v: open zone not switched off before delete", calls)
	}
	expect(t, e.do("GET", fmt.Sprintf("/api/zones/%d", id), nil), 404)
	expect(t, e.do("DELETE", fmt.Sprintf("/api/zones/%d", id), nil), 404)
	expect(t, e.do("DELETE", "/api/zones/abc", nil), 404)
}

func TestZoneControlRoutesNeedController(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("POST", "/api/operations/stop-all", nil), 404)
}

// A start during a running global stop is rejected with 409 (BE-01).
func TestStartDuringStopAll(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	a, b := e.createLoxoneZone("VI_1"), e.createLoxoneZone("VI_2")
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", a), nil), 200)
	<-act.Entered()
	open := act.Gate(actuatortest.Key{Zone: a, On: false})
	done := make(chan resp, 1)
	go func() { done <- e.do("POST", "/api/operations/stop-all", nil) }()
	<-act.Entered() // OFF of A is in flight
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 409).object(t)
	if o["success"] != false || o["error"] != "Globalstopp läuft, Start nicht möglich" {
		t.Fatalf("start during stop-all: %v", o)
	}
	open()
	expect(t, <-done, 200)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 200)
}

// valve_state tells what the run control knows about the valve (BE-02):
// is_active alone does not show an unconfirmed or failed command.
func TestZoneValveState(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	a, b := e.createLoxoneZone("VI_1"), e.createLoxoneZone("VI_2")
	state := func(id int64) any {
		t.Helper()
		got := e.zoneField(id, "valve_state")
		for _, z := range expect(t, e.do("GET", "/api/zones", nil), 200).array(t) {
			if m := z; m["id"] == float64(id) && m["valve_state"] != got {
				t.Fatalf("zone %d: list %v, detail %v", id, m["valve_state"], got)
			}
		}
		return got
	}
	if state(a) != "off" {
		t.Fatalf("new zone: %v", state(a))
	}
	act.SetFeedback(actuatortest.Key{Zone: a, On: true}, actuator.Unconfirmed)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", a), nil), 200)
	if state(a) != "uncertain" || e.zoneField(a, "is_active") != 0.0 {
		t.Fatalf("unconfirmed start: valve_state %v, is_active %v", state(a), e.zoneField(a, "is_active"))
	}
	// The uncertain valve cannot be switched off: B is blocked (interlock).
	act.Fail(actuatortest.Key{Zone: a, On: false}, errors.New("Loxone: HTTP 500"))
	o := expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 502).object(t)
	if o["success"] != false || o["error"] == nil {
		t.Fatalf("interlock: %v", o)
	}
	if state(a) != "uncertain" || state(b) != "off" {
		t.Fatalf("after interlock failure: %v, %v", state(a), state(b))
	}
	act.Fail(actuatortest.Key{Zone: a, On: false}, nil)
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", b), nil), 200)
	if state(a) != "off" || state(b) != "on" {
		t.Fatalf("after interlock: %v, %v", state(a), state(b))
	}
}
