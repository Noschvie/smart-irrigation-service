// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package irrigation

import (
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

func TestScaleAdjust(t *testing.T) {
	limits := map[int64]int64{1: 15}
	for _, tc := range []struct {
		source     string
		factor     float64
		zone, base int64
		minutes    int64
		skip       string
	}{
		{SourceWeather, 1.5, 1, 8, 12, ""},
		{SourceWeather, 1.5, 1, 12, 15, ""}, // PulseTime of the device
		{SourceWeather, 1.5, 2, 12, 18, ""}, // no Tasmota zone
		{SourceWeather, 1.5, 1, 20, 20, ""}, // planned longer already
		{SourceWeather, 0.5, 1, 20, 10, ""},
		{SourceWeather, 0, 1, 20, 0, "Wetterfaktor zu niedrig (0%)"},
		{SourceWeather, 0.5, 1, 2, 0, "Dauer zu kurz (1 Min < 2 Min)"},
		{SourceSeason, 0.05, 1, 20, 0, "Saisonaler Faktor zu niedrig (5%)"},
	} {
		s := Scale{Factor: control.Factor{Value: tc.factor, Source: tc.source}, Limits: limits}
		if a := s.adjust(tc.zone, tc.base); a.Minutes != tc.minutes || a.Skip != tc.skip {
			t.Errorf("%+v: %d %q", tc, a.Minutes, a.Skip)
		}
	}
}

// The clock stands in June: seasonal factor 0.9.
func TestWeatherFactor(t *testing.T) {
	e := newAenv(t)
	loxone := e.zone("a", 12)
	m, topic := store.MethodTasmota, "tasmota_b"
	tasmota, err := e.db.CreateZone(e.ctx, store.NewZone{Name: "b", Control: store.ZoneControl{Method: &m, TasmotaTopic: &topic}})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := e.db.CreateSequence(e.ctx, "S", []store.SequenceStep{{ZoneID: loxone, Duration: 12}, {ZoneID: tasmota, Duration: 12}})
	if err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{}
	e.s.Runner = r
	settings := appconfig.Evapotranspiration{Enabled: true, Days: 3, ReferenceMm: 5, MaxPercent: 150}
	balance := weather.Balance{Available: true, Factor: 1.5}
	e.s.WeatherFactor = func() (appconfig.Evapotranspiration, weather.Balance) { return settings, balance }
	e.s.PulseTime = func() time.Duration { return 15 * time.Minute }

	check := func(name string, factor control.Factor, minutes ...int64) {
		t.Helper()
		run, err := e.s.StartSequence(e.ctx, seq, control.Trigger{Type: "sequence"})
		if err != nil {
			t.Fatal(err)
		}
		spec := r.specs[len(r.specs)-1]
		if run.Factor != factor.Value || spec.Factor == nil || *spec.Factor != factor {
			t.Errorf("%s: factor %v, run %+v, want %+v", name, run.Factor, spec.Factor, factor)
		}
		for i, want := range minutes {
			if got := spec.Steps[i].Duration; got != time.Duration(want)*time.Minute {
				t.Errorf("%s: step %d %v, want %d minutes", name, i, got, want)
			}
		}
	}
	check("hot", control.Factor{Value: 1.5, Source: SourceWeather}, 18, 14)
	balance.Factor = 0
	check("after rain", control.Factor{Source: SourceWeather}, 0, 0)
	balance = weather.Balance{Reason: weather.BalanceProvider}
	check("not available", control.Factor{Value: 0.9, Source: SourceSeason, Fallback: "provider"}, 11, 11)
	settings.Enabled = false
	check("switched off", control.Factor{Value: 0.9, Source: SourceSeason}, 11, 11)

	settings.Enabled, balance = true, weather.Balance{Available: true, Factor: 1.5}
	if err := e.db.SetSeasonalFactor(e.ctx, 6, 0); err != nil {
		t.Fatal(err)
	}
	check("month locked", control.Factor{Source: SourceSeason}, 0, 0)
}

// The moisture measurement already contains the weather, so the moisture
// automation keeps the seasonal factor; the daily check uses the weather.
func TestWeatherFactorAutomations(t *testing.T) {
	e := newAenv(t)
	a := e.zone("a", 10)
	auto := true
	if err := e.db.UpdateZoneSettings(e.ctx, a, store.ZoneSettings{AutoWaterEnabled: &auto}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.db.SetZoneMoisture(e.ctx, a, 20, now); err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{}
	e.s.Runner = r
	e.s.WeatherFactor = func() (appconfig.Evapotranspiration, weather.Balance) {
		return appconfig.Evapotranspiration{Enabled: true, Days: 3}, weather.Balance{Available: true, Factor: 0.5}
	}
	if _, _, err := e.s.MoistureRun(e.ctx); err != nil {
		t.Fatal(err)
	}
	e.s.DailyCheck(e.ctx)
	if len(r.specs) != 2 {
		t.Fatalf("%d runs", len(r.specs))
	}
	if f := r.specs[0].Factor; f == nil || f.Source != SourceSeason || f.Value != 0.9 {
		t.Errorf("moisture automation: %+v", f)
	}
	if f := r.specs[1].Factor; f == nil || f.Source != SourceWeather || r.specs[1].Steps[0].Duration != 5*time.Minute {
		t.Errorf("daily check: %+v %+v", f, r.specs[1].Steps)
	}
}
