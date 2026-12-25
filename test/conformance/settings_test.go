// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"strings"
	"testing"
	"time"
)

func TestSchedulerTimezones(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "GET /scheduler/timezones", nil)
	if e.Deviates(t, "BE-10-SCHEDULER-TIMEZONES", r) {
		// The route is Go-only in the OpenAPI document (x-backends: [go]).
		r.Undocumented().Expect(t, 404)
		return
	}
	o := r.Expect(t, 200).JSONContent(t).Object(t).Equal(t, "success", true)
	o.Kinds(t, "weekly_schedules", "string|null", "daily_check", "string|null")
	if len(o.Raw()) != 3 {
		t.Errorf("timezone metadata must not claim a next run or confirmation: %v", o.Raw())
	}
	for _, key := range []string{"weekly_schedules", "daily_check"} {
		name, ok := o.Raw()[key].(string)
		if !ok {
			t.Errorf("%s: %v, want the configured zone", key, o.Raw()[key])
			continue
		}
		if _, err := time.LoadLocation(name); err != nil || name == "" || name == "Local" {
			t.Errorf("%s is not an explicit IANA identifier: %q", key, name)
		}
		// The test environment sets IRRIGATION_TIMEZONE (E-08).
		if name != BackendTimeZone {
			t.Errorf("%s = %q, want %q", key, name, BackendTimeZone)
		}
	}
}

func TestSettingsConfig(t *testing.T) {
	e := setup(t)
	o := e.Call(t, "GET /settings/config", nil).Expect(t, 200).JSONContent(t).Object(t)
	// Secrets are removed (GUI specification 7.2).
	lox := o.Obj(t, "loxone")
	lox.Kind(t, "host", KString).Lacks(t, "password")
	w := o.Obj(t, "weather")
	w.Kinds(t, "provider", KString, "location", KObject, "rain", KObject, "temperature", KObject, "apiKeyConfigured", KBool).
		Lacks(t, "apiKey")
	o.Obj(t, "mqtt").Kinds(t, "enabled", KBool, "broker", KString, "baseTopic", KString).Lacks(t, "password")
}

func TestGlobalMoistureOption(t *testing.T) {
	e := setup(t)
	config := e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t)
	if e.Deviates(t, "MOISTURE-OPTION") {
		config.Lacks(t, "moisture")
		return
	}
	original, ok := config.Obj(t, "moisture").Raw()["enabled"].(bool)
	if !ok {
		t.Fatal("moisture.enabled must be a boolean")
	}
	t.Cleanup(func() {
		e.Call(t, "POST /settings/config", map[string]any{"moisture": map[string]any{"enabled": original}}).Expect(t, 200)
	})
	e.Call(t, "POST /settings/config", map[string]any{"moisture": map[string]any{"enabled": false}}).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "moisture").Equal(t, "enabled", false)
	e.Call(t, "POST /mqtt/test", map[string]any{"sensor": "test", "value": 42}).Expect(t, 409).Object(t).ErrorOnly(t)
	e.Call(t, "POST /settings/config", map[string]any{"moisture": map[string]any{"enabled": true}}).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "moisture").Equal(t, "enabled", true)
}

// TestTasmotaPulseTimeOption covers the expected PulseTime of the Tasmota
// relays (#114).
func TestTasmotaPulseTimeOption(t *testing.T) {
	e := setup(t)
	config := e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t)
	if e.Deviates(t, "TASMOTA-PULSE-TIME") {
		config.Lacks(t, "tasmota")
		return
	}
	original := config.Obj(t, "tasmota").Raw()["pulseTimeMinutes"]
	save := func(minutes any) *Response {
		return e.Call(t, "POST /settings/config", map[string]any{"tasmota": map[string]any{"pulseTimeMinutes": minutes}})
	}
	t.Cleanup(func() { save(original).Expect(t, 200) })
	save(20).Expect(t, 200).Object(t).Success(t)
	e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "tasmota").Equal(t, "pulseTimeMinutes", 20)
	save(0).Expect(t, 400).Object(t).Failure(t)
}

// TestNotificationOptions covers the notification events (#116). The test
// environment has no Apprise server.
func TestNotificationOptions(t *testing.T) {
	e := setup(t)
	config := e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t)
	if e.Deviates(t, "NOTIFICATIONS") {
		config.Lacks(t, "notifications")
		return
	}
	original := config.Obj(t, "notifications").Raw()["dailyCheck"]
	save := func(events any) *Response {
		return e.Call(t, "POST /settings/config", map[string]any{"notifications": events})
	}
	t.Cleanup(func() { save(map[string]any{"dailyCheck": original}).Expect(t, 200) })
	save(map[string]any{"dailyCheck": true}).Expect(t, 200).Object(t).Success(t)
	n := e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "notifications")
	n.Equal(t, "configured", false)
	n.Equal(t, "dailyCheck", true)
	save(map[string]any{"dailyCheck": "yes"}).Expect(t, 400).Object(t).Failure(t)
	e.Call(t, "POST /notifications/test", nil).Expect(t, 400).Object(t).Failure(t)
}

func TestSettingsConfigSave(t *testing.T) {
	e := setup(t)
	id, _ := e.loxoneZone(t)
	name := unique("setup-name")
	// Body as the setup page sends it: weather settings and zone names.
	e.Call(t, "POST /settings/config", map[string]any{
		"weather": weatherConfig(),
		"zones":   []any{map[string]any{"id": id, "name": name}},
	}).Expect(t, 200).Object(t).Success(t)
	e.zone(t, id).Equal(t, "name", name)
	w := e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "weather")
	w.Equal(t, "provider", "open-meteo")
	w.Obj(t, "rain").Equal(t, "thresholdMm", 2)
}

func TestSetupTestConnection(t *testing.T) {
	e := setup(t)
	sim := e.Sim(t)
	sim.Reset(t)
	e.Call(t, "POST /setup/test-connection", nil).Expect(t, 200).Object(t).Equal(t, "success", true)
	calls := sim.LoxoneCalls(t)
	if len(calls) == 0 || calls[len(calls)-1].Path != "/dev/cfg/api" || !calls[len(calls)-1].Auth {
		t.Errorf("Loxone calls %+v, want /dev/cfg/api with Basic auth", calls)
	}

	sim.SetLoxone(t, ModeDenied)
	e.Call(t, "POST /setup/test-connection", nil).Expect(t, 200).Object(t).Failure(t)
}

func TestWinterMode(t *testing.T) {
	e := setup(t)
	e.Call(t, "GET /settings/winter-mode", nil).Expect(t, 200).Object(t).
		Kinds(t, "enabled", KBool, "activatedAt", "string|null").Equal(t, "enabled", false)

	e.winterMode(t, true)
	o := e.Call(t, "GET /settings/winter-mode", nil).Expect(t, 200).Object(t)
	o.Equal(t, "enabled", true).Kind(t, "activatedAt", KString)

	r := e.Call(t, "POST /settings/winter-mode", map[string]any{"enabled": false}).Expect(t, 200).Object(t).Success(t)
	r.Obj(t, "winterMode").Equal(t, "enabled", false).Equal(t, "activatedAt", nil)

	e.Call(t, "POST /settings/winter-mode", map[string]any{"enabled": "yes"}).Expect(t, 400).Object(t).Failure(t)
	e.Call(t, "POST /settings/winter-mode", map[string]any{}).Expect(t, 400).Object(t).Failure(t)
}

func TestPause(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "GET /settings/pause", nil)
	if e.Deviates(t, "PAUSE", r) {
		// The routes are Go-only in the OpenAPI document (x-backends: [go]).
		r.Undocumented().Expect(t, 404)
		return
	}
	t.Cleanup(func() { e.Call(t, "DELETE /settings/pause", nil) })
	r.Expect(t, 200).Object(t).Equal(t, "active", false).Equal(t, "start", nil).Equal(t, "end", nil)

	p := e.Call(t, "POST /settings/pause", map[string]any{"hours": 24}).Expect(t, 200).Object(t).Success(t).Obj(t, "pause")
	p.Equal(t, "active", true).Kinds(t, "start", KString, "end", KString)
	e.Call(t, "GET /settings/pause", nil).Expect(t, 200).Object(t).
		Equal(t, "active", true).Equal(t, "start", p.Raw()["start"]).Equal(t, "end", p.Raw()["end"])
	e.Call(t, "POST /settings/pause", map[string]any{"end": "2020-01-01T00:00"}).Expect(t, 400).Object(t).Failure(t)
	e.Call(t, "DELETE /settings/pause", nil).Expect(t, 200).Object(t).Success(t).Obj(t, "pause").Equal(t, "active", false)
}

func TestDailyCheck(t *testing.T) {
	e := setup(t)
	prev := e.Call(t, "GET /settings/daily-check", nil).Expect(t, 200).Object(t).
		Kinds(t, "enabled", KBool, "time", KString, "mode", KString, "sequence_id", "integer|null")
	t.Cleanup(func() { e.Call(t, "POST /settings/daily-check", prev.Raw()) })

	body := map[string]any{"enabled": false, "time": "04:30", "mode": "zones", "sequence_id": nil}
	o := e.Call(t, "POST /settings/daily-check", body).Expect(t, 200).Object(t).Success(t)
	o.Obj(t, "config").Equal(t, "time", "04:30").Equal(t, "mode", "zones").Equal(t, "enabled", false)
	e.Call(t, "GET /settings/daily-check", nil).Expect(t, 200).Object(t).
		Equal(t, "time", "04:30").Equal(t, "enabled", false).Equal(t, "sequence_id", nil)
}

func TestSettingsControlMethods(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "GET /settings/control-methods", nil)
	if e.Deviates(t, "NODE-01-CONTROL-METHODS", r) {
		r.Expect(t, 500)
		return
	}
	o := r.Expect(t, 200).Object(t).Kinds(t, "methods", KArray, "mqtt_connected", KBool, "mqtt_enabled", KBool)
	var values []string
	for _, m := range o.ObjArr(t, "methods") {
		values = append(values, m.Str(t, "value"))
		m.Kinds(t, "label", KString, "requires_mqtt", KBool)
	}
	if strings.Join(values, ",") != "loxone,tasmota" {
		t.Errorf("methods %v, want loxone, tasmota", values)
	}
}
