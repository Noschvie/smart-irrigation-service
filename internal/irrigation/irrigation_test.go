// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package irrigation

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

func ptr[T any](v T) *T { return &v }

var now = time.Date(2026, 6, 15, 6, 0, 0, 0, time.UTC)

func TestAdjust(t *testing.T) {
	for _, tc := range []struct {
		base    int64
		factor  float64
		minutes int64
		skip    string
	}{
		{10, 1, 10, ""},
		{10, 0, 0, "Saisonaler Faktor zu niedrig (0%)"}, // BE-06: 0 % waters nothing
		{100, 0.09, 0, "Saisonaler Faktor zu niedrig (9%)"},
		{10, 0.1, 0, "Dauer zu kurz (1 Min < 2 Min)"},
		{20, 0.1, 2, ""},
		{5, 0.3, 2, ""}, // 1.5 rounds up like Math.round
		{3, 0.5, 2, ""}, // 1.5 -> 2
		{2, 0.6, 0, "Dauer zu kurz (1 Min < 2 Min)"},
		{1, 1, 0, "Dauer zu kurz (1 Min < 2 Min)"},
		{2, 1, 2, ""},
		{10, 0.85, 9, ""}, // 8.5 -> 9
		{30, 0.9, 27, ""},
		{7, 0.7, 5, ""}, // 4.9 -> 5
	} {
		a := Adjust(tc.base, tc.factor)
		if a.Minutes != tc.minutes || a.Skip != tc.skip {
			t.Errorf("Adjust(%d, %v) = %d %q, want %d %q", tc.base, tc.factor, a.Minutes, a.Skip, tc.minutes, tc.skip)
		}
	}
}

func TestSequenceSteps(t *testing.T) {
	steps := SequenceSteps([]store.SequenceStep{{ZoneID: 3, Duration: 10}, {ZoneID: 1, Duration: 2}, {ZoneID: 2, Duration: 20}}, Seasonal(0.5))
	want := []control.Step{
		{ZoneID: 3, Duration: 5 * time.Minute},
		{ZoneID: 1, Skip: "Dauer zu kurz (1 Min < 2 Min)"},
		{ZoneID: 2, Duration: 10 * time.Minute},
	}
	if len(steps) != len(want) {
		t.Fatalf("%d steps, want %d", len(steps), len(want))
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Errorf("step %d: %+v, want %+v (order of the sequence kept)", i, steps[i], want[i])
		}
	}
}

func TestMoisture(t *testing.T) {
	fresh, old := now.Add(-time.Hour), now.Add(-25*time.Hour)
	for _, tc := range []struct {
		name  string
		value *int64
		at    *time.Time
		want  MoistureStatus
	}{
		{"measured 0", ptr[int64](0), &fresh, MoistureValid},
		{"measured 100", ptr[int64](100), &fresh, MoistureValid},
		{"legacy 0 without time", ptr[int64](0), nil, MoistureMissing},
		{"NULL without time", nil, nil, MoistureMissing},
		{"NULL with time", nil, &fresh, MoistureInvalid},
		{"101", ptr[int64](101), &fresh, MoistureInvalid},
		{"-1", ptr[int64](-1), &fresh, MoistureInvalid},
		{"older than 24 h", ptr[int64](40), &old, MoistureStale},
		{"exactly 24 h", ptr[int64](40), ptr(now.Add(-24 * time.Hour)), MoistureValid},
	} {
		if got := Moisture(tc.value, tc.at, now, DefaultMoistureMaxAge); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

func zone(id int64, moisture *int64, measured bool, threshold, optimal *int64) store.AutomationZone {
	z := store.AutomationZone{ID: id, Name: "Zone", Moisture: moisture, MoistureThreshold: threshold,
		MoistureOptimal: optimal, AutoWaterEnabled: true, DefaultDuration: ptr[int64](10)}
	if measured {
		at := now.Add(-time.Minute)
		z.MoistureUpdatedAt = &at
	}
	return z
}

func TestMoistureDecision(t *testing.T) {
	for _, tc := range []struct {
		name               string
		z                  store.AutomationZone
		water              bool
		minutes            int64
		status             MoistureStatus
		threshold, optimal int64
	}{
		// Measured 0 % is dry, never replaced by 100 (BE-05).
		{"0 %", zone(1, ptr[int64](0), true, ptr[int64](30), ptr[int64](60)), true, 30, MoistureValid, 0, 0},
		{"100 %", zone(1, ptr[int64](100), true, ptr[int64](30), ptr[int64](60)), false, 0, MoistureValid, 0, 0},
		{"at optimum", zone(1, ptr[int64](60), true, ptr[int64](30), ptr[int64](60)), false, 0, MoistureValid, 0, 0},
		{"between", zone(1, ptr[int64](45), true, ptr[int64](30), ptr[int64](60)), false, 0, MoistureValid, 0, 0},
		{"equal to threshold", zone(1, ptr[int64](30), true, ptr[int64](30), ptr[int64](60)), true, 22, MoistureValid, 0, 0},
		{"below threshold", zone(1, ptr[int64](28), true, ptr[int64](30), ptr[int64](60)), true, 22, MoistureValid, 0, 0},
		{"10 below optimum", zone(1, ptr[int64](20), true, ptr[int64](30), ptr[int64](30)), true, 14, MoistureValid, 0, 0},
		// Threshold 0 is a value, not "missing" (no default 30).
		{"threshold 0, moisture 5", zone(1, ptr[int64](5), true, ptr[int64](0), ptr[int64](60)), false, 0, MoistureValid, 0, 0},
		{"threshold 0, moisture 0", zone(1, ptr[int64](0), true, ptr[int64](0), ptr[int64](60)), true, 30, MoistureValid, 0, 0},
		// Optimal 0: every measurement is at the optimum.
		{"optimal 0", zone(1, ptr[int64](0), true, ptr[int64](0), ptr[int64](0)), false, 0, MoistureValid, 0, 0},
		// NULL thresholds take the defaults 30/60.
		{"NULL thresholds", zone(1, ptr[int64](30), true, nil, nil), true, 22, MoistureValid, 0, 0},
		{"missing sensor", zone(1, ptr[int64](0), false, ptr[int64](30), ptr[int64](60)), false, 0, MoistureMissing, 0, 0},
	} {
		d := MoistureDecision(tc.z, now, DefaultMoistureMaxAge)
		if d.Water != tc.water || d.Minutes != tc.minutes || d.Status != tc.status {
			t.Errorf("%s: %+v, want water=%v minutes=%d status=%s", tc.name, d, tc.water, tc.minutes, tc.status)
		}
	}
}

func TestDailyCheckZones(t *testing.T) {
	zones := []store.AutomationZone{
		zone(1, ptr[int64](80), true, ptr[int64](30), ptr[int64](60)), // wet: skipped
		zone(2, ptr[int64](30), true, ptr[int64](30), ptr[int64](60)), // equal to threshold: watered
		zone(3, ptr[int64](0), false, ptr[int64](30), ptr[int64](60)), // no measurement: watered with hint (E-06)
		zone(4, ptr[int64](0), true, ptr[int64](30), ptr[int64](60)),  // measured 0: watered
	}
	zones[2].DefaultDuration = nil // default 10

	p := DailyCheckZones(zones, Seasonal(1), now, DefaultMoistureMaxAge)
	if len(p.Steps) != 3 || p.Steps[0].ZoneID != 2 || p.Steps[1].ZoneID != 3 || p.Steps[2].ZoneID != 4 {
		t.Fatalf("steps %+v, want zones 2, 3, 4 in order", p.Steps)
	}
	if p.Results[0].Skip != "Feuchtigkeit 80% über Schwellwert 30%" {
		t.Errorf("zone 1: %+v", p.Results[0])
	}
	if p.Results[1].Hint != "" || p.Results[1].Minutes != 10 {
		t.Errorf("zone 2: %+v", p.Results[1])
	}
	if p.Results[2].Hint == "" || p.Results[2].Status != MoistureMissing || p.Results[2].Minutes != 10 {
		t.Errorf("zone 3 without measurement: %+v, want watered with hint", p.Results[2])
	}
	if len(p.Watered()) != 3 {
		t.Errorf("watered %+v", p.Watered())
	}

	// BE-06: factor 0 % starts no zone and gives the reason.
	p = DailyCheckZones(zones, Seasonal(0), now, DefaultMoistureMaxAge)
	if len(p.Steps) != 0 {
		t.Fatalf("factor 0: steps %+v", p.Steps)
	}
	for _, r := range p.Results[1:] {
		if r.Skip != "Saisonaler Faktor zu niedrig (0%)" {
			t.Errorf("factor 0: %+v", r)
		}
	}
	// 15 %: 10 min -> 2 min (1.5 rounded); 5 %: skipped.
	if p = DailyCheckZones(zones[1:2], Seasonal(0.15), now, DefaultMoistureMaxAge); len(p.Steps) != 1 || p.Steps[0].Duration != 2*time.Minute {
		t.Errorf("factor 0.15: %+v", p)
	}
	if p = DailyCheckZones(zones[1:2], Seasonal(0.05), now, DefaultMoistureMaxAge); len(p.Steps) != 0 {
		t.Errorf("factor 0.05: %+v", p)
	}
}

func TestDailyCheckWithoutMoisture(t *testing.T) {
	zones := []store.AutomationZone{
		zone(1, ptr[int64](80), true, ptr[int64](30), ptr[int64](60)),
		zone(2, ptr[int64](0), false, ptr[int64](30), ptr[int64](60)),
	}
	p := dailyCheckZonesPlan(zones, Seasonal(0.5), now, DefaultMoistureMaxAge, false)
	if len(p.Steps) != 2 {
		t.Fatalf("steps: %+v", p.Steps)
	}
	for _, result := range p.Results {
		if result.Status != MoistureDisabled || result.Hint != "" || result.Skip != "" || result.Minutes != 5 {
			t.Errorf("result: %+v", result)
		}
	}
	if p = dailyCheckZonesPlan(zones, Seasonal(0), now, DefaultMoistureMaxAge, false); len(p.Steps) != 0 {
		t.Errorf("seasonal lock ignored: %+v", p)
	}
	s := &Service{MoistureEnabled: func() bool { return false }}
	if _, _, err := s.MoistureRun(context.Background()); !errors.Is(err, ErrMoistureDisabled) {
		t.Errorf("MoistureRun: %v", err)
	}
}

func TestMoistureAutomation(t *testing.T) {
	zones := []store.AutomationZone{
		zone(1, ptr[int64](0), true, ptr[int64](30), ptr[int64](60)),
		zone(2, ptr[int64](0), false, ptr[int64](30), ptr[int64](60)), // no measurement: nothing to decide on
		zone(3, ptr[int64](0), true, ptr[int64](30), ptr[int64](60)),
		zone(4, ptr[int64](90), true, ptr[int64](30), ptr[int64](60)),
	}
	zones[2].AutoWaterEnabled = false
	p := MoistureAutomation(zones, 0.5, now, DefaultMoistureMaxAge)
	if len(p.Steps) != 1 || p.Steps[0].ZoneID != 1 || p.Steps[0].Duration != 15*time.Minute {
		t.Fatalf("steps %+v, want zone 1 for 15 min (30 x 50 %%)", p.Steps)
	}
	if len(p.Results) != 3 || p.Results[1].Status != MoistureMissing || p.Results[1].Skip == "" {
		t.Errorf("results %+v", p.Results)
	}
	if p = MoistureAutomation(zones, 0, now, DefaultMoistureMaxAge); len(p.Steps) != 0 {
		t.Errorf("factor 0: %+v", p.Steps)
	}
}

type fakeRunner struct{ specs []control.RunSpec }

func (f *fakeRunner) AcceptRun(control.RunSpec) (string, error)          { return "run-1", nil }
func (f *fakeRunner) FinishCheck(string, error, string, json.RawMessage) {}

func (f *fakeRunner) StartRun(spec control.RunSpec) (string, error) {
	f.specs = append(f.specs, spec)
	return "run-1", nil
}

func (f *fakeRunner) Wait(context.Context, string) (control.RunStatus, error) {
	return control.RunStatus{}, nil
}

func (f *fakeRunner) StopGeneration() uint64 { return 1 }

func TestStartSequence(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "irrigation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, out := store.MethodLoxone, "VI_1"
	z, err := db.CreateZone(ctx, store.NewZone{Name: "A", Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := db.CreateSequence(ctx, "S", []store.SequenceStep{{ZoneID: z, Duration: 10}, {ZoneID: z, Duration: 3}})
	if err != nil {
		t.Fatal(err)
	}
	vienna, _ := time.LoadLocation("Europe/Vienna")
	r := &fakeRunner{}
	// 31 May 23:30 UTC is June in Vienna: factor of June (0.9).
	s := &Service{Store: db, Runner: r, Location: vienna, Now: func() time.Time { return time.Date(2026, 5, 31, 23, 30, 0, 0, time.UTC) }}
	tr := control.Trigger{Type: "sequence", Source: "manual_start"}
	run, err := s.StartSequence(ctx, seq, tr)
	if err != nil {
		t.Fatal(err)
	}
	if run.Factor != 0.9 || run.RunID != "run-1" {
		t.Errorf("run %+v", run)
	}
	spec := r.specs[0]
	if spec.Kind != control.KindSequence || spec.SequenceID != seq || spec.Pause != SequencePause || spec.Start != tr {
		t.Errorf("spec %+v", spec)
	}
	if spec.Steps[0].Duration != 9*time.Minute || spec.Steps[1].Duration != 3*time.Minute {
		t.Errorf("steps %+v, want 9 and 3 minutes", spec.Steps)
	}
	if _, err := s.StartSequence(ctx, 999, tr); err != ErrSequenceNotFound {
		t.Errorf("unknown sequence: %v", err)
	}
}
