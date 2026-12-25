// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/api"
	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/mqtt"
	"github.com/Noschvie/smart-irrigation-service/internal/scheduler"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
	"github.com/Noschvie/smart-irrigation-service/internal/ws"
)

func testDB(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "irrigation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAutomationsReload(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	vienna, _ := time.LoadLocation("Europe/Vienna")
	sched := scheduler.New(clock.NewFake(time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)), nil)
	t.Cleanup(func() { _ = sched.Close(context.Background()) })
	a := &automations{sched: sched, db: db, loc: vienna, log: discard(),
		irr: &irrigation.Service{Store: db}, wx: weather.NewService(nil), pulse: &pulseCheck{}}

	m, out := store.MethodLoxone, "VI_1"
	z, err := db.CreateZone(ctx, store.NewZone{Name: "A", Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := db.CreateSequence(ctx, "S", []store.SequenceStep{{ZoneID: z, Duration: 5}})
	if err != nil {
		t.Fatal(err)
	}
	on, days, at := true, "[1,2]", "05:30"
	s1, err := db.CreateSchedule(ctx, store.ScheduleFields{SequenceID: &seq, Days: &days, Time: &at, Enabled: &on})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetSettings(ctx, [][2]any{{"daily_check_enabled", "1"}, {"daily_check_time", "04:15"}}); err != nil {
		t.Fatal(err)
	}
	a.start(ctx)
	names := sched.Names("")
	want := []string{"daily_check", "moisture", "schedule_1", "tasmota_pulse_time", "weather"}
	if s1 != 1 || !slices.Equal(names, want) {
		t.Fatalf("jobs %v, want %v", names, want)
	}
	enabled := false
	a.irr.MoistureEnabled = func() bool { return enabled }
	a.reload(ctx)
	if slices.Contains(sched.Names(""), jobMoisture) {
		t.Fatal("disabled moisture job is scheduled")
	}
	enabled = true
	a.reload(ctx)
	if !slices.Contains(sched.Names(""), jobMoisture) {
		t.Fatal("enabled moisture job is missing")
	}
	var next map[string]time.Time
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		next = sched.Next()
		if !next["daily_check"].IsZero() && !next["schedule_1"].IsZero() &&
			!next[jobWeather].IsZero() && !next[jobMoisture].IsZero() && !next[jobPulseTime].IsZero() {
			break
		}
	}
	if d := next["daily_check"].In(vienna); d.Hour() != 4 || d.Minute() != 15 {
		t.Errorf("daily check due %s", d)
	}
	if d := next["schedule_1"].In(vienna); d.Hour() != 5 || d.Minute() != 30 || (d.Weekday() != time.Monday && d.Weekday() != time.Tuesday) {
		t.Errorf("schedule due %s", d)
	}

	if d := next[jobPulseTime].In(vienna); d.Hour() != 3 || d.Minute() != 0 {
		t.Errorf("PulseTime check due %s", d)
	}

	h := api.NewHandler(api.Options{Logger: discard(), ScheduleLocation: a.loc, DailyCheckLocation: a.loc})
	readTimezones := func() {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/scheduler/timezones", nil))
		var zones map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &zones); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || zones["success"] != true ||
			zones["weekly_schedules"] != a.loc.String() || zones["daily_check"] != a.loc.String() {
			t.Fatalf("timezones %d %v", w.Code, zones)
		}
	}
	readTimezones()
	readTimezones()
	if !slices.Equal(sched.Names(""), names) || !maps.Equal(sched.Next(), next) {
		t.Error("reading timezone metadata changed scheduled jobs or due times")
	}
	for _, name := range []string{"daily_check", "schedule_1"} {
		if next[name].Location().String() != a.loc.String() {
			t.Errorf("%s uses %s, metadata says %s", name, next[name].Location(), a.loc)
		}
	}

	// Disabled schedule and daily check are removed on reload.
	off := false
	if err := db.UpdateSchedule(ctx, s1, store.ScheduleFields{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSettings(ctx, [][2]any{{"daily_check_enabled", "0"}}); err != nil {
		t.Fatal(err)
	}
	a.reload(ctx)
	if names := sched.Names(""); !slices.Equal(names, []string{"moisture", "tasmota_pulse_time", "weather"}) {
		t.Errorf("jobs after reload %v", names)
	}
	// Zone metadata stays available even when both automations are disabled.
	readTimezones()
	// An invalid daily check time is not scheduled.
	if err := db.SetSettings(ctx, [][2]any{{"daily_check_enabled", "1"}, {"daily_check_time", "25:00"}}); err != nil {
		t.Fatal(err)
	}
	a.reload(ctx)
	if names := sched.Names(""); slices.Contains(names, "daily_check") {
		t.Errorf("invalid time scheduled: %v", names)
	}
}

func TestInbound(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	act := actuatortest.New()
	ctl := control.New(control.Options{Store: db, Actuators: act})
	t.Cleanup(func() { _ = ctl.Close(context.Background()) })
	hub := ws.NewHub(nil)
	in := &inbound{db: db, ctl: ctl, feedback: actuator.NewFeedbackHub(), hub: hub,
		base: func() string { return "irrigation" }, now: time.Now, log: discard()}

	m, out := store.MethodLoxone, "VI_1"
	z, err := db.CreateZone(ctx, store.NewZone{Name: "A", Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		t.Fatal(err)
	}
	moisture := func() (int64, bool) {
		t.Helper()
		zs, err := db.EnabledZones(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range zs {
			if x.ID == z {
				return *x.Moisture, x.MoistureUpdatedAt != nil
			}
		}
		t.Fatal("zone missing")
		return 0, false
	}
	in.handle(ctx, mqtt.Message{Topic: "irrigation/moisture/zone/" + itoa(z), Payload: []byte("37.5")})
	if v, measured := moisture(); v != 38 || !measured {
		t.Errorf("moisture %d %v, want 38 measured", v, measured)
	}
	// Out of range: ignored, the measurement stays.
	in.handle(ctx, mqtt.Message{Topic: "irrigation/moisture/zone/" + itoa(z), Payload: []byte("150")})
	if v, _ := moisture(); v != 38 {
		t.Errorf("moisture after 150: %d", v)
	}
	in.moistureEnabled = func() bool { return false }
	in.handle(ctx, mqtt.Message{Topic: "irrigation/moisture/zone/" + itoa(z), Payload: []byte("12")})
	in.handle(ctx, mqtt.Message{Topic: "tele/device/SENSOR", Payload: []byte(`{"Moisture":12}`)})
	if v, _ := moisture(); v != 38 {
		t.Errorf("disabled moisture changed measurement: %d", v)
	}

	in.handle(ctx, mqtt.Message{Topic: "irrigation/command/zone/" + itoa(z), Payload: []byte("START")})
	if _, err := act.WaitCalls(1, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	in.handle(ctx, mqtt.Message{Topic: "irrigation/command/zone/" + itoa(z), Payload: []byte("stop")})
	calls, err := act.WaitCalls(2, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if calls[0].String() != itoa(z)+":ON" || calls[1].String() != itoa(z)+":OFF" {
		t.Errorf("commands %v", calls)
	}
	runs := ctl.Runs()
	if len(runs) != 1 || runs[0].Steps[0].Duration != manualMinutes*time.Minute {
		t.Errorf("runs %+v", runs)
	}
}

func TestInboundTasmotaMoistureDisabled(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	method, topic := store.MethodTasmota, "sensor"
	id, err := db.CreateZone(ctx, store.NewZone{Name: "Sensor", Control: store.ZoneControl{Method: &method, TasmotaTopic: &topic}})
	if err != nil {
		t.Fatal(err)
	}
	enabled := true
	in := &inbound{db: db, hub: ws.NewHub(nil), base: func() string { return "irrigation" },
		now: time.Now, log: discard(), moistureEnabled: func() bool { return enabled }}
	message := func(value string) {
		in.handle(ctx, mqtt.Message{Topic: "tele/sensor/SENSOR", Payload: []byte(`{"Moisture":` + value + `}`)})
	}
	message("42")
	enabled = false
	message("15")
	zones, err := db.EnabledZones(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range zones {
		if z.ID == id {
			if z.Moisture == nil || *z.Moisture != 42 || z.MoistureUpdatedAt == nil {
				t.Fatalf("measurement not preserved: %+v", z)
			}
			return
		}
	}
	t.Fatal("sensor zone not found")
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }
