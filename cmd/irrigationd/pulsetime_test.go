// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/mqtt"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// pulseDevices answers PulseTime queries like Tasmota, through the handling
// of received messages.
type pulseDevices struct {
	in      *inbound
	set     map[string]int // cmnd topic -> value; missing: no answer
	offline bool
	topics  []string
}

func (d *pulseDevices) Connected() bool { return !d.offline }

func (d *pulseDevices) Publish(ctx context.Context, topic string, payload []byte, _ byte, _ bool) error {
	d.topics = append(d.topics, topic+"="+string(payload))
	parts := strings.Split(topic, "/")
	if v, ok := d.set[topic]; ok {
		d.in.handle(ctx, mqtt.Message{Topic: "stat/" + parts[1] + "/RESULT",
			Payload: []byte(`{"` + parts[2] + `":{"Set":` + strconv.Itoa(v) + `,"Remaining":0}}`)})
	}
	return nil
}

func TestPulseCheck(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	defaults, err := db.TasmotaZoneTargets(ctx) // zones of a new database
	if err != nil {
		t.Fatal(err)
	}
	for _, z := range defaults {
		if err := db.DeleteZone(ctx, z.ID); err != nil {
			t.Fatal(err)
		}
	}
	zone := func(device string, relay, minutes int64) store.ZoneTarget {
		t.Helper()
		m := store.MethodTasmota
		id, err := db.CreateZone(ctx, store.NewZone{Name: "Z" + device, DefaultMins: &minutes,
			Control: store.ZoneControl{Method: &m, TasmotaTopic: &device, TasmotaRelay: &relay}})
		if err != nil {
			t.Fatal(err)
		}
		z, _, err := db.ZoneTarget(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return z
	}
	a := zone("a", 1, 10)
	zone("b", 2, 10)

	var logs syncBuffer
	times := actuator.NewPulseTimes()
	dev := &pulseDevices{in: &inbound{db: db, pulseTimes: times, log: discard()}}
	expected, moisture := 15*time.Minute, false
	p := &pulseCheck{db: db, pub: dev, times: times, timeout: 10 * time.Millisecond,
		expected: func() time.Duration { return expected }, moistureEnabled: func() bool { return moisture },
		log: slog.New(slog.NewTextHandler(&logs, nil))}
	run := func(setA, setB int, want ...string) {
		t.Helper()
		logs.reset()
		dev.set = map[string]int{"cmnd/b/PulseTime2": setB}
		if setA >= 0 {
			dev.set["cmnd/a/PulseTime1"] = setA
		}
		if !p.run(ctx) {
			t.Fatal("check not completed")
		}
		got := logs.String()
		if n := strings.Count(got, "level=WARN"); n != len(want) {
			t.Errorf("%d warnings, want %d: %s", n, len(want), got)
		}
		for _, w := range append(want, "Tasmota PulseTime checked", "relays=2", "zones_with_deviation="+strconv.Itoa(len(want))) {
			if !strings.Contains(got, w) {
				t.Errorf("%q missing in %s", w, got)
			}
		}
	}

	run(1000, 1000)
	if len(dev.topics) != 2 || dev.topics[0] != "cmnd/a/PulseTime1=" || dev.topics[1] != "cmnd/b/PulseTime2=" {
		t.Fatalf("published %q, want one query per relay", dev.topics)
	}
	run(-1, 1000, "no answer from the device")
	run(0, 1000, "PulseTime is off")
	run(1300, 1000, "deviates from the expected value")
	run(400, 1000, "shorter than the longest planned run")
	expected = 20 * time.Minute
	run(1000, 1000, "device=a", "device=b")
	expected = 15 * time.Minute

	// Sequence steps and the moisture automation count as planned runs.
	if _, err := db.CreateSequence(ctx, "S", []store.SequenceStep{{ZoneID: a.ID, Duration: 20}, {ZoneID: a.ID, Duration: 5}}); err != nil {
		t.Fatal(err)
	}
	run(1000, 1000, "planned=20m0s")
	auto := true
	if err := db.UpdateZoneSettings(ctx, a.ID, store.ZoneSettings{AutoWaterEnabled: &auto}); err != nil {
		t.Fatal(err)
	}
	moisture = true
	run(1000, 1000, "planned=30m0s")

	// Starting for longer than the device allows warns (A4).
	z := control.ToZone(a)
	logs.reset()
	p.started(z, 15)
	if logs.String() != "" {
		t.Errorf("warning for a run within the PulseTime: %s", logs.String())
	}
	p.started(z, 16)
	if !strings.Contains(logs.String(), "started for longer than the Tasmota PulseTime") {
		t.Errorf("no warning: %s", logs.String())
	}
	logs.reset()
	p.started(actuator.Zone{ID: 9, Method: store.MethodLoxone}, 60)
	p.started(actuator.Zone{ID: 9, Method: store.MethodTasmota, TasmotaTopic: "unknown"}, 60)
	if logs.String() != "" {
		t.Errorf("warning without a known PulseTime: %s", logs.String())
	}

	dev.offline = true
	if p.run(ctx) || !strings.Contains(logs.String(), "PulseTime not checked") {
		t.Errorf("check without MQTT: %s", logs.String())
	}
}
