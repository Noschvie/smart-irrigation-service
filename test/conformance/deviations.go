// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package conformance

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Deviation is a known, wanted difference between a backend and the target
// behaviour of the API specification. Tests assert the target behaviour;
// where a backend deviates, the test asserts the documented actual behaviour
// of that backend instead and the deviation shows up in the summary. A
// deviation is never adapted silently: removing an entry makes the
// affected tests expect the target behaviour.
type Deviation struct {
	ID       string
	Issue    string   // BE item or decision, e.g. "BE-02 (#2)"
	Summary  string   // actual behaviour of the deviating backends
	Target   string   // behaviour of the API specification / Go backend
	Backends []string // backends that show the actual behaviour
}

// deviations lists every expected deviation. IDs: BE-nn-... for the backend
// issues, E-nn-... for decisions, NEW-nn-... for findings without a BE item
// yet, NODE-nn-... for Node routes that do not work as intended.
var deviations = []Deviation{
	{
		ID: "BE-02-LOXONE-FAIL", Issue: "BE-02 (#2), E-03",
		Summary:  "Loxone answers HTTP 500: the start still returns 200 success:true and the zone is stored as active",
		Target:   "HTTP 502 with success:false and error; the zone stays inactive",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-NO-TARGET", Issue: "BE-02 (#2), BE-03 (#3)",
		Summary:  "Tasmota zone without topic: nothing is switched, the start returns 200 success:true",
		Target:   "HTTP 502 with success:false and error",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-UNCONFIRMED", Issue: "BE-02 (#2), E-03",
		Summary:  "Tasmota without feedback: success:true without any hint that the device did not confirm",
		Target:   "success:true with confirmed:false",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-STOP-FAIL", Issue: "BE-02 (#2), E-03",
		Summary:  "Loxone answers HTTP 500 to the stop: 200 success:true, the zone is stored as inactive",
		Target:   "HTTP 502 with success:false; stored state kept, valve_state uncertain",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-INTERLOCK", Issue: "BE-02 (#2)",
		Summary:  "the running zone cannot be switched off: the new zone still starts (200) and the old one is stored as inactive",
		Target:   "HTTP 502 with the interlock error; the new zone does not start, the old one stays active and uncertain",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-TASMOTA-STUCK", Issue: "BE-02 (#2), E-03",
		Summary:  "Tasmota reports the old state after ON: 200 success:true (any report counts as success)",
		Target:   "HTTP 502 with success:false; the zone stays inactive",
		Backends: []string{BackendNode},
	},
	{
		ID: "NODE-GENERIC-MQTT", Issue: "PO decision 2026-12-12",
		Summary:  "Node accepts generic MQTT control and ignores the requested method when creating zones",
		Target:   "HTTP 400 for generic MQTT zone creation or control updates",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-STOP-ALL-FAIL", Issue: "BE-02 (#2)",
		Summary:  "stop-all while Loxone answers HTTP 500: 200 success:true, the failure is not reported",
		Target:   "HTTP 502 with success:false and failed_zones",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-02-WS-ZONE-ERROR", Issue: "BE-02 (#2)",
		Summary:  "failed valve commands are not sent to WebSocket clients",
		Target:   "zone_error event with zone, phase, error and run",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-09-DAILY-PERIODS", Issue: "BE-09 (#9)",
		Summary:  "forecast.daily only: no period, coverage or availability; OpenWeatherMap placeholders 0 look like real 0 %",
		Target:   "forecast.dailyPeriods with start, end, kind, hours, available and rainProbability (null without values); dailyForecast[].precipitationProbabilityMax",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-10-SCHEDULER-TIMEZONES", Issue: "BE-10 (#10)",
		Summary:  "GET /scheduler/timezones does not exist (404): the effective scheduler time zones are not readable",
		Target:   "200 with weekly_schedules and daily_check as IANA identifiers (null if unknown)",
		Backends: []string{BackendNode},
	},
	{
		ID: "PAUSE", Issue: "#117",
		Summary:  "GET, POST and DELETE /settings/pause do not exist (404): the automations can only be stopped by the winter lock",
		Target:   "one pause of the automations with start and end",
		Backends: []string{BackendNode},
	},
	{
		ID: "WEATHER-FACTOR", Issue: "#115",
		Summary:  "no weather factor: GET /weather/irrigation-factor and /weather/reference-evapotranspiration do not exist (404), GET /settings/config has no evapotranspiration",
		Target:   "durations follow evapotranspiration minus rain if switched on, else the seasonal factor",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-11-RUNS", Issue: "BE-11 (#11), E-09",
		Summary:  "GET /runs and /runs/{id} do not exist (404); asynchronous sequence starts have no run_id",
		Target:   "persistent reconnect snapshot with distinct run IDs, progress, results and bounded history; additive run_id in sequence/schedule start responses",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-12-WEATHER-REASON", Issue: "BE-12 (#12)",
		Summary:  "GET /weather/status has no restriction: rain, temperature, invalid settings and missing or stale data cannot be told apart",
		Target:   "additive restriction with a stable reason, the values and thresholds of the rules, staleAfter and outageGraceMinutes",
		Backends: []string{BackendNode},
	},
	{
		ID: "NEW-01-TASMOTA-SUBSCRIBE", Issue: "new finding, no BE item yet",
		Summary:  "Tasmota feedback topics are subscribed only for devices known at MQTT connect; a device added later gets no feedback until the MQTT connection restarts",
		Target:   "feedback of a new Tasmota device is processed immediately",
		Backends: []string{BackendNode},
	},
	{
		ID: "NODE-01-CONTROL-METHODS", Issue: "Node route defect",
		Summary:  "GET /settings/control-methods answers HTTP 500 (HTML): the route uses an undefined MQTT config",
		Target:   "200 with methods, mqtt_connected and mqtt_enabled",
		Backends: []string{BackendNode},
	},
	{
		ID: "NODE-02-CONTROL-STATS", Issue: "Node route defect",
		Summary:  "GET /zones/control-stats is shadowed by GET /zones/{id} and answers 400",
		Target:   "200 with the number of zones per control method",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-03-CREATE", Issue: "BE-03 (#3)",
		Summary:  "POST /zones ignores control_method and stores every new zone as tasmota without topic",
		Target:   "control_method and target of the request are stored together",
		Backends: []string{BackendNode},
	},
	{
		ID: "E-05-NO-METHOD", Issue: "E-05, BE-03 (#3)",
		Summary:  "POST /zones without control_method creates a zone (200)",
		Target:   "HTTP 400; the old GUI can no longer create zones",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-03-INVALID", Issue: "BE-03 (#3), E-05",
		Summary:  "POST /zones without name answers HTTP 500 with the SQLite error text",
		Target:   "HTTP 400 with error",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-08-PARTIAL", Issue: "BE-08 (#8)",
		Summary:  "POST /seasonal-factors/bulk with an invalid value keeps the months before it changed",
		Target:   "HTTP 400 and no month changed",
		Backends: []string{BackendNode},
	},
	{
		ID: "MOISTURE-OPTION", Issue: "Global soil moisture option",
		Summary:  "Node has no global moisture setting or disabled moisture status",
		Target:   "Go exposes moisture.enabled (default true) and disables moisture processing when false",
		Backends: []string{BackendNode},
	},
	{
		ID: "TASMOTA-PULSE-TIME", Issue: "#114",
		Summary:  "Node has no expected PulseTime of the Tasmota relays",
		Target:   "Go exposes tasmota.pulseTimeMinutes (default 15, 1 to 1080)",
		Backends: []string{BackendNode},
	},
	{
		ID: "NOTIFICATIONS", Issue: "#116",
		Summary:  "Node has no notifications through Apprise",
		Target:   "Go exposes the notifications settings and POST /notifications/test",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-05-MOISTURE-STATUS", Issue: "BE-05 (#5)",
		Summary:  "zones have no moisture_status: a new zone reports moisture 0 like a measured value",
		Target:   "moisture_status tells valid, missing, stale or invalid; a new zone is missing until a measurement arrives",
		Backends: []string{BackendNode},
	},
	{
		ID: "NODE-03-VALIDATION", Issue: "Node route defect (E-10: intended behaviour)",
		Summary:  "POST /sequences stores steps with unknown zones or invalid durations; POST /schedules stores invalid days and times and answers HTTP 500 for enabled:true and unknown sequences",
		Target:   "HTTP 400 for invalid values; enabled accepts true/false and 0/1",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-01-SEQUENCE-RESTART", Issue: "BE-01 (#1)",
		Summary:  "a second start of a running sequence overwrites its run registration; stop-all aborts only the second run, the first one starts the next zone after its step",
		Target:   "stop-all aborts every run of the sequence; no zone starts afterwards",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-06-DAILY-CHECK-SEASON", Issue: "BE-06 (#6), E-07",
		Summary:  "a seasonal factor of 0 % still waters every zone of the daily check in single-zone mode for at least one minute",
		Target:   "factor 0 % (and below 10 %) waters no zone; the reason is logged",
		Backends: []string{BackendNode},
	},
	{
		ID: "BE-01-DAILY-CHECK", Issue: "BE-01 (#1)",
		Summary:  "stop-all does not abort the daily check in single-zone mode: it starts the next zone after the waiting time",
		Target:   "stop-all aborts the daily check; no zone starts afterwards",
		Backends: []string{BackendNode},
	},
}

var (
	deviationMu   sync.Mutex
	deviationHits = map[string][]string{} // ID -> tests
)

func lookupDeviation(id string) Deviation {
	for _, d := range deviations {
		if d.ID == id {
			return d
		}
	}
	panic(fmt.Sprintf("unknown deviation %q", id))
}

// Deviates reports whether the backend under test shows deviation id. If so,
// the test is marked, the deviation logged and the responses rs (if any)
// are flagged in the records for the OpenAPI check.
func (e *Env) Deviates(t *testing.T, id string, rs ...*Response) bool {
	t.Helper()
	d := lookupDeviation(id)
	if !slices.Contains(d.Backends, e.Backend) {
		return false
	}
	t.Logf("EXPECTED DEVIATION %s [%s]: %s (target: %s)", d.ID, d.Issue, d.Summary, d.Target)
	for _, r := range rs {
		if r != nil && r.rec != nil {
			r.rec.Deviations = append(r.rec.Deviations, id)
		}
	}
	deviationMu.Lock()
	if !slices.Contains(deviationHits[id], t.Name()) {
		deviationHits[id] = append(deviationHits[id], t.Name())
	}
	deviationMu.Unlock()
	return true
}

// deviationSummary lists the deviations seen in this run and those of the
// backend that no test exercised.
func deviationSummary(backend string) string {
	deviationMu.Lock()
	defer deviationMu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "Expected deviations of backend %q:\n", backend)
	ids := make([]string, 0, len(deviations))
	for _, d := range deviations {
		if slices.Contains(d.Backends, backend) {
			ids = append(ids, d.ID)
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		b.WriteString("  none\n")
	}
	for _, id := range ids {
		d := lookupDeviation(id)
		tests := deviationHits[id]
		state := "seen in " + strings.Join(tests, ", ")
		if len(tests) == 0 {
			state = "NOT EXERCISED"
		}
		fmt.Fprintf(&b, "  %-18s %-28s %s\n  %18s %s\n", id, d.Issue, d.Summary, "", state)
	}
	return b.String()
}
