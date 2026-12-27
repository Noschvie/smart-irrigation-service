// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func runsAvailable(t *testing.T, e *Env) bool {
	t.Helper()
	r := e.Call(t, "GET /runs", nil)
	if e.Deviates(t, "BE-11-RUNS", r) {
		r.Undocumented().Expect(t, 404)
		e.Call(t, "GET /runs/{id}", nil, "unknown").Undocumented().Expect(t, 404)
		return false
	}
	r.Expect(t, 200).JSONContent(t).Object(t).Equal(t, "success", true).Kind(t, "runs", KArray)
	return true
}

func (e *Env) run(t *testing.T, id string) Obj {
	t.Helper()
	o := e.Call(t, "GET /runs/{id}", nil, id).Expect(t, 200).JSONContent(t).Object(t).Equal(t, "success", true).Obj(t, "run")
	o.Kinds(t, "id", KString, "kind", KString, "state", KString, "trigger_type", KString,
		"trigger_source", KString, "started_at", KString, "finished_at", "string|null",
		"current_zone_id", "integer|null", "current_step", "integer|null", "device_confirmed", KBool, "steps", KArray)
	for _, step := range o.ObjArr(t, "steps") {
		step.Kinds(t, "zone_id", KInteger, "duration_seconds", KNumber, "state", KString,
			"start_feedback", KString, "stop_feedback", KString, "device_confirmed", KBool)
	}
	return o
}

func TestRunsSkippedSequence(t *testing.T) {
	e := setup(t)
	if !runsAvailable(t, e) {
		return
	}
	e.season(t, 0)
	zones := e.Call(t, "GET /zones", nil).Expect(t, 200).Array(t)
	if len(zones) == 0 {
		t.Fatal("test dataset has no zone")
	}
	id := e.newSequence(t, step(zones[0].Int(t, "id"), 2))
	ids := []string{}
	for range 2 {
		o := e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t).
			Kind(t, "message", KString).Equal(t, "zones", 1).Kind(t, "run_id", KString)
		runID := o.Str(t, "run_id")
		ids = append(ids, runID)
		Eventually(t, 5*time.Second, "skipped run finished", func() bool {
			return e.run(t, runID).Str(t, "state") == "completed"
		})
		run := e.run(t, runID)
		run.Lacks(t, "result")
		run.Equal(t, "sequence_id", id).Equal(t, "kind", "sequence").
			Equal(t, "trigger_source", "manual_start").Equal(t, "device_confirmed", false).
			Equal(t, "current_zone_id", nil).Equal(t, "current_step", nil).Kind(t, "finished_at", KString)
		steps := run.ObjArr(t, "steps")
		if len(steps) != 1 {
			t.Fatalf("steps %v", steps)
		}
		steps[0].Equal(t, "state", "skipped").Equal(t, "device_confirmed", false).Kind(t, "error", KString)
	}
	if ids[0] == ids[1] {
		t.Fatal("repeated sequence starts share a run ID")
	}
	list := e.Call(t, "GET /runs", nil).Expect(t, 200).Object(t).Equal(t, "success", true).ObjArr(t, "runs")
	for _, id := range ids {
		found := false
		for _, run := range list {
			found = found || run.Str(t, "id") == id
		}
		if !found {
			t.Errorf("run %s absent from history", id)
		}
	}
	e.Call(t, "GET /runs/{id}", nil, "unknown").Expect(t, 404).Object(t).Failure(t)
}

func TestRunsWebSocketReconnect(t *testing.T) {
	e := setup(t)
	if !runsAvailable(t, e) {
		return
	}
	sim := e.Sim(t)
	if e.WSURL == "" {
		t.Skip("IRRIGATION_TEST_WS_URL not set")
	}
	sim.Reset(t)
	e.stopAllAtEnd(t)
	e.fullSeason(t)
	z, output := e.loxoneZone(t)
	id := e.newSequence(t, step(z, 2))
	connect := func() *websocket.Conn {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ws, _, err := websocket.Dial(ctx, e.WSURL+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ws.CloseNow() })
		return ws
	}
	ws := connect()
	first := e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t).Str(t, "run_id")
	e.waitLoxone(t, sim, output, "1")
	Eventually(t, 5*time.Second, "running sequence", func() bool {
		return e.run(t, first).Str(t, "state") == "running"
	})
	e.run(t, first).Equal(t, "current_zone_id", z).Equal(t, "current_step", 0).Equal(t, "device_confirmed", false)
	_ = ws.CloseNow()
	second := e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t).Str(t, "run_id")
	if first == second {
		t.Fatal("repeated start reused its ID")
	}
	Eventually(t, 5*time.Second, "first run aborted", func() bool {
		return e.run(t, first).Str(t, "state") == "aborted"
	})
	e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200).Object(t).Success(t)
	_ = connect()
	Eventually(t, 5*time.Second, "completion retrievable after reconnect", func() bool {
		return e.run(t, second).Str(t, "state") == "aborted"
	})
	e.run(t, second).Kind(t, "finished_at", KString).Equal(t, "device_confirmed", false)
}

// A Tasmota device that closes its valve early (PulseTime) fails the step
// with the time it ran; the next zone follows (#114).
func TestRunTasmotaClosedEarly(t *testing.T) {
	e := setup(t)
	if !runsAvailable(t, e) {
		return
	}
	sim := e.Sim(t)
	sim.Reset(t)
	e.stopAllAtEnd(t)
	e.fullSeason(t)
	device := unique("early")
	a := e.newZone(t, zoneSpec{Method: MethodTasmota, TasmotaTopic: device})
	b, output := e.loxoneZone(t)
	id := e.newSequence(t, step(a, 5), step(b, 5))
	runID := e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t).Str(t, "run_id")
	Eventually(t, 10*time.Second, "first zone on", func() bool {
		return e.run(t, runID).ObjArr(t, "steps")[0].Str(t, "start_feedback") == "confirmed"
	})
	sim.Publish(t, "stat/"+device+"/POWER1", "OFF", false)
	e.waitLoxone(t, sim, output, "1") // after the pause of 5 seconds
	first := e.run(t, runID).Equal(t, "state", "running").Equal(t, "current_zone_id", b).ObjArr(t, "steps")[0]
	first.Equal(t, "state", "failed").Equal(t, "device_confirmed", false)
	if msg := first.Str(t, "error"); !strings.HasPrefix(msg, "Vom Gerät nach 0:") || !strings.HasSuffix(msg, " von 5:00 Minuten abgeschaltet") {
		t.Errorf("error %q", msg)
	}
	e.valveState(t, a, "off")
	e.zone(t, a).Equal(t, "is_active", 0)
}
