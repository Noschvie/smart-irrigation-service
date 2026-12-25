// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

var (
	vienna        = time.FixedZone("CET", 3600)
	dashboardTime = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) // 13:00 in Vienna
)

// fakeBackend answers GET requests with the JSON text per path; a missing
// path is 503.
type fakeBackend struct {
	*httptest.Server
	mu      sync.Mutex
	answers map[string]string
	calls   map[string]int
}

func newFakeBackend(t *testing.T, answers map[string]string) *fakeBackend {
	t.Helper()
	b := &fakeBackend{answers: map[string]string{
		"/api/zones":                `[]`,
		"/api/settings/winter-mode": `{"enabled":false}`,
		"/api/settings/pause":       `{"active":false,"start":null,"end":null}`,
		"/api/settings/config":      `{"weather":{"rain":{"thresholdMm":2,"forecastDays":1}}}`,
		"/api/weather/status":       `{"status":"healthy","restriction":{"reason":"none"}}`,
		"/api/weather/complete":     `{"current":{},"forecast":{}}`,
	}, calls: map[string]int{}}
	for path, answer := range answers {
		b.answers[path] = answer
	}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.calls[r.URL.Path]++
		if b.answers[r.URL.Path] == "" || r.Method != http.MethodGet {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(b.answers[r.URL.Path]))
	}))
	t.Cleanup(b.Close)
	return b
}

func (b *fakeBackend) handler(base string, id *auth.Identity) http.Handler {
	return NewHandler(Dependencies{Auth: fixed{id}, BasePath: base, BackendURL: b.URL, Location: vienna,
		Now: func() time.Time { return dashboardTime }})
}

var (
	tags   = regexp.MustCompile(`<[^>]*>`)
	spaces = regexp.MustCompile(`\s+`)
)

// plain is the text of a piece of HTML.
func plain(s string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(html.UnescapeString(tags.ReplaceAllString(s, " ")), " "))
}

// part returns the HTML of an element with data-part up to the next one.
func part(t *testing.T, body, name string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, `data-part="`+name+`"`)
	if !ok {
		t.Fatalf("missing part %q", name)
	}
	rest, _, _ = strings.Cut(rest, `data-part="`)
	rest, _, _ = strings.Cut(rest, `</section>`)
	return "<x " + rest
}

const testZones = `[
	{"id":1,"name":"Rasen","is_active":1,"control_method":"loxone","loxone_output":"V1","moisture":0,"moisture_status":"valid","last_watered":"2026-12-09 12:30:00"},
	{"id":2,"name":"<b>Beet</b>","is_active":0,"control_method":"tasmota","tasmota_topic":"garden","moisture":41.26,"moisture_status":"stale","last_watered":"2026-12-09 08:00:00"},
	{"id":3,"name":null,"is_active":"0","valve_state":"uncertain","moisture":null,"last_watered":null},
	{"id":4,"name":"Alt","is_active":0,"control_method":"mqtt","loxone_output":"V1","tasmota_topic":"x"},
	{"id":5,"name":"Leer","is_active":false,"control_method":"loxone","loxone_output":"  "},
	{"id":6,"name":"Hecke","is_active":0,"control_method":"loxone","loxone_output":"V6","moisture":12,"moisture_status":"disabled","last_watered":"2026-12-06T10:00:00Z"}
]`

func TestDashboardArrivesWithZones(t *testing.T) {
	backend := newFakeBackend(t, map[string]string{"/api/zones": testZones, "/api/settings/winter-mode": `{"enabled":1}`})
	for _, base := range basePaths {
		for _, id := range []*auth.Identity{admin, user} {
			h := backend.handler(base, id)
			for _, path := range []string{"/", "/fragments/dashboard/zones"} {
				res := get(t, h, base+path, "Accept-Language", "de")
				if res.code != http.StatusOK || res.header.Get("Cache-Control") != "no-store" {
					t.Fatalf("%s%s: %d %q", base, path, res.code, res.header.Get("Cache-Control"))
				}
				if !strings.Contains(res.body, `data-section="zones" data-state="ready"`) {
					t.Errorf("%s: zones not ready", path)
				}
				zones := part(t, res.body, "zones")
				zones, _, _ = strings.Cut(zones, `<p class="field-hint"`)
				want := "Rasen Aktiv Gerade 💧 0% Stoppen " +
					"<b>Beet</b> Inaktiv Vor 5 Stunden 💧 41,3% · Daten möglicherweise veraltet Starten " +
					"Zone 3 Inaktiv Ventilzustand unklar Nie Keine Angabe Stoppen " +
					"Hecke Inaktiv Vor 3 Tagen Starten"
				if got := plain(zones); got != want {
					t.Errorf("%s zones:\n got %s\nwant %s", path, got, want)
				}
				for _, want := range []string{
					`aria-label="Bodenfeuchtigkeit: 💧 0%"`, `data-zone-action="stop" data-zone-id="1" data-zone-name="Rasen"`,
					`data-zone-action="stop" data-zone-id="3"`, `data-zone-action="start" data-zone-id="6"`,
				} {
					if !strings.Contains(zones, want) {
						t.Errorf("%s: missing %q", path, want)
					}
				}
				for _, secret := range []string{"garden", "V1", "loxone", "tasmota"} {
					if strings.Contains(zones, secret) {
						t.Errorf("%s: zone card names the valve %q", path, secret)
					}
				}
				if got := plain(part(t, res.body, "zones-updated")); !strings.HasPrefix(got, "Aktualisiert 13:00") {
					t.Errorf("updated: %s", got)
				}
				if winter := part(t, res.body, "winter"); !strings.Contains(winter, "Wintersperre ist aktiv") || strings.Contains(strings.SplitN(winter, ">", 2)[0], "hidden") {
					t.Errorf("winter notice: %s", winter)
				}
				link := `href="` + base + `/setup#zones" hx-boost="false">Zonen verwalten</a>`
				if got := strings.Contains(res.body, link) && strings.Contains(res.body, "2 Zonen ohne Ventil ausgeblendet."); got != id.IsAdmin() {
					t.Errorf("%s: hidden zones shown = %t for admin = %t", path, got, id.IsAdmin())
				}
			}
		}
	}
}

func TestDashboardEmptyZones(t *testing.T) {
	for _, tc := range []struct{ zones, lang, want, hidden string }{
		{`[]`, "en", "No zones configured.", ""},
		{`[{"id":1,"control_method":"mqtt"}]`, "en", "No zone with a valve configured.", "1 zone without a valve hidden."},
		{`[{"id":1,"control_method":"mqtt"}]`, "de", "Keine Zone mit Ventil konfiguriert.", "1 Zone ohne Ventil ausgeblendet."},
	} {
		h := newFakeBackend(t, map[string]string{"/api/zones": tc.zones}).handler("", admin)
		body := get(t, h, "/", "Accept-Language", tc.lang).body
		if !strings.Contains(part(t, body, "zones"), tc.want) {
			t.Errorf("%s (%s): missing %q", tc.zones, tc.lang, tc.want)
		}
		note := part(t, body, "hidden-zones")
		if hidden := strings.Contains(strings.SplitN(note, ">", 2)[0], "hidden"); hidden != (tc.hidden == "") || !strings.Contains(note, tc.hidden) {
			t.Errorf("%s: note %s", tc.zones, note)
		}
		if winter := part(t, body, "winter"); !strings.Contains(strings.SplitN(winter, ">", 2)[0], "hidden") {
			t.Errorf("winter notice shown: %s", winter)
		}
	}
}

func TestDashboardPause(t *testing.T) {
	hidden := func(s string) bool { return strings.Contains(strings.SplitN(s, ">", 2)[0], "hidden") }
	for _, tc := range []struct{ pause, lang, want string }{
		{`{"active":true,"start":"2026-12-09T12:00:00+01:00","end":"2026-12-10T12:00:00+01:00"}`, "de",
			"Pause bis 10.12.26, 12:00: Die Automatik startet nicht; manuelle Starts bleiben möglich. Pause beenden"},
		{`{"active":true,"start":"2026-12-09T11:00:00Z","end":"2026-12-10T11:00:00Z"}`, "en",
			"Paused until 10/12/2026, 12:00: the automation does not start; manual starts stay possible. End pause"},
		{`{"active":false,"start":"2026-12-24T06:00:00+01:00","end":"2026-12-27T18:30:00+01:00"}`, "de",
			"Pause geplant: 24.12.26, 06:00 bis 27.12.26, 18:30. Pause verwerfen"},
		{`{"active":false,"start":null,"end":null}`, "de", ""},
		{``, "de", ""}, // unknown
	} {
		// Both roles may pause (D3).
		for _, id := range []*auth.Identity{admin, user} {
			h := newFakeBackend(t, map[string]string{"/api/settings/pause": tc.pause}).handler("", id)
			for _, path := range []string{"/", "/fragments/dashboard/zones"} {
				body := get(t, h, path, "Accept-Language", tc.lang).body
				note, _, _ := strings.Cut(part(t, body, "pause"), `<div class="zone-grid"`)
				if got := plain(note); got != tc.want {
					t.Errorf("%s %s: %q, want %q", path, tc.pause, got, tc.want)
				}
				if hidden(note) != (tc.want == "") {
					t.Errorf("%s %s: hidden = %t", path, tc.pause, hidden(note))
				}
				if !strings.Contains(body, `data-dialog-open="pause-dialog"`) {
					t.Errorf("%s: no button for a pause", path)
				}
			}
		}
	}
	page := get(t, newFakeBackend(t, nil).handler("", user), "/", "Accept-Language", "de").body
	for _, want := range []string{`id="pause-dialog"`, `data-pause-hours="24"`, `data-pause-hours="48"`, `data-pause-hours="72"`,
		`data-pause-form hx-boost="false"`, `type="datetime-local"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page without %s", want)
		}
	}
}

func hourlyJSON(values ...string) string {
	var times []string
	for i := range values {
		times = append(times, fmt.Sprintf(`"2026-12-09T%02d:00"`, i))
	}
	return `{"time":[` + strings.Join(times, ",") + `],"precipitation":[` + strings.Join(values, ",") + `]}`
}

func repeat(value string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = value
	}
	return out
}

func TestDashboardWeather(t *testing.T) {
	complete := `{"current":{"temperature":18.04,"humidity":45,"windSpeed":3,"condition":"clear","emoji":"☀️"},
		"history":{"rainLast24h":0},"location":"Testgarten","provider":"test","timestamp":"2026-12-09T11:30:00.000Z",
		"forecast":{"rainAmountForecastMm":3,"daily":[1,2,3],"dailyPeriods":[
			{"start":"2026-12-09T11:00:00+01:00","end":"2026-12-10T11:00:00+01:00","hours":24,"available":true,"rainProbability":40},
			{"start":"2026-12-10T11:00:00+01:00","end":"2026-12-11T11:00:00+01:00","hours":24,"available":false,"rainProbability":null},
			{"start":"2026-12-11T11:00:00+01:00","end":"2026-12-12T11:00:00+01:00","hours":18,"available":true,"rainProbability":0}]},
		"forecastHourly":` + hourlyJSON(repeat("0.2", 24)...) + `}`
	backend := newFakeBackend(t, map[string]string{
		"/api/weather/complete": complete,
		"/api/weather/status":   `{"status":"healthy","restriction":{"reason":"rain","rainForecastMm":3,"rainThresholdMm":2.5}}`,
	})
	for _, tc := range []struct {
		lang string
		want map[string]string
	}{
		{"de", map[string]string{
			"weather-updated": "Wetterdatenstand: 09.12.26, 12:30",
			"rain-warning":    "Regenwarnung: 3,0 mm für den Prognosezeitraum von 1 Tagen (Schwelle: 2,0 mm).",
			"weather":         "☀️ 18 °C Klar Testgarten Luftfeuchtigkeit 45 % Wind 3 km/h Regen letzte 24 h 0 mm Regen letzte 48 h — Provider test Wetterregeln Regenprognose 3 mm erreicht oder überschreitet die Schwelle 2,5 mm.",
			"hourly":          "Summe: 4,8 mm · Leichter Niederschlag 00:00 0,2 mm 01:00 0,2 mm",
			"daily": "Nächste 24 h 09.12.26, 11:00 – 10.12.26, 11:00 40 % 24–48 h 10.12.26, 11:00 – 11.12.26, 11:00 Keine Angabe " +
				"48–72 h 11.12.26, 11:00 – 12.12.26, 11:00 0 % · unvollständige Daten",
		}},
		{"en", map[string]string{
			"weather-updated": "Weather data as of: 09/12/2026, 12:30",
			"rain-warning":    "3.0 mm",
			"hourly":          "4.8 mm",
		}},
	} {
		for _, path := range []string{"/", "/fragments/dashboard/weather"} {
			body := get(t, backend.handler("", user), path, "Accept-Language", tc.lang).body
			for name, want := range tc.want {
				if tc.lang == "en" && name == "weather-updated" {
					want = "09/12/2026, 12:30"
				}
				if got := plain(part(t, body, name)); !strings.Contains(got, want) {
					t.Errorf("%s %s %s:\n got %s\nwant %s", tc.lang, path, name, got, want)
				}
			}
			if strings.Contains(plain(part(t, body, "daily")), i18n.T(i18n.Lang(tc.lang), "dashboard.daily_unmarked")) {
				t.Error("rolling windows carry the note for unmarked values")
			}
		}
	}
}

// The irrigation factor appears once the weather factor is switched on
// (O-58).
func TestDashboardFactor(t *testing.T) {
	const balance = `"balance":{"available":true,"days":3,"referenceMm":5,"evapotranspirationMm":15.04,"rainMm":2.5}`
	for _, tc := range []struct{ name, answer, want string }{
		{"weather", `{"enabled":true,"percentage":83,"source":"weather","fallback":null,` + balance + `}`,
			"Bewässerungsfaktor: 83 % Verdunstung 15 mm, Regen 2,5 mm in den letzten 3 × 24 Stunden; Referenz 5 mm pro Tag."},
		{"fallback", `{"enabled":true,"percentage":90,"source":"season","fallback":"provider","balance":{"available":false,"rainMm":null}}`,
			"Bewässerungsfaktor: 90 % Es gilt der Saisonfaktor, der Wetterfaktor ist nicht verfügbar. Der Wetteranbieter liefert keine Verdunstungswerte."},
		{"locked month", `{"enabled":true,"percentage":0,"source":"season","fallback":null,` + balance + `}`,
			"Bewässerungsfaktor: 0 % Es gilt der Saisonfaktor: Der laufende Monat ist gesperrt."},
		{"off", `{"enabled":false,"percentage":90,"source":"season","fallback":null,` + balance + `}`, ""},
		{"no answer", "", ""},
	} {
		backend := newFakeBackend(t, map[string]string{"/api/weather/irrigation-factor": tc.answer})
		got := plain(part(t, get(t, backend.handler("", user), "/", "Accept-Language", "de").body, "weather"))
		if tc.want == "" && strings.Contains(got, "Bewässerungsfaktor") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %s, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDashboardWeatherGaps(t *testing.T) {
	missing := append(repeat("0.2", 23), "null")
	for _, tc := range []struct {
		name, complete, status, config string
		part, want, notWant            string
	}{
		{name: "missing hour is no zero", complete: `{"forecastHourly":` + hourlyJSON(missing...) + `}`,
			part: "hourly", want: "4.6 mm · Light", notWant: "0 mm"},
		{name: "partial sum", complete: `{"forecastHourly":` + hourlyJSON(missing...) + `}`, part: "hourly", want: "partial data"},
		{name: "hourly data are unavailable", complete: `{"current":{}}`, part: "hourly", want: "Hourly precipitation data"},
		{name: "node daily values", complete: `{"forecast":{"daily":[30,0,0]}}`, part: "daily", want: "Today 30 % Tomorrow 0 % Day after tomorrow 0 %"},
		{name: "no weather, rule stays", status: `{"status":"unavailable","restriction":{"reason":"no_data"}}`,
			part: "weather", want: "No valid weather data"},
		{name: "no weather", part: "weather", want: "Weather data are"},
		{name: "legacy rain amount", complete: `{"forecast":{"rainAmountNext24h":2}}`, part: "rain-warning", want: "2.0 mm"},
		{name: "below threshold", complete: `{"forecast":{"rainAmountForecastMm":1.9}}`, part: "rain-warning", want: "hidden></div>"},
		{name: "unknown threshold", complete: `{"forecast":{"rainAmountForecastMm":9}}`, config: `{}`, part: "rain-warning", want: "hidden></div>"},
		{name: "temperature", complete: `{}`, status: `{"restriction":{"reason":"temperature","temperatureCelsius":3.25,"minimumTemperatureCelsius":5}}`,
			part: "weather", want: "3.3 °C"},
		{name: "stale", complete: `{}`, status: `{"restriction":{"reason":"stale_data","staleAfter":"2026-12-09T10:00:00.000Z"}}`,
			part: "weather", want: "09/12/2026, 11:00"},
		{name: "unexpected types", complete: `{"current":{"temperature":"x"},"forecast":[],"history":null,"forecastHourly":7}`, part: "weather", want: "— "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answers := map[string]string{"/api/weather/complete": tc.complete}
			if tc.status != "" {
				answers["/api/weather/status"] = tc.status
			}
			if tc.config != "" {
				answers["/api/settings/config"] = tc.config
			}
			raw := part(t, get(t, newFakeBackend(t, answers).handler("", user), "/", "Accept-Language", "en").body, tc.part)
			if got := plain(raw); !strings.Contains(got, tc.want) && !strings.Contains(raw, tc.want) {
				t.Errorf("got %s, want %q", got, tc.want)
			}
			if tc.notWant != "" && strings.Contains(plain(raw), " "+tc.notWant) {
				t.Errorf("got %s, contains %q", plain(raw), tc.notWant)
			}
		})
	}
}

func TestRainForecastArrivesWithHours(t *testing.T) {
	rain := repeat("0", 24)
	rain[3], rain[5], rain[7] = "0.4", "6", "null"
	complete := `{"current":{"temperature":7.5,"humidity":80,"windSpeed":12},"location":"Garten","provider":"open-meteo",
		"timestamp":"2026-12-09T00:00:00Z","forecastHourly":` + strings.Replace(hourlyJSON(rain...), "{", `{"temperature":[5.5],`, 1) + `}`
	h := newFakeBackend(t, map[string]string{"/api/weather/complete": complete}).handler("/irrigation", user)
	for _, path := range []string{"/irrigation/rain", "/irrigation/fragments/dashboard/rain"} {
		body := get(t, h, path, "Accept-Language", "de").body
		for name, want := range map[string]string{
			"rain-updated":  "Aktualisiert: 13:00:00",
			"rain-source":   "Standort: Garten Provider: open-meteo Wetterdatenstand: 09.12.26, 01:00",
			"rain-current":  "Temperatur 7,5 °C Luftfeuchtigkeit 80 % Wind 12 km/h Summe 6,4 mm · unvollständige Daten",
			"rain-analysis": "Analyse: Summe 6,4 mm · Mäßiger Niederschlag · Erster Niederschlag ab 03:00 · stärkster Niederschlag 6,0 mm um 05:00 · unvollständige Daten",
			"rain-hours":    "00:00 0 mm — 5,5 °C — — 01:00 0 mm — — — —",
		} {
			if got := plain(part(t, body, name)); !strings.Contains(got, want) {
				t.Errorf("%s %s:\n got %s\nwant %s", path, name, got, want)
			}
		}
		if !strings.Contains(plain(part(t, body, "rain-hours")), "07:00 — ") {
			t.Error("a missing hour is not marked")
		}
	}
	for complete, want := range map[string]string{
		`{"current":{}}`: "hourly data are unavailable",
		`{"forecastHourly":` + hourlyJSON(repeat("0", 24)...) + `}`:    "Total 0.0 mm · No significant precipitation",
		`{"forecastHourly":` + hourlyJSON(repeat("null", 24)...) + `}`: "hourly data are unavailable",
		``: "Unavailable",
	} {
		body := get(t, newFakeBackend(t, map[string]string{"/api/weather/complete": complete}).handler("", user), "/rain", "Accept-Language", "en").body
		if got := plain(part(t, body, "rain-analysis")); !strings.Contains(strings.ToLower(got), strings.ToLower(want)) {
			t.Errorf("%.40s: %s, want %s", complete, got, want)
		}
	}
}

// Without the zones the fragment is an error, so the browser keeps the last
// state; the page itself still appears and says so.
func TestDashboardBackendFailure(t *testing.T) {
	h := newFakeBackend(t, map[string]string{"/api/zones": "", "/api/settings/winter-mode": ""}).handler("", admin)
	page := get(t, h, "/", "Accept-Language", "en")
	if page.code != http.StatusOK || !strings.Contains(page.body, `data-section="zones" data-state="failed"`) ||
		!strings.Contains(part(t, page.body, "zones"), "Unavailable") {
		t.Errorf("page = %d", page.code)
	}
	fragment := get(t, h, "/fragments/dashboard/zones")
	if fragment.code != http.StatusBadGateway || !strings.Contains(fragment.body, `"success":false`) {
		t.Errorf("fragment = %d %s", fragment.code, fragment.body)
	}
}

func TestDashboardFragmentsNeedAnIdentity(t *testing.T) {
	backend := newFakeBackend(t, nil)
	for _, path := range []string{"/fragments/dashboard/zones", "/fragments/dashboard/weather", "/fragments/dashboard/rain"} {
		h := NewHandler(Dependencies{Auth: anonymous{}, SignIn: signInStub{}, BackendURL: backend.URL})
		if res := get(t, h, path); res.code != http.StatusUnauthorized || res.header.Get("Location") != "" {
			t.Errorf("%s anonymous: %d", path, res.code)
		}
		if res := get(t, backend.handler("", norol), path); res.code != http.StatusForbidden {
			t.Errorf("%s without role: %d", path, res.code)
		}
	}
	if len(backend.calls) != 0 {
		t.Errorf("backend asked without access: %v", backend.calls)
	}
}

// A slow weather provider neither holds up the page nor is its request
// cancelled or repeated: the backend would count that as an outage.
func TestDashboardDoesNotWaitForSlowWeather(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		h := &handler{Dependencies: Dependencies{Now: time.Now, Location: time.UTC, BackendURL: "invalid"}}
		h.Logger = slog.New(slog.DiscardHandler)
		h.weather.timeout = weatherFetchTimeout
		h.weather.fetch = func(ctx context.Context) (weatherData, error) {
			calls.Add(1)
			select {
			case <-time.After(5 * time.Second):
				return weatherData{Provider: lenient[string]{"test", true}}, nil
			case <-ctx.Done():
				return weatherData{}, ctx.Err()
			}
		}
		request, leave := context.WithCancel(context.Background())
		started := time.Now()
		if view := h.loadWeather(request, pageWait); view.State != StatePending || time.Since(started) != pageWait {
			t.Errorf("page: %s after %s", view.State, time.Since(started))
		}
		leave()
		view := h.loadWeather(context.Background(), fragmentWait)
		if view.State != StateReady || view.Data.Provider.V != "test" || time.Since(started) != 5*time.Second {
			t.Errorf("fragment: %s after %s", view.State, time.Since(started))
		}
		if calls.Load() != 1 {
			t.Errorf("weather requested %d times", calls.Load())
		}
	})
}

func TestLenientValues(t *testing.T) {
	for raw, want := range map[string]lenient[float64]{
		`0`: {0, true}, `1.5`: {1.5, true}, `null`: {}, `"x"`: {}, `{}`: {},
	} {
		var got lenient[float64]
		if err := json.Unmarshal([]byte(raw), &got); err != nil || got != want {
			t.Errorf("%s: %v %v", raw, got, err)
		}
	}
	if stateOf(errors.New("x")) != StateFailed || stateOf(fmt.Errorf("x: %w", context.DeadlineExceeded)) != StatePending {
		t.Error("states of errors")
	}
}

func TestFormatNumber(t *testing.T) {
	for _, tc := range []struct {
		value  float64
		fixed  bool
		de, en string
	}{
		{0, false, "0", "0"}, {-0.04, false, "0", "0"}, {2, true, "2,0", "2.0"}, {4.8000000001, false, "4,8", "4.8"}, {-3.25, true, "-3,3", "-3.3"},
	} {
		if de, en := formatNumber(i18n.German, tc.value, tc.fixed), formatNumber(i18n.English, tc.value, tc.fixed); de != tc.de || en != tc.en {
			t.Errorf("%v: %s %s", tc.value, de, en)
		}
	}
}
