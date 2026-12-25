// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

func TestEvapotranspirationSettings(t *testing.T) {
	e := newEnv(t)
	const path = "/api/settings/config"
	get := func() any { return expect(t, e.do("GET", path, nil), 200).object(t)["evapotranspiration"] }
	if want := map[string]any{"enabled": false, "days": 3.0, "referenceMm": 5.0, "maxPercent": 150.0}; !reflect.DeepEqual(get(), any(want)) {
		t.Errorf("default %v", get())
	}
	valid := func() map[string]any {
		return map[string]any{"enabled": true, "days": 4.0, "referenceMm": 4.8, "maxPercent": 130.0}
	}
	expect(t, e.do("POST", path, map[string]any{"evapotranspiration": valid()}), 200)
	if !reflect.DeepEqual(get(), any(valid())) {
		t.Errorf("saved %v", get())
	}
	for key, values := range map[string][]any{
		"enabled": {nil, "true"}, "days": {nil, 0, 8, 1.5, "3"}, "referenceMm": {nil, 0.4, 15.1, "5"}, "maxPercent": {nil, 99, 201, 120.5},
	} {
		for _, v := range values {
			body := valid()
			body[key] = v
			expect(t, e.do("POST", path, map[string]any{"evapotranspiration": body}), 400)
		}
	}
	expect(t, e.do("POST", path, map[string]any{"evapotranspiration": true}), 400)
	if !reflect.DeepEqual(get(), any(valid())) {
		t.Errorf("changed by a refused request: %v", get())
	}
}

func TestIrrigationFactorRoute(t *testing.T) {
	e := newEnv(t)
	e.opts.Weather = newWeatherFake(t, e.opts.Config, e.opts.Location).svc
	settings := appconfig.Evapotranspiration{Days: 3, ReferenceMm: 5, MaxPercent: 150}
	to := time.Date(2026, 7, 31, 22, 0, 0, 0, time.UTC)
	balance := weather.Balance{Available: true, From: to.Add(-72 * time.Hour), To: to, ET0Mm: 14.996, RainMm: 2.5, Factor: 0.83307}
	e.opts.Irrigation = &irrigation.Service{Store: e.opts.Store, Location: e.opts.Location, Now: e.opts.Now,
		WeatherFactor: func() (appconfig.Evapotranspiration, weather.Balance) { return settings, balance }}
	e.h = NewHandler(e.opts)
	check := func(name string, want map[string]any) map[string]any {
		t.Helper()
		o := expect(t, e.do("GET", "/api/weather/irrigation-factor", nil), 200).object(t)
		for k, v := range want {
			if !reflect.DeepEqual(o[k], v) {
				t.Errorf("%s: %s = %v, want %v", name, k, o[k], v)
			}
		}
		return o["balance"].(map[string]any)
	}
	b := check("off", map[string]any{"enabled": false, "factor": 1.0, "percentage": 100.0, "source": "season", "fallback": nil, "seasonFactor": 1.0})
	want := map[string]any{"available": true, "reason": nil, "days": 3.0, "referenceMm": 5.0, "maxPercent": 150.0,
		"from": "2026-07-29T00:00:00+02:00", "to": "2026-08-01T00:00:00+02:00",
		"evapotranspirationMm": 15.0, "rainMm": 2.5, "factor": 0.83}
	if !reflect.DeepEqual(b, want) {
		t.Errorf("balance %v", b)
	}
	settings.Enabled = true
	check("on", map[string]any{"enabled": true, "factor": 0.83, "percentage": 83.0, "source": "weather", "fallback": nil})
	balance = weather.Balance{Reason: weather.BalanceIncomplete}
	b = check("fallback", map[string]any{"factor": 1.0, "source": "season", "fallback": "incomplete"})
	if b["available"] != false || b["reason"] != "incomplete" || b["rainMm"] != nil || b["from"] != nil {
		t.Errorf("balance without data %v", b)
	}
}

func TestReferenceEvapotranspirationRoute(t *testing.T) {
	e := newEnv(t)
	var latitude string
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		latitude = r.URL.Query().Get("latitude")
		if fail {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		times, values := []string{}, []float64{}
		for at := time.Date(2021, 6, 1, 0, 0, 0, 0, time.UTC); at.Year() < 2026; at = at.AddDate(0, 0, 1) {
			times, values = append(times, at.Format("2006-01-02")), append(values, 5.04)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"daily": map[string]any{"time": times, "et0_fao_evapotranspiration": values}})
	}))
	defer srv.Close()
	svc := weather.NewService(e.opts.Config.Get)
	svc.OpenMeteoArchiveURL, svc.Now = srv.URL, e.opts.Now
	e.opts.Weather = svc
	e.h = NewHandler(e.opts)
	const path = "/api/weather/reference-evapotranspiration"
	o := expect(t, e.do("GET", path+"?latitude=47.5&longitude=13", nil), 200).object(t)
	if o["referenceMm"] != 5.0 || o["fromYear"] != 2021.0 || o["toYear"] != 2025.0 || latitude != "47.5" {
		t.Errorf("%v for latitude %s", o, latitude)
	}
	expect(t, e.do("GET", path, nil), 200) // the saved location
	if latitude == "47.5" {
		t.Error("saved location not used")
	}
	for _, q := range []string{"?latitude=47.5", "?latitude=x&longitude=1", "?latitude=91&longitude=1", "?latitude=NaN&longitude=1"} {
		expect(t, e.do("GET", path+q, nil), 400)
	}
	fail = true
	expect(t, e.do("GET", path, nil), 502)
}

func TestRunFactor(t *testing.T) {
	v := viewRun(control.RunStatus{Factor: &control.Factor{Value: 0.9, Source: "season", Fallback: "no_data"}})
	if b, _ := json.Marshal(v.Factor); string(b) != `{"value":0.9,"source":"season","fallback":"no_data"}` {
		t.Errorf("factor %s", b)
	}
	if v := viewRun(control.RunStatus{}); v.Factor != nil {
		t.Errorf("run without a factor: %+v", v.Factor)
	}
}
