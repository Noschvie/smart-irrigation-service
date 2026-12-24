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
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/api"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

// fixed identifies every request as the same user (test double for the
// Keycloak session of step 3).
type fixed struct{ id *auth.Identity }

func (f fixed) Identify(*http.Request) (*auth.Identity, error) { return f.id, nil }

type anonymous struct{}

func (anonymous) Identify(*http.Request) (*auth.Identity, error) { return nil, auth.ErrNotSignedIn }

type signInStub struct{}

func (signInStub) Login(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (signInStub) Callback(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (signInStub) Logout(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (signInStub) FormActionOrigin() string { return "https://keycloak.example.org" }

var (
	admin = &auth.Identity{Name: "Anna Gruber", Username: "anna", Roles: []auth.Role{auth.RoleAdmin}, CSRFToken: "csrf-a"}
	user  = &auth.Identity{Name: "Ben Huber", Username: "ben", Roles: []auth.Role{auth.RoleUser}, CSRFToken: "csrf-b"}
	norol = &auth.Identity{Name: "Cleo", Username: "cleo", Roles: nil}
)

func newHandler(basePath string, a auth.Authenticator) http.Handler {
	return NewHandler(Dependencies{
		Auth:     a,
		BasePath: basePath,
		Version:  "2026.12.09",
		Logger:   nil,
		Now:      func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) },
	})
}

type response struct {
	code   int
	header http.Header
	body   string
}

func get(t *testing.T, h http.Handler, target string, headers ...string) response {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, target, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body, _ := io.ReadAll(w.Result().Body)
	return response{w.Code, w.Result().Header, string(body)}
}

// Every route works in the root and below a base path (S06, plan 4.2).
var basePaths = []string{"", "/irrigation"}

func TestHealthzWithoutSignIn(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, auth.Pending{})
		for _, target := range []string{"/healthz", base + "/healthz"} {
			res := get(t, h, target)
			if res.code != http.StatusOK {
				t.Fatalf("%s (base %q): %d", target, base, res.code)
			}
			var body map[string]string
			if err := json.Unmarshal([]byte(res.body), &body); err != nil || body["status"] != "ok" || body["version"] != "2026.12.09" {
				t.Errorf("%s: body %s", target, res.body)
			}
			if len(body) != 2 {
				t.Errorf("%s: healthz carries more than status and version: %s", target, res.body)
			}
		}
	}
}

// Until step 3 nobody is identified: every view answers 503 with a notice,
// without navigation and without content (fail closed, 11.9).
func TestPendingReleasesNoContent(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, auth.Pending{})
		for _, p := range pages {
			res := get(t, h, base+p.Path)
			if res.code != http.StatusServiceUnavailable {
				t.Errorf("%s%s: %d, want 503", base, p.Path, res.code)
			}
			if !strings.Contains(res.body, "Anmeldung fehlgeschlagen") || strings.Contains(res.body, `class="tb-groups"`) {
				t.Errorf("%s%s: notice missing or navigation shown", base, p.Path)
			}
		}
	}
}

func TestAnonymousRequestsUseOIDCAndSignInErrorsAreLocalized(t *testing.T) {
	h := NewHandler(Dependencies{
		Auth: anonymous{}, SignIn: signInStub{}, BasePath: "/irrigation", Version: "test",
	})
	res := get(t, h, "/irrigation/schedules?view=week")
	if res.code != http.StatusFound || res.header.Get("Location") != "/irrigation/auth/login?return=%2Fschedules%3Fview%3Dweek" {
		t.Fatalf("anonymous redirect: %d %q", res.code, res.header.Get("Location"))
	}

	// Boosted htmx navigation cannot follow a redirect to Keycloak with
	// fetch; it gets HX-Redirect and loads the sign-in as a full page.
	res = get(t, h, "/irrigation/zones", "HX-Request", "true")
	if res.code != http.StatusUnauthorized || res.header.Get("HX-Redirect") != "/irrigation/auth/login?return=%2Fzones" ||
		res.header.Get("Location") != "" {
		t.Fatalf("htmx redirect: %d %q %q", res.code, res.header.Get("HX-Redirect"), res.header.Get("Location"))
	}

	res = get(t, h, "/irrigation/auth/login")
	if res.code != http.StatusNoContent {
		t.Fatalf("login route: %d", res.code)
	}
	res = get(t, h, "/irrigation/auth/error", "Accept-Language", "en")
	if res.code != http.StatusUnauthorized || !strings.Contains(res.body, "Try signing in again") ||
		res.header.Get("Content-Language") != "en" {
		t.Fatalf("localized sign-in error: %d %s", res.code, res.body)
	}
	res = get(t, h, "/irrigation/")
	if !strings.Contains(res.header.Get("Content-Security-Policy"), "form-action 'self' https://keycloak.example.org") {
		t.Fatalf("Keycloak origin missing from CSP: %s", res.header.Get("Content-Security-Policy"))
	}
}

func TestShellForAdmin(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, fixed{admin})
		for _, p := range pages {
			if p.Key == "wallpanel" {
				continue
			}
			res := get(t, h, base+p.Path)
			if res.code != http.StatusOK {
				t.Fatalf("%s%s: %d", base, p.Path, res.code)
			}
			for _, want := range []string{
				`<html lang="de"`,
				`href="#main"`,
				`<span class="um-first">Anna</span>`,
				`irrigation-admins`,
				`action="` + base + `/auth/logout"`,
				`value="csrf-a"`,
				`action="` + base + `/language"`,
				`<input type="hidden" name="return" value="` + p.Path + `">`,
				`href="` + base + `/static/app.css?v=2026.12.09"`,
				`aria-current="page"`,
				">Einstellungen</a>",
			} {
				if !strings.Contains(res.body, want) {
					t.Errorf("%s%s: missing %s", base, p.Path, want)
				}
			}
		}
	}
}

func TestUserButtonPreservedOnlyForSameIdentityAndLanguage(t *testing.T) {
	button := regexp.MustCompile(`<summary id="(user-button-[a-f0-9]+)" hx-preserve="true"`)
	getID := func(h http.Handler, path, language string) string {
		t.Helper()
		res := get(t, h, path, "Accept-Language", language)
		match := button.FindStringSubmatch(res.body)
		if len(match) != 2 {
			t.Fatalf("%s: preserved user button missing", path)
		}
		return match[1]
	}
	h := newHandler("/irrigation", fixed{admin})
	first := getID(h, "/irrigation/", "de")
	if got := getID(h, "/irrigation/help", "de"); got != first {
		t.Errorf("same user and language: %q != %q", got, first)
	}
	if got := getID(h, "/irrigation/", "en"); got == first {
		t.Error("language change must replace the button")
	}
	if got := getID(newHandler("/irrigation", fixed{user}), "/irrigation/", "de"); got == first {
		t.Error("identity change must replace the button")
	}
}

func TestDashboardReplacesPreviewWithOperationalView(t *testing.T) {
	for _, tc := range []struct {
		accept string
		want   []string
	}{
		{"de", []string{"Zonenübersicht", "Wetterübersicht", "Globaler Stopp"}},
		{"en", []string{"Zones", "Weather overview", "Global stop"}},
	} {
		res := get(t, newHandler("", fixed{admin}), "/", "Accept-Language", tc.accept)
		if res.code != http.StatusOK {
			t.Fatalf("dashboard (%s): %d", tc.accept, res.code)
		}
		for _, want := range tc.want {
			if !strings.Contains(res.body, want) {
				t.Errorf("dashboard (%s): missing %q", tc.accept, want)
			}
		}
		if strings.Contains(res.body, "UI-Komponenten") || strings.Contains(res.body, "UI components") ||
			strings.Contains(res.body, "page.placeholder") || strings.Contains(res.body, "component-preview") {
			t.Errorf("dashboard (%s) still contains the design placeholder", tc.accept)
		}
	}
	if res := get(t, newHandler("", fixed{user}), "/"); res.code != http.StatusOK || !strings.Contains(res.body, "data-zone-list") {
		t.Error("dashboard for irrigation-users lacks the zones view")
	}
	if res := get(t, newHandler("", fixed{admin}), "/setup"); strings.Contains(res.body, "data-zone-list") {
		t.Error("dashboard shown outside the dashboard route")
	}
}

func TestPlanningAndSetupPagesRenderLocalizedFeatureViews(t *testing.T) {
	tests := []struct {
		path, language string
		want           []string
	}{
		{"/sequences", "de", []string{"planning-page", "data-kind=\"sequences\"", "Schritt hinzufügen", "Ausführungsreihenfolge"}},
		{"/sequences", "en", []string{"planning-page", "data-kind=\"sequences\"", "Add step", "execution order"}},
		{"/schedules", "de", []string{"planning-page", "data-kind=\"schedules\"", "Wochentage", "Zeitzone des Zeitplaners nicht verfügbar", "planning-confirm-dialog"}},
		{"/schedules", "en", []string{"planning-page", "data-kind=\"schedules\"", "Weekdays", "scheduler time zone unavailable", "planning-confirm-dialog"}},
		{"/setup", "de", []string{"setup-page", `role="tablist"`, "Anlage", "Zonen", "Wetter", "Sensoren", "Bewässerung", "Daten &amp; Wartung", `data-setup-panel="system"`, "Wetterkonfiguration", "Saisonale Faktoren", "Datenexport", "setup-confirm-dialog", "setup-control-dialog", "Steuerung bearbeiten", "Gerät prüfen", "Zone erst stoppen"}},
		{"/setup", "en", []string{"setup-page", `role="tablist"`, "System", "Zones", "Weather", "Sensors", "Irrigation", "Data &amp; maintenance", `data-setup-panel="system"`, "Weather configuration", "Seasonal factors", "Data export", "setup-confirm-dialog", "setup-control-dialog", "Edit control", "Check device", "Stop the zone first"}},
	}
	for _, tc := range tests {
		res := get(t, newHandler("/irrigation", fixed{admin}), "/irrigation"+tc.path, "Accept-Language", tc.language)
		if res.code != http.StatusOK {
			t.Fatalf("%s (%s): %d", tc.path, tc.language, res.code)
		}
		for _, want := range tc.want {
			if !strings.Contains(res.body, want) {
				t.Errorf("%s (%s): missing %q", tc.path, tc.language, want)
			}
		}
		if strings.Contains(res.body, "page.placeholder") {
			t.Errorf("%s (%s) still renders the placeholder", tc.path, tc.language)
		}
		if dup := duplicateAttribute(res.body); dup != "" {
			t.Errorf("%s (%s): attribute %s set twice on one element", tc.path, tc.language, dup)
		}
	}
	userSequences := get(t, newHandler("", fixed{user}), "/sequences")
	if !strings.Contains(userSequences.body, `data-admin="false"`) {
		t.Error("sequence page does not convey read-only role")
	}
	if userSchedules := get(t, newHandler("", fixed{user}), "/schedules"); !strings.Contains(userSchedules.body, `data-admin="false"`) {
		t.Error("schedule page does not convey read-only role")
	}
	// irrigation-users get no create button at all (A07, A09).
	for _, path := range []string{"/sequences", "/schedules"} {
		if res := get(t, newHandler("", fixed{user}), path); strings.Contains(res.body, " data-create>") {
			t.Errorf("%s offers a create button to irrigation-users", path)
		}
		if res := get(t, newHandler("", fixed{admin}), path); !strings.Contains(res.body, " data-create>") {
			t.Errorf("%s offers no create button to admins", path)
		}
	}
}

func TestSetupZoneTabLayout(t *testing.T) {
	for _, lang := range []struct{ code, tab, hint string }{
		{"de", "Zonen", "Kein Ventil"},
		{"en", "Zones", "No valve"},
	} {
		res := get(t, newHandler("/irrigation", fixed{admin}), "/irrigation/setup", "Accept-Language", lang.code)
		previous := -1
		for _, id := range []string{"system", "zones", "weather", "sensors", "irrigation", "maintenance"} {
			tab := `data-setup-tab="` + id + `"`
			index := strings.Index(res.body, tab)
			if strings.Count(res.body, tab) != 1 || index <= previous {
				t.Fatalf("%s: tab %s missing or out of order", lang.code, id)
			}
			previous = index
		}
		for _, want := range []string{
			`data-setup-tab="zones">` + lang.tab + `</button>`,
			`data-no-valve="` + lang.hint + `"`,
			`id="setup-panel-zones" aria-labelledby="setup-tab-zones" data-setup-panel="zones" hidden`,
		} {
			if !strings.Contains(res.body, want) {
				t.Errorf("%s: missing %q", lang.code, want)
			}
		}
		zones := strings.Index(res.body, `data-setup-panel="zones"`)
		weather := strings.Index(res.body, `data-setup-panel="weather"`)
		irrigation := strings.Index(res.body, `data-setup-panel="irrigation"`)
		maintenance := strings.Index(res.body, `data-setup-panel="maintenance"`)
		if zones < 0 || weather <= zones || irrigation <= weather || maintenance <= irrigation {
			t.Fatalf("%s: panels missing or out of order", lang.code)
		}
		for _, marker := range []string{`data-add-zone`, `data-zone-create`, `data-zones aria-busy`, `data-zone-names-save`} {
			if !strings.Contains(res.body[zones:weather], marker) || strings.Contains(res.body[irrigation:maintenance], marker) {
				t.Errorf("%s: %s not exclusively in zones panel", lang.code, marker)
			}
		}
		for _, marker := range []string{`data-winter`, `data-seasonal-form`, `data-daily-form`} {
			if !strings.Contains(res.body[irrigation:maintenance], marker) {
				t.Errorf("%s: %s missing in irrigation panel", lang.code, marker)
			}
		}
		visibility := strings.Index(res.body, `/static/zone-visibility.js`)
		setup := strings.Index(res.body, `/static/setup.js`)
		if visibility < 0 || setup <= visibility {
			t.Errorf("%s: zone visibility must load before setup", lang.code)
		}
	}
}

// Scripts in the body would run again with every boosted navigation.
func TestPageScriptsLoadedOnceInShell(t *testing.T) {
	for _, path := range []string{"/", "/sequences", "/schedules", "/setup"} {
		res := get(t, newHandler("/irrigation", fixed{admin}), "/irrigation"+path)
		headEnd := strings.Index(res.body, "</head>")
		if res.code != http.StatusOK || headEnd < 0 {
			t.Fatalf("%s: invalid response %d", path, res.code)
		}
		previous := -1
		for _, script := range []string{"/static/initial-data.js", "/static/schedule-time.js", "/static/confirm-dialog.js", "/static/planning.js", "/static/zone-visibility.js", "/static/setup.js", "/static/services.js"} {
			index := strings.Index(res.body, script)
			if strings.Count(res.body, script) != 1 || index <= previous || index >= headEnd {
				t.Errorf("%s: %s must occur once in the head in dependency order", path, script)
			}
			previous = index
		}
	}
}

func TestDashboardPrioritizesRainWarningAndCollapsesForecasts(t *testing.T) {
	res := get(t, newHandler("", fixed{admin}), "/")
	if res.code != http.StatusOK {
		t.Fatalf("dashboard: %d", res.code)
	}
	warning := strings.Index(res.body, `data-part="rain-warning"`)
	weather := strings.Index(res.body, `class="weather-grid"`)
	if warning < 0 || weather < 0 || warning > weather {
		t.Error("rain warning should appear before the weather details")
	}
	for _, forecast := range []string{`<details class="forecast-summary">`, `<details class="daily-forecast">`} {
		if !strings.Contains(res.body, forecast) {
			t.Errorf("dashboard is missing collapsed forecast %s", forecast)
		}
	}
	if strings.Contains(res.body, `<details class="forecast-summary" open>`) ||
		strings.Contains(res.body, `<details class="daily-forecast" open>`) {
		t.Error("forecast details should be collapsed by default")
	}
}

func TestLogsHelpAndAPIDocumentation(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, fixed{admin})
		for _, tc := range []struct {
			path, language string
			want           []string
		}{
			{"/logs", "de", []string{"logs-query", "logs-actions", "data-log-list", "Alle 5 Sekunden", "Die Suche durchsucht nur die geladenen Zeilen"}},
			{"/logs", "en", []string{"logs-query", "logs-actions", "data-log-list", "Every 5 seconds", "Search only covers the loaded lines"}},
			{"/help", "de", []string{`details class="panel help-topic" open`, "Loxone-Einrichtung", "/dev/sps/io/", "MQTT-Einrichtung", "/moisture/zone/", "Port 8030", "Fehlerbehebung", "/api-docs"}},
			{"/help", "en", []string{`details class="panel help-topic" open`, "Loxone setup", "/dev/sps/io/", "MQTT setup", "/moisture/zone/", "port 8030", "Troubleshooting", "/api-docs"}},
			{"/api-docs", "de", []string{"swagger-document", "OpenAPI-Datei", "tatsächlich implementierten Backend-Routen"}},
			{"/api-docs", "en", []string{"swagger-document", "OpenAPI file", "implemented backend routes"}},
		} {
			res := get(t, h, base+tc.path, "Accept-Language", tc.language)
			if res.code != http.StatusOK {
				t.Fatalf("%s (%s): %d", tc.path, tc.language, res.code)
			}
			for _, want := range tc.want {
				if !strings.Contains(res.body, want) {
					t.Errorf("%s (%s): missing %q", tc.path, tc.language, want)
				}
			}
			if tc.path == "/api-docs" && !strings.Contains(res.body, `body hx-boost="false"`) {
				t.Errorf("%s (%s) must be a full navigation to keep the scoped CSP", tc.path, tc.language)
			}
			if tc.path == "/help" && strings.Count(res.body, `<details class="panel help-topic"`) != 6 {
				t.Errorf("%s (%s) must render six collapsible help topics", tc.path, tc.language)
			}
			if strings.Contains(res.body, "page.placeholder") {
				t.Errorf("%s (%s) still renders the placeholder", tc.path, tc.language)
			}
		}

		res := get(t, h, base+"/docs/swagger-ui.html")
		if res.code != http.StatusOK || !strings.Contains(res.body, "swagger-document") {
			t.Errorf("%s/docs/swagger-ui.html: %d", base, res.code)
		}
		// Swagger UI runs from the viewer's own files under the CSP of
		// every other page (O-43): no external origin, no inline code.
		if csp := res.header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") ||
			!strings.Contains(csp, "style-src 'self';") || strings.Contains(csp, "http") || strings.Contains(csp, "unsafe") {
			t.Errorf("%s/docs/swagger-ui.html: CSP %q", base, csp)
		}
		for _, asset := range []string{base + "/static/swagger-ui-bundle.js?v=", base + "/static/swagger-ui.css?v="} {
			if !strings.Contains(res.body, asset) {
				t.Errorf("%s/docs/swagger-ui.html: missing local asset %s", base, asset)
			}
		}
		if strings.Contains(res.body, "unpkg.com") {
			t.Errorf("%s/docs/swagger-ui.html refers to an external origin", base)
		}
		document, err := api.Specification.ReadFile("openapi.yaml")
		if err != nil {
			t.Fatal(err)
		}
		res = get(t, h, base+"/docs/openapi.yaml")
		if res.code != http.StatusOK || !strings.HasPrefix(res.body, "openapi: 3.0.3") ||
			res.header.Get("Content-Type") != "application/yaml; charset=utf-8" {
			t.Errorf("%s/docs/openapi.yaml: %d %q", base, res.code, res.header.Get("Content-Type"))
		}
		if res.body != string(document) {
			t.Errorf("%s/docs/openapi.yaml: response differs from the embedded document", base)
		}

		userHandler := newHandler(base, fixed{user})
		if help := get(t, userHandler, base+"/help"); !strings.Contains(help.body, "nur für Administratoren") ||
			strings.Contains(help.body, `href="`+base+`/api-docs"`) {
			t.Errorf("%s/help exposes administrator-only API documentation", base)
		}
		for _, path := range []string{"/api-docs", "/docs/swagger-ui.html", "/docs/openapi.yaml"} {
			if res := get(t, userHandler, base+path); res.code != http.StatusForbidden {
				t.Errorf("%s as irrigation-users: %d, want 403", path, res.code)
			}
		}
	}
}

// duplicateAttribute returns an attribute that a start tag sets twice; the
// browser keeps only the first.
func duplicateAttribute(body string) string {
	tag := regexp.MustCompile(`<[a-z][^>]*>`)
	attr := regexp.MustCompile(`\s([a-z][a-z0-9-]*)=`)
	for _, start := range tag.FindAllString(body, -1) {
		seen := map[string]bool{}
		for _, m := range attr.FindAllStringSubmatch(start, -1) {
			if seen[m[1]] {
				return m[1]
			}
			seen[m[1]] = true
		}
	}
	return ""
}

// irrigation-users see no admin entries and get 403 on admin pages without
// any of their content (11.10).
func TestUserRole(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, fixed{user})
		res := get(t, h, base+"/")
		if res.code != http.StatusOK {
			t.Fatalf("dashboard: %d", res.code)
		}
		for _, hidden := range []string{"Einstellungen", `href="/setup"`, `href="/logs"`, `href="/api-docs"`} {
			if strings.Contains(res.body, hidden) {
				t.Errorf("dashboard of irrigation-users shows %s", hidden)
			}
		}
		if !strings.Contains(res.body, "irrigation-users") {
			t.Error("role missing in the user menu")
		}
		for _, p := range pages {
			res := get(t, h, base+p.Path)
			want := http.StatusOK
			if p.AdminOnly {
				want = http.StatusForbidden
			}
			if res.code != want {
				t.Errorf("%s as irrigation-users: %d, want %d", p.Path, res.code, want)
			}
			if p.AdminOnly && strings.Contains(res.body, "Schritt") {
				t.Errorf("%s: 403 page shows the page content", p.Path)
			}
		}
	}
}

func TestNoRole(t *testing.T) {
	h := newHandler("", fixed{norol})
	res := get(t, h, "/")
	if res.code != http.StatusForbidden || !strings.Contains(res.body, "Kein Zugriff") {
		t.Fatalf("no role: %d", res.code)
	}
	if strings.Contains(res.body, `class="tb-groups"`) {
		t.Error("navigation shown without role")
	}
	if !strings.Contains(res.body, "Abmelden") {
		t.Error("sign-out missing on the no-access page (11.10)")
	}
}

func TestNavigationMarksCurrent(t *testing.T) {
	h := newHandler("", fixed{admin})
	res := get(t, h, "/schedules")
	for _, want := range []string{
		`<a class="tb-group" href="/sequences" aria-current="true">Planung</a>`,
		`<a class="subnav-item" href="/schedules" aria-current="page">Zeitpläne</a>`,
		`<a class="subnav-item" href="/sequences">Sequenzen</a>`,
		`<a class="tb-group" href="/">Übersicht</a>`,
	} {
		if !strings.Contains(res.body, want) {
			t.Errorf("missing %s", want)
		}
	}
	res = get(t, h, "/")
	if !strings.Contains(res.body, `<a class="tb-group" href="/" aria-current="page">Übersicht</a>`) {
		t.Error("group link of the current page not marked as page")
	}
	// The help group of irrigation-users has one page: no second row.
	res = get(t, newHandler("", fixed{user}), "/help")
	if strings.Contains(res.body, `class="subnav"`) {
		t.Error("second row for a group with one page")
	}
}

func TestNotFound(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, fixed{admin})
		res := get(t, h, base+"/no-such-page")
		if res.code != http.StatusNotFound || !strings.Contains(res.body, "Seite nicht gefunden") {
			t.Errorf("base %q: %d", base, res.code)
		}
		res = get(t, h, base+"/mqtt")
		if res.code != http.StatusNotFound {
			t.Errorf("base %q MQTT view should not exist: %d", base, res.code)
		}
	}
	// Outside the base path there is nothing but /healthz.
	h := newHandler("/irrigation", fixed{admin})
	if res := get(t, h, "/rain"); res.code != http.StatusNotFound {
		t.Errorf("/rain outside the base path: %d", res.code)
	}
	if res := get(t, h, "/irrigation"); res.code != http.StatusMovedPermanently || res.header.Get("Location") != "/irrigation/" {
		t.Errorf("base path without slash: %d %s", res.code, res.header.Get("Location"))
	}
}

func TestLanguageFromBrowser(t *testing.T) {
	h := newHandler("", fixed{admin})
	res := get(t, h, "/", "Accept-Language", "en-GB,en;q=0.9,de;q=0.5")
	if !strings.Contains(res.body, `<html lang="en"`) || !strings.Contains(res.body, "Sign out") ||
		!strings.Contains(res.body, ">Settings</a>") || res.header.Get("Content-Language") != "en" {
		t.Error("English not chosen from Accept-Language")
	}
	if !strings.Contains(res.body, `value="en" lang="en" aria-pressed="true"`) {
		t.Error("language switch does not mark English")
	}
	res = get(t, h, "/", "Accept-Language", "fr")
	if !strings.Contains(res.body, `<html lang="de"`) {
		t.Error("German is not the default")
	}
	res = get(t, h, "/", "Accept-Language", "de", "Cookie", i18n.CookieName+"=en")
	if !strings.Contains(res.body, `<html lang="en"`) {
		t.Error("the stored choice does not win over the browser")
	}
}

func TestLanguageSwitch(t *testing.T) {
	for _, base := range basePaths {
		for _, tt := range []struct{ ret, want string }{
			{"/schedules?x=1", base + "/schedules?x=1"},
			{"//evil.example/", base + "/"},
			{`/\evil.example`, base + "/"},
			{"https://evil.example/", base + "/"},
			{"", base + "/"},
		} {
			h := newHandler(base, auth.Pending{})
			form := url.Values{"lang": {"en"}, "return": {tt.ret}}
			r := httptest.NewRequest(http.MethodPost, base+"/language", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusSeeOther || w.Header().Get("Location") != tt.want {
				t.Errorf("base %q return %q: %d %s, want %s", base, tt.ret, w.Code, w.Header().Get("Location"), tt.want)
			}
			cookies := w.Result().Cookies()
			if len(cookies) != 1 || cookies[0].Name != i18n.CookieName || cookies[0].Value != "en" ||
				cookies[0].Path != base+"/" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
				t.Errorf("base %q: cookie %+v", base, cookies)
			}
		}
	}
	h := newHandler("", auth.Pending{})
	r := httptest.NewRequest(http.MethodPost, "/language", strings.NewReader("lang=fr"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown language: %d", w.Code)
	}
}

func TestLanguageSwitchRequiresCSRFForSignedInUsers(t *testing.T) {
	h := newHandler("", fixed{admin})
	r := httptest.NewRequest(http.MethodPost, "/language", strings.NewReader("lang=en"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF token: %d, want 403", w.Code)
	}

	r = httptest.NewRequest(http.MethodPost, "/language", strings.NewReader("lang=en&csrf_token=csrf-a"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("valid CSRF token: %d, want 303", w.Code)
	}
}

func TestStaticAndHeaders(t *testing.T) {
	for _, base := range basePaths {
		h := newHandler(base, auth.Pending{})
		for _, file := range []string{"app.css", "app.js", "dashboard.js", "planning.js", "setup.js", "schedule-time.js", "confirm-dialog.js", "rain-forecast.js", "theme.js", "htmx.min.js", "favicon.svg", "geist-latin.woff2", "geist-OFL.txt", "HTMX-LICENSE.txt", "logs.js", "swagger.js", "swagger-ui-bundle.js", "swagger-ui.css", "SWAGGER-UI-LICENSE.txt"} {
			res := get(t, h, base+"/static/"+file+"?v=1")
			if res.code != http.StatusOK || !strings.Contains(res.header.Get("Cache-Control"), "immutable") {
				t.Errorf("%s: %d %s", file, res.code, res.header.Get("Cache-Control"))
			}
		}
		res := get(t, h, base+"/")
		if csp := res.header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("CSP: %s", csp)
		}
		if res.header.Get("X-Content-Type-Options") != "nosniff" || res.header.Get("Cache-Control") != "no-store" {
			t.Error("hardening headers missing")
		}
	}
}

// Names from Keycloak are escaped like all data (11.6).
func TestEscaping(t *testing.T) {
	evil := &auth.Identity{Name: `<script>alert(1)</script>`, Roles: []auth.Role{auth.RoleUser}}
	res := get(t, newHandler("", fixed{evil}), "/")
	if strings.Contains(res.body, "<script>alert") {
		t.Error("display name not escaped")
	}
}

func TestAssetVersion(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	if assetVersion("2026.12.09", start) != "2026.12.09" {
		t.Error("release version not used")
	}
	if v := assetVersion("dev", start); v == "dev" || v == "" {
		t.Errorf("development build: %q", v)
	}
}
