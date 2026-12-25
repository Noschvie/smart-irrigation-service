// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAPIPermissionAllowlist(t *testing.T) {
	tests := []struct {
		method, path string
		adminOnly    bool
		allowed      bool
	}{
		{http.MethodGet, "/api/zones", false, true},
		{http.MethodPost, "/api/zones", true, true},
		{http.MethodPut, "/api/zones/12", true, true},
		{http.MethodDelete, "/api/zones/12", true, true},
		{http.MethodPost, "/api/zones/12/start", false, true},
		{http.MethodPost, "/api/zones/12/stop", false, true},
		{http.MethodPut, "/api/zones/12/control", true, true},
		{http.MethodPost, "/api/zones/12/control", false, false},
		{http.MethodPut, "/api/zones/012/control", false, false},
		{http.MethodPost, "/api/tasmota/test", true, true},
		{http.MethodGet, "/api/tasmota/test", true, false},
		{http.MethodPost, "/api/tasmota/query-all", false, false},
		{http.MethodPost, "/api/operations/stop-all", false, true},
		{http.MethodGet, "/api/sequences", false, true},
		{http.MethodPost, "/api/sequences", true, true},
		{http.MethodPut, "/api/sequences/12", true, true},
		{http.MethodDelete, "/api/sequences/12", true, true},
		{http.MethodPost, "/api/sequences/12/start", false, true},
		{http.MethodGet, "/api/schedules", false, true},
		{http.MethodPost, "/api/schedules", true, true},
		{http.MethodPut, "/api/schedules/12", true, true},
		{http.MethodDelete, "/api/schedules/12", true, true},
		{http.MethodGet, "/api/settings/config", true, true},
		{http.MethodPost, "/api/settings/config", true, true},
		{http.MethodPost, "/api/setup/test-connection", true, true},
		{http.MethodPost, "/api/notifications/test", true, true},
		{http.MethodGet, "/api/notifications/test", true, false},
		{http.MethodPost, "/api/weather/test", true, true},
		{http.MethodGet, "/api/settings/winter-mode", false, true},
		{http.MethodPost, "/api/settings/winter-mode", true, true},
		{http.MethodGet, "/api/settings/pause", false, true},
		{http.MethodPost, "/api/settings/pause", false, true},
		{http.MethodDelete, "/api/settings/pause", false, true},
		{http.MethodPut, "/api/settings/pause", false, false},
		{http.MethodGet, "/api/seasonal-factors", true, true},
		{http.MethodPost, "/api/seasonal-factors/bulk", true, true},
		{http.MethodGet, "/api/settings/daily-check", true, true},
		{http.MethodPost, "/api/settings/daily-check", true, true},
		{http.MethodGet, "/api/mqtt/status", false, true},
		{http.MethodPost, "/api/mqtt/config", false, false},
		{http.MethodPost, "/api/backup/export", true, true},
		{http.MethodGet, "/api/weather/complete", false, true},
		{http.MethodGet, "/api/weather/current", false, true},
		{http.MethodGet, "/api/weather/forecast", false, true},
		{http.MethodGet, "/api/weather/forecast-hourly", false, true},
		{http.MethodGet, "/api/weather/status", false, true},
		{http.MethodGet, "/api/weather/irrigation-factor", false, true},
		{http.MethodGet, "/api/weather/reference-evapotranspiration", true, true},
		{http.MethodPost, "/api/weather/reference-evapotranspiration", true, false},
		{http.MethodPost, "/api/weather/refresh", false, true},
		{http.MethodGet, "/api/logs", true, true},
		{http.MethodGet, "/api/config/ws-port", false, true},
		{http.MethodGet, "/api/runs", false, true},
		{http.MethodGet, "/api/runs/7", false, true},
		{http.MethodDelete, "/api/runs/7", false, false},
		{http.MethodGet, "/api/runs/007", false, false},
		{http.MethodGet, "/api/scheduler/timezones", false, true},
		{http.MethodPost, "/api/scheduler/timezones", false, false},
		{http.MethodGet, "/api/settings/config/extra", false, false},
		{http.MethodGet, "/api/settings/config/", false, false},
		{http.MethodGet, "/api/zones/0", false, false},
		{http.MethodGet, "/api/zones/12/unknown", false, false},
		{http.MethodGet, "/api/admin", false, false},
		{http.MethodPost, "/api/weather/current", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			parsed, err := url.Parse(tt.path)
			if err != nil {
				t.Fatal(err)
			}
			adminOnly, allowed := apiPermission(tt.method, parsed)
			if allowed != tt.allowed || adminOnly != tt.adminOnly {
				t.Fatalf("apiPermission() = (%t, %t), want (%t, %t)",
					adminOnly, allowed, tt.adminOnly, tt.allowed)
			}
		})
	}

	encodedSlash, err := url.Parse("/api/zones%2F12")
	if err != nil {
		t.Fatal(err)
	}
	if _, allowed := apiPermission(http.MethodGet, encodedSlash); allowed {
		t.Fatal("encoded slash was accepted")
	}
}

func TestAPIProxyForwardsAllowedRequestAndStripsCredentials(t *testing.T) {
	for _, base := range basePaths {
		t.Run("base "+base, func(t *testing.T) {
			var receivedMethod, receivedPath, receivedQuery, receivedBody, receivedHost string
			var receivedHeaders http.Header
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				receivedMethod = r.Method
				receivedPath = r.URL.Path
				receivedQuery = r.URL.RawQuery
				receivedHost = r.Host
				receivedHeaders = r.Header.Clone()
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read backend request: %v", err)
				}
				receivedBody = string(body)
				w.Header().Set("Set-Cookie", "backend=secret")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, `{"success":true}`)
			}))
			defer backend.Close()

			h := NewHandler(Dependencies{Auth: fixed{admin}, BasePath: base, BackendURL: backend.URL})
			request := httptest.NewRequest(http.MethodPost,
				base+"/api/zones/12/start?source=viewer", strings.NewReader(`{}`))
			request.Header.Set(csrfHeader, admin.CSRFToken)
			request.Header.Set("Cookie", "irrigation_session=opaque")
			request.Header.Set("Authorization", "Bearer must-not-reach-backend")
			request.Header.Set("X-Forwarded-Host", "attacker.example")
			request.Host = "attacker.example"
			response := httptest.NewRecorder()
			h.ServeHTTP(response, request)

			if response.Code != http.StatusAccepted || response.Body.String() != `{"success":true}` {
				t.Fatalf("proxy response: %d %q", response.Code, response.Body.String())
			}
			if receivedMethod != http.MethodPost || receivedPath != "/api/zones/12/start" ||
				receivedQuery != "source=viewer" || receivedBody != "{}" ||
				receivedHost != strings.TrimPrefix(backend.URL, "http://") {
				t.Errorf("backend request: method=%q path=%q query=%q body=%q host=%q",
					receivedMethod, receivedPath, receivedQuery, receivedBody, receivedHost)
			}
			for _, name := range []string{"Cookie", "Authorization", "X-CSRF-Token", "X-Forwarded-Host"} {
				if receivedHeaders.Get(name) != "" {
					t.Errorf("sensitive/untrusted %s reached backend: %q", name, receivedHeaders.Get(name))
				}
			}
			if response.Result().Header.Get("Set-Cookie") != "" {
				t.Error("backend Set-Cookie was exposed to the browser")
			}
		})
	}
}

func TestAPIAuthenticationAuthorizationAndCSRF(t *testing.T) {
	backendCalls := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		backendCalls++
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()

	tests := []struct {
		name   string
		auth   fixed
		method string
		path   string
		csrf   string
		want   int
	}{
		{"user read", fixed{user}, http.MethodGet, "/api/zones", "", http.StatusNoContent},
		{"user admin read denied", fixed{user}, http.MethodGet, "/api/settings/config", "", http.StatusForbidden},
		{"user admin write denied", fixed{user}, http.MethodPost, "/api/sequences", user.CSRFToken, http.StatusForbidden},
		{"user control denied", fixed{user}, http.MethodPut, "/api/zones/1/control", user.CSRFToken, http.StatusForbidden},
		{"user tasmota denied", fixed{user}, http.MethodPost, "/api/tasmota/test", user.CSRFToken, http.StatusForbidden},
		{"admin control", fixed{admin}, http.MethodPut, "/api/zones/1/control", admin.CSRFToken, http.StatusNoContent},
		{"admin tasmota", fixed{admin}, http.MethodPost, "/api/tasmota/test", admin.CSRFToken, http.StatusNoContent},
		{"admin control requires csrf", fixed{admin}, http.MethodPut, "/api/zones/1/control", "", http.StatusForbidden},
		{"admin tasmota requires csrf", fixed{admin}, http.MethodPost, "/api/tasmota/test", "", http.StatusForbidden},
		{"user winter status", fixed{user}, http.MethodGet, "/api/settings/winter-mode", "", http.StatusNoContent},
		{"user mqtt status", fixed{user}, http.MethodGet, "/api/mqtt/status", "", http.StatusNoContent},
		{"unlisted request", fixed{admin}, http.MethodGet, "/api/admin", "", http.StatusForbidden},
		{"missing CSRF", fixed{admin}, http.MethodPost, "/api/zones/1/start", "", http.StatusForbidden},
		{"valid CSRF", fixed{admin}, http.MethodPost, "/api/zones/1/start", admin.CSRFToken, http.StatusNoContent},
		{"no role", fixed{norol}, http.MethodGet, "/api/zones", "", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(Dependencies{Auth: tt.auth, BackendURL: backend.URL})
			request := httptest.NewRequest(tt.method, tt.path, nil)
			if tt.csrf != "" {
				request.Header.Set(csrfHeader, tt.csrf)
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", response.Code, tt.want, response.Body.String())
			}
		})
	}

	h := NewHandler(Dependencies{Auth: anonymous{}, SignIn: signInStub{}, BackendURL: backend.URL})
	response := get(t, h, "/api/zones")
	if response.code != http.StatusUnauthorized || strings.Contains(response.header.Get("Location"), "/auth/login") {
		t.Fatalf("anonymous API request should return 401 without OIDC redirect: %d %q",
			response.code, response.header.Get("Location"))
	}
	if backendCalls != 6 {
		t.Fatalf("backend received %d calls, want 6 allowed requests", backendCalls)
	}
}

func TestAPIErrorsAreLocalizedLikeBackendErrors(t *testing.T) {
	h := NewHandler(Dependencies{Auth: fixed{user}, BackendURL: "http://backend:3000"})
	for lang, want := range map[string]string{
		"de": "Diese Aktion ist der Rolle irrigation-admins vorbehalten.",
		"en": "This action is reserved for the irrigation-admins role.",
	} {
		request := httptest.NewRequest(http.MethodGet, "/api/settings/config", nil)
		request.Header.Set("Accept-Language", lang)
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		var body struct {
			Success *bool  `json:"success"`
			Error   string `json:"error"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusForbidden || body.Success == nil || *body.Success || body.Error != want {
			t.Errorf("%s: %d %s", lang, response.Code, response.Body.String())
		}
	}
}
