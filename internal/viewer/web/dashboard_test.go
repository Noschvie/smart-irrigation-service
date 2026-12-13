// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardAndRainViews(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, fixed{admin})
		for _, tc := range []struct {
			path, script, content string
		}{
			{"/", "/static/dashboard.js", `data-csrf=`},
			{"/rain", "/static/rain-forecast.js", `class="hourly-table"`},
		} {
			res := get(t, h, base+tc.path, "Accept-Language", "en")
			if res.code != http.StatusOK {
				t.Fatalf("%s%s: %d", base, tc.path, res.code)
			}
			for _, want := range []string{
				`<html lang="en"`,
				base + tc.script,
				tc.content,
				"Dashboard", // page title is localized via the current page metadata
			} {
				if tc.path == "/rain" && want == "Dashboard" {
					continue
				}
				if !strings.Contains(res.body, want) {
					t.Errorf("%s%s: missing %q", base, tc.path, want)
				}
			}
			if tc.path == "/rain" {
				for _, want := range []string{
					`data-forecast-refresh`,
					`data-forecast-temperature`,
					`data-forecast-data-time`,
					`data-csrf="csrf-a"`,
				} {
					if !strings.Contains(res.body, want) {
						t.Errorf("rain view missing %q", want)
					}
				}
			}
			if tc.path == "/" {
				if strings.Contains(res.body, `data-status="rest"`) {
					t.Error("dashboard still contains service status tiles")
				}
				for _, want := range []string{
					`data-csrf="csrf-a"`,
					`data-live-status`,
					`data-global-stop-confirm`,
					`not a guaranteed emergency stop`,
					`data-weather-refresh`,
					`<details class="forecast-summary">`,
					`<details class="daily-forecast">`,
					`data-daily-hint hidden`,
					`data-label-valve-uncertain="Valve state unclear"`,
				} {
					if !strings.Contains(res.body, want) {
						t.Errorf("dashboard missing %q", want)
					}

				}
			}
		}
	}
}

func TestDashboardZoneVisibilityLabelsAndAdminLink(t *testing.T) {
	for _, base := range basePaths {
		for _, identity := range []fixed{{admin}, {user}} {
			for _, lang := range []struct {
				code, empty, hidden, link string
			}{
				{"de", "Keine Zone mit Ventil konfiguriert.", "%d Zonen ohne Ventil ausgeblendet.", "Zonen verwalten"},
				{"en", "No zone with a valve configured.", "%d zones without a valve hidden.", "Manage zones"},
			} {
				res := get(t, newHandler(base, identity), base+"/", "Accept-Language", lang.code)
				for _, want := range []string{
					lang.empty, lang.hidden, `data-label-last-watered=`, `data-label-moisture=`,
					base + `/static/zone-visibility.js`, base + `/static/dashboard.js`,
					`data-zone-list aria-busy="true" tabindex="-1"`,
				} {
					if !strings.Contains(res.body, want) {
						t.Errorf("base %q lang %s: missing %q", base, lang.code, want)
					}
				}
				if strings.Index(res.body, `/static/zone-visibility.js`) > strings.Index(res.body, `/static/dashboard.js`) {
					t.Error("zone visibility must load before dashboard")
				}
				if strings.Contains(res.body, `data-label-valve=`) || strings.Contains(res.body, `data-label-relay=`) {
					t.Error("dashboard still exposes valve or relay labels")
				}
				link := `href="` + base + `/setup#zones" hx-boost="false">` + lang.link + `</a>`
				if got := strings.Contains(res.body, link); got != identity.id.IsAdmin() {
					t.Errorf("base %q lang %s admin %t: setup link present = %t", base, lang.code, identity.id.IsAdmin(), got)
				}
			}
		}
	}
}

func TestServicesView(t *testing.T) {
	for _, base := range basePaths {
		for _, identity := range []fixed{{admin}, {user}} {
			for _, lang := range []string{"de", "en"} {
				res := get(t, newHandler(base, identity), base+"/services", "Accept-Language", lang)
				if res.code != http.StatusOK {
					t.Fatalf("%s services (%s): %d", base, lang, res.code)
				}
				for _, want := range []string{
					`data-services`, `data-live-status`, base + `/static/services.js`,
					`href="` + base + `/services"`,
					`data-status="rest"`, `data-status="websocket"`, `data-status="weather"`,
					`data-status="mqtt"`, `data-status="winter"`,
				} {
					if !strings.Contains(res.body, want) {
						t.Errorf("%s services (%s): missing %q", base, lang, want)
					}
				}
			}
		}
	}
}

func TestDashboardWeatherConfigOnlyExposesRainSettings(t *testing.T) {
	for _, base := range basePaths {
		backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/settings/config" {
				t.Errorf("backend request = %s %s", r.Method, r.URL.Path)
			}
			_, _ = w.Write([]byte(`{
				"weather":{"provider":"open-meteo","apiKeyConfigured":true,"apiKey":"secret",
					"rain":{"thresholdMm":2.5,"forecastDays":3}},
				"loxone":{"password":"secret"},
				"mqtt":{"password":"secret"}
			}`))
		}))
		defer backend.Close()

		for _, identity := range []fixed{{admin}, {user}} {
			h := NewHandler(Dependencies{Auth: identity, BasePath: base, BackendURL: backend.URL})
			res := get(t, h, base+"/dashboard/weather-config")
			if res.code != http.StatusOK {
				t.Fatalf("base %q: %d %s", base, res.code, res.body)
			}
			if strings.TrimSpace(res.body) != `{"forecastDays":3,"moistureEnabled":true,"rainThresholdMm":2.5}` {
				t.Errorf("exposed dashboard config: %s", res.body)
			}
			if !strings.Contains(res.header.Get("Cache-Control"), "no-store") {
				t.Errorf("cache policy: %s", res.header.Get("Cache-Control"))
			}
		}
	}
}

func TestDashboardWeatherConfigErrorsAndFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"missing values", `{}`, http.StatusOK, `{"forecastDays":null,"moistureEnabled":true,"rainThresholdMm":null}`},
		{"legacy rain threshold", `{"weather":{"rainAmountThreshold":4}}`, http.StatusOK, `{"forecastDays":null,"moistureEnabled":true,"rainThresholdMm":4}`},
		{"moisture disabled", `{"moisture":{"enabled":false}}`, http.StatusOK, `{"forecastDays":null,"moistureEnabled":false,"rainThresholdMm":null}`},
		{"backend error", `failure`, http.StatusServiceUnavailable, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer backend.Close()
			h := NewHandler(Dependencies{Auth: fixed{user}, BackendURL: backend.URL})
			res := get(t, h, "/dashboard/weather-config")
			if tc.status == http.StatusOK {
				if res.code != tc.status || strings.TrimSpace(res.body) != tc.want {
					t.Errorf("response = %d %s, want %d %s", res.code, res.body, tc.status, tc.want)
				}
			} else if res.code != http.StatusBadGateway || !strings.Contains(res.body, "success") {
				t.Errorf("backend error response = %d %s", res.code, res.body)
			}
		})
	}

	h := NewHandler(Dependencies{Auth: fixed{user}, BackendURL: "file:///etc/passwd"})
	if res := get(t, h, "/dashboard/weather-config"); res.code != http.StatusBadGateway {
		t.Errorf("invalid backend URL: %d", res.code)
	}

	// The browser fetches the endpoint: errors are JSON like the REST
	// forwarding (O-23, O-32), never a redirect or an HTML page, and the
	// backend is not asked.
	asked := false
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked = true
		_, _ = w.Write([]byte(`{}`))
	}))
	defer backend.Close()
	for _, tc := range []struct {
		name string
		auth any
		code int
	}{
		{"anonymous", anonymous{}, http.StatusUnauthorized},
		{"without role", fixed{norol}, http.StatusForbidden},
	} {
		deps := Dependencies{SignIn: signInStub{}, BackendURL: backend.URL}
		switch a := tc.auth.(type) {
		case anonymous:
			deps.Auth = a
		case fixed:
			deps.Auth = a
		}
		res := get(t, NewHandler(deps), "/dashboard/weather-config", "Accept-Language", "en")
		if res.code != tc.code || res.header.Get("Location") != "" ||
			!strings.Contains(res.header.Get("Content-Type"), "application/json") ||
			!strings.Contains(res.body, `"success":false`) {
			t.Errorf("%s: %d %q %s", tc.name, res.code, res.header.Get("Location"), res.body)
		}
	}
	if asked {
		t.Error("backend asked without access")
	}
}

func TestDashboardConfigURLRejectsPathsAndCredentials(t *testing.T) {
	for _, raw := range []string{
		"http://backend.example/path",
		"http://user:password@backend.example",
		"http://backend.example?token=secret",
		"file:///tmp/config",
	} {
		if _, err := dashboardConfigURL(raw); err == nil {
			t.Errorf("dashboardConfigURL(%q) accepted unsafe URL", raw)
		}
	}
	got, err := dashboardConfigURL("https://backend.example/")
	if err != nil || got != "https://backend.example/api/settings/config" {
		t.Errorf("dashboardConfigURL = %q, %v", got, err)
	}
}
