// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Closing the valves left open by a crash (#114).

// crashed returns an environment whose zones are stored as active, after
// Recover.
func crashed(t *testing.T, zones int) (*tenv, *recorder) {
	t.Helper()
	e := newEnv(t, zones)
	rec := e.withRecorder()
	ctx := context.Background()
	for _, id := range e.zones {
		if err := e.db.SetZoneActive(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.c.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	return e, rec
}

// recovered waits until the recovery has ended.
func (e *tenv) recovered() {
	e.t.Helper()
	done := make(chan struct{})
	go func() { e.c.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait):
		e.t.Fatal("recovery did not end")
	}
}

func TestRecoveryClosesOpenValves(t *testing.T) {
	e, rec := crashed(t, 2)
	a, b := e.zones[0], e.zones[1]
	e.noMoreCalls(0) // Recover itself does not switch
	e.c.StartRecovery(nil)
	e.calls(c(a, false), c(b, false))
	e.recovered()
	if e.active(a) || e.active(b) || len(e.c.OpenZones()) != 0 {
		t.Fatal("valves still open after the recovery")
	}
	hist, err := e.db.History(context.Background(), 10, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(hist)
	var entries []map[string]any
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0]["trigger_type"] != "system" || entries[0]["trigger_source"] != "backend_restart" {
		t.Fatalf("history %s", raw)
	}
	if fails, status, _ := rec.snapshot(); len(fails) != 0 || len(status) != 2 {
		t.Fatalf("failures %v, status %v", fails, status)
	}
}

func TestRecoveryWithoutOpenValves(t *testing.T) {
	e := newEnv(t, 1)
	if err := e.c.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.c.StartRecovery(nil)
	e.recovered()
	e.noMoreCalls(0)
}

func TestRecoveryRetriesAndReportsOnce(t *testing.T) {
	e, rec := crashed(t, 1)
	a := e.zones[0]
	off := actuatortest.Key{Zone: a, On: false}
	e.act.Fail(off, errors.New("HTTP 500"))
	e.c.StartRecovery(nil)
	e.calls(c(a, false))
	e.timers(1)
	e.clk.Advance(recoveryMinDelay)
	e.calls(c(a, false), c(a, false))
	e.timers(1)
	// The second delay is twice as long.
	e.clk.Advance(recoveryMinDelay)
	e.noMoreCalls(2)
	// Unconfirmed is not good enough either.
	e.act.Fail(off, nil)
	e.act.SetFeedback(off, actuator.Unconfirmed)
	e.clk.Advance(recoveryMinDelay)
	e.calls(c(a, false), c(a, false), c(a, false))
	e.timers(1)
	if got := e.c.ValveStates(); got[a] != ValveUncertain {
		t.Fatalf("valve states %v, want uncertain", got)
	}
	e.act.SetFeedback(off, actuator.Confirmed)
	e.clk.Advance(4 * recoveryMinDelay)
	e.recovered()
	if e.active(a) {
		t.Fatal("zone still active")
	}
	fails, _, _ := rec.snapshot()
	if len(fails) != 1 || fails[0].ZoneID != a || fails[0].Phase != PhaseStop || fails[0].Trigger != restartTrigger {
		t.Fatalf("failures %+v, want one", fails)
	}
}

func TestRecoveryWaitsUntilReady(t *testing.T) {
	e, _ := crashed(t, 2)
	a, b := e.zones[0], e.zones[1]
	var connected atomic.Bool
	e.c.StartRecovery(func(z actuator.Zone) bool { return z.ID != b || connected.Load() })
	e.calls(c(a, false))
	e.timers(1)
	e.noMoreCalls(1)
	connected.Store(true)
	e.c.RecoverNow() // the connection is up: no waiting for the timer
	e.calls(c(a, false), c(b, false))
	e.recovered()
}

// A zone started by the user meanwhile is not switched off.
func TestRecoveryLeavesNewRunAlone(t *testing.T) {
	e, _ := crashed(t, 1)
	a := e.zones[0]
	var connected atomic.Bool
	e.c.StartRecovery(func(actuator.Zone) bool { return connected.Load() })
	e.timers(1)
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	n := len(e.act.Calls())
	connected.Store(true)
	e.c.RecoverNow()
	e.noMoreCalls(n)
	if got := e.c.ValveStates(); got[a] != ValveOn {
		t.Fatalf("valve states %v, want on", got)
	}
}

// The device reports OFF by itself, e.g. after its PulseTime.
func TestRecoveryEndsWithDeviceOff(t *testing.T) {
	e := newEnv(t, 0)
	ctx := context.Background()
	m, topic := store.MethodTasmota, "garden"
	id, err := e.db.CreateZone(ctx, store.NewZone{Name: "T", Control: store.ZoneControl{Method: &m, TasmotaTopic: &topic}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetZoneActive(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := e.c.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	var connected atomic.Bool
	e.c.StartRecovery(func(actuator.Zone) bool { return connected.Load() })
	e.timers(1)
	e.c.DeviceFeedback(ctx, actuator.Report{Device: topic, Relay: 1, On: false})
	connected.Store(true)
	e.c.RecoverNow()
	e.recovered()
	e.noMoreCalls(0)
}

// The ON command may have been sent although the zone is not yet stored as
// active.
func TestRecoveryIncludesRunningStep(t *testing.T) {
	e := newEnv(t, 2)
	ctx := context.Background()
	a, b := e.zones[0], e.zones[1]
	now := e.clk.Now()
	raw, err := json.Marshal(RunStatus{ID: "r", Kind: KindSequence, State: RunRunning, StartedAt: now,
		Steps: []StepStatus{{ZoneID: a, State: StepRunning}, {ZoneID: b, State: StepPending}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.SaveRun(ctx, store.RunRecord{ID: "r", Snapshot: raw}, now); err != nil {
		t.Fatal(err)
	}
	if err := e.c.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	e.c.StartRecovery(nil)
	e.calls(c(a, false))
	e.recovered()
	e.noMoreCalls(1)
}

func TestCloseEndsRecovery(t *testing.T) {
	e, _ := crashed(t, 1)
	e.c.StartRecovery(func(actuator.Zone) bool { return false })
	e.timers(1)
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_ = e.c.Close(ctx)
	e.recovered()
}

// Runs ended by a crash or a shutdown are reported at the next start, once
// (#116).
func TestInterruptedRunsReportedOnce(t *testing.T) {
	e := newEnv(t, 2)
	ctx := context.Background()
	now := e.clk.Now()
	raw, err := json.Marshal(RunStatus{ID: "crash", Kind: KindSchedule, State: RunRunning, StartedAt: now,
		Steps: []StepStatus{{ZoneID: e.zones[0], State: StepDone}, {ZoneID: e.zones[1], State: StepRunning}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.SaveRun(ctx, store.RunRecord{ID: "crash", Snapshot: raw}, now); err != nil {
		t.Fatal(err)
	}
	id, err := e.c.StartRun(seqSpec(KindSequence, 0, Step{ZoneID: e.zones[0], Duration: time.Minute}))
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	if err := e.c.Close(ctx); err != nil {
		t.Fatal(err)
	}

	restart := func() (reported []string) {
		t.Helper()
		c := New(Options{Store: e.db, Actuators: e.act, Clock: e.clk, OnInterrupted: func(st RunStatus) {
			if st.State != RunInterrupted {
				t.Errorf("run %s is %s", st.ID, st.State)
			}
			reported = append(reported, st.ID)
		}})
		if err := c.Recover(ctx); err != nil {
			t.Fatal(err)
		}
		_ = c.Close(ctx)
		return reported
	}
	got := restart()
	slices.Sort(got)
	want := []string{"crash", id}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("reported %v, want %v", got, want)
	}
	if got := restart(); len(got) != 0 {
		t.Fatalf("reported again: %v", got)
	}
}
