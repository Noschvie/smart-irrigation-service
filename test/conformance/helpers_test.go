// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Control methods of a zone.
const (
	MethodLoxone  = "loxone"
	MethodTasmota = "tasmota"
)

// zoneSpec describes a test zone and its control target.
type zoneSpec struct {
	Method       string
	LoxoneOutput string
	TasmotaTopic string
	TasmotaRelay int
}

var seq atomic.Int64

// unique returns a name that is unique within the run, e.g. "ct-3-loxone".
func unique(prefix string) string {
	return fmt.Sprintf("ct-%d-%s", seq.Add(1), prefix)
}

// newZone creates a zone with the given control target and removes it at
// the end of the test. The target is sent on creation, which the Go backend
// requires (BE-03, E-05), and set again with PUT /zones/{id}/control,
// because the Node backend ignores control fields on creation.
func (e *Env) newZone(t *testing.T, spec zoneSpec) int64 {
	t.Helper()
	name := unique("zone")
	ctl := spec.control()
	body := map[string]any{"name": name, "position": 900}
	for k, v := range ctl {
		body[k] = v
	}
	r := e.Call(t, "POST /zones", body).Expect(t, 200)
	id := r.Object(t).Int(t, "id")
	t.Cleanup(func() {
		e.Call(t, "POST /zones/{id}/stop", nil, id)
		e.Call(t, "DELETE /zones/{id}", nil, id)
	})
	e.Call(t, "PUT /zones/{id}/control", ctl, id).Expect(t, 200)
	return id
}

// control returns the control fields of the zone.
func (spec zoneSpec) control() map[string]any {
	ctl := map[string]any{"control_method": spec.Method}
	switch spec.Method {
	case MethodLoxone:
		ctl["loxone_output"] = spec.LoxoneOutput
	case MethodTasmota:
		ctl["tasmota_topic"] = spec.TasmotaTopic
		relay := spec.TasmotaRelay
		if relay == 0 {
			relay = 1
		}
		ctl["tasmota_relay"] = relay
	}
	return ctl
}

// loxoneZone creates a Loxone zone with a unique output.
func (e *Env) loxoneZone(t *testing.T) (id int64, output string) {
	t.Helper()
	output = "VI_" + strings.ReplaceAll(unique("out"), "-", "_")
	return e.newZone(t, zoneSpec{Method: MethodLoxone, LoxoneOutput: output}), output
}

// zone reads one zone.
func (e *Env) zone(t *testing.T, id int64) Obj {
	t.Helper()
	return e.Call(t, "GET /zones/{id}", nil, id).Expect(t, 200).Object(t)
}

// stopAllAtEnd stops every zone and sequence when the test ends, so a
// failing test leaves no valve of the simulator open for the next one.
func (e *Env) stopAllAtEnd(t *testing.T) {
	t.Cleanup(func() { e.Call(t, "POST /operations/stop-all", nil) })
}

// winterMode sets the winter lock and restores "off" at the end of the test.
func (e *Env) winterMode(t *testing.T, on bool) {
	t.Helper()
	e.Call(t, "POST /settings/winter-mode", map[string]bool{"enabled": on}).Expect(t, 200)
	if on {
		t.Cleanup(func() { e.Call(t, "POST /settings/winter-mode", map[string]bool{"enabled": false}) })
	}
}

// loxoneValues returns the values sent to output, in order.
func loxoneValues(calls []LoxoneCall, output string) []string {
	var out []string
	for _, c := range calls {
		if c.Output == output {
			out = append(out, c.Value)
		}
	}
	return out
}

// waitLoxone waits until output received want as its last value.
func (e *Env) waitLoxone(t *testing.T, sim *Sim, output, want string) {
	t.Helper()
	Eventually(t, 5*time.Second, fmt.Sprintf("Loxone output %s = %s", output, want), func() bool {
		v := loxoneValues(sim.LoxoneCalls(t), output)
		return len(v) > 0 && v[len(v)-1] == want
	})
}

// fullSeason sets the seasonal factor of the current month to 1.0, so that
// sequences and schedules run with their base durations, and restores the
// previous factor at the end of the test.
func (e *Env) fullSeason(t *testing.T) {
	t.Helper()
	e.season(t, 1)
}

// season sets the factor of the current month for the test.
func (e *Env) season(t *testing.T, factor float64) {
	t.Helper()
	cur := e.Call(t, "GET /seasonal-factors/current", nil).Expect(t, 200).Object(t)
	month := cur.Int(t, "month")
	prev := cur.Float(t, "factor")
	e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": factor}, month).Expect(t, 200)
	t.Cleanup(func() {
		e.Call(t, "PUT /seasonal-factors/{month}", map[string]any{"factor": prev}, month)
	})
}
