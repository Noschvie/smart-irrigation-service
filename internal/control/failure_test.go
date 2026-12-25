// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package control

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Tests of BE-02: failed valve commands reach the clients, status is only
// published for a known state, and the valve state is readable.

// recorder records failures and published states.
type recorder struct {
	mu       sync.Mutex
	failures []Failure
	status   []string // "<zone>:ON|OFF" from ZoneStatus
	reported []string // "<zone>:ON|OFF" from ZoneReported
}

func onOffStr(id int64, on bool) string { return actuatortest.Call{Zone: id, On: on}.String() }

func (r *recorder) fail(f Failure) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = append(r.failures, f)
}

func (r *recorder) ZoneStatus(_ context.Context, z actuator.Zone, on bool, _ Trigger, _ int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = append(r.status, onOffStr(z.ID, on))
}

func (r *recorder) ZoneReported(_ context.Context, z actuator.Zone, on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reported = append(r.reported, onOffStr(z.ID, on))
}

func (r *recorder) snapshot() ([]Failure, []string, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Failure(nil), r.failures...), append([]string(nil), r.status...), append([]string(nil), r.reported...)
}

// withRecorder replaces the controller of e by one that reports to a
// recorder.
func (e *tenv) withRecorder() *recorder {
	e.t.Helper()
	rec := &recorder{}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	_ = e.c.Close(ctx)
	e.c = New(Options{Store: e.db, Actuators: e.act, Clock: e.clk, Status: rec, OnFailure: rec.fail})
	c := e.c
	e.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		_ = c.Close(ctx)
	})
	return rec
}

func TestFailureInterlock(t *testing.T) {
	e := newEnv(t, 2)
	rec := e.withRecorder()
	a, b := e.zones[0], e.zones[1]
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.act.Fail(actuatortest.Key{Zone: a, On: false}, errors.New("HTTP 500"))
	if _, err := e.c.StartZone(b, 10*time.Minute, manual); err == nil {
		t.Fatal("start succeeded")
	}
	fs, _, _ := rec.snapshot()
	if len(fs) != 1 {
		t.Fatalf("failures %+v, want one", fs)
	}
	f := fs[0]
	if f.Phase != PhaseInterlock || f.ZoneID != b || f.BlockingZoneID != a || f.BlockingZoneName != "Zone 0" ||
		f.RunID == "" || f.Kind != KindManual || f.Trigger != manual || f.Err == nil || f.At.IsZero() {
		t.Fatalf("failure %+v", f)
	}
}

func TestFailureStart(t *testing.T) {
	e := newEnv(t, 1)
	rec := e.withRecorder()
	a := e.zones[0]
	e.act.Fail(actuatortest.Key{Zone: a, On: true}, errors.New("timeout"))
	if _, err := e.c.StartZone(a, 10*time.Minute, manual); err == nil {
		t.Fatal("start succeeded")
	}
	fs, status, _ := rec.snapshot()
	if len(fs) != 1 || fs[0].Phase != PhaseStart || fs[0].ZoneID != a {
		t.Fatalf("failures %+v, want start failure of A", fs)
	}
	// The precautionary OFF after the failed start was delivered.
	if len(status) != 1 || status[0] != onOffStr(a, false) {
		t.Fatalf("status %v, want only the OFF after the failed start", status)
	}
}

// A sequence reports failures that no API caller sees: a failed start of
// one step and a failed switch-off at the end of another.
func TestFailureInSequence(t *testing.T) {
	e := newEnv(t, 3)
	rec := e.withRecorder()
	a, b, cz := e.zones[0], e.zones[1], e.zones[2]
	e.act.Fail(actuatortest.Key{Zone: a, On: true}, errors.New("HTTP 500"))
	e.act.Fail(actuatortest.Key{Zone: b, On: false}, errors.New("HTTP 500"))
	seq := Trigger{Type: "schedule", Source: "schedule_1"}
	id, err := e.c.StartRun(RunSpec{Kind: KindSchedule, SequenceID: 1, Start: seq, Stop: seq,
		Steps: []Step{{ZoneID: a, Duration: time.Minute}, {ZoneID: b, Duration: time.Minute}, {ZoneID: cz, Duration: time.Minute}}})
	if err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true), c(a, false), c(b, true))
	e.timers(1)
	e.clk.Advance(time.Minute)
	// B could not be switched off: the interlock before C fails, too.
	e.calls(c(a, true), c(a, false), c(b, true), c(b, false), c(b, false))
	st := e.waitRun(id)
	if st.State != RunFailed || st.Steps[0].State != StepFailed || st.Steps[1].State != StepFailed || st.Steps[2].State != StepFailed {
		t.Fatalf("steps %+v", st.Steps)
	}
	fs, _, _ := rec.snapshot()
	phases := []string{}
	for _, f := range fs {
		if f.RunID != id || f.Kind != KindSchedule || f.Trigger != seq {
			t.Fatalf("failure %+v not tied to the run", f)
		}
		phases = append(phases, f.Phase)
	}
	want := []string{PhaseStart, PhaseStop, PhaseInterlock}
	if len(phases) != len(want) || phases[0] != want[0] || phases[1] != want[1] || phases[2] != want[2] {
		t.Fatalf("phases %v, want %v", phases, want)
	}
	if fs[1].ZoneID != b || fs[2].ZoneID != cz || fs[2].BlockingZoneID != b {
		t.Fatalf("failures %+v", fs)
	}
	if got := e.c.ValveStates(); got[b] != ValveUncertain || len(got) != 1 {
		t.Fatalf("valve states %v, want B uncertain", got)
	}
}

// An unconfirmed switch-off at the end of a step is reported: nobody else
// learns that the valve blocks further starts.
func TestFailureUnconfirmedOffAtStepEnd(t *testing.T) {
	e := newEnv(t, 1)
	rec := e.withRecorder()
	a := e.zones[0]
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: false}, actuator.Unconfirmed)
	res, err := e.c.StartZone(a, time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.timers(1)
	e.clk.Advance(time.Minute)
	st := e.waitRun(res.RunID)
	if st.Steps[0].State != StepFailed {
		t.Fatalf("step %+v", st.Steps[0])
	}
	fs, _, _ := rec.snapshot()
	if len(fs) != 1 || fs[0].Phase != PhaseStop || !errors.Is(fs[0].Err, ErrUnconfirmedOff) {
		t.Fatalf("failures %+v", fs)
	}
}

func TestFailureStopZoneAndStopAll(t *testing.T) {
	e := newEnv(t, 2)
	rec := e.withRecorder()
	ctx := context.Background()
	a, b := e.zones[0], e.zones[1]
	e.act.Fail(actuatortest.Key{Zone: a, On: false}, errors.New("HTTP 500"))
	if _, err := e.c.StopZone(ctx, a, manual); err == nil {
		t.Fatal("stop succeeded")
	}
	if err := e.db.SetZoneActive(ctx, b, true); err != nil {
		t.Fatal(err)
	}
	e.act.Fail(actuatortest.Key{Zone: b, On: false}, errors.New("HTTP 500"))
	if _, err := e.c.StopAll(ctx, manual); err != nil {
		t.Fatal(err)
	}
	fs, _, _ := rec.snapshot()
	// StopZone: A; StopAll: A (now uncertain) and B (stored as active).
	if len(fs) != 3 {
		t.Fatalf("failures %+v, want 3", fs)
	}
	for i, want := range []int64{a, a, b} {
		if fs[i].Phase != PhaseStop || fs[i].ZoneID != want || fs[i].RunID != "" {
			t.Fatalf("failure %d: %+v", i, fs[i])
		}
	}
}

// A command without confirmation is not published as a state; the device
// report is, also after the command timed out.
func TestStatusOnlyForKnownState(t *testing.T) {
	e := newEnv(t, 0)
	rec := e.withRecorder()
	ctx := context.Background()
	m, topic := store.MethodTasmota, "garden"
	id, err := e.db.CreateZone(ctx, store.NewZone{Name: "T", Control: store.ZoneControl{Method: &m, TasmotaTopic: &topic}})
	if err != nil {
		t.Fatal(err)
	}
	e.act.SetFeedback(actuatortest.Key{Zone: id, On: true}, actuator.Unconfirmed)
	if _, err := e.c.StartZone(id, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := rec.snapshot(); len(status) != 0 {
		t.Fatalf("status %v published for an unconfirmed start", status)
	}
	if got := e.c.ValveStates(); got[id] != ValveUncertain {
		t.Fatalf("valve states %v, want uncertain", got)
	}
	// The device reports ON late.
	e.c.DeviceFeedback(ctx, actuator.Report{Device: "garden", Relay: 1, On: true})
	if _, _, reported := rec.snapshot(); len(reported) != 1 || reported[0] != onOffStr(id, true) {
		t.Fatalf("reported %v, want ON", reported)
	}
	if got := e.c.ValveStates(); got[id] != ValveOn {
		t.Fatalf("valve states %v, want on", got)
	}
	// Unconfirmed OFF: no status; the later OFF report is published.
	e.act.SetFeedback(actuatortest.Key{Zone: id, On: false}, actuator.Unconfirmed)
	if _, err := e.c.StopZone(ctx, id, manual); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := rec.snapshot(); len(status) != 0 {
		t.Fatalf("status %v published for an unconfirmed stop", status)
	}
	e.c.DeviceFeedback(ctx, actuator.Report{Device: "garden", Relay: 1, On: false})
	if _, _, reported := rec.snapshot(); len(reported) != 2 || reported[1] != onOffStr(id, false) {
		t.Fatalf("reported %v, want ON, OFF", reported)
	}
	if got := e.c.ValveStates(); len(got) != 0 {
		t.Fatalf("valve states %v, want all off", got)
	}
	// A confirmed start is published.
	e.act.SetFeedback(actuatortest.Key{Zone: id, On: true}, actuator.Confirmed)
	if _, err := e.c.StartZone(id, 10*time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := rec.snapshot(); len(status) != 1 || status[0] != onOffStr(id, true) {
		t.Fatalf("status %v, want ON", status)
	}
}

func TestValveStatesAfterRestart(t *testing.T) {
	e := newEnv(t, 2)
	ctx := context.Background()
	a, b := e.zones[0], e.zones[1]
	if err := e.db.SetZoneActive(ctx, a, true); err != nil {
		t.Fatal(err)
	}
	if err := e.c.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.c.ValveStates(); got[a] != ValveUncertain || len(got) != 1 {
		t.Fatalf("valve states %v, want A uncertain", got)
	}
	if _, err := e.c.StartZone(b, time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	if got := e.c.ValveStates(); got[b] != ValveOn || len(got) != 1 {
		t.Fatalf("valve states %v, want B on (A switched off by the interlock)", got)
	}
}

// An unconfirmed command that is no failure for the caller is reported apart
// (#116).
func TestUnconfirmedReported(t *testing.T) {
	e := newEnv(t, 1)
	a := e.zones[0]
	var mu sync.Mutex
	var got []Failure
	rec := &recorder{}
	c := New(Options{Store: e.db, Actuators: e.act, Clock: e.clk, OnFailure: rec.fail, OnUnconfirmed: func(f Failure) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, f)
	}})
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: true}, actuator.Unconfirmed)
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: false}, actuator.Unconfirmed)
	if _, err := c.StartZone(a, time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StopZone(context.Background(), a, manual); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StopAll(context.Background(), manual); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 || got[0].Phase != PhaseStart || !errors.Is(got[0].Err, ErrUnconfirmedOn) || got[0].RunID == "" ||
		got[1].Phase != PhaseStop || !errors.Is(got[1].Err, ErrUnconfirmedOff) || got[2].Phase != PhaseStop {
		t.Fatalf("unconfirmed %+v", got)
	}
	if fs, _, _ := rec.snapshot(); len(fs) != 0 {
		t.Fatalf("failures %+v", fs)
	}
}
