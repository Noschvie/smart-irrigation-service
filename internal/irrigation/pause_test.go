// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package irrigation

import (
	"errors"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// During a pause no automation starts; before and after it they do, and
// manual starts are always allowed (#117, D1).
func TestPauseBlocksAutomationsOnly(t *testing.T) {
	e := newAenv(t)
	a := e.zone("a", 10)
	auto := true
	if err := e.db.UpdateZoneSettings(e.ctx, a, store.ZoneSettings{AutoWaterEnabled: &auto}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.db.SetZoneMoisture(e.ctx, a, 20, now); err != nil {
		t.Fatal(err)
	}
	seq, err := e.db.CreateSequence(e.ctx, "S", []store.SequenceStep{{ZoneID: a, Duration: 3}})
	if err != nil {
		t.Fatal(err)
	}
	days, at := "[1]", "06:00"
	schedule, err := e.db.CreateSchedule(e.ctx, store.ScheduleFields{SequenceID: &seq, Days: &days, Time: &at})
	if err != nil {
		t.Fatal(err)
	}
	stop := func() {
		t.Helper()
		if _, err := e.ctl.StopAll(e.ctx, control.Trigger{Type: "manual"}); err != nil {
			t.Fatal(err)
		}
	}
	set := func(from, to time.Duration) {
		t.Helper()
		if err := e.db.SetPause(e.ctx, store.Pause{Start: now.Add(from), End: now.Add(to)}); err != nil {
			t.Fatal(err)
		}
	}

	set(0, 24*time.Hour)
	if _, err := e.s.RunSchedule(e.ctx, schedule); !errors.Is(err, ErrPaused) {
		t.Errorf("schedule: %v", err)
	}
	if _, _, err := e.s.MoistureRun(e.ctx); !errors.Is(err, ErrPaused) {
		t.Errorf("moisture: %v", err)
	}
	r := e.s.DailyCheck(e.ctx)
	want := now.Add(24 * time.Hour).In(e.s.Location).Format(time.RFC3339)
	if r.Reason != "Pause aktiv" || r.PausedUntil != want || r.WinterMode || len(r.ZonesWatered) != 0 {
		t.Errorf("daily check: %+v", r)
	}
	if len(e.pub.results) != 1 || e.pub.results[0].PausedUntil != want {
		t.Errorf("published %+v", e.pub.results)
	}
	if e.w.checks != 0 || len(e.act.Calls()) != 0 {
		t.Errorf("%d weather checks, valve calls %v", e.w.checks, e.act.Calls())
	}
	if _, err := e.s.StartSequence(e.ctx, seq, control.Trigger{Type: "sequence", Source: "manual_start"}); err != nil {
		t.Errorf("manual start: %v", err)
	}
	stop()

	for name, period := range map[string][2]time.Duration{
		"not begun yet": {time.Second, time.Hour}, "ends now": {-time.Hour, 0},
	} {
		set(period[0], period[1])
		if _, err := e.s.RunSchedule(e.ctx, schedule); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		stop()
	}
}
