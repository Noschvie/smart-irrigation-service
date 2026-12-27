// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

// The run history (O-55) shows GET /api/runs. The backend keeps finished
// runs for 30 days, at most 500 (BE-11).

// runsStep is how many runs the page shows at first and adds with "more".
const runsStep = 50

// Run is what the viewer reads of a run (docs/BACKEND.md, "Laufstatus und
// Ergebnis").
type Run struct {
	ID            string             `json:"id"`
	Kind          string             `json:"kind"`
	SequenceID    int64              `json:"sequence_id"`
	State         string             `json:"state"`
	TriggerType   string             `json:"trigger_type"`
	TriggerSource string             `json:"trigger_source"`
	StartedAt     lenient[string]    `json:"started_at"`
	FinishedAt    lenient[string]    `json:"finished_at"`
	Reason        string             `json:"reason"`
	Factor        lenient[runFactor] `json:"factor"`
	Steps         []RunStep          `json:"steps"`
	Result        lenient[runReport] `json:"result"`
}

// runFactor is the factor that scaled the durations of the run (#115).
type runFactor struct {
	Value    float64 `json:"value"`
	Source   string  `json:"source"`
	Fallback string  `json:"fallback"`
}

// RunStep is one zone of a run.
type RunStep struct {
	ZoneID          int64   `json:"zone_id"`
	DurationSeconds float64 `json:"duration_seconds"`
	State           string  `json:"state"`
	StartFeedback   string  `json:"start_feedback"`
	StopFeedback    string  `json:"stop_feedback"`
	DeviceConfirmed bool    `json:"device_confirmed"`
	Error           string  `json:"error"`
	// name and hint come from the report of a daily check.
	name, hint string
}

// runReport is the report of a daily check. It also names zones that were
// left out before the run and therefore have no step.
type runReport struct {
	ZonesWatered []runReportZone `json:"zonesWatered"`
	ZonesSkipped []runReportZone `json:"zonesSkipped"`
	SequenceRun  *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"sequenceRun"`
	PausedUntil string `json:"pausedUntil"`
	// Weather explains why the weather skipped the check, as restriction in
	// GET /api/weather/status; reports of older backends have none.
	Weather *runWeather `json:"weather"`
}

type runWeather struct {
	Reason                    string           `json:"reason"`
	RainForecastMm            lenient[float64] `json:"rainForecastMm"`
	RainThresholdMm           lenient[float64] `json:"rainThresholdMm"`
	ForecastDays              lenient[float64] `json:"forecastDays"`
	TemperatureCelsius        lenient[float64] `json:"temperatureCelsius"`
	MinimumTemperatureCelsius lenient[float64] `json:"minimumTemperatureCelsius"`
	StaleAfter                string           `json:"staleAfter"`
	OutageGraceMinutes        float64          `json:"outageGraceMinutes"`
}

type runReportZone struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Hint   string `json:"hint"`
}

// Outcomes of a run: the states of the backend, except that accepted and
// running are one, and that a completed run without any watering is
// "skipped".
const (
	outcomeRunning = "running"
	outcomeSkipped = "skipped"
)

// runOutcomes are the values of the filter, in their order.
var runOutcomes = []string{outcomeRunning, "completed", "partially_failed", "failed", "aborted", "interrupted", outcomeSkipped}

func (r Run) active() bool { return r.State == "accepted" || r.State == "running" }

func (r Run) outcome() string {
	switch {
	case r.active():
		return outcomeRunning
	case r.State == "completed" && !slices.ContainsFunc(r.Steps, func(s RunStep) bool { return s.State != "skipped" }):
		return outcomeSkipped
	}
	return r.State
}

// outcomeStatus is the color of the badge; an unknown state is neutral.
func outcomeStatus(outcome string) StatusKind {
	switch outcome {
	case "completed", "done":
		return StatusGood
	case "failed":
		return StatusBad
	case outcomeRunning, "partially_failed", "aborted", "interrupted":
		return StatusWarning
	}
	return StatusNeutral
}

// outcomeText is the label of a state; states unknown to this viewer
// appear as the backend names them.
func outcomeText(ctx context.Context, group, state string) string {
	key := "runs." + group + "." + state
	if value := i18n.Text(ctx, key); value != key {
		return value
	}
	return state
}

// zones are the steps of the run, completed with the report of the daily
// check: zones without a step follow as skipped.
func (r Run) zones() []RunStep {
	steps := slices.Clone(r.Steps)
	for _, zone := range r.Result.V.ZonesSkipped {
		i := slices.IndexFunc(steps, func(s RunStep) bool { return s.ZoneID == zone.ID })
		if i < 0 {
			reason := zone.Reason
			if r.Result.V.Weather != nil && reason == reasonWeather {
				reason = "" // the run explains it in detail
			}
			steps = append(steps, RunStep{ZoneID: zone.ID, State: "skipped", Error: reason, name: zone.Name})
			continue
		}
		steps[i].name = zone.Name
	}
	for _, zone := range r.Result.V.ZonesWatered {
		for i := range steps {
			if steps[i].ZoneID == zone.ID {
				steps[i].name, steps[i].hint = zone.Name, zone.Hint
			}
		}
	}
	return steps
}

func (r Run) hasZone(id int64) bool {
	return slices.ContainsFunc(r.zones(), func(s RunStep) bool { return s.ZoneID == id })
}

// runNames are the current names; what was deleted in the meantime is
// named by its number.
type runNames struct {
	Zones, Sequences, Schedules map[int64]string
}

func (n runNames) zone(ctx context.Context, step RunStep) string {
	return cmp.Or(n.Zones[step.ZoneID], step.name, i18n.Text(ctx, "runs.zone_number", step.ZoneID))
}

// RunsFilter is the filter of the page; it is part of the URL.
type RunsFilter struct {
	Zone    int64
	Outcome string
	Limit   int
}

// parseRunsFilter ignores values it does not know.
func parseRunsFilter(query url.Values) RunsFilter {
	filter := RunsFilter{Limit: runsStep}
	if id, err := strconv.ParseInt(query.Get("zone"), 10, 64); err == nil && id > 0 {
		filter.Zone = id
	}
	if outcome := query.Get("result"); slices.Contains(runOutcomes, outcome) {
		filter.Outcome = outcome
	}
	if limit, err := strconv.Atoi(query.Get("limit")); err == nil && limit > runsStep {
		filter.Limit = limit
	}
	return filter
}

func (f RunsFilter) active() bool { return f.Zone != 0 || f.Outcome != "" }

func (f RunsFilter) matches(r Run) bool {
	return (f.Zone == 0 || r.hasZone(f.Zone)) && (f.Outcome == "" || r.outcome() == f.Outcome)
}

// RunsView is the data of the run history.
type RunsView struct {
	State  ViewState
	Now    time.Time
	Runs   []Run
	Names  runNames
	Filter RunsFilter
}

func (h *handler) loadRuns(ctx context.Context, filter RunsFilter, wait time.Duration) (RunsView, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var answer struct {
		Runs []Run `json:"runs"`
	}
	view := RunsView{Filter: filter}
	var runsErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		runsErr = h.readBackend(ctx, "/api/runs", &answer)
		h.logBackend("runs", runsErr)
	})
	// Without the names the runs are still useful.
	for path, names := range map[string]*map[int64]string{
		"/api/zones": &view.Names.Zones, "/api/sequences": &view.Names.Sequences, "/api/schedules": &view.Names.Schedules,
	} {
		wg.Go(func() {
			var rows []struct {
				ID   int64           `json:"id"`
				Name lenient[string] `json:"name"`
			}
			if err := h.readBackend(ctx, path, &rows); err != nil {
				h.logBackend("names of "+path, err)
				return
			}
			*names = make(map[int64]string, len(rows))
			for _, row := range rows {
				(*names)[row.ID] = row.Name.V
			}
		})
	}
	wg.Wait()
	view.State = stateOf(runsErr)
	view.Now = h.Now().In(h.Location)
	view.Runs = answer.Runs
	return view, runsErr
}

// runsFragment answers 502 without runs: the browser then keeps the last
// known state and shows the error.
func (h *handler) runsFragment(w http.ResponseWriter, r *http.Request) {
	view, err := h.loadRuns(r.Context(), parseRunsFilter(r.URL.Query()), fragmentWait)
	if err != nil {
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	h.render(w, r, http.StatusOK, runList(view))
}
