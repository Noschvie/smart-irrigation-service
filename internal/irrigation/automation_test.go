// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package irrigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

type fakeWeather struct {
	skip   bool
	checks int
	// onCheck runs during the weather check (preparation of a run).
	onCheck func()
}

func (f *fakeWeather) Check(context.Context) (bool, string) {
	f.checks++
	if f.onCheck != nil {
		f.onCheck()
	}
	if f.skip {
		return true, "Regenprognose 3 mm >= Schwelle 2 mm"
	}
	return false, ""
}

func (f *fakeWeather) Status() weather.Status {
	return weather.Status{Restriction: weather.StatusRestriction{Reason: weather.ReasonRain, RainForecastMm: ptr(3.0), RainThresholdMm: ptr(2.0)}}
}

func (f *fakeWeather) Fetch(context.Context) *weather.Data {
	return &weather.Data{Forecast: weather.Forecast{RainProbability: 35}}
}

type published struct {
	mu      sync.Mutex
	results []DailyCheckResult
}

func (p *published) DailyCheckResult(_ context.Context, b []byte, ts string, watered, skipped int, reason string) {
	var r DailyCheckResult
	if err := json.Unmarshal(b, &r); err != nil {
		panic(err)
	}
	if r.Timestamp != ts || len(r.ZonesWatered) != watered || len(r.ZonesSkipped) != skipped || r.Reason != reason {
		panic(fmt.Sprintf("details do not match the result: %s", b))
	}
	p.mu.Lock()
	p.results = append(p.results, r)
	p.mu.Unlock()
}

type aenv struct {
	t   *testing.T
	ctx context.Context
	db  *store.Store
	clk *clock.Fake
	act *actuatortest.Fake
	ctl *control.Controller
	w   *fakeWeather
	pub *published
	s   *Service
}

// newAenv: the twelve default zones of a new database report 100 %
// moisture, so the daily check skips them; June has factor 0.9 unless
// changed.
func newAenv(t *testing.T) *aenv {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "irrigation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	vienna, _ := time.LoadLocation("Europe/Vienna")
	e := &aenv{t: t, ctx: ctx, db: db, clk: clock.NewFake(now), act: actuatortest.New(), w: &fakeWeather{}, pub: &published{}}
	e.ctl = control.New(control.Options{Store: db, Actuators: e.act, Clock: e.clk})
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = e.ctl.Close(cctx)
	})
	e.s = &Service{Store: db, Runner: e.ctl, Location: vienna, Now: e.clk.Now, Weather: e.w, Results: e.pub}
	for id := int64(1); id <= 12; id++ {
		if _, _, err := db.SetZoneMoisture(ctx, id, 100, now); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *aenv) zone(name string, defaultMinutes int64) int64 {
	e.t.Helper()
	m, out := store.MethodLoxone, "VI_"+name
	id, err := e.db.CreateZone(e.ctx, store.NewZone{Name: name, Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.db.UpdateZoneSettings(e.ctx, id, store.ZoneSettings{DefaultDuration: &defaultMinutes}); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *aenv) factor(f float64) {
	e.t.Helper()
	if err := e.db.SetSeasonalFactor(e.ctx, int(now.Month()), f); err != nil {
		e.t.Fatal(err)
	}
}

// runDailyCheck runs the daily check and advances the clock until it ends.
func (e *aenv) runDailyCheck() DailyCheckResult {
	e.t.Helper()
	done := make(chan DailyCheckResult, 1)
	go func() { done <- e.s.DailyCheck(e.ctx) }()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case r := <-done:
			return r
		case <-deadline:
			e.t.Fatal("daily check did not finish")
		default:
			if e.clk.Pending() > 0 {
				e.clk.Advance(time.Minute)
			} else {
				time.Sleep(time.Millisecond)
			}
		}
	}
}

func TestDailyCheckRunZones(t *testing.T) {
	e := newAenv(t)
	dry := e.zone("dry", 10)    // valid 20 % <= 30 %: default duration
	wet := e.zone("wet", 10)    // valid 50 % > 30 %: skipped
	nodata := e.zone("none", 4) // no measurement: default duration with hint (E-06)
	for id, m := range map[int64]int64{dry: 20, wet: 50} {
		if _, _, err := e.db.SetZoneMoisture(e.ctx, id, m, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	r := e.runDailyCheck()
	if r.Mode != ModeZones || r.RainProbability != 35 || r.WinterMode || r.RunID == "" {
		t.Errorf("result %+v", r)
	}
	// June 0.9: 10 -> 9 minutes, 4 -> 4 (3.6 rounds up).
	if len(r.ZonesWatered) != 2 || r.ZonesWatered[0] != (DailyCheckZone{ID: dry, Name: "dry", Duration: 9}) ||
		r.ZonesWatered[1].ID != nodata || r.ZonesWatered[1].Duration != 4 || !strings.Contains(r.ZonesWatered[1].Hint, "missing") {
		t.Errorf("watered %+v", r.ZonesWatered)
	}
	skippedWet := false
	for _, z := range r.ZonesSkipped {
		skippedWet = skippedWet || (z.ID == wet && strings.Contains(z.Reason, "50% über Schwellwert 30%"))
	}
	if !skippedWet || len(r.ZonesSkipped) != 13 {
		t.Errorf("skipped %+v", r.ZonesSkipped)
	}
	if r.Reason != "2 Zonen bewässert, 13 übersprungen" || len(e.pub.results) != 1 {
		t.Errorf("reason %q, published %d", r.Reason, len(e.pub.results))
	}
	got := e.act.Calls()
	want := []string{fmt.Sprintf("%d:ON", dry), fmt.Sprintf("%d:OFF", dry), fmt.Sprintf("%d:ON", nodata), fmt.Sprintf("%d:OFF", nodata)}
	if len(got) != len(want) {
		t.Fatalf("commands %v, want %v", got, want)
	}
	for i := range want {
		if !strings.HasPrefix(got[i].String(), want[i]) {
			t.Errorf("commands %v, want %v", got, want)
		}
	}
	st, _ := e.ctl.Wait(e.ctx, r.RunID)
	if st.Kind != control.KindDailyCheck {
		t.Errorf("run kind %s", st.Kind)
	}
}

// TestDailyCheckSeasonZero is the acceptance test of BE-06: with factor 0
// and otherwise allowed conditions the daily check in single-zone mode
// starts no zone and records the reason.
func TestDailyCheckSeasonZero(t *testing.T) {
	e := newAenv(t)
	e.factor(0)
	a := e.zone("a", 10)
	r := e.runDailyCheck()
	if len(r.ZonesWatered) != 0 || r.RunID == "" || len(e.act.Calls()) != 0 {
		t.Fatalf("watered %+v, commands %v", r.ZonesWatered, e.act.Calls())
	}
	found := false
	for _, z := range r.ZonesSkipped {
		if z.ID == a {
			found = z.Reason == "Saisonaler Faktor zu niedrig (0%)"
		}
	}
	if !found {
		t.Errorf("skipped %+v", r.ZonesSkipped)
	}
	st, err := e.ctl.Wait(e.ctx, r.RunID)
	if err != nil || st.State != control.RunCompleted || len(st.Result) == 0 {
		t.Fatalf("daily check without watering not recorded: %+v, %v", st, err)
	}
	if e.w.checks != 0 {
		t.Error("weather checked although nothing is to be watered")
	}

	// Just above 0: below 10 % still nothing, 10 % waters 20 minutes as 2.
	e.factor(0.05)
	if r := e.runDailyCheck(); len(r.ZonesWatered) != 0 {
		t.Errorf("5 %%: %+v", r.ZonesWatered)
	}
	e.factor(0.1)
	if err := e.db.UpdateZoneSettings(e.ctx, a, store.ZoneSettings{DefaultDuration: ptr[int64](20)}); err != nil {
		t.Fatal(err)
	}
	if r := e.runDailyCheck(); len(r.ZonesWatered) != 1 || r.ZonesWatered[0].Duration != 2 {
		t.Errorf("10 %%: %+v", r.ZonesWatered)
	}
}

func TestDailyCheckRegisteredBeforeWeather(t *testing.T) {
	e := newAenv(t)
	e.zone("dry", 10)
	e.w.skip = true
	var accepted string
	e.w.onCheck = func() {
		runs := e.ctl.Runs()
		if len(runs) != 1 || runs[0].State != control.RunAccepted || runs[0].Kind != control.KindDailyCheck {
			t.Fatalf("not registered before weather: %+v", runs)
		}
		accepted = runs[0].ID
	}
	res := e.s.DailyCheck(e.ctx)
	if accepted == "" || res.RunID != accepted || len(e.act.Calls()) != 0 {
		t.Fatalf("daily check %+v, accepted %s", res, accepted)
	}
	st, err := e.ctl.Wait(e.ctx, accepted)
	var report DailyCheckResult
	if err != nil || json.Unmarshal(st.Result, &report) != nil || report.RunID != accepted ||
		report.Reason != weather.SkipReason || st.State != control.RunCompleted || len(report.ZonesSkipped) == 0 {
		t.Fatalf("weather-skipped report %+v, %v", st, err)
	}
}

func TestDailyCheckBlocked(t *testing.T) {
	e := newAenv(t)
	e.zone("a", 10)
	e.w.skip = true
	r := e.runDailyCheck()
	if r.Reason != weather.SkipReason || len(r.ZonesWatered) != 0 || len(e.act.Calls()) != 0 {
		t.Errorf("weather: %+v", r)
	}
	if w := r.Weather; w == nil || w.Reason != weather.ReasonRain || *w.RainForecastMm != 3 {
		t.Errorf("weather detail: %+v", w)
	}
	e.w.skip = false
	if err := e.db.SetWinterMode(e.ctx, true, now); err != nil {
		t.Fatal(err)
	}
	r = e.runDailyCheck()
	if r.Reason != "Wintersperre aktiv" || !r.WinterMode || r.Weather != nil || len(e.act.Calls()) != 0 {
		t.Errorf("winter: %+v", r)
	}
	if len(e.pub.results) != 2 {
		t.Errorf("published %d results", len(e.pub.results))
	}
}

func TestDailyCheckSequence(t *testing.T) {
	e := newAenv(t)
	a, b := e.zone("a", 10), e.zone("b", 10)
	set := func(id any) {
		t.Helper()
		if err := e.db.SetSettings(e.ctx, [][2]any{{"daily_check_mode", "sequence"}, {"daily_check_sequence_id", id}}); err != nil {
			t.Fatal(err)
		}
	}
	set(nil)
	if r := e.runDailyCheck(); r.Reason != "Keine Sequenz ausgewählt" || r.Mode != ModeSequence {
		t.Errorf("no sequence: %+v", r)
	}
	set("999")
	if r := e.runDailyCheck(); r.Reason != "Sequenz nicht gefunden" {
		t.Errorf("unknown sequence: %+v", r)
	}
	seq, err := e.db.CreateSequence(e.ctx, "Abend", []store.SequenceStep{{ZoneID: a, Duration: 5}, {ZoneID: b, Duration: 1}})
	if err != nil {
		t.Fatal(err)
	}
	set(fmt.Sprint(seq))
	r := e.runDailyCheck()
	// 5 x 0.9 -> 5 minutes (4.5 rounds up); 1 minute is skipped (< 2).
	if r.SequenceRun == nil || r.SequenceRun.Name != "Abend" || len(r.ZonesWatered) != 1 || r.ZonesWatered[0].Duration != 5 ||
		len(r.ZonesSkipped) != 1 || r.ZonesSkipped[0].ID != b || !strings.Contains(r.ZonesSkipped[0].Reason, "Dauer zu kurz") {
		t.Errorf("result %+v", r)
	}
	if r.Reason != `Sequenz "Abend" abgeschlossen: 1 Zonen ok, 0 Fehler` {
		t.Errorf("reason %q", r.Reason)
	}
}

func TestDailyCheckStopAll(t *testing.T) {
	e := newAenv(t)
	a, b := e.zone("a", 10), e.zone("b", 10)
	done := make(chan DailyCheckResult, 1)
	go func() { done <- e.s.DailyCheck(e.ctx) }()
	if _, err := e.act.WaitCalls(1, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ctl.StopAll(e.ctx, control.Trigger{Type: "manual", Source: "stop_all"}); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if len(r.ZonesWatered) != 1 || r.ZonesWatered[0].ID != a {
		t.Errorf("watered %+v", r.ZonesWatered)
	}
	for _, z := range r.ZonesSkipped {
		if z.ID == b && z.Reason != control.ErrAborted.Error() {
			t.Errorf("zone b: %+v", z)
		}
	}
	for _, c := range e.act.Calls() {
		if strings.HasPrefix(c.String(), fmt.Sprintf("%d:ON", b)) {
			t.Error("zone b started after stop-all")
		}
	}
}

func TestRunSchedule(t *testing.T) {
	e := newAenv(t)
	a := e.zone("a", 10)
	seq, err := e.db.CreateSequence(e.ctx, "S", []store.SequenceStep{{ZoneID: a, Duration: 3}})
	if err != nil {
		t.Fatal(err)
	}
	on, days, at := true, "[1]", "06:00"
	id, err := e.db.CreateSchedule(e.ctx, store.ScheduleFields{SequenceID: &seq, Days: &days, Time: &at, Enabled: &on})
	if err != nil {
		t.Fatal(err)
	}
	run, err := e.s.RunSchedule(e.ctx, id)
	if err != nil || run.RunID == "" {
		t.Fatal(run, err)
	}
	if _, err := e.act.WaitCalls(1, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	runs := e.ctl.Runs()
	if len(runs) != 1 || runs[0].Kind != control.KindSchedule || runs[0].SequenceID != seq {
		t.Errorf("runs %+v", runs)
	}
	e.w.skip = true
	if _, err := e.s.RunSchedule(e.ctx, id); err == nil || !strings.Contains(err.Error(), "Wetter") {
		t.Errorf("weather: %v", err)
	}
	e.w.skip = false
	if err := e.db.SetWinterMode(e.ctx, true, now); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.RunSchedule(e.ctx, id); !errors.Is(err, control.ErrWinterLock) {
		t.Errorf("winter: %v", err)
	}
	if _, err := e.s.RunSchedule(e.ctx, 999); err == nil {
		t.Error("unknown schedule started")
	}
}

func TestMoistureRun(t *testing.T) {
	e := newAenv(t)
	a, b := e.zone("a", 10), e.zone("b", 10)
	auto := true
	for _, id := range []int64{a, b} {
		if err := e.db.UpdateZoneSettings(e.ctx, id, store.ZoneSettings{AutoWaterEnabled: &auto}); err != nil {
			t.Fatal(err)
		}
	}
	// a: valid 20 % (10 + 2*8 = 26 min x 0.9 = 23); b: no measurement.
	if _, _, err := e.db.SetZoneMoisture(e.ctx, a, 20, now); err != nil {
		t.Fatal(err)
	}
	plan, id, err := e.s.MoistureRun(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 1 || plan.Steps[0].ZoneID != a || plan.Steps[0].Duration != 23*time.Minute {
		t.Errorf("steps %+v", plan.Steps)
	}
	if _, err := e.act.WaitCalls(1, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if st := e.ctl.Runs(); len(st) != 1 || st[0].ID != id || st[0].Kind != control.KindMoisture {
		t.Errorf("runs %+v", st)
	}
	if _, err := e.ctl.StopAll(e.ctx, control.Trigger{Type: "manual"}); err != nil {
		t.Fatal(err)
	}

	e.w.skip = true
	if _, _, err := e.s.MoistureRun(e.ctx); err == nil {
		t.Error("weather: started")
	}
	e.w.skip = false
	if _, _, err := e.db.SetZoneMoisture(e.ctx, a, 80, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.MoistureRun(e.ctx); !errors.Is(err, ErrNothingToWater) {
		t.Errorf("nothing to water: %v", err)
	}
}

// A stop-all during the preparation of an automation (here: during the
// weather check) prevents its run; later runs start normally (BE-01).
func TestStopAllDuringPreparation(t *testing.T) {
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
	on, days, at := true, "[1]", "06:00"
	sched, err := e.db.CreateSchedule(e.ctx, store.ScheduleFields{SequenceID: &seq, Days: &days, Time: &at, Enabled: &on})
	if err != nil {
		t.Fatal(err)
	}
	e.w.onCheck = func() {
		if _, err := e.ctl.StopAll(e.ctx, control.Trigger{Type: "manual", Source: "stop_all"}); err != nil {
			t.Error(err)
		}
	}

	// Daily check, single-zone mode: zone a (valid 20 %) would be watered.
	r := e.s.DailyCheck(e.ctx)
	if r.Reason != msgStoppedBeforeStart || len(r.ZonesWatered) != 0 || r.RunID == "" {
		t.Errorf("daily check %+v", r)
	}
	found := false
	for _, z := range r.ZonesSkipped {
		if z.ID == a {
			found = z.Reason == msgStoppedBeforeStart
		}
	}
	if !found {
		t.Errorf("zone a not skipped with stop reason: %+v", r.ZonesSkipped)
	}
	if st, err := e.ctl.Wait(e.ctx, r.RunID); err != nil || st.State != control.RunAborted {
		t.Fatalf("stopped daily check status %+v, %v", st, err)
	}
	if _, err := e.s.RunSchedule(e.ctx, sched); !errors.Is(err, control.ErrAborted) {
		t.Errorf("schedule: %v, want ErrAborted", err)
	}
	if _, _, err := e.s.MoistureRun(e.ctx); !errors.Is(err, control.ErrAborted) {
		t.Errorf("moisture automation: %v, want ErrAborted", err)
	}
	for _, c := range e.act.Calls() {
		if c.On {
			t.Fatalf("zone switched on after stop-all: %v", e.act.Calls())
		}
	}

	// Without a stop the next scheduled start runs.
	e.w.onCheck = nil
	run, err := e.s.RunSchedule(e.ctx, sched)
	if err != nil || run.RunID == "" {
		t.Fatalf("later schedule: %+v, %v", run, err)
	}
	if _, err := e.act.WaitCalls(1, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

// Failed valve commands appear in the daily check result (BE-02): a failed
// start in zonesSkipped, a failed switch-off in zonesWatered, both with
// error, and the reason counts them.
func TestDailyCheckZonesFailures(t *testing.T) {
	e := newAenv(t)
	a, b := e.zone("a", 10), e.zone("b", 10) // no measurement: watered (E-06)
	e.act.Fail(actuatortest.Key{Zone: a, On: true}, errors.New("Loxone: HTTP 500"))
	e.act.Fail(actuatortest.Key{Zone: b, On: false}, errors.New("Loxone: HTTP 500"))
	r := e.runDailyCheck()
	var skippedA *DailyCheckZone
	for i, z := range r.ZonesSkipped {
		if z.ID == a {
			skippedA = &r.ZonesSkipped[i]
		}
		if z.ID != a && z.Error != "" {
			t.Errorf("error for skipped zone %+v", z)
		}
	}
	if skippedA == nil || !strings.Contains(skippedA.Error, "HTTP 500") || skippedA.Reason != skippedA.Error {
		t.Errorf("zone a %+v, want skipped with error", skippedA)
	}
	if len(r.ZonesWatered) != 1 || r.ZonesWatered[0].ID != b || !strings.Contains(r.ZonesWatered[0].Error, "HTTP 500") {
		t.Errorf("watered %+v, want b with error", r.ZonesWatered)
	}
	if !strings.HasSuffix(r.Reason, ", 2 Fehler") || !strings.HasPrefix(r.Reason, "1 Zonen bewässert, ") {
		t.Errorf("reason %q", r.Reason)
	}
}

func TestDailyCheckSequenceFailures(t *testing.T) {
	e := newAenv(t)
	a, b := e.zone("a", 10), e.zone("b", 10)
	seq, err := e.db.CreateSequence(e.ctx, "Abend", []store.SequenceStep{{ZoneID: a, Duration: 5}, {ZoneID: b, Duration: 5}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetSettings(e.ctx, [][2]any{{"daily_check_mode", "sequence"}, {"daily_check_sequence_id", fmt.Sprint(seq)}}); err != nil {
		t.Fatal(err)
	}
	// A cannot be switched off: A counts as watered with error, and the
	// interlock keeps B from starting.
	e.act.Fail(actuatortest.Key{Zone: a, On: false}, errors.New("Loxone: HTTP 500"))
	r := e.runDailyCheck()
	if len(r.ZonesWatered) != 1 || r.ZonesWatered[0].ID != a || r.ZonesWatered[0].Error == "" {
		t.Errorf("watered %+v", r.ZonesWatered)
	}
	if len(r.ZonesSkipped) != 1 || r.ZonesSkipped[0].ID != b || !strings.Contains(r.ZonesSkipped[0].Error, "Interlock") {
		t.Errorf("skipped %+v", r.ZonesSkipped)
	}
	if r.Reason != `Sequenz "Abend" abgeschlossen: 0 Zonen ok, 2 Fehler` {
		t.Errorf("reason %q", r.Reason)
	}
}

// The result names how long the zone got water if the device closed the
// valve early (#114).
func TestStepMinutes(t *testing.T) {
	st := control.StepStatus{State: control.StepFailed, Feedback: "confirmed", Duration: 20 * time.Minute}
	if got := stepMinutes(st); got != 20 {
		t.Errorf("planned: %d", got)
	}
	st.Ran = 15*time.Minute + 2*time.Second
	if got := stepMinutes(st); got != 15 || !stepRan(st) {
		t.Errorf("closed early: %d minutes, ran %v", got, stepRan(st))
	}
}
