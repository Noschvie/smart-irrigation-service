// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// checkZone checks the zone model (GUI specification 7.3, openapi Zone).
// SQLite flags are integers 0/1, not booleans.
func checkZone(t *testing.T, z Obj) {
	t.Helper()
	z.Kinds(t,
		"id", KInteger,
		"name", KString,
		"position", "integer|string|null", // legacy rows hold "unbekannt"
		"valve", "string|null",
		"loxone_output", "string|null",
		"loxone_input", "string|null",
		"tasmota_topic", "string|null",
		"tasmota_relay", "integer|null",
		"mqtt_control_topic", "string|null",
		"mqtt_payload_format", "string|null",
		"mqtt_retain", KInt01,
		"control_method", KString,
		"enabled", KInt01,
		"priority", "integer|null",
		"default_duration", KInteger,
		"moisture", "number|null",
		"moisture_threshold", "number|null",
		"moisture_optimal", "number|null",
		"auto_water_enabled", KInt01,
		"is_active", KInt01,
		"last_watered", "string|null",
		"created_at", KString,
	)
}

func TestZonesList(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	zones := e.Call(t, "GET /zones", nil).Expect(t, 200).JSONContent(t).Array(t)
	found := false
	for _, z := range zones {
		checkZone(t, z)
		if z.Int(t, "id") == id {
			found = true
		}
	}
	if !found {
		t.Errorf("created zone %d not in list", id)
	}
}

func TestZoneGet(t *testing.T) {
	e := setup(t)
	id, out := e.loxoneZone(t)
	z := e.zone(t, id)
	checkZone(t, z)
	z.Equal(t, "loxone_output", out).Equal(t, "control_method", MethodLoxone).Equal(t, "is_active", 0)

	e.Call(t, "GET /zones/{id}", nil, 999999).Expect(t, 404).Object(t).ErrorOnly(t)
	e.Call(t, "GET /zones/{id}", nil, "abc").Expect(t, 400).Object(t).ErrorOnly(t)
}

func TestZoneCreate(t *testing.T) {
	e := setup(t)
	name := unique("create")
	r := e.Call(t, "POST /zones", map[string]any{
		"name": name, "position": 901, "control_method": MethodLoxone, "loxone_output": "VI_create",
	}).Expect(t, 200)
	o := r.Object(t).Success(t).Kind(t, "id", KInteger)
	id := o.Int(t, "id")
	t.Cleanup(func() { e.Call(t, "DELETE /zones/{id}", nil, id) })

	z := e.zone(t, id)
	checkZone(t, z)
	z.Equal(t, "name", name).Equal(t, "loxone_output", "VI_create")
	if e.Deviates(t, "BE-03-CREATE") {
		z.Equal(t, "control_method", MethodTasmota).Equal(t, "tasmota_topic", nil)
	} else {
		z.Equal(t, "control_method", MethodLoxone)
	}
}

func TestZoneCreateWithoutControlMethod(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "POST /zones", map[string]any{"name": unique("nomethod"), "loxone_output": "VI_x"})
	if e.Deviates(t, "E-05-NO-METHOD", r) {
		id := r.Expect(t, 200).Object(t).Success(t).Int(t, "id")
		e.Call(t, "DELETE /zones/{id}", nil, id).Expect(t, 200)
		return
	}
	r.Expect(t, 400).Object(t).Kind(t, "error", KString)
}

func TestZoneCreateInvalid(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "POST /zones", map[string]any{})
	if e.Deviates(t, "BE-03-INVALID", r) {
		r.Expect(t, 500).Object(t).ErrorOnly(t)
		return
	}
	r.Expect(t, 400).Object(t).Kind(t, "error", KString)
}

func TestZoneUpdate(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	name := unique("renamed")
	e.Call(t, "PUT /zones/{id}", map[string]any{
		"name": name, "default_duration": 7, "moisture_threshold": 25, "moisture_optimal": 55, "auto_water_enabled": 1,
	}, id).Expect(t, 200).Object(t).Success(t)
	e.zone(t, id).Equal(t, "name", name).Equal(t, "default_duration", 7).
		Equal(t, "moisture_threshold", 25).Equal(t, "moisture_optimal", 55).Equal(t, "auto_water_enabled", 1)

	// Partial update keeps the other fields.
	e.Call(t, "PUT /zones/{id}", map[string]any{"auto_water_enabled": 0}, id).Expect(t, 200).Object(t).Success(t)
	e.zone(t, id).Equal(t, "name", name).Equal(t, "default_duration", 7).Equal(t, "auto_water_enabled", 0)

	e.Call(t, "PUT /zones/{id}", map[string]any{"default_duration": 7}, 999999).Expect(t, 404).Object(t).ErrorOnly(t)
}

func TestZoneDelete(t *testing.T) {
	e := setup(t)
	id := e.Call(t, "POST /zones", map[string]any{"name": unique("delete"), "control_method": MethodLoxone, "loxone_output": "VI_del"}).
		Expect(t, 200).Object(t).Int(t, "id")
	e.Call(t, "DELETE /zones/{id}", nil, id).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /zones/{id}", nil, id).Expect(t, 404)
	e.Call(t, "DELETE /zones/{id}", nil, id).Expect(t, 404).Object(t).ErrorOnly(t)
}

func TestZoneControlUpdate(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	r := e.Call(t, "PUT /zones/{id}/control", map[string]any{
		"control_method": "mqtt", "mqtt_control_topic": "ct/valve", "mqtt_payload_format": "binary",
	}, id)
	if e.Deviates(t, "NODE-GENERIC-MQTT", r) {
		r.Expect(t, 200).Object(t).Success(t)
		return
	}
	r.Expect(t, 400).Object(t).ErrorOnly(t)
	e.zone(t, id).Equal(t, "control_method", MethodLoxone)
}

func TestZoneStartStopLoxone(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, out := e.loxoneZone(t)

	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, out, "1")
	e.zone(t, id).Equal(t, "is_active", 1)
	for _, c := range sim.LoxoneCalls(t) {
		if !c.Auth {
			t.Errorf("Loxone call %s without valid Basic auth", c.Path)
		}
	}

	e.Call(t, "POST /zones/{id}/stop", nil, id).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, out, "0")
	e.zone(t, id).Equal(t, "is_active", 0).Kind(t, "last_watered", KString)

	// The history records start and stop of the zone.
	hist := e.Call(t, "GET /history", nil, "?zone_id="+jsonString(id)).Expect(t, 200).Array(t)
	var actions []string
	for _, h := range hist {
		if v, _ := h.Get("zone_id"); jsonEqual(v, id) {
			actions = append(actions, h.Str(t, "action"))
		}
	}
	if !strings.Contains(strings.Join(actions, ","), "start") || !strings.Contains(strings.Join(actions, ","), "stop") {
		t.Errorf("history of zone %d: actions %v, want start and stop", id, actions)
	}
}

func TestZoneStartDefaultDuration(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, out := e.loxoneZone(t)
	// The GUI core sends {} and the zone runs for its default duration.
	e.Call(t, "POST /zones/{id}/start", map[string]any{}, id).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, out, "1")
}

func TestZoneStartLoxoneFailure(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, _ := e.loxoneZone(t)
	sim.SetLoxone(t, ModeError)

	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id)
	if e.Deviates(t, "BE-02-LOXONE-FAIL", r) {
		r.Expect(t, 200).Object(t).Success(t)
		e.zone(t, id).Equal(t, "is_active", 1)
		return
	}
	r.Expect(t, 502).Object(t).Failure(t)
	e.zone(t, id).Equal(t, "is_active", 0)
}

func TestZoneStartTasmota(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	device := unique("tasmota")
	id := e.newZone(t, zoneSpec{Method: MethodTasmota, TasmotaTopic: device, TasmotaRelay: 2})
	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200)
	o := r.Object(t).Success(t)
	if e.Backend != BackendNode {
		o.Equal(t, "confirmed", true)
	}
	// An empty payload is a status query (sent after connect), ON the command.
	// The recorder gets the command via the broker, possibly after the
	// response: wait for it instead of checking once.
	Eventually(t, 5*time.Second, "Tasmota command cmnd/"+device+"/POWER2 = ON", func() bool {
		return hasMessage(sim.Messages(t, "cmnd/"+device+"/"), "cmnd/"+device+"/POWER2", "ON")
	})
	// The device feedback (stat/.../POWER2) sets the zone active.
	Eventually(t, 5*time.Second, "zone active after Tasmota feedback", func() bool {
		v, _ := e.zone(t, id).Get("is_active")
		return jsonEqual(v, 1)
	})

	e.Call(t, "POST /zones/{id}/stop", nil, id).Expect(t, 200).Object(t).Success(t)
	Eventually(t, 5*time.Second, "zone inactive after Tasmota feedback", func() bool {
		v, _ := e.zone(t, id).Get("is_active")
		return jsonEqual(v, 0)
	})
}

func TestZoneStartTasmotaUnconfirmed(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	device := unique("silent")
	id := e.newZone(t, zoneSpec{Method: MethodTasmota, TasmotaTopic: device})
	sim.SetTasmota(t, device, ModeSilent)

	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200)
	o := r.Object(t).Success(t)
	if e.Deviates(t, "BE-02-UNCONFIRMED", r) {
		o.Kind(t, "confirmed", KMissing)
	} else {
		o.Equal(t, "confirmed", false)
	}
}

func TestZoneStartWithoutTarget(t *testing.T) {
	e := setup(t)
	e.stopAllAtEnd(t)
	// Created like the old GUI does: Node stores tasmota without topic.
	id := e.Call(t, "POST /zones", map[string]any{"name": unique("notarget"), "control_method": MethodTasmota}).
		Expect(t, 200, 400).Object(t)
	if _, ok := id.Get("id"); !ok {
		t.Skip("backend rejects zones without target (BE-03)")
	}
	zid := id.Int(t, "id")
	t.Cleanup(func() { e.Call(t, "DELETE /zones/{id}", nil, zid) })

	r := e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, zid)
	if e.Deviates(t, "BE-02-NO-TARGET", r) {
		r.Expect(t, 200).Object(t).Success(t)
		return
	}
	r.Expect(t, 502).Object(t).Failure(t)
}

func TestZoneCreateGenericMQTTRejected(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "POST /zones", map[string]any{
		"name": unique("mqtt"), "control_method": "mqtt", "mqtt_control_topic": "ct/valve",
	})
	if e.Deviates(t, "NODE-GENERIC-MQTT", r) {
		id := r.Expect(t, 200).Object(t).Int(t, "id")
		t.Cleanup(func() { e.Call(t, "DELETE /zones/{id}", nil, id) })
		return
	}
	r.Expect(t, 400).Object(t).ErrorOnly(t)
}

func hasMessage(msgs []MQTTMessage, topic, payload string) bool {
	for _, m := range msgs {
		if m.Topic == topic && m.Payload == payload {
			return true
		}
	}
	return false
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestZoneStartInvalid(t *testing.T) {
	e := setup(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{}, 999999).Expect(t, 400).Object(t).Failure(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{}, "abc").Expect(t, 400).Object(t).Failure(t)
}

func TestZoneStartWinterMode(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, out := e.loxoneZone(t)
	e.winterMode(t, true)

	e.Call(t, "POST /zones/{id}/start", map[string]any{}, id).Expect(t, 423).Object(t).Failure(t).Kind(t, "message", KString)
	if v := loxoneValues(sim.LoxoneCalls(t), out); len(v) != 0 {
		t.Errorf("winter mode: Loxone output %s switched: %v", out, v)
	}
}

func TestZonesStopAll(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	id, out := e.loxoneZone(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200)

	// /zones/stopall, not /zones/stop-all: the Node paths are binding.
	e.Call(t, "POST /zones/stopall", nil).Expect(t, 200).Object(t).Success(t)
	e.waitLoxone(t, sim, out, "0")
	e.zone(t, id).Equal(t, "is_active", 0)
}

func TestOperationsStopAll(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	id, out := e.loxoneZone(t)
	e.Call(t, "POST /zones/{id}/start", map[string]any{"duration": 1}, id).Expect(t, 200)
	e.waitLoxone(t, sim, out, "1")

	o := e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t).
		Kinds(t, "zones_stopped", KInteger, "sequences_stopped", KInteger)
	if n := o.Int(t, "zones_stopped"); n < 1 {
		t.Errorf("zones_stopped = %d, want >= 1", n)
	}
	e.waitLoxone(t, sim, out, "0")
	e.zone(t, id).Equal(t, "is_active", 0)

	// Stop without anything running is a success with zero counters.
	e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t).
		Equal(t, "zones_stopped", 0).Equal(t, "sequences_stopped", 0)
}

// TestZoneThresholdZero (BE-05): 0 is a valid threshold and optimum.
func TestZoneThresholdZero(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	e.Call(t, "PUT /zones/{id}", map[string]any{"moisture_threshold": 0, "moisture_optimal": 0}, id).
		Expect(t, 200).Object(t).Success(t)
	e.zone(t, id).Equal(t, "moisture_threshold", 0).Equal(t, "moisture_optimal", 0)
}

// TestZoneMoistureStatus (BE-05): a new zone has no measurement; moisture
// stays a number for old clients.
func TestZoneMoistureStatus(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	z := e.zone(t, id)
	checkZone(t, z)
	if e.Deviates(t, "BE-05-MOISTURE-STATUS") {
		z.Lacks(t, "moisture_status").Equal(t, "moisture", 0)
		return
	}
	z.Equal(t, "moisture_status", "missing").Equal(t, "moisture_updated_at", nil)
	for _, z := range e.Call(t, "GET /zones", nil).Expect(t, 200).Array(t) {
		z.Kind(t, "moisture_status", KString)
	}
}
