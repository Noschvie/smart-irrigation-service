// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"cmp"
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

func (v RunsView) matching() []Run {
	return slices.DeleteFunc(slices.Clone(v.Runs), func(r Run) bool { return !v.Filter.matches(r) })
}

func (v RunsView) shown() []Run {
	runs := v.matching()
	return runs[:min(len(runs), v.Filter.Limit)]
}

// running tells the browser to ask again soon, whatever the filter shows.
func (v RunsView) running() bool { return slices.ContainsFunc(v.Runs, Run.active) }

func (v RunsView) more() bool { return len(v.matching()) > v.Filter.Limit }

func (v RunsView) statusText(ctx context.Context) string {
	switch v.State {
	case StatePending:
		return text(ctx, "loading")
	case StateFailed:
		return text(ctx, "unavailable")
	}
	return i18n.Text(ctx, "runs.count", len(v.shown()), len(v.matching())) + " · " + text(ctx, "updated") + " " + v.Now.Format("15:04")
}

// emptyText replaces the runs when there are none to show.
func (v RunsView) emptyText(ctx context.Context) string {
	switch {
	case v.State != StateReady:
		return v.statusText(ctx)
	case len(v.Runs) == 0:
		return i18n.Text(ctx, "runs.empty")
	case len(v.matching()) == 0:
		return i18n.Text(ctx, "runs.no_match")
	}
	return ""
}

type runZoneOption struct {
	ID   int64
	Name string
}

// zoneOptions are the zones of the system and those that only the history
// still knows, sorted by name.
func (v RunsView) zoneOptions(ctx context.Context) []runZoneOption {
	names := map[int64]string{}
	for id := range v.Names.Zones {
		names[id] = v.Names.zone(ctx, RunStep{ZoneID: id})
	}
	for _, run := range v.Runs {
		for _, step := range run.zones() {
			if names[step.ZoneID] == "" {
				names[step.ZoneID] = v.Names.zone(ctx, step)
			}
		}
	}
	if id := v.Filter.Zone; id != 0 && names[id] == "" {
		names[id] = v.Names.zone(ctx, RunStep{ZoneID: id})
	}
	options := make([]runZoneOption, 0, len(names))
	for id, name := range names {
		options = append(options, runZoneOption{ID: id, Name: name})
	}
	slices.SortFunc(options, func(a, b runZoneOption) int {
		return cmp.Or(strings.Compare(nameOrder(a.Name), nameOrder(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return options
}

var (
	digits  = regexp.MustCompile(`\d+`)
	letters = strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss")
)

// nameOrder is the key to sort names as people expect: without regard to
// case, umlauts next to their vowels, and numbers by value ("Zone 2" before
// "Zone 10").
func nameOrder(name string) string {
	key := letters.Replace(strings.ToLower(strings.TrimSpace(name)))
	return digits.ReplaceAllStringFunc(key, func(number string) string {
		number = strings.TrimLeft(number, "0")
		return strings.Repeat("0", max(0, 20-len(number))) + number
	})
}

var scheduleSource = regexp.MustCompile(`^schedule_(\d+)(_manual)?$`)

// title names what started the run.
func (v RunsView) title(ctx context.Context, r Run) string {
	if match := scheduleSource.FindStringSubmatch(r.TriggerSource); match != nil {
		id, _ := strconv.ParseInt(match[1], 10, 64)
		name := cmp.Or(v.Names.Schedules[id], "#"+match[1])
		if match[2] != "" {
			return i18n.Text(ctx, "runs.trigger.schedule_manual", name)
		}
		return i18n.Text(ctx, "runs.trigger.schedule", name)
	}
	switch {
	case r.Kind == "manual" && r.TriggerType == "mqtt":
		return i18n.Text(ctx, "runs.trigger.mqtt")
	case r.Kind == "sequence":
		return i18n.Text(ctx, "runs.trigger.sequence", v.sequence(r))
	}
	return outcomeText(ctx, "trigger", r.Kind)
}

func (v RunsView) sequence(r Run) string {
	report := r.Result.V.SequenceRun
	id, name := r.SequenceID, ""
	if report != nil {
		name = report.Name
		id = cmp.Or(id, report.ID)
	}
	if id == 0 {
		return ""
	}
	return cmp.Or(v.Names.Sequences[id], name, "#"+strconv.FormatInt(id, 10))
}

// subtitle is the sequence, if the title does not name it, and the zones.
func (v RunsView) subtitle(ctx context.Context, r Run) string {
	var parts []string
	if name := v.sequence(r); name != "" && r.Kind != "sequence" {
		parts = append(parts, i18n.Text(ctx, "runs.sequence", name))
	} else if name != "" && scheduleSource.MatchString(r.TriggerSource) {
		parts = append(parts, i18n.Text(ctx, "runs.sequence", name))
	}
	var zones []string
	for _, step := range r.zones() {
		if name := v.Names.zone(ctx, step); !slices.Contains(zones, name) {
			zones = append(zones, name)
		}
	}
	if len(zones) > 0 {
		parts = append(parts, strings.Join(zones, ", "))
	}
	return strings.Join(parts, " · ")
}

func (v RunsView) started(ctx context.Context, r Run) string {
	return formatDateTime(i18n.From(ctx), r.StartedAt.V, v.Now.Location())
}

// duration is the time from the start to the end of the run, including
// preparation and pauses.
func (v RunsView) duration(ctx context.Context, r Run) string {
	from, ok := parseBackendTime(r.StartedAt.V, v.Now.Location())
	if !ok {
		return noValue
	}
	if r.active() {
		return i18n.Text(ctx, "runs.since", durationText(ctx, v.Now.Sub(from)))
	}
	to, ok := parseBackendTime(r.FinishedAt.V, v.Now.Location())
	if !ok {
		return noValue
	}
	return durationText(ctx, to.Sub(from))
}

func durationText(ctx context.Context, d time.Duration) string {
	if d < time.Minute {
		return i18n.Text(ctx, "runs.under_minute")
	}
	minutes := int(math.Round(d.Minutes()))
	if minutes < 60 {
		return i18n.Text(ctx, "runs.minutes", minutes)
	}
	return i18n.Text(ctx, "runs.hours", minutes/60, minutes%60)
}

// factor names the factor of the planned durations; runs without one, such
// as manual starts, have no text.
func (r Run) factor(ctx context.Context) string {
	f := r.Factor.V
	percent := strconv.Itoa(int(math.Round(f.Value * 100)))
	switch {
	case !r.Factor.OK:
		return ""
	case f.Source == "weather":
		return i18n.Text(ctx, "runs.factor.weather", percent)
	case f.Fallback != "":
		return i18n.Text(ctx, "runs.factor.fallback", percent, factorReason(ctx, f.Fallback))
	case f.Source == "season":
		return i18n.Text(ctx, "runs.factor.season", percent)
	}
	return ""
}

func (s RunStep) planned(ctx context.Context) string {
	if s.DurationSeconds <= 0 {
		return noValue
	}
	return durationText(ctx, time.Duration(s.DurationSeconds*float64(time.Second)))
}

// notes explain a step: its error or reason and what the device reported.
func (s RunStep) notes(ctx context.Context) []string {
	var notes []string
	if s.Error != "" {
		notes = append(notes, reasonText(ctx, s.Error))
	}
	if s.hint != "" {
		notes = append(notes, reasonText(ctx, s.hint))
	}
	if s.DeviceConfirmed {
		notes = append(notes, i18n.Text(ctx, "runs.device.confirmed"))
	}
	if s.StartFeedback == "unconfirmed" {
		notes = append(notes, i18n.Text(ctx, "runs.device.start_unconfirmed"))
	}
	if s.StopFeedback == "unconfirmed" {
		notes = append(notes, i18n.Text(ctx, "runs.device.stop_unconfirmed"))
	}
	return notes
}

// reason explains a run that did not simply complete. If the backend only
// says that steps failed, the common reason of these steps tells more.
func (v RunsView) reason(ctx context.Context, r Run) string {
	if outcome := r.outcome(); outcome == "completed" || outcome == outcomeRunning {
		return ""
	}
	if value := v.reportReason(ctx, r); value != "" {
		return value
	}
	if r.Reason != "" && r.Reason != reasonSomeFailed && r.Reason != reasonAllFailed {
		if match := stoppedZone.FindStringSubmatch(r.Reason); match != nil {
			id, _ := strconv.ParseInt(match[1], 10, 64)
			return i18n.Text(ctx, "runs.reason.zone_stopped", v.Names.zone(ctx, RunStep{ZoneID: id}))
		}
		return reasonText(ctx, r.Reason)
	}
	var common string
	for _, step := range r.Steps {
		if step.State == "done" || step.Error == "" || step.Error == common {
			continue
		}
		if common != "" {
			common = ""
			break
		}
		common = step.Error
	}
	return reasonText(ctx, cmp.Or(common, r.Reason))
}

// reportReason explains with the values of the report why the weather or a
// pause skipped the daily check; "" if the report does not say more than
// the reason of the run.
func (v RunsView) reportReason(ctx context.Context, r Run) string {
	report, lang, loc := r.Result.V, i18n.From(ctx), v.Now.Location()
	if _, ok := parseBackendTime(report.PausedUntil, loc); ok && r.Reason == reasonPaused {
		return i18n.Text(ctx, "runs.reason.paused_until", formatDateTime(lang, report.PausedUntil, loc))
	}
	w := report.Weather
	if w == nil || r.Reason != reasonWeather {
		return ""
	}
	switch w.Reason {
	case "rain":
		amount, threshold := formatValue(lang, w.RainForecastMm, " mm"), formatValue(lang, w.RainThresholdMm, " mm")
		if w.ForecastDays.OK && w.ForecastDays.V > 1 {
			return i18n.Text(ctx, "runs.reason.weather_rain_days", amount, formatNumber(lang, w.ForecastDays.V, false), threshold)
		}
		return i18n.Text(ctx, "runs.reason.weather_rain", amount, threshold)
	case "temperature":
		return i18n.Text(ctx, "runs.reason.weather_temperature", formatValue(lang, w.TemperatureCelsius, " °C"),
			formatValue(lang, w.MinimumTemperatureCelsius, " °C"))
	case "no_data", "stale_data":
		if until, ok := parseBackendTime(w.StaleAfter, loc); ok {
			last := until.Add(-time.Duration(w.OutageGraceMinutes * float64(time.Minute)))
			return i18n.Text(ctx, "runs.reason.weather_stale", formatDateTime(lang, last.Format(time.RFC3339), loc))
		}
		return i18n.Text(ctx, "runs.reason.weather_no_data")
	case "invalid_data", "invalid_settings", "setup_incomplete":
		return i18n.Text(ctx, "runs.reason.weather_"+w.Reason)
	}
	return ""
}

const (
	reasonPaused     = "Pause aktiv"
	reasonWeather    = "Automatische Bewässerung wegen Wetterbedingungen oder fehlender Wetterdaten übersprungen"
	reasonSomeFailed = "Mindestens ein Schritt fehlgeschlagen"
	reasonAllFailed  = "Kein Schritt erfolgreich abgeschlossen"
)

var stoppedZone = regexp.MustCompile(`^Zone (\d+) gestoppt$`)

// runReasons translates the fixed German texts of the backend. A test
// checks that the backend still uses them; other texts appear unchanged.
var runReasons = map[string]string{
	reasonSomeFailed:      "some_failed",
	reasonAllFailed:       "all_failed",
	"Wintersperre aktiv":  "winter",
	reasonPaused:          "paused",
	"Zone nicht gefunden": "zone_missing",
	"Ablauf abgebrochen":  "aborted",
	"Ventil durch spaeteren Start uebernommen":       "taken_over",
	"Backend-Neustart; nicht fortgesetzt":            "restart",
	"Backend-Shutdown; nicht fortgesetzt":            "shutdown",
	"Durch Globalstopp vor dem Start abgebrochen":    "stopped_before_start",
	"Globalstopp läuft, Start nicht möglich":         "stop_in_progress",
	"Abschalten vom Gerät nicht bestätigt":           "off_unconfirmed",
	"Steuerungsart mqtt wird nicht mehr unterstützt": "legacy_mqtt",
	reasonWeather:              "weather",
	"Keine Sequenz ausgewählt": "no_sequence",
	"Sequenz nicht gefunden":   "sequence_missing",
	"Ungültige Zonen-Daten":    "invalid_zone",
	"Feuchtigkeit ausreichend": "moist_enough",
	"Noch über Schwellwert":    "above_threshold",
}

// runReasonPatterns are the texts with values. Groups are inserted into the
// text; the last group is translated itself if nested is set. The interlock
// wraps the error of the same zone, which is named only once.
var runReasonPatterns = []struct {
	pattern *regexp.Regexp
	key     string
	nested  bool
}{
	{regexp.MustCompile(`^Globalstopp \(.*\)$`), "global_stop", false},
	{regexp.MustCompile(`^Saisonaler Faktor zu niedrig \((\d+)%\)$`), "season", false},
	{regexp.MustCompile(`^Wetterfaktor zu niedrig \((\d+)%\)$`), "weather_factor", false},
	{regexp.MustCompile(`^Dauer zu kurz \((\d+) Min < (\d+) Min\)$`), "too_short", false},
	{regexp.MustCompile(`^Feuchtigkeit (\d+)% über Schwellwert (\d+)%$`), "moisture_above", false},
	{regexp.MustCompile(`^Keine gültige Feuchtigkeitsmessung \(\w+\): Standarddauer$`), "moisture_default", false},
	{regexp.MustCompile(`^(\d+) Zonen bewässert, (\d+) übersprungen$`), "daily_result", false},
	{regexp.MustCompile(`^Vom Gerät nach (\d+:\d\d) von (\d+:\d\d) Minuten abgeschaltet$`), "device_off", false},
	{regexp.MustCompile(`(?s)^Interlock: Zone "(.*?)" konnte nicht ausgeschaltet werden: (?:Zone ".*?" konnte nicht ausgeschaltet werden: )?(.*)$`), "interlock", true},
	{regexp.MustCompile(`(?s)^Zone "(.*?)" konnte nicht eingeschaltet werden: (.*)$`), "start_failed", true},
	{regexp.MustCompile(`(?s)^Zone "(.*?)" konnte nicht ausgeschaltet werden: (.*)$`), "stop_failed", true},
	{regexp.MustCompile(`(?s)^Fehler: (.*)$`), "error", true},
}

func reasonText(ctx context.Context, reason string) string {
	if key, ok := runReasons[reason]; ok {
		return i18n.Text(ctx, "runs.reason."+key)
	}
	for _, p := range runReasonPatterns {
		match := p.pattern.FindStringSubmatch(reason)
		if match == nil {
			continue
		}
		args := make([]any, 0, len(match)-1)
		for i, group := range match[1:] {
			if p.nested && i == len(match)-2 {
				group = reasonText(ctx, group)
			}
			args = append(args, group)
		}
		return i18n.Text(ctx, "runs.reason."+p.key, args...)
	}
	return reason
}
