// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/notify"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

type notifyEnv struct {
	t      *testing.T
	o      *notifications
	events appconfig.Notifications
	got    chan map[string]string
}

func newNotifyEnv(t *testing.T) *notifyEnv {
	t.Helper()
	e := &notifyEnv{t: t, got: make(chan map[string]string, 10),
		events: appconfig.Notifications{ValveFailure: true, WeatherOutage: true, RunInterrupted: true, DailyCheck: true}}
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		e.got <- m
	}))
	t.Cleanup(srv.Close)
	n := notify.New(notify.Options{URL: srv.URL})
	t.Cleanup(func() { n.Close(context.Background()) })
	vienna, _ := time.LoadLocation("Europe/Vienna")
	e.o = &notifications{n: n, events: func() appconfig.Notifications { return e.events }, db: testDB(t), loc: vienna,
		now: func() time.Time { return time.Date(2026, 7, 1, 8, 30, 0, 0, time.UTC) }, log: discard()}
	return e
}

func (e *notifyEnv) want(typ, title string, body ...string) {
	e.t.Helper()
	select {
	case m := <-e.got:
		if m["type"] != typ || m["title"] != title {
			e.t.Errorf("message %q %q, want %q %q", m["type"], m["title"], typ, title)
		}
		for _, b := range body {
			if !strings.Contains(m["body"], b) {
				e.t.Errorf("no %q in %q", b, m["body"])
			}
		}
	case <-time.After(5 * time.Second):
		e.t.Fatalf("no message %q", title)
	}
}

func (e *notifyEnv) none() {
	e.t.Helper()
	select {
	case m := <-e.got:
		e.t.Fatalf("unexpected message %v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestNotifyValve(t *testing.T) {
	e := newNotifyEnv(t)
	at := time.Date(2026, 7, 1, 4, 0, 0, 0, time.UTC)
	f := control.Failure{ZoneID: 1, ZoneName: "Rasen", Phase: control.PhaseStop, At: at,
		Trigger: control.Trigger{Type: "schedule"}, Err: control.ErrUnconfirmedOff}
	e.o.valve(f)
	e.want("failure", "Ventilfehler: Rasen", "Abschalten vom Gerät nicht bestätigt", "möglicherweise noch offen",
		"Auslöser: Zeitplan", "Zeit: 01.07.2026 06:00")
	e.o.valve(f) // the same again is throttled
	e.none()
	f.Phase, f.BlockingZoneID, f.BlockingZoneName = control.PhaseInterlock, 2, "Hecke"
	e.o.valve(f)
	e.want("failure", "Ventilfehler: Rasen nicht gestartet", "„Hecke“ ist möglicherweise noch offen")
	f.Phase, f.Err = control.PhaseDeviceOff, &control.EarlyOffError{Ran: 15 * time.Minute, Planned: 20 * time.Minute}
	e.o.valve(f)
	e.want("warning", "Rasen: vorzeitig vom Gerät abgeschaltet", "nach 15:00 von 20:00 Minuten abgeschaltet", "weniger Wasser")
	e.events.ValveFailure = false
	f.ZoneID = 3
	e.o.valve(f)
	e.none()
}

func TestNotifyInterrupted(t *testing.T) {
	e := newNotifyEnv(t)
	m, out := store.MethodLoxone, "VI_1"
	z, err := e.o.db.CreateZone(context.Background(), store.NewZone{Name: "Beet", Control: store.ZoneControl{Method: &m, LoxoneOutput: &out}})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := e.o.db.CreateSequence(context.Background(), "Morgens", []store.SequenceStep{{ZoneID: z, Duration: 5}})
	if err != nil {
		t.Fatal(err)
	}
	st := control.RunStatus{Kind: control.KindSchedule, SequenceID: seq, StartedAt: time.Date(2026, 7, 1, 4, 0, 0, 0, time.UTC),
		Steps: []control.StepStatus{{ZoneID: 9999, State: control.StepDone}, {ZoneID: z, State: control.StepInterrupted}}}
	e.o.interrupted(st)
	e.want("warning", "Bewässerung durch Neustart unterbrochen", "Lauf: Zeitplan (Sequenz Morgens)", "Begonnen: 01.07.2026 06:00",
		"vollständig bewässert: Beet")
	e.events.RunInterrupted = false
	e.o.interrupted(st)
	e.none()
}

func TestNotifyDailyCheck(t *testing.T) {
	e := newNotifyEnv(t)
	raw, _ := json.Marshal(irrigation.DailyCheckResult{
		ZonesWatered: []irrigation.DailyCheckZone{{Name: "Rasen", Duration: 12}},
		ZonesSkipped: []irrigation.DailyCheckZone{{Name: "Beet", Reason: "HTTP 500", Error: "HTTP 500"}}})
	e.o.DailyCheckResult(context.Background(), raw, "", 1, 1, "1 Zonen bewässert, 1 übersprungen, 1 Fehler")
	e.want("warning", "Daily-Check: 1 Zone bewässert, mit Fehlern", "1 Fehler\n- Rasen: 12 min\n- Beet: nicht bewässert, HTTP 500")
	e.events.DailyCheck = false
	e.o.DailyCheckResult(context.Background(), raw, "", 1, 1, "x")
	e.none()
}

func TestNotifyDailyCheckNotWatered(t *testing.T) {
	e := newNotifyEnv(t)
	num := func(v float64) *float64 { return &v }
	stale := "2026-07-01T06:00:00.000Z"
	skipped := []irrigation.DailyCheckZone{{Name: "Rasen", Reason: weather.SkipReason}, {Name: "Beet", Reason: weather.SkipReason},
		{Name: "Hecke", Reason: "Feuchtigkeit 60% über Schwellwert 40%"}}
	zones := "\n- Rasen, Beet: nicht bewässert\n- Hecke: nicht bewässert, Feuchtigkeit 60% über Schwellwert 40%"
	for _, tc := range []struct {
		res              irrigation.DailyCheckResult
		typ, title, body string
	}{
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonRain, RainForecastMm: num(8.4000001), RainThresholdMm: num(5), ForecastDays: num(2)}},
			"info", "nicht bewässert, Regen erwartet", "Erwarteter Regen in den nächsten 2 Tagen: 8,4 mm. Ab 5 mm wird nicht bewässert." + zones},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonRain, RainForecastMm: num(5), RainThresholdMm: num(5), ForecastDays: num(1)}},
			"info", "nicht bewässert, Regen erwartet", "in den nächsten 24 Stunden: 5 mm"},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonTemperature, TemperatureCelsius: num(-1.5), MinimumTemperatureCelsius: num(5)}},
			"info", "nicht bewässert, zu kalt", "Aktuelle Temperatur: -1,5 °C. Unter 5 °C wird nicht bewässert."},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonStaleData, StaleAfter: &stale, OutageGraceMinutes: 120}},
			"warning", "nicht bewässert, Wetterdaten fehlen", "Letztes erfolgreiches Wetter-Update: 01.07.2026 06:00."},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonNoData}},
			"warning", "nicht bewässert, Wetterdaten fehlen", "Es gibt keine aktuellen Wetterdaten.\n- Rasen"},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonInvalidData}},
			"warning", "nicht bewässert, Wetterdaten ungültig", "keine brauchbaren Werte"},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonInvalidSettings}},
			"warning", "nicht bewässert, Wetterregeln ungültig", "Bitte prüfen"},
		{irrigation.DailyCheckResult{Weather: &weather.StatusRestriction{Reason: weather.ReasonSetupIncomplete}},
			"warning", "nicht bewässert, Einrichtung unvollständig", "nicht abgeschlossen"},
		{irrigation.DailyCheckResult{WinterMode: true, Reason: "Wintersperre aktiv"},
			"info", "nicht bewässert, Wintersperre", "Wintersperre aktiv"},
		{irrigation.DailyCheckResult{PausedUntil: "2026-07-03T06:00:00+02:00", Reason: "Pause aktiv"},
			"info", "nicht bewässert, Pause", "Die Automatik pausiert bis 03.07.2026 06:00."},
		{irrigation.DailyCheckResult{Reason: "Fehler: database is locked"},
			"warning", "fehlgeschlagen", "Fehler: database is locked"},
		{irrigation.DailyCheckResult{Reason: "0 Zonen bewässert, 3 übersprungen"},
			"info", "nicht bewässert", "0 Zonen bewässert, 3 übersprungen"},
	} {
		if tc.res.Weather != nil {
			tc.res.Reason, tc.res.ZonesSkipped = weather.SkipReason, skipped
		}
		raw, _ := json.Marshal(tc.res)
		e.o.DailyCheckResult(context.Background(), raw, "", 0, len(tc.res.ZonesSkipped), tc.res.Reason)
		e.want(tc.typ, "Daily-Check: "+tc.title, tc.body)
	}
}

func TestNotifyWeather(t *testing.T) {
	e := newNotifyEnv(t)
	ctx := context.Background()
	last := "2026-07-01T04:00:00.000Z"
	outage := weather.Status{Status: "suspended", LastSuccessfulUpdate: &last}
	healthy := weather.Status{Status: "healthy", WeatherServiceAvailable: true}
	const recovered = "Wetterdaten wieder verfügbar"

	e.o.checkWeather(ctx, healthy)
	e.o.checkWeather(ctx, weather.Status{Status: "degraded", WeatherServiceAvailable: true})
	e.none()
	e.o.checkWeather(ctx, outage)
	e.o.checkWeather(ctx, outage)
	e.want("warning", "Automatische Bewässerung ausgesetzt", "Wetter-Update: 01.07.2026 06:00")
	e.none()
	// A cleared cache is no recovery.
	e.o.checkWeather(ctx, weather.Status{Status: "unavailable"})
	e.none()
	e.o.checkWeather(ctx, healthy)
	e.o.checkWeather(ctx, healthy)
	e.want("success", recovered, "01.07.2026 10:30")
	e.none()

	// Under the winter lock an outage does not matter; it is reported once
	// the lock is lifted.
	if err := e.o.db.SetWinterMode(ctx, true, e.o.now()); err != nil {
		t.Fatal(err)
	}
	e.o.checkWeather(ctx, outage)
	e.none()
	if err := e.o.db.SetWinterMode(ctx, false, e.o.now()); err != nil {
		t.Fatal(err)
	}
	e.o.checkWeather(ctx, weather.Status{Status: "suspended"})
	e.want("warning", "Automatische Bewässerung ausgesetzt", "keines")
	e.o.checkWeather(ctx, healthy)
	e.want("success", recovered, "")

	// The same during a pause (#117).
	now := e.o.now()
	if err := e.o.db.SetPause(ctx, store.Pause{Start: now.Add(-time.Hour), End: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	e.o.checkWeather(ctx, outage)
	e.none()
	if err := e.o.db.ClearPause(ctx); err != nil {
		t.Fatal(err)
	}
	e.o.checkWeather(ctx, outage)
	e.want("warning", "Automatische Bewässerung ausgesetzt", "")
}

func TestNotifyOff(t *testing.T) {
	o := &notifications{} // no Apprise address
	o.valve(control.Failure{})
	o.interrupted(control.RunStatus{})
	o.DailyCheckResult(context.Background(), nil, "", 0, 0, "")
	o.watchWeather(context.Background(), nil, nil)
}
