// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// tasmotaEnv has two zones on relays 1 and 2 of the device "garden", which
// confirms every command.
func tasmotaEnv(t *testing.T) (e *tenv, rec *recorder, a, b int64) {
	t.Helper()
	e = newEnv(t, 0)
	rec = e.withRecorder()
	for relay := int64(1); relay <= 2; relay++ {
		m, topic := store.MethodTasmota, "garden"
		id, err := e.db.CreateZone(context.Background(), store.NewZone{Name: "T",
			Control: store.ZoneControl{Method: &m, TasmotaTopic: &topic, TasmotaRelay: &relay}})
		if err != nil {
			t.Fatal(err)
		}
		e.act.SetFeedback(actuatortest.Key{Zone: id, On: true}, actuator.Confirmed)
		e.act.SetFeedback(actuatortest.Key{Zone: id, On: false}, actuator.Confirmed)
		e.zones = append(e.zones, id)
	}
	return e, rec, e.zones[0], e.zones[1]
}

func (e *tenv) report(relay int64, on bool) {
	e.c.DeviceFeedback(context.Background(), actuator.Report{Device: "garden", Relay: relay, On: on})
}

// The device closes the valve of the first step early: the step fails with
// the time it ran, the next zone follows.
func TestDeviceOffDuringStep(t *testing.T) {
	e, rec, a, b := tasmotaEnv(t)
	seq := Trigger{Type: "schedule", Source: "schedule_1"}
	id, err := e.c.StartRun(RunSpec{Kind: KindSchedule, Start: seq, Stop: seq,
		Steps: []Step{{ZoneID: a, Duration: 20 * time.Minute}, {ZoneID: b, Duration: 5 * time.Minute}}})
	if err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true))
	e.timers(1)
	e.clk.Advance(15 * time.Minute)
	e.report(1, false)
	// No OFF command for A: the device reported it.
	e.calls(c(a, true), c(b, true))
	e.timers(1)
	e.report(1, false) // repeated reports of A do not matter to B
	e.clk.Advance(5 * time.Minute)
	st := e.waitRun(id)
	s := st.Steps[0]
	if s.State != StepFailed || s.Ran != 15*time.Minute || s.Error != "Vom Gerät nach 15:00 von 20:00 Minuten abgeschaltet" || s.StopFeedback != "" {
		t.Fatalf("step A %+v", s)
	}
	if st.State != RunPartiallyFailed || st.Steps[1].State != StepDone || st.Steps[1].Ran != 0 {
		t.Fatalf("run %+v", st)
	}
	fs, _, _ := rec.snapshot()
	var early *EarlyOffError
	if len(fs) != 1 || fs[0].Phase != PhaseDeviceOff || fs[0].ZoneID != a || fs[0].RunID != id || fs[0].Trigger != seq || !errors.As(fs[0].Err, &early) {
		t.Fatalf("failures %+v", fs)
	}
	if e.active(a) || len(e.c.OpenZones()) != 0 {
		t.Fatal("zone still active or open")
	}
}

// A manual start has a single step: the run fails, and the zone can be
// started again.
func TestDeviceOffManualRun(t *testing.T) {
	e, _, a, _ := tasmotaEnv(t)
	res, err := e.c.StartZone(a, 20*time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(90 * time.Second)
	e.report(1, false)
	if st := e.waitRun(res.RunID); st.State != RunFailed || st.Steps[0].Error != "Vom Gerät nach 1:30 von 20:00 Minuten abgeschaltet" {
		t.Fatalf("run %+v", st)
	}
	if _, err := e.c.StartZone(a, time.Minute, manual); err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true), c(a, true))
}

// Reports that do not mean an early end leave the step alone.
func TestDeviceOffIgnored(t *testing.T) {
	for name, tc := range map[string]struct {
		start actuator.Feedback
		after time.Duration
		relay int64
	}{
		"within the tolerance": {actuator.Confirmed, 20*time.Minute - earlyOffTolerance, 1},
		"other relay":          {actuator.Confirmed, time.Minute, 2},
		"start unconfirmed":    {actuator.Unconfirmed, time.Second, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e, rec, a, _ := tasmotaEnv(t)
			e.act.SetFeedback(actuatortest.Key{Zone: a, On: true}, tc.start)
			res, err := e.c.StartZone(a, 20*time.Minute, manual)
			if err != nil {
				t.Fatal(err)
			}
			e.timers(1)
			e.clk.Advance(tc.after)
			e.report(tc.relay, false)
			e.clk.Advance(20*time.Minute - tc.after)
			e.calls(c(a, true), c(a, false))
			if st := e.waitRun(res.RunID); st.State != RunCompleted || st.Steps[0].State != StepDone {
				t.Fatalf("run %+v", st)
			}
			if fs, _, _ := rec.snapshot(); len(fs) != 0 {
				t.Fatalf("failures %+v", fs)
			}
		})
	}
}

// An ON reported late makes a later OFF an early end.
func TestDeviceOffAfterLateOn(t *testing.T) {
	e, _, a, _ := tasmotaEnv(t)
	e.act.SetFeedback(actuatortest.Key{Zone: a, On: true}, actuator.Unconfirmed)
	res, err := e.c.StartZone(a, 20*time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.report(1, true)
	e.clk.Advance(15 * time.Minute)
	e.report(1, false)
	if st := e.waitRun(res.RunID); st.Steps[0].State != StepFailed || st.Steps[0].Ran != 15*time.Minute {
		t.Fatalf("run %+v", st)
	}
}

// The OFF report that answers a stop is no early end.
func TestDeviceOffAnswersStop(t *testing.T) {
	e, rec, a, _ := tasmotaEnv(t)
	res, err := e.c.StartZone(a, 20*time.Minute, manual)
	if err != nil {
		t.Fatal(err)
	}
	e.calls(c(a, true))
	<-e.act.Entered()
	open := e.act.Gate(actuatortest.Key{Zone: a, On: false})
	defer open()
	stopped := make(chan error, 1)
	go func() {
		_, err := e.c.StopZone(context.Background(), a, manual)
		stopped <- err
	}()
	<-e.act.Entered() // the OFF command is under way
	e.report(1, false)
	open()
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if st := e.waitRun(res.RunID); st.State != RunAborted || st.Steps[0].State != StepAborted {
		t.Fatalf("run %+v", st)
	}
	if fs, _, _ := rec.snapshot(); len(fs) != 0 {
		t.Fatalf("failures %+v", fs)
	}
}
