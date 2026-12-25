// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// weatherHandler answers the weather and geocoding requests of the backend
// with a deterministic forecast built from the current weather settings.
// The host header selects the simulated service.
func weatherHandler(st *state, loc *time.Location) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if i := strings.IndexByte(host, ':'); i >= 0 {
			host = host[:i]
		}
		st.mu.Lock()
		ws := st.weather
		st.mu.Unlock()

		status := http.StatusOK
		var body any
		switch {
		case ws.Mode == modeTimeout:
			time.Sleep(timeoutDelay)
			status = http.StatusGatewayTimeout
		case ws.Mode == modeError:
			status = http.StatusInternalServerError
		case ws.Mode == modeDenied:
			status = http.StatusUnauthorized
		case host == "api.open-meteo.com" && r.URL.Path == "/v1/forecast":
			body = openMeteo(r, ws, loc)
		case host == "archive-api.open-meteo.com" && r.URL.Path == "/v1/archive":
			body = openMeteoArchive(r)
		case host == "nominatim.openstreetmap.org" && r.URL.Path == "/reverse":
			body = map[string]any{"address": map[string]string{"city": ws.LocationName, "country": "Testland"}}
		case host == "api.openweathermap.org" && r.URL.Path == "/data/2.5/weather":
			body = owmCurrent(ws)
		case host == "api.openweathermap.org" && r.URL.Path == "/data/2.5/forecast":
			body = owmForecast(r, ws)
		default:
			status = http.StatusNotFound
		}

		st.mu.Lock()
		st.weatherCalls = append(st.weatherCalls, weatherCall{
			Time: time.Now().UTC(), Host: host, Path: r.URL.Path, Query: r.URL.RawQuery, Status: status,
		})
		st.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if body == nil {
			body = map[string]any{"error": true, "reason": http.StatusText(status)}
		}
		_ = json.NewEncoder(w).Encode(body)
	})
}

func intParam(r *http.Request, name string, def int) int {
	const maxParamValue = 240

	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	if v < 0 {
		return def
	}
	if v > maxParamValue {
		return maxParamValue
	}
	return v
}

// evapotranspirationMm is the simulated reference evapotranspiration of
// every hour, 4.8 mm per day.
const evapotranspirationMm = 0.2

// openMeteoArchive builds the daily reference evapotranspiration between
// start_date and end_date.
func openMeteoArchive(r *http.Request) map[string]any {
	const (
		layout  = "2006-01-02"
		maxDays = 10 * 366
	)
	times, et0 := []string{}, []float64{}
	day, startErr := time.Parse(layout, r.URL.Query().Get("start_date"))
	end, endErr := time.Parse(layout, r.URL.Query().Get("end_date"))
	if startErr == nil && endErr == nil {
		for ; !day.After(end) && len(times) < maxDays; day = day.AddDate(0, 0, 1) {
			times = append(times, day.Format(layout))
			et0 = append(et0, evapotranspirationMm*24)
		}
	}
	return map[string]any{"daily": map[string]any{"time": times, "et0_fao_evapotranspiration": et0}}
}

// openMeteo builds a response in the shape of api.open-meteo.com/v1/forecast
// with timezone=auto: local times without offset, hourly from midnight
// past_days ago.
func openMeteo(r *http.Request, ws weatherSettings, loc *time.Location) map[string]any {
	past := intParam(r, "past_days", 0)
	days := intParam(r, "forecast_days", 7)
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -past)
	const layout = "2006-01-02T15:04"

	n := (past + days) * 24
	hTime := make([]string, n)
	hCode := make([]int, n)
	hTemp := make([]float64, n)
	hHum := make([]int, n)
	hWind := make([]float64, n)
	hPrec := make([]float64, n)
	hProb := make([]float64, n)
	hET0 := make([]float64, n)
	for i := range n {
		hTime[i] = start.Add(time.Duration(i) * time.Hour).Format(layout)
		hCode[i] = weatherCode(ws)
		hTemp[i] = ws.TemperatureC
		hHum[i] = 60
		hWind[i] = 5
		hPrec[i] = ws.PrecipitationMm
		hProb[i] = ws.ProbabilityPct
		hET0[i] = evapotranspirationMm
	}
	d := past + days
	dTime := make([]string, d)
	dCode := make([]int, d)
	dMax := make([]float64, d)
	dMin := make([]float64, d)
	dSum := make([]float64, d)
	dWind := make([]float64, d)
	dProb := make([]float64, d)
	for i := range d {
		dTime[i] = start.AddDate(0, 0, i).Format("2006-01-02")
		dCode[i] = weatherCode(ws)
		dMax[i] = ws.TemperatureC + 4
		dMin[i] = ws.TemperatureC - 4
		dSum[i] = ws.PrecipitationMm * 24
		dWind[i] = 8
		dProb[i] = ws.ProbabilityPct
	}
	_, offset := now.Zone()
	q := r.URL.Query()
	return map[string]any{
		"latitude":           q.Get("latitude"),
		"longitude":          q.Get("longitude"),
		"timezone":           loc.String(),
		"utc_offset_seconds": offset,
		"current": map[string]any{
			"time":                 now.Truncate(15 * time.Minute).Format(layout),
			"interval":             900,
			"weather_code":         weatherCode(ws),
			"temperature_2m":       ws.TemperatureC,
			"relative_humidity_2m": 60,
			"wind_speed_10m":       5.0,
		},
		"hourly": map[string]any{
			"time":                       hTime,
			"weather_code":               hCode,
			"temperature_2m":             hTemp,
			"relative_humidity_2m":       hHum,
			"wind_speed_10m":             hWind,
			"precipitation":              hPrec,
			"precipitation_probability":  hProb,
			"et0_fao_evapotranspiration": hET0,
		},
		"daily": map[string]any{
			"time":                          dTime,
			"weather_code":                  dCode,
			"temperature_2m_max":            dMax,
			"temperature_2m_min":            dMin,
			"precipitation_sum":             dSum,
			"wind_speed_10m_max":            dWind,
			"precipitation_probability_max": dProb,
		},
	}
}

// weatherCode: WMO code, 61 (rain) with precipitation, else 1 (mainly clear).
func weatherCode(ws weatherSettings) int {
	if ws.PrecipitationMm > 0 {
		return 61
	}
	return 1
}

func owmCondition(ws weatherSettings) map[string]any {
	if ws.PrecipitationMm > 0 {
		return map[string]any{"id": 500, "main": "Rain", "description": "leichter Regen", "icon": "10d"}
	}
	return map[string]any{"id": 800, "main": "Clear", "description": "klarer Himmel", "icon": "01d"}
}

func owmCurrent(ws weatherSettings) map[string]any {
	return map[string]any{
		"weather": []any{owmCondition(ws)},
		"main":    map[string]any{"temp": ws.TemperatureC, "humidity": 60, "temp_min": ws.TemperatureC - 4, "temp_max": ws.TemperatureC + 4},
		"wind":    map[string]any{"speed": 1.4},
		"rain":    map[string]any{"1h": ws.PrecipitationMm},
		"dt":      time.Now().Unix(),
		"name":    ws.LocationName,
	}
}

func owmForecast(r *http.Request, ws weatherSettings) map[string]any {
	const maxCnt = 240
	cnt := intParam(r, "cnt", 40)
	if cnt < 0 {
		cnt = 0
	}
	if cnt > maxCnt {
		cnt = maxCnt
	}
	start := time.Now().Truncate(3 * time.Hour).Add(3 * time.Hour)
	list := make([]any, cnt)
	for i := range cnt {
		t := start.Add(time.Duration(i) * 3 * time.Hour)
		list[i] = map[string]any{
			"dt":      t.Unix(),
			"dt_txt":  t.UTC().Format("2006-01-02 15:04:05"),
			"main":    map[string]any{"temp": ws.TemperatureC, "temp_min": ws.TemperatureC - 4, "temp_max": ws.TemperatureC + 4, "humidity": 60},
			"weather": []any{owmCondition(ws)},
			"wind":    map[string]any{"speed": 1.4},
			"pop":     ws.ProbabilityPct / 100,
			"rain":    map[string]any{"3h": ws.PrecipitationMm * 3},
		}
	}
	return map[string]any{"cnt": cnt, "list": list, "city": map[string]any{"name": ws.LocationName}}
}
