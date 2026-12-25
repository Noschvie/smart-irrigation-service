// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

const csrfHeader = "X-CSRF-Token"

func newRESTProxy(backendURL string, logger *slog.Logger) *httputil.ReverseProxy {
	target, err := url.Parse(backendURL)
	if err != nil || target.Host == "" || target.User != nil || target.RawQuery != "" ||
		target.ForceQuery || target.Fragment != "" || strings.ContainsAny(backendURL, "?#") ||
		(target.Path != "" && target.Path != "/") {
		return nil
	}

	proxy := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.Out.Host = target.Host
			for _, name := range []string{
				"Authorization", "Cookie", "Forwarded", "Proxy-Authorization",
				"X-CSRF-Token", "X-Forwarded-For", "X-Forwarded-Host",
				"X-Forwarded-Proto", "X-Real-Ip",
			} {
				request.Out.Header.Del(name)
			}
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Set-Cookie")
			response.Header.Set("Cache-Control", "no-store")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			logger.Error("backend REST request failed", "path", r.URL.Path, "error", err)
			writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", logger)
		},
	}
	return proxy
}

func (h *handler) apiAccess(proxy http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		adminOnly, allowed := apiPermission(r.Method, r.URL)
		if !allowed {
			writeAPIError(w, r, http.StatusForbidden, "api.error.notallowed", h.Logger)
			return
		}

		id, ok := h.apiIdentity(w, r)
		switch {
		case !ok:
			return
		case adminOnly && !id.IsAdmin():
			writeAPIError(w, r, http.StatusForbidden, "api.error.admin", h.Logger)
			return
		}

		if r.Method != http.MethodGet {
			if id.CSRFToken == "" ||
				subtle.ConstantTimeCompare([]byte(r.Header.Get(csrfHeader)), []byte(id.CSRFToken)) != 1 {
				writeAPIError(w, r, http.StatusForbidden, "api.error.csrf", h.Logger)
				return
			}
		}
		if proxy == nil {
			writeAPIError(w, r, http.StatusServiceUnavailable, "api.error.backend", h.Logger)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// apiIdentity identifies the user of a JSON request of the GUI. It
// answers like the REST forwarding (O-23) and never redirects: without a
// session 401, sign-in unavailable 503, without a GUI role 403.
func (h *handler) apiIdentity(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	id, err := h.Auth.Identify(r)
	switch {
	case errors.Is(err, auth.ErrNotSignedIn):
		writeAPIError(w, r, http.StatusUnauthorized, "api.error.signedout", h.Logger)
		return nil, false
	case errors.Is(err, auth.ErrSignInUnavailable):
		writeAPIError(w, r, http.StatusServiceUnavailable, "api.error.signin", h.Logger)
		return nil, false
	case err != nil:
		h.Logger.Error("identifying user for a JSON request failed", "path", r.URL.Path, "error", err)
		writeAPIError(w, r, http.StatusServiceUnavailable, "api.error.signin", h.Logger)
		return nil, false
	case id == nil || !id.HasAccess():
		writeAPIError(w, r, http.StatusForbidden, "api.error.norole", h.Logger)
		return nil, false
	}
	return id, true
}

// jsonAccess guards a viewer endpoint that the browser calls with fetch:
// errors are JSON in the backend's form instead of a redirect or an HTML
// page, so the scripts can react to 401 (O-32).
func (h *handler) jsonAccess(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := h.apiIdentity(w, r); ok {
			next(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, id)))
		}
	})
}

// apiPermission is the GUI-Core allowlist (specification 7.2 and 11.10)
// plus the additive run endpoints of the Go backend (7.3, BE-11) and its
// scheduler time zones (BE-10, O-26).
// It only accepts canonical paths, exact methods and positive numeric IDs.
func apiPermission(method string, requestURL *url.URL) (adminOnly, allowed bool) {
	if requestURL == nil || requestURL.RawPath != "" || requestURL.Path != requestURL.EscapedPath() {
		return false, false
	}
	path := requestURL.Path
	if !strings.HasPrefix(path, "/api/") {
		return false, false
	}

	switch path {
	case "/api/zones":
		return method == http.MethodPost, method == http.MethodGet || method == http.MethodPost
	case "/api/operations/stop-all":
		return false, method == http.MethodPost
	case "/api/sequences":
		return method == http.MethodPost, method == http.MethodGet || method == http.MethodPost
	case "/api/schedules":
		return method == http.MethodPost, method == http.MethodGet || method == http.MethodPost
	case "/api/settings/config":
		return true, method == http.MethodGet || method == http.MethodPost
	case "/api/setup/test-connection", "/api/notifications/test", "/api/weather/test", "/api/tasmota/test",
		"/api/seasonal-factors/bulk", "/api/backup/export":
		return true, method == http.MethodPost
	case "/api/settings/daily-check":
		return true, method == http.MethodGet || method == http.MethodPost
	case "/api/settings/winter-mode":
		if method == http.MethodGet {
			return false, true
		}
		return true, method == http.MethodPost
	case "/api/settings/pause":
		// Additive Go contract #117: both roles may pause.
		return false, method == http.MethodGet || method == http.MethodPost || method == http.MethodDelete
	case "/api/seasonal-factors":
		return true, method == http.MethodGet
	case "/api/mqtt/status":
		return false, method == http.MethodGet
	case "/api/weather/complete", "/api/weather/current",
		"/api/weather/forecast", "/api/weather/forecast-hourly",
		"/api/weather/status", "/api/weather/irrigation-factor", "/api/config/ws-port":
		return false, method == http.MethodGet
	case "/api/weather/reference-evapotranspiration":
		return true, method == http.MethodGet
	case "/api/weather/refresh":
		return false, method == http.MethodPost
	case "/api/logs":
		return true, method == http.MethodGet
	case "/api/runs":
		// Additive Go contract BE-11 (specification 7.3, O-12).
		return false, method == http.MethodGet
	case "/api/scheduler/timezones":
		// Additive Go contract BE-10 (specification 3.3), released for
		// the wall panel's next schedules (O-26).
		return false, method == http.MethodGet
	}

	parts := strings.Split(path, "/")
	if len(parts) == 4 && parts[1] == "api" && parts[2] == "zones" && validID(parts[3]) {
		return true, method == http.MethodPut || method == http.MethodDelete
	}
	if len(parts) == 5 && parts[1] == "api" && parts[2] == "zones" && validID(parts[3]) {
		if parts[4] == "control" {
			return method == http.MethodPut, method == http.MethodPut
		}
		return false, (parts[4] == "start" || parts[4] == "stop") && method == http.MethodPost
	}
	if len(parts) == 4 && parts[1] == "api" && parts[2] == "sequences" && validID(parts[3]) {
		return true, method == http.MethodPut || method == http.MethodDelete
	}
	if len(parts) == 5 && parts[1] == "api" && parts[2] == "sequences" &&
		validID(parts[3]) && parts[4] == "start" {
		return false, method == http.MethodPost
	}
	if len(parts) == 4 && parts[1] == "api" && parts[2] == "runs" && validID(parts[3]) {
		return false, method == http.MethodGet
	}
	if len(parts) == 4 && parts[1] == "api" && parts[2] == "schedules" && validID(parts[3]) {
		return true, method == http.MethodPut || method == http.MethodDelete
	}
	return false, false
}

func validID(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	id, err := strconv.ParseUint(value, 10, 64)
	return err == nil && id > 0 && strconv.FormatUint(id, 10) == value
}

// writeAPIError answers like the backend ({"success":false,"error":...})
// with a message in the language of the request (11.10). key names the
// text in the language files.
func writeAPIError(w http.ResponseWriter, r *http.Request, status int, key string, logger *slog.Logger) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	body := map[string]any{"success": false, "error": i18n.Text(r.Context(), key)}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.Error("writing API error response failed", "error", err)
	}
}
