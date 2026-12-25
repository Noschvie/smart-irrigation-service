// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// pulseTimeHour is the local time of the daily PulseTime check, before the
// default time of the daily check (04:00).
const pulseTimeHour = 3

// pulseCheck reads the PulseTime of the Tasmota relays and logs deviations
// (#114). It is the safety net if the backend ends while a valve is open.
// The check never switches a relay nor changes a setting.
type pulseCheck struct {
	db              *store.Store
	pub             actuator.Publisher
	times           *actuator.PulseTimes
	expected        func() time.Duration
	moistureEnabled func() bool
	timeout         time.Duration // 0: actuator.TasmotaTimeout
	log             *slog.Logger
}

// run checks every relay of the Tasmota zones once. It reports whether the
// check was completed; without an MQTT connection it is not.
func (p *pulseCheck) run(ctx context.Context) bool {
	zones, err := p.db.TasmotaZoneTargets(ctx)
	if err != nil {
		p.log.Error("database", "op", "tasmota zones", "error", err)
		return false
	}
	longest, err := p.longestRuns(ctx, zones)
	if err != nil {
		p.log.Error("database", "op", "longest runs", "error", err)
		return false
	}
	type relay struct {
		device string
		number int64
	}
	type answer struct {
		after time.Duration
		err   error
	}
	answers := map[relay]answer{}
	deviations := 0
	for _, zt := range zones {
		if zt.Method != store.MethodTasmota {
			continue
		}
		r := relay{zt.TasmotaTopic, control.ToZone(zt).Relay()}
		a, asked := answers[r]
		if !asked {
			a.after, a.err = p.times.Query(ctx, p.pub, r.device, r.number, p.timeout)
			if ctx.Err() != nil {
				return false
			}
			if errors.Is(a.err, actuator.ErrNotConnected) {
				p.log.Warn("Tasmota PulseTime not checked", "reason", a.err)
				return false
			}
			answers[r] = a
		}
		log := p.log.With("zone", zt.ID, "name", zt.Name, "device", r.device, "relay", r.number)
		expected, planned := p.expected(), longest[zt.ID]
		ok := false
		switch {
		case a.err != nil:
			log.Warn("Tasmota PulseTime unknown: no answer from the device", "error", a.err)
		case a.after == 0:
			log.Warn("Tasmota PulseTime is off: the device does not close the valve by itself", "expected", expected.String())
		case a.after < planned:
			log.Warn("Tasmota PulseTime is shorter than the longest planned run",
				"actual", a.after.String(), "expected", expected.String(), "planned", planned.String())
		case a.after != expected:
			log.Warn("Tasmota PulseTime deviates from the expected value", "actual", a.after.String(), "expected", expected.String())
		default:
			ok = true
		}
		if !ok {
			deviations++
		}
	}
	if len(answers) > 0 {
		p.log.Info("Tasmota PulseTime checked", "relays", len(answers), "zones_with_deviation", deviations)
	}
	return true
}

// longestRuns returns the longest run of every zone that is configured:
// default duration, sequence steps and the moisture automation. The
// seasonal factor only shortens them, and the weather factor extends them at
// most to irrigation.PulseTimeReserve below the expected PulseTime (#115).
func (p *pulseCheck) longestRuns(ctx context.Context, zones []store.ZoneTarget) (map[int64]time.Duration, error) {
	minutes, err := p.db.LongestSequenceSteps(ctx)
	if err != nil {
		return nil, err
	}
	for _, z := range zones {
		minutes[z.ID] = max(minutes[z.ID], z.DefaultMinute)
	}
	if p.moistureEnabled() {
		enabled, err := p.db.EnabledZones(ctx)
		if err != nil {
			return nil, err
		}
		for _, z := range enabled {
			if z.AutoWaterEnabled {
				minutes[z.ID] = max(minutes[z.ID], irrigation.MaxMoistureMinutes)
			}
		}
	}
	out := make(map[int64]time.Duration, len(minutes))
	for id, m := range minutes {
		out[id] = time.Duration(m) * time.Minute
	}
	return out, nil
}

// started warns if a zone was started for longer than its device keeps the
// relay on (#114, A4). The run continues.
func (p *pulseCheck) started(z actuator.Zone, minutes int64) {
	if z.Method != store.MethodTasmota {
		return
	}
	after, ok := p.times.Known(z.TasmotaTopic, z.Relay())
	if planned := time.Duration(minutes) * time.Minute; ok && after > 0 && after < planned {
		p.log.Warn("zone started for longer than the Tasmota PulseTime: the device closes the valve early",
			"zone", z.ID, "name", z.Name, "device", z.TasmotaTopic, "relay", z.Relay(),
			"actual", after.String(), "planned", planned.String())
	}
}
