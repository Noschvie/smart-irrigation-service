// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package weather

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

var et = appconfig.Evapotranspiration{Enabled: true, Days: 3, ReferenceMm: 5, MaxPercent: 150}

// series covers seven past days and two days ahead of now with the same
// evapotranspiration every hour and no rain.
func series(now time.Time, perDay float64) *waterSeries {
	w := &waterSeries{start: now.Truncate(time.Hour).Add(-7 * 24 * time.Hour)}
	for range 9 * 24 {
		e, r := perDay/24, 0.0
		w.et0, w.rain = append(w.et0, &e), append(w.rain, &r)
	}
	return w
}

// hoursAgo is the index of the value of the hour that ends ago before the last full hour.
func (w *waterSeries) hoursAgo(ago int) int { return 7*24 - ago }

func TestBalance(t *testing.T) {
	now := testNow.Add(20 * time.Minute)
	for _, tc := range []struct {
		name   string
		perDay float64
		rain   map[int]float64 // by hours ago
		change func(*appconfig.Evapotranspiration)
		factor float64
	}{
		{name: "reference weather", perDay: 5, factor: 1},
		{name: "hot", perDay: 6, factor: 1.2},
		{name: "limited to the maximum", perDay: 9, factor: 1.5},
		{name: "rain today", perDay: 5, rain: map[int]float64{0: 7.5}, factor: 0.5},
		{name: "rain at the edge counts", perDay: 5, rain: map[int]float64{71: 7.5}, factor: 0.5},
		{name: "older rain does not count", perDay: 5, rain: map[int]float64{72: 7.5}, factor: 1},
		{name: "forecast rain does not count", perDay: 5, rain: map[int]float64{-1: 7.5}, factor: 1},
		{name: "heavy rain counts over the period", perDay: 5, rain: map[int]float64{60: 16}, factor: 0},
		{name: "one day", perDay: 5, rain: map[int]float64{30: 16}, factor: 1,
			change: func(c *appconfig.Evapotranspiration) { c.Days = 1 }},
		{name: "seven days", perDay: 5, rain: map[int]float64{167: 7}, factor: 0.8,
			change: func(c *appconfig.Evapotranspiration) { c.Days = 7 }},
	} {
		w, c := series(now, tc.perDay), et
		for ago, mm := range tc.rain {
			w.rain[w.hoursAgo(ago)] = &mm
		}
		if tc.change != nil {
			tc.change(&c)
		}
		b := w.balance(now, c)
		if !b.Available || math.Abs(b.Factor-tc.factor) > 1e-9 {
			t.Errorf("%s: %+v, want %v", tc.name, b, tc.factor)
		}
		if hours := time.Duration(c.Days) * 24 * time.Hour; !b.To.Equal(testNow) || b.To.Sub(b.From) != hours {
			t.Errorf("%s: period %v to %v", tc.name, b.From, b.To)
		}
	}
	for _, missing := range []func(*waterSeries){
		func(w *waterSeries) { w.et0[w.hoursAgo(5)] = nil },
		func(w *waterSeries) { w.rain[w.hoursAgo(71)] = nil },
		func(w *waterSeries) { w.et0 = w.et0[:w.hoursAgo(3)] },
		func(w *waterSeries) { w.start = now.Add(-70 * time.Hour) },
		func(w *waterSeries) { w.start = now.Add(time.Hour) },
	} {
		w := series(now, 5)
		missing(w)
		if b := w.balance(now, et); b.Available || b.Reason != BalanceIncomplete {
			t.Errorf("missing values: %+v", b)
		}
	}
}

// waterAnswer is a complete answer at testNow with 0.25 mm
// evapotranspiration per hour and 1 mm of rain in the hour before testNow.
func waterAnswer(t *testing.T, loc *time.Location) []byte {
	t.Helper()
	start := time.Date(2026, 6, 3, 0, 0, 0, 0, loc)
	hourly := map[string][]any{}
	for i := range 12 * 24 {
		at, rain := start.Add(time.Duration(i)*time.Hour), 0.0
		if at.Equal(testNow) {
			rain = 1
		}
		if at.Before(time.Date(2026, 6, 10, 0, 0, 0, 0, loc)) && !at.Before(time.Date(2026, 6, 9, 0, 0, 0, 0, loc)) {
			rain = 0.5
		}
		for k, v := range map[string]any{"time": at.Format("2006-01-02T15:04"), "precipitation": rain,
			"precipitation_probability": 0, "et0_fao_evapotranspiration": 0.25} {
			hourly[k] = append(hourly[k], v)
		}
	}
	b, err := json.Marshal(map[string]any{"timezone": "Europe/Vienna", "current": map[string]any{"temperature_2m": 20}, "hourly": hourly})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestServiceBalance(t *testing.T) {
	s, fp, now, _ := newTestService(t, config(OpenMeteo))
	if b := s.Balance(et); b.Available || b.Reason != BalanceNoData {
		t.Errorf("before the first update: %+v", b)
	}
	fp.files = map[string][]byte{"open-meteo.json": waterAnswer(t, s.Location)}
	d := s.Fetch(context.Background())
	// 72 x 0.25 mm - 1 mm today - 12 mm yesterday, of 15 mm.
	b := s.Balance(et)
	if !b.Available || b.ET0Mm != 18 || b.RainMm != 13 || math.Abs(b.Factor-0.33) > 1e-9 || !b.To.Equal(testNow) {
		t.Errorf("balance %+v", b)
	}
	if d.History.RainLast24h != 12 || d.History.RainLast48h != 12 {
		t.Errorf("history %+v", d.History)
	}
	*now = testNow.Add(time.Hour) // the cached forecast serves the next hours
	if b := s.Balance(et); !b.Available || !b.To.Equal(testNow.Add(time.Hour)) {
		t.Errorf("one hour later: %+v", b)
	}
	*now = testNow.Add(OutageGrace)
	if b := s.Balance(et); b.Available || b.Reason != BalanceStaleData {
		t.Errorf("stale: %+v", b)
	}

	s, _, _, _ = newTestService(t, config(OpenWeatherMap))
	s.Fetch(context.Background())
	if b := s.Balance(et); b.Available || b.Reason != BalanceProvider {
		t.Errorf("OpenWeatherMap: %+v", b)
	}
}

func TestReferenceEvapotranspiration(t *testing.T) {
	var query map[string][]string
	days, status := 2000, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		start, _ := time.Parse("2006-01-02", r.URL.Query().Get("start_date"))
		times, values := []string{}, []any{}
		for i := range days {
			at := start.AddDate(0, 0, i)
			v := any(1.0) // outside the summer
			switch at.Month() {
			case time.June, time.August:
				v = 4.0
			case time.July:
				v = 6.0
			}
			if at.Month() == time.July && at.Day() == 1 {
				v = nil
			}
			times, values = append(times, at.Format("2006-01-02")), append(values, v)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"daily": map[string]any{"time": times, "et0_fao_evapotranspiration": values}})
	}))
	defer srv.Close()
	s := NewService(nil)
	s.OpenMeteoArchiveURL = srv.URL
	for now, want := range map[string][2]int{"2026-09-08": {2022, 2026}, "2026-09-05": {2021, 2025}, "2027-01-03": {2022, 2026}} {
		s.Now = func() time.Time { v, _ := time.Parse("2006-01-02", now); return v }
		ref, err := s.ReferenceEvapotranspiration(context.Background(), 48.2, 16.4)
		if err != nil || ref.Mm != 4.7 || ref.FromYear != want[0] || ref.ToYear != want[1] {
			t.Errorf("%s: %+v, %v", now, ref, err)
		}
	}
	if query["latitude"][0] != "48.2" || query["daily"][0] != "et0_fao_evapotranspiration" {
		t.Errorf("query %v", query)
	}
	if _, err := s.ReferenceEvapotranspiration(context.Background(), 91, 0); !errors.Is(err, ErrCoordinates) {
		t.Errorf("coordinates: %v", err)
	}
	days = 100
	if _, err := s.ReferenceEvapotranspiration(context.Background(), 48.2, 16.4); err == nil {
		t.Error("too few values accepted")
	}
	status = http.StatusBadRequest
	if _, err := s.ReferenceEvapotranspiration(context.Background(), 48.2, 16.4); err == nil {
		t.Error("failed request accepted")
	}
}
