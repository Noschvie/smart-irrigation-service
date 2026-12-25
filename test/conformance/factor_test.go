// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"testing"
)

// TestWeatherFactor covers the weather factor of the durations (#115):
// settings, current value, suggested reference and the factor of a run. The
// simulated evapotranspiration is 0.2 mm per hour.
func TestWeatherFactor(t *testing.T) {
	e := setup(t)
	r := e.Call(t, "GET /weather/irrigation-factor", nil)
	if e.Deviates(t, "WEATHER-FACTOR", r) {
		// The routes are Go-only in the OpenAPI document (x-backends: [go]).
		r.Undocumented().Expect(t, 404)
		e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Lacks(t, "evapotranspiration")
		return
	}
	r.Expect(t, 200)
	config := func() Obj {
		return e.Call(t, "GET /settings/config", nil).Expect(t, 200).Object(t).Obj(t, "evapotranspiration")
	}
	save := func(v any) *Response {
		return e.Call(t, "POST /settings/config", map[string]any{"evapotranspiration": v})
	}
	original := config().Raw()
	t.Cleanup(func() { save(original).Expect(t, 200) })
	e.Call(t, "POST /settings/config", map[string]any{"weather": weatherConfig()}).Expect(t, 200)
	e.fullSeason(t)
	t.Cleanup(func() { e.Sim(t).Reset(t) })
	e.freshWeather(t, Weather{TemperatureC: 20})

	settings := func(maxPercent int) map[string]any {
		return map[string]any{"enabled": true, "days": 2, "referenceMm": 4, "maxPercent": maxPercent}
	}
	save(settings(150)).Expect(t, 200).Object(t).Success(t)
	config().Equal(t, "enabled", true).Equal(t, "days", 2).Equal(t, "referenceMm", 4).Equal(t, "maxPercent", 150)
	save(settings(250)).Expect(t, 400).Object(t).Failure(t)
	save(map[string]any{"enabled": true}).Expect(t, 400).Object(t).Failure(t)

	// 9.6 mm of evapotranspiration in 48 hours, 8 mm are the reference.
	f := e.Call(t, "GET /weather/irrigation-factor", nil).Expect(t, 200).Object(t)
	f.Equal(t, "enabled", true).Equal(t, "source", "weather").Equal(t, "factor", 1.2).
		Equal(t, "percentage", 120).Equal(t, "fallback", nil).Equal(t, "seasonFactor", 1)
	f.Obj(t, "balance").Equal(t, "available", true).Equal(t, "reason", nil).Equal(t, "evapotranspirationMm", 9.6).
		Equal(t, "rainMm", 0).Equal(t, "factor", 1.2).Kinds(t, "from", KString, "to", KString)

	e.stopAllAtEnd(t)
	z, _ := e.loxoneZone(t)
	id := e.newSequence(t, step(z, 10))
	runID := e.Call(t, "POST /sequences/{id}/start", nil, id).Expect(t, 200).Object(t).Success(t).Str(t, "run_id")
	run := e.run(t, runID)
	run.Obj(t, "factor").Equal(t, "value", 1.2).Equal(t, "source", "weather").Lacks(t, "fallback")
	run.ObjArr(t, "steps")[0].Equal(t, "duration_seconds", 720)
	e.Call(t, "POST /operations/stop-all", nil).Expect(t, 200)

	// More rain than evapotranspiration: no demand.
	e.freshWeather(t, Weather{TemperatureC: 20, PrecipitationMmPerHour: 1})
	e.Call(t, "GET /weather/irrigation-factor", nil).Expect(t, 200).Object(t).
		Equal(t, "source", "weather").Equal(t, "factor", 0)

	e.Call(t, "GET /weather/reference-evapotranspiration", nil).Expect(t, 200).Object(t).Equal(t, "success", true).
		Equal(t, "referenceMm", 4.8).Kinds(t, "fromYear", KInteger, "toYear", KInteger)
}
