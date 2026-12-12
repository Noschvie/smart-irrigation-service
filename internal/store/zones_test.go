// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"errors"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestZoneActiveAndHistory(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.CreateZone(ctx, NewZone{Name: "Rasen", Control: ZoneControl{Method: ptr(MethodLoxone), LoxoneOutput: ptr("VI_1")}})
	if err != nil {
		t.Fatal(err)
	}
	lastWatered := func() any {
		var v any
		if err := s.db.QueryRow(`SELECT last_watered FROM zones WHERE id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	// OFF of an inactive zone does not set last_watered.
	if err := s.SetZoneActive(ctx, id, false); err != nil || lastWatered() != nil {
		t.Fatalf("last_watered %v, %v", lastWatered(), err)
	}
	if err := s.SetZoneActive(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if z, _, _ := s.ZoneTarget(ctx, id); !z.Active {
		t.Fatal("not active")
	}
	if err := s.SetZoneActive(ctx, id, false); err != nil || lastWatered() == nil {
		t.Fatalf("last_watered not set on stop: %v", err)
	}

	if err := s.WriteHistory(ctx, HistoryEntry{ZoneID: id, ZoneName: "Rasen", Start: true, ControlMethod: MethodLoxone}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteZone(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteZone(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	// The stop of a deleted zone is still recorded, without zone id.
	if err := s.WriteHistory(ctx, HistoryEntry{ZoneID: id, ZoneName: "Rasen", TriggerType: "manual", ControlMethod: MethodLoxone}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.History(ctx, 10, "")
	if err != nil || len(rows) != 2 {
		t.Fatalf("history %v, %v", rows, err)
	}
	var dur, trig any
	if err := s.db.QueryRow(`SELECT duration, trigger_source FROM history WHERE action = 'start'`).Scan(&dur, &trig); err != nil {
		t.Fatal(err)
	}
	if dur != int64(10) || trig != "unknown" {
		t.Fatalf("defaults of a start entry: duration %v, trigger_source %v", dur, trig)
	}
}

func TestZonesByTasmota(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	a, _ := s.CreateZone(ctx, NewZone{Name: "A", Control: ZoneControl{Method: ptr(MethodTasmota), TasmotaTopic: ptr("dev")}})
	b, _ := s.CreateZone(ctx, NewZone{Name: "B", Control: ZoneControl{Method: ptr(MethodTasmota), TasmotaTopic: ptr("dev"), TasmotaRelay: ptr(int64(2))}})
	// A legacy row without relay counts as relay 1.
	if _, err := s.db.Exec(`UPDATE zones SET tasmota_relay = NULL WHERE id = ?`, a); err != nil {
		t.Fatal(err)
	}
	for relay, want := range map[int64]int64{1: a, 2: b} {
		zs, err := s.ZonesByTasmota(ctx, "dev", relay)
		if err != nil || len(zs) != 1 || zs[0].ID != want {
			t.Errorf("relay %d: %v, %v", relay, zs, err)
		}
	}
	all, err := s.TasmotaZoneTargets(ctx)
	// The twelve default zones (topics Power1..Power12) and A and B.
	if err != nil || len(all) != 14 {
		t.Fatalf("tasmota zones %v, %v", all, err)
	}
}

func TestUpdateZoneControlValidatesResult(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	id, err := s.CreateZone(ctx, NewZone{Name: "A", Control: ZoneControl{Method: ptr(MethodLoxone), LoxoneOutput: ptr("VI_1")}})
	if err != nil {
		t.Fatal(err)
	}
	var verr *ValidationError
	if err := s.UpdateZoneControl(ctx, id, ZoneControl{Method: ptr("mqtt")}); !errors.As(err, &verr) {
		t.Fatalf("mqtt without topic: %v", err)
	}
	if err := s.UpdateZoneControl(ctx, id, ZoneControl{LoxoneOutput: ptr("")}); !errors.As(err, &verr) {
		t.Fatalf("clearing the target of the method: %v", err)
	}
	z, _, _ := s.ZoneTarget(ctx, id)
	if z.Method != MethodLoxone || z.LoxoneOutput != "VI_1" {
		t.Fatalf("zone %+v", z)
	}
	if err := s.UpdateZoneControl(ctx, 999, ZoneControl{LoxoneOutput: ptr("x")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown zone: %v", err)
	}
}
