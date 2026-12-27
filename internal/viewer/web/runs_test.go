// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

// testRuns has one run of every kind and outcome, newest first; it is
// 13:00 in Vienna (dashboardTime).
const testRuns = `{"success":true,"runs":[
	{"id":"r1","kind":"schedule","sequence_id":7,"state":"running","trigger_type":"schedule","trigger_source":"schedule_3",
	 "started_at":"2026-12-09T11:48:00Z","finished_at":null,"steps":[
		{"zone_id":1,"duration_seconds":600,"state":"done","start_feedback":"confirmed","stop_feedback":"confirmed","device_confirmed":true},
		{"zone_id":2,"duration_seconds":300,"state":"running","start_feedback":"unconfirmed","stop_feedback":""}]},
	{"id":"r2","kind":"manual","state":"aborted","trigger_type":"manual","trigger_source":"web_ui","reason":"Zone 1 gestoppt",
	 "started_at":"2026-12-09T09:00:00Z","finished_at":"2026-12-09T09:00:20Z","steps":[{"zone_id":1,"duration_seconds":600,"state":"aborted"}]},
	{"id":"r3","kind":"daily_check","state":"completed","trigger_type":"daily_check","trigger_source":"automatic",
	 "reason":"Automatische Bewässerung wegen Wetterbedingungen oder fehlender Wetterdaten übersprungen",
	 "started_at":"2026-12-09T05:00:00Z","finished_at":"2026-12-09T05:00:01Z","steps":[],
	 "result":{"sequenceRun":null,"zonesWatered":[],"zonesSkipped":[{"id":1,"name":"Rasen","reason":"Feuchtigkeit 60% über Schwellwert 40%"},{"id":9,"name":"Altes Beet","reason":"Noch über Schwellwert"}]}},
	{"id":"r4","kind":"sequence","sequence_id":7,"state":"partially_failed","trigger_type":"sequence","trigger_source":"manual_start",
	 "reason":"Mindestens ein Schritt fehlgeschlagen",
	 "started_at":"2026-12-08T05:00:00Z","finished_at":"2026-12-08T06:05:00Z","steps":[
		{"zone_id":1,"duration_seconds":600,"state":"done"},
		{"zone_id":2,"duration_seconds":600,"state":"failed","error":"Interlock: Zone \"Rasen\" konnte nicht ausgeschaltet werden: Abschalten vom Gerät nicht bestätigt"}]},
	{"id":"r5","kind":"sequence","sequence_id":8,"state":"interrupted","trigger_type":"manual","trigger_source":"schedule_4_manual",
	 "reason":"Backend-Neustart; nicht fortgesetzt",
	 "started_at":"2026-12-07T05:00:00Z","finished_at":"2026-12-07T05:10:00Z","steps":[{"zone_id":5,"duration_seconds":600,"state":"interrupted"}]},
	{"id":"r6","kind":"manual","state":"failed","trigger_type":"mqtt","trigger_source":"mqtt_command","reason":"Kein Schritt erfolgreich abgeschlossen",
	 "started_at":"2026-12-06T05:00:00Z","finished_at":"2026-12-06T05:00:00Z","steps":[{"zone_id":2,"duration_seconds":600,"state":"failed","error":"Zone \"<b>Beet</b>\" konnte nicht eingeschaltet werden: dial tcp: timeout"}]},
	{"id":"r7","kind":"moisture","state":"completed","trigger_type":"auto_water","trigger_source":"moisture_based",
	 "started_at":"2026-12-05T05:00:00Z","finished_at":"2026-12-05T05:10:00Z","steps":[{"zone_id":2,"duration_seconds":600,"state":"done"}]}
]}`

func runsBackend(t *testing.T, answers map[string]string) *fakeBackend {
	all := map[string]string{
		"/api/runs":      testRuns,
		"/api/zones":     `[{"id":1,"name":"Rasen"},{"id":2,"name":"<b>Beet</b>"},{"id":5,"name":null}]`,
		"/api/sequences": `[{"id":7,"name":"Morgens"}]`,
		"/api/schedules": `[{"id":3,"name":"Werktags"},{"id":4,"name":"Wochenende"}]`,
	}
	for path, answer := range answers {
		all[path] = answer
	}
	return newFakeBackend(t, all)
}

// runTexts are the summary and the zones of every run on the page.
func runTexts(body string) []string {
	var out []string
	for _, piece := range strings.Split(body, `<details class="run"`)[1:] {
		piece, _, _ = strings.Cut(piece, "</details>")
		out = append(out, plain("<x "+piece))
	}
	return out
}

func TestRunsArriveWithThePage(t *testing.T) {
	backend := runsBackend(t, nil)
	want := map[string][]string{
		"de": {
			"09.12.26, 12:48 Zeitplan „Werktags“ Sequenz „Morgens“ · Rasen, <b>Beet</b> Gesamtdauer: seit 12 Min. Läuft " +
				"Rasen Geplant: 10 Min. Abgeschlossen Ein- und Ausschalten vom Gerät bestätigt. " +
				"<b>Beet</b> Geplant: 5 Min. Läuft Das Gerät hat das Einschalten nicht bestätigt.",
			"09.12.26, 10:00 Manuell Rasen Zone „Rasen“ gestoppt Gesamtdauer: unter 1 Min. Abgebrochen Rasen Geplant: 10 Min. Abgebrochen",
			"09.12.26, 06:00 Tägliche Bewässerungsprüfung Rasen, Altes Beet Wegen Wetter oder fehlender Wetterdaten übersprungen Gesamtdauer: unter 1 Min. Entfallen " +
				"Rasen Geplant: — Übersprungen Feuchtigkeit 60 % über Schwellwert 40 % Altes Beet Geplant: — Übersprungen Noch über dem Schwellwert",
			"08.12.26, 06:00 Sequenz „Morgens“, manuell Rasen, <b>Beet</b> Zone „Rasen“ ließ sich vorher nicht ausschalten: Abschalten vom Gerät nicht bestätigt Gesamtdauer: 1 Std. 05 Min. Teilweise fehlgeschlagen " +
				"Rasen Geplant: 10 Min. Abgeschlossen <b>Beet</b> Geplant: 10 Min. Fehlgeschlagen Zone „Rasen“ ließ sich vorher nicht ausschalten: Abschalten vom Gerät nicht bestätigt",
			"07.12.26, 06:00 Zeitplan „Wochenende“, manuell gestartet Sequenz „#8“ · Zone 5 Neustart des Backends, nicht fortgesetzt Gesamtdauer: 10 Min. Unterbrochen Zone 5 Geplant: 10 Min. Unterbrochen",
			"06.12.26, 06:00 Manuell über MQTT <b>Beet</b> Zone „<b>Beet</b>“ ließ sich nicht einschalten: dial tcp: timeout Gesamtdauer: unter 1 Min. Fehlgeschlagen " +
				"<b>Beet</b> Geplant: 10 Min. Fehlgeschlagen Zone „<b>Beet</b>“ ließ sich nicht einschalten: dial tcp: timeout",
			"05.12.26, 06:00 Feuchte-Automatik <b>Beet</b> Gesamtdauer: 10 Min. Abgeschlossen <b>Beet</b> Geplant: 10 Min. Abgeschlossen",
		},
		"en": {"", "09/12/2026, 10:00 Manual Rasen Zone “Rasen” stopped Total duration: under 1 min Stopped Rasen Planned: 10 min Stopped"},
	}
	for _, base := range basePaths {
		for _, id := range []*auth.Identity{admin, user} {
			h := backend.handler(base, id)
			for _, path := range []string{"/runs", "/fragments/runs"} {
				for lang, texts := range want {
					res := get(t, h, base+path, "Accept-Language", lang)
					if res.code != http.StatusOK || res.header.Get("Cache-Control") != "no-store" {
						t.Fatalf("%s%s: %d %q", base, path, res.code, res.header.Get("Cache-Control"))
					}
					if !strings.Contains(res.body, `data-section="runs" data-state="ready" data-running="true"`) {
						t.Errorf("%s: section is not ready and running", path)
					}
					got := runTexts(res.body)
					if len(got) != 7 {
						t.Fatalf("%s: %d runs", path, len(got))
					}
					for i, text := range texts {
						if text != "" && got[i] != text {
							t.Errorf("%s run %d:\n got %s\nwant %s", path, i, got[i], text)
						}
					}
				}
			}
		}
	}
}

func TestRunsFilter(t *testing.T) {
	h := runsBackend(t, nil).handler("", user)
	for query, want := range map[string]string{
		"":                            "r1 r2 r3 r4 r5 r6 r7",
		"?zone=1":                     "r1 r2 r3 r4",
		"?zone=9":                     "r3",
		"?result=skipped":             "r3",
		"?result=completed":           "r7",
		"?result=running":             "r1",
		"?zone=2&result=failed":       "r6",
		"?zone=77":                    "",
		"?zone=x&result=y&limit=-1":   "r1 r2 r3 r4 r5 r6 r7",
		"?zone=1&result=interrupted":  "",
		"?result=partially_failed":    "r4",
		"?limit=99999999999999999999": "r1 r2 r3 r4 r5 r6 r7",
	} {
		for _, path := range []string{"/runs", "/fragments/runs"} {
			body := get(t, h, path+query).body
			var ids []string
			for _, match := range regexp.MustCompile(`data-run="(r\d+)"`).FindAllStringSubmatch(body, -1) {
				ids = append(ids, match[1])
			}
			if got := strings.Join(ids, " "); got != want {
				t.Errorf("%s%s: %q, want %q", path, query, got, want)
			}
			if empty := strings.Contains(body, "Keine Läufe passen"); empty != (want == "") {
				t.Errorf("%s%s: empty text = %v", path, query, empty)
			}
		}
	}
	body := get(t, h, "/runs?zone=9&result=skipped").body
	for _, want := range []string{
		`<option value="9" selected>Altes Beet</option>`, `<option value="skipped" selected>Entfallen</option>`, `<option value="5">Zone 5</option>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("filter misses %s", want)
		}
	}
}

func TestRunsZoneFilterIsSortedByName(t *testing.T) {
	h := runsBackend(t, map[string]string{"/api/runs": `{"runs":[]}`, "/api/zones": `[
		{"id":1,"name":"Zone 10"},{"id":2,"name":"Zone 2"},{"id":3,"name":"Terrasse"},{"id":4,"name":"zone 1"},
		{"id":5,"name":"Übergang"},{"id":6,"name":"Äpfel"},{"id":7,"name":"Beet"},{"id":8,"name":" Rasen"},{"id":12,"name":null},{"id":9,"name":"Zone 02"}
	]`}).handler("", user)
	_, list, _ := strings.Cut(get(t, h, "/runs").body, `id="runs-zone"`)
	list, _, _ = strings.Cut(list, "</select>")
	want := "Alle Zonen Äpfel Beet Rasen Terrasse Übergang zone 1 Zone 2 Zone 02 Zone 10 Zone 12"
	if got := plain("<x " + list); got != want {
		t.Errorf("zones:\n got %s\nwant %s", got, want)
	}
}

func TestRunsAppearInSteps(t *testing.T) {
	var runs []string
	for i := range 120 {
		runs = append(runs, fmt.Sprintf(`{"id":"n%d","kind":"manual","state":"completed","steps":[{"zone_id":1,"state":"done"}]}`, i))
	}
	h := runsBackend(t, map[string]string{"/api/runs": `{"runs":[` + strings.Join(runs, ",") + `]}`}).handler("", user)
	for query, want := range map[string][2]any{"": {50, `data-runs-more="100"`}, "?limit=100": {100, `data-runs-more="150"`}, "?limit=150": {120, ""}} {
		body := get(t, h, "/runs"+query).body
		if got := len(runTexts(body)); got != want[0] {
			t.Errorf("%s: %d runs, want %d", query, got, want[0])
		}
		if more := want[1].(string); more == "" && strings.Contains(body, "data-runs-more") || !strings.Contains(body, more) {
			t.Errorf("%s: button for more runs, want %q", query, more)
		}
	}
}

func TestRunsWithoutData(t *testing.T) {
	for name, tc := range map[string]struct{ runs, state, text string }{
		"none":   {`{"success":true,"runs":[]}`, "ready", "Noch keine Läufe."},
		"failed": {"", "failed", "Nicht verfügbar"},
	} {
		h := runsBackend(t, map[string]string{"/api/runs": tc.runs}).handler("", user)
		res := get(t, h, "/runs")
		if res.code != http.StatusOK || !strings.Contains(res.body, `data-state="`+tc.state+`"`) || !strings.Contains(res.body, tc.text) {
			t.Errorf("%s: %d, state or text missing", name, res.code)
		}
		if !strings.Contains(res.body, "Abgeschlossene Läufe bleiben 30 Tage erhalten") {
			t.Errorf("%s: retention is not explained", name)
		}
		if code := get(t, h, "/fragments/runs").code; (code == http.StatusOK) != (tc.state == "ready") {
			t.Errorf("%s: fragment %d", name, code)
		}
	}
	// Names are optional.
	h := runsBackend(t, map[string]string{"/api/zones": "", "/api/sequences": "", "/api/schedules": ""}).handler("", user)
	if got := runTexts(get(t, h, "/runs").body); len(got) != 7 || !strings.Contains(got[0], "Zeitplan „#3“ Sequenz „#7“ · Zone 1, Zone 2") {
		t.Errorf("without names: %v", got)
	}
}

func TestRunsNeedAnIdentity(t *testing.T) {
	b := runsBackend(t, nil)
	if code := get(t, b.handler("", &auth.Identity{}), "/fragments/runs").code; code != http.StatusForbidden {
		t.Errorf("without role: %d", code)
	}
	if b.calls["/api/runs"] != 0 {
		t.Error("the backend was asked")
	}
}

// The translated texts must still exist in the backend; a changed text
// would silently appear untranslated.
func TestRunReasonsExistInTheBackend(t *testing.T) {
	var source strings.Builder
	for _, dir := range []string{"../../control", "../../irrigation", "../../weather"} {
		err := fs.WalkDir(os.DirFS(dir), ".", func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			content, err := os.ReadFile(dir + "/" + path)
			source.Write(content)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	keys := i18n.Keys(i18n.English)
	known := func(key string) {
		if !strings.Contains(" "+strings.Join(keys, " ")+" ", " runs.reason."+key+" ") {
			t.Errorf("no text for %s", key)
		}
	}
	for reason, key := range runReasons {
		if !strings.Contains(source.String(), `"`+reason+`"`) {
			t.Errorf("the backend has no text %q", reason)
		}
		known(key)
	}
	// The format of the backend and an example of its output.
	ctx := i18n.WithLang(context.Background(), i18n.English)
	for format, example := range map[string][2]string{
		`"Globalstopp (" + t.Source + ")"`:          {"Globalstopp (web_ui_stop_all)", "Global stop"},
		`"Zone %d gestoppt"`:                        {"", ""}, // RunsView.reason
		`"Wetterfaktor zu niedrig (%s%%)"`:          {"Wetterfaktor zu niedrig (0%)", "No demand by evapotranspiration and rain (0 %)"},
		`"Saisonaler Faktor zu niedrig (%s%%)"`:     {"Saisonaler Faktor zu niedrig (5%)", "Seasonal factor too low (5 %)"},
		`"Dauer zu kurz (%d Min < %d Min)"`:         {"Dauer zu kurz (1 Min < 2 Min)", "Adjusted duration too short (1 min, at least 2 min)"},
		`"Feuchtigkeit %d%% über Schwellwert %d%%"`: {"Feuchtigkeit 60% über Schwellwert 40%", "Moisture 60 % above threshold 40 %"},
		`"Keine gültige Feuchtigkeitsmessung (" + string(r.Status) + "): Standarddauer"`: {"Keine gültige Feuchtigkeitsmessung (stale): Standarddauer", "No valid moisture measurement, default duration used"},
		`"%d Zonen bewässert, %d übersprungen"`:                                          {"0 Zonen bewässert, 3 übersprungen", "0 zones watered, 3 skipped"},
		`"Interlock: Zone %q konnte nicht ausgeschaltet werden: %v"`:                     {`Interlock: Zone "A" konnte nicht ausgeschaltet werden: Zone "A" konnte nicht ausgeschaltet werden: Abschalten vom Gerät nicht bestätigt`, "Zone “A” could not be switched off beforehand: The device did not confirm switching off"},
		`"Zone %q konnte nicht eingeschaltet werden: %v"`:                                {`Zone "A" konnte nicht eingeschaltet werden: x`, "Zone “A” could not be switched on: x"},
		`"Zone %q konnte nicht ausgeschaltet werden: %v"`:                                {`Zone "A" konnte nicht ausgeschaltet werden: x`, "Zone “A” could not be switched off: x"},
		`"Vom Gerät nach %s von %s Minuten abgeschaltet"`:                                {"Vom Gerät nach 15:00 von 20:00 Minuten abgeschaltet", "Switched off by the device after 15:00 of 20:00 minutes"},
		`"Fehler: " + err.Error()`:                                                       {"Fehler: Zone nicht gefunden", "Error: Zone not found"},
	} {
		if !strings.Contains(source.String(), format) {
			t.Errorf("the backend has no text %s", format)
		}
		if got := reasonText(ctx, example[0]); got != example[1] {
			t.Errorf("%q = %q, want %q", example[0], got, example[1])
		}
	}
	for _, p := range runReasonPatterns {
		known(p.key)
	}
	if got := reasonText(ctx, "unbekannt"); got != "unbekannt" {
		t.Errorf("unknown text = %q", got)
	}
}

func TestRunReasonOfTheReport(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	v := RunsView{Now: time.Date(2026, 12, 27, 13, 0, 0, 0, loc)}
	const generic = "Wegen Wetter oder fehlender Wetterdaten übersprungen"
	for _, tc := range []struct{ reason, report, want string }{
		{reasonWeather, `{"weather":{"reason":"rain","rainForecastMm":8.44,"rainThresholdMm":5,"forecastDays":2}}`, "Regen erwartet: 8,4 mm in 2 Tagen, Schwelle 5 mm"},
		{reasonWeather, `{"weather":{"reason":"rain","rainForecastMm":5,"rainThresholdMm":5,"forecastDays":1}}`, "Regen erwartet: 5 mm in 24 Stunden, Schwelle 5 mm"},
		{reasonWeather, `{"weather":{"reason":"temperature","temperatureCelsius":-1.5,"minimumTemperatureCelsius":5}}`, "Zu kalt: -1,5 °C, Mindestwert 5 °C"},
		{reasonWeather, `{"weather":{"reason":"stale_data","staleAfter":"2026-12-27T06:00:00.000Z","outageGraceMinutes":120}}`, "Keine aktuellen Wetterdaten, letztes Update 27.12.26, 05:00"},
		{reasonWeather, `{"weather":{"reason":"no_data","staleAfter":null}}`, "Keine Wetterdaten vorhanden"},
		{reasonWeather, `{"weather":{"reason":"invalid_data"}}`, "Wetterdienst lieferte keine brauchbaren Werte"},
		{reasonWeather, `{"weather":{"reason":"invalid_settings"}}`, "Wetterregeln in den Einstellungen ungültig"},
		{reasonWeather, `{"weather":{"reason":"setup_incomplete"}}`, "Einrichtung nicht abgeschlossen"},
		{reasonWeather, `{"weather":{"reason":"something_new"}}`, generic},
		{reasonWeather, `{}`, generic}, // report of an older backend
		{reasonPaused, `{"pausedUntil":"2027-01-03T06:00:00+01:00"}`, "Automatik pausiert bis 03.01.27, 06:00"},
		{reasonPaused, `{}`, "Pause aktiv"},
	} {
		var run Run
		answer := fmt.Sprintf(`{"kind":"daily_check","state":"completed","reason":%q,"result":%s}`, tc.reason, tc.report)
		if err := json.Unmarshal([]byte(answer), &run); err != nil {
			t.Fatal(err)
		}
		if got := v.reason(i18n.WithLang(context.Background(), i18n.German), run); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.report, got, tc.want)
		}
	}
	// The zones do not repeat what the run explains.
	run := Run{}
	run.Result.V = runReport{Weather: &runWeather{Reason: "rain"}, ZonesSkipped: []runReportZone{{ID: 1, Reason: reasonWeather}, {ID: 2, Reason: "Noch über Schwellwert"}}}
	if z := run.zones(); z[0].Error != "" || z[1].Error != "Noch über Schwellwert" {
		t.Errorf("zones: %+v", z)
	}
}

func TestRunFactorText(t *testing.T) {
	ctx := i18n.WithLang(context.Background(), i18n.English)
	for answer, want := range map[string]string{
		`{}`: "",
		`{"factor":{"value":0.834,"source":"weather"}}`:                      "Duration factor: 83 % by evapotranspiration and rain",
		`{"factor":{"value":0.9,"source":"season"}}`:                         "Duration factor: 90 % by season",
		`{"factor":{"value":0.9,"source":"season","fallback":"stale_data"}}`: "Duration factor: 90 % by season, weather factor not available. The weather data are stale.",
	} {
		var run Run
		if err := json.Unmarshal([]byte(answer), &run); err != nil {
			t.Fatal(err)
		}
		if got := run.factor(ctx); got != want {
			t.Errorf("%s: %q, want %q", answer, got, want)
		}
	}
}
