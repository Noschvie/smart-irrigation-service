// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"errors"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
)

func TestZoneErrorEvent(t *testing.T) {
	at := time.Date(2026, 6, 1, 4, 0, 0, 0, time.UTC)
	ev := zoneErrorEvent(control.Failure{
		ZoneID: 2, ZoneName: "Beet", Phase: control.PhaseInterlock,
		BlockingZoneID: 1, BlockingZoneName: "Rasen",
		RunID: "abc", Kind: control.KindSchedule,
		Trigger: control.Trigger{Type: "schedule", Source: "schedule_3"},
		Err:     errors.New("Interlock: Zone \"Rasen\" konnte nicht ausgeschaltet werden: HTTP 500"), At: at,
	})
	if ev["type"] != "zone_error" {
		t.Fatalf("type %v", ev["type"])
	}
	d := ev["data"].(map[string]any)
	want := map[string]any{
		"zone_id": int64(2), "zone_name": "Beet", "phase": "interlock",
		"error":        "Interlock: Zone \"Rasen\" konnte nicht ausgeschaltet werden: HTTP 500",
		"trigger_type": "schedule", "trigger_source": "schedule_3", "timestamp": "2026-06-01T04:00:00.000Z",
		"run_id": "abc", "run_kind": "schedule", "blocking_zone_id": int64(1), "blocking_zone_name": "Rasen",
	}
	if len(d) != len(want) {
		t.Fatalf("data %v, want %v", d, want)
	}
	for k, v := range want {
		if d[k] != v {
			t.Errorf("%s = %v, want %v", k, d[k], v)
		}
	}

	// A stop requested by a caller has no run and no blocking zone.
	d = zoneErrorEvent(control.Failure{ZoneID: 1, Phase: control.PhaseStop, Err: errors.New("x"), At: at})["data"].(map[string]any)
	for _, k := range []string{"run_id", "run_kind", "blocking_zone_id", "blocking_zone_name"} {
		if _, ok := d[k]; ok {
			t.Errorf("stop failure has %s: %v", k, d)
		}
	}

	// The text of an early end by the device names the zone.
	d = zoneErrorEvent(control.Failure{ZoneID: 1, ZoneName: "Rasen", Phase: control.PhaseDeviceOff, At: at,
		Err: &control.EarlyOffError{Ran: 15 * time.Minute, Planned: 20 * time.Minute}})["data"].(map[string]any)
	if d["phase"] != "device_off" || d["error"] != `Zone "Rasen": Vom Gerät nach 15:00 von 20:00 Minuten abgeschaltet` {
		t.Errorf("early end %v", d)
	}
}
