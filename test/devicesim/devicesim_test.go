// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLoxoneHandler(t *testing.T) {
	st := newState()
	srv := httptest.NewServer(loxoneHandler(st, "u", "p"))
	defer srv.Close()

	get := func(path, user, pass string) int {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if user != "" {
			req.SetBasicAuth(user, pass)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	tests := []struct {
		name, mode, user, path string
		want                   int
	}{
		{"switch on", modeOK, "u", "/dev/sps/io/VI1/1", 200},
		{"wrong password", modeOK, "x", "/dev/sps/io/VI1/0", 401},
		{"error mode", modeError, "u", "/dev/sps/io/VI1/0", 500},
		{"denied mode", modeDenied, "u", "/dev/cfg/api", 401},
		{"connection test", modeOK, "u", "/dev/cfg/api", 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st.mu.Lock()
			st.loxoneMode = tt.mode
			st.mu.Unlock()
			if got := get(tt.path, tt.user, "p"); got != tt.want {
				t.Errorf("status %d, want %d", got, tt.want)
			}
		})
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.loxoneOutputs["VI1"] != "1" {
		t.Errorf("output VI1 = %q, want 1 (failed calls must not change it)", st.loxoneOutputs["VI1"])
	}
	if len(st.loxoneCalls) != len(tests) {
		t.Errorf("%d calls recorded, want %d", len(st.loxoneCalls), len(tests))
	}
}

func TestOpenMeteoShape(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://api.open-meteo.com/v1/forecast?past_days=2&forecast_days=4&latitude=1&longitude=2", nil)
	body := openMeteo(r, weatherSettings{Mode: modeOK, TemperatureC: 20, PrecipitationMm: 0.5, ProbabilityPct: 70}, loc)

	hourly := body["hourly"].(map[string]any)
	times := hourly["time"].([]string)
	if len(times) != 6*24 {
		t.Fatalf("%d hourly entries, want %d", len(times), 6*24)
	}
	for _, f := range []string{"precipitation", "precipitation_probability", "temperature_2m", "et0_fao_evapotranspiration"} {
		if n := len(hourly[f].([]float64)); n != len(times) {
			t.Errorf("hourly.%s has %d entries, want %d", f, n, len(times))
		}
	}
	// Local time without offset, starting at midnight two days ago.
	first, err := time.ParseInLocation("2006-01-02T15:04", times[0], loc)
	if err != nil {
		t.Fatalf("time %q: %v", times[0], err)
	}
	if first.Hour() != 0 || time.Since(first) < 48*time.Hour || time.Since(first) > 72*time.Hour {
		t.Errorf("first hour %s, want midnight two days ago", first)
	}
	if len(body["daily"].(map[string]any)["time"].([]string)) != 6 {
		t.Errorf("daily entries, want 6")
	}
	if c := body["current"].(map[string]any); c["weather_code"] != 61 {
		t.Errorf("weather_code %v, want 61 (rain)", c["weather_code"])
	}
}

func TestOpenMeteoArchiveShape(t *testing.T) {
	r := httptest.NewRequest("GET", "https://archive-api.open-meteo.com/v1/archive?start_date=2022-06-01&end_date=2022-08-31", nil)
	daily := openMeteoArchive(r)["daily"].(map[string]any)
	if n, m := len(daily["time"].([]string)), len(daily["et0_fao_evapotranspiration"].([]float64)); n != 92 || m != 92 {
		t.Errorf("%d days, %d values, want 92", n, m)
	}
}

func TestWeatherHandlerTLS(t *testing.T) {
	certs, err := newCertificates(weatherHosts)
	if err != nil {
		t.Fatal(err)
	}
	st := newState()
	loc, _ := time.LoadLocation("UTC")
	srv := httptest.NewUnstartedServer(weatherHandler(st, loc))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{certs.leaf}}
	srv.StartTLS()
	defer srv.Close()

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(certs.caPEM) {
		t.Fatal("CA not parsable")
	}
	addr := strings.TrimPrefix(srv.URL, "https://")
	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "nominatim.openstreetmap.org"},
	}}
	req, _ := http.NewRequest("GET", "https://"+addr+"/reverse?lat=1&lon=2", nil)
	req.Host = "nominatim.openstreetmap.org"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("TLS with the generated CA: %v", err)
	}
	defer resp.Body.Close()
	var out struct {
		Address struct {
			City string `json:"city"`
		} `json:"address"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Address.City != "Teststadt" {
		t.Errorf("reverse geocoding: %+v, %v", out, err)
	}
}
