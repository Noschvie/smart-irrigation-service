// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package irrigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

// Weather is the weather check of the automations; *weather.Service
// implements it.
type Weather interface {
	// Check tells whether the automations must not water.
	Check(ctx context.Context) (skip bool, detail string)
	// Status explains the last decision with its values.
	Status() weather.Status
	// Fetch returns the current weather data or nil.
	Fetch(ctx context.Context) *weather.Data
}

// ResultPublisher publishes the result of the daily check;
// *mqtt.Client implements it.
type ResultPublisher interface {
	DailyCheckResult(ctx context.Context, result []byte, timestamp string, watered, skipped int, reason string)
}

func (s *Service) maxAge() time.Duration {
	if s.MoistureMaxAge > 0 {
		return s.MoistureMaxAge
	}
	return DefaultMoistureMaxAge
}

func (s *Service) winterLock(ctx context.Context) (bool, error) {
	wm, err := s.Store.WinterMode(ctx)
	return wm.Enabled, err
}

// ErrPaused: the automations are paused (#117). Manual starts stay allowed.
var ErrPaused = errors.New("Pause aktiv")

// paused reads whether the automations are paused now, and until when.
func (s *Service) paused(ctx context.Context) (until time.Time, on bool, err error) {
	p, err := s.Store.Pause(ctx)
	if err != nil || !p.Active(s.now()) {
		return time.Time{}, false, err
	}
	loc := s.Location
	if loc == nil {
		loc = time.UTC
	}
	return p.End.In(loc), true, nil
}

// weatherSkip runs the weather check; false without a weather service.
func (s *Service) weatherSkip(ctx context.Context) (bool, string) {
	if s.Weather == nil {
		return false, ""
	}
	return s.Weather.Check(ctx)
}

// skippedByWeather records that the weather skipped the daily check.
func (s *Service) skippedByWeather(res *DailyCheckResult) {
	res.Reason = weather.SkipReason
	r := s.Weather.Status().Restriction
	res.Weather = &r
}

// --- Schedules ---

// RunSchedule starts the sequence of a schedule at its time: not under
// the winter lock and not if the weather forbids watering, as the Node
// backend, and not during a pause (#117). The run is of kind schedule with trigger schedule/schedule_<id>.
func (s *Service) RunSchedule(ctx context.Context, id int64) (SequenceRun, error) {
	log := s.logger().With("schedule", id)
	gen := s.Runner.StopGeneration()
	seqID, _, found, err := s.Store.ScheduleSequence(ctx, id)
	if err != nil {
		return SequenceRun{}, err
	}
	if !found {
		return SequenceRun{}, fmt.Errorf("Zeitplan %d nicht gefunden", id)
	}
	if on, err := s.winterLock(ctx); err != nil {
		return SequenceRun{}, err
	} else if on {
		log.Info("schedule skipped: winter lock")
		return SequenceRun{}, control.ErrWinterLock
	}
	if until, on, err := s.paused(ctx); err != nil {
		return SequenceRun{}, err
	} else if on {
		log.Info("schedule skipped: pause", "until", until.Format(time.RFC3339))
		return SequenceRun{}, ErrPaused
	}
	if skip, detail := s.weatherSkip(ctx); skip {
		log.Info("schedule skipped: weather", "reason", detail)
		return SequenceRun{}, fmt.Errorf("%s: %s", weather.SkipReason, detail)
	}
	run, err := s.startSequence(ctx, seqID, control.KindSchedule,
		control.Trigger{Type: "schedule", Source: "schedule_" + strconv.FormatInt(id, 10)}, gen)
	if err != nil {
		return SequenceRun{}, err
	}
	log.Info("schedule started sequence", "sequence", seqID, "name", run.Sequence.Name, "run", run.RunID)
	return run, nil
}

// --- Daily check ---

// DailyCheckZone is a zone in the result of the daily check.
type DailyCheckZone struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Duration int64  `json:"duration,omitempty"` // minutes, watered zones
	Reason   string `json:"reason,omitempty"`   // skipped zones
	// Hint: watered without a valid moisture measurement (E-06).
	Hint string `json:"hint,omitempty"`
	// Error: a valve command of the zone failed (BE-02): switching on or
	// the interlock before it (zone in zonesSkipped), or switching off at
	// the end of its duration (zone in zonesWatered, valve state unknown),
	// or the device closed the valve early (zone in zonesWatered, Duration
	// is the time it was open, #114).
	Error string `json:"error,omitempty"`
}

// SequenceRef names the sequence of the daily check in sequence mode.
type SequenceRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// DailyCheckResult is the result of the daily check, published to
// <base>/status/daily-check in the format of the Node backend; hint and
// run_id are additions.
type DailyCheckResult struct {
	Timestamp       string           `json:"timestamp"`
	WinterMode      bool             `json:"winterMode"`
	RainProbability float64          `json:"rainProbability"`
	Mode            string           `json:"mode"`
	ZonesWatered    []DailyCheckZone `json:"zonesWatered"`
	ZonesSkipped    []DailyCheckZone `json:"zonesSkipped"`
	SequenceRun     *SequenceRef     `json:"sequenceRun"`
	Reason          string           `json:"reason"`
	RunID           string           `json:"run_id,omitempty"`
	// PausedUntil is the end of the pause that skipped the check (#117).
	PausedUntil string `json:"pausedUntil,omitempty"`
	// Weather explains why the weather skipped the check: the values and
	// rules of GET /api/weather/status (BE-12); Reason stays the general
	// text of the Node backend.
	Weather *weather.StatusRestriction `json:"weather,omitempty"`
}

// Daily check modes.
const (
	ModeZones    = "zones"
	ModeSequence = "sequence"
)

// stepRan reports whether a step switched its zone on.
func stepRan(st control.StepStatus) bool {
	switch st.State {
	case control.StepDone, control.StepInterrupted:
		return true
	case control.StepAborted, control.StepFailed:
		// Feedback is set once the valve was switched on.
		return st.Feedback != ""
	}
	return false
}

// stepMinutes is the planned duration of a step that ran, or how long the
// valve was open if the device closed it early (#114).
func stepMinutes(st control.StepStatus) int64 {
	if st.Ran > 0 {
		return int64(st.Ran / time.Minute)
	}
	return int64(st.Duration / time.Minute)
}

// stepError returns the error of a failed step, "" otherwise. Aborted
// steps (stop) are no errors.
func stepError(st control.StepStatus) string {
	if st.State != control.StepFailed {
		return ""
	}
	if st.Error == "" {
		return "Schaltfehler"
	}
	return st.Error
}

func stepReason(st control.StepStatus) string {
	switch {
	case st.Error != "":
		return st.Error
	case st.State == control.StepAborted || st.State == control.StepPending:
		return control.ErrAborted.Error()
	}
	return "Nicht ausgeführt (" + string(st.State) + ")"
}

// DailyCheck runs the daily check now and waits until its run has
// finished; the scheduler calls it at the configured time. Like the Node
// backend it checks the winter lock (and the pause, #117), reads the rain probability for the
// report and runs either the configured sequence or the enabled zones by
// priority (single-zone mode, 60 seconds between zones). In single-zone
// mode a valid moisture above the threshold skips a zone; without a valid
// measurement the zone gets its default duration with a hint (E-06); the
// duration is adjusted to the season or the weather and a factor below 10 % waters no
// zone (BE-06, E-07). The weather check applies if a zone is to be
// watered. The result is logged and published (Results).
func (s *Service) DailyCheck(ctx context.Context) DailyCheckResult {
	log := s.logger().With("automation", "daily_check")
	log.Info("daily check started")
	res := DailyCheckResult{
		Timestamp:    s.now().UTC().Format("2006-01-02T15:04:05.000Z"),
		Mode:         ModeZones,
		ZonesWatered: []DailyCheckZone{},
		ZonesSkipped: []DailyCheckZone{},
	}
	gen := s.Runner.StopGeneration()
	t := control.Trigger{Type: "daily_check", Source: "automatic"}
	id, err := s.Runner.AcceptRun(control.RunSpec{Kind: control.KindDailyCheck, Start: t, Stop: t, Generation: gen})
	if err != nil {
		res.Reason = "Fehler: " + err.Error()
		log.Error("accept daily check failed", "error", err)
		return res
	}
	res.RunID = id
	defer func() {
		report, marshalErr := json.Marshal(res)
		if marshalErr != nil {
			log.Error("encode daily check report", "run", id, "error", marshalErr)
			if err == nil {
				err = marshalErr
			}
		}
		s.Runner.FinishCheck(id, err, res.Reason, report)
	}()
	err = s.dailyCheck(ctx, &res, gen)
	if err != nil {
		if ctx.Err() != nil {
			log.Warn("daily check interrupted by shutdown", "error", err)
			return res
		}
		if errors.Is(err, control.ErrAborted) {
			res.Reason = msgStoppedBeforeStart
			log.Warn("daily check stopped before its run started")
		} else {
			res.Reason = "Fehler: " + err.Error()
			log.Error("daily check failed", "error", err)
		}
	}
	s.finishDailyCheck(ctx, log, res)
	return res
}

// msgStoppedBeforeStart is the reason of a daily check that a global stop
// ended while it was being prepared.
const msgStoppedBeforeStart = "Durch Globalstopp vor dem Start abgebrochen"

// finishDailyCheck logs and publishes the result of the daily check.
func (s *Service) finishDailyCheck(ctx context.Context, log *slog.Logger, res DailyCheckResult) {
	for _, z := range res.ZonesSkipped {
		log.Info("daily check: zone skipped", "zone", z.ID, "name", z.Name, "reason", z.Reason)
	}
	for _, z := range res.ZonesWatered {
		if z.Hint != "" {
			log.Warn("daily check: zone watered without valid moisture", "zone", z.ID, "name", z.Name, "hint", z.Hint)
		}
	}
	log.Info("daily check result", "reason", res.Reason, "watered", len(res.ZonesWatered), "skipped", len(res.ZonesSkipped))
	if s.Results != nil {
		b, _ := json.Marshal(res)
		s.Results.DailyCheckResult(ctx, b, res.Timestamp, len(res.ZonesWatered), len(res.ZonesSkipped), res.Reason)
	}
}

// dailyCheck prepares and runs the daily check; gen is the stop generation
// read when it began (control.RunSpec.Generation).
func (s *Service) dailyCheck(ctx context.Context, res *DailyCheckResult, gen uint64) error {
	on, err := s.winterLock(ctx)
	if err != nil {
		return err
	}
	res.WinterMode = on
	if on {
		res.Reason = "Wintersperre aktiv"
		return nil
	}
	if until, on, err := s.paused(ctx); err != nil {
		return err
	} else if on {
		res.PausedUntil = until.Format(time.RFC3339)
		res.Reason = ErrPaused.Error()
		return nil
	}
	if s.Weather != nil {
		if d := s.Weather.Fetch(ctx); d != nil {
			res.RainProbability = d.Forecast.RainProbability
		}
	}
	settings, err := s.Store.Settings(ctx, "daily_check_%")
	if err != nil {
		return err
	}
	if m := settings["daily_check_mode"]; m.Valid && m.String != "" {
		res.Mode = m.String
	}
	if res.Mode == ModeSequence {
		return s.dailyCheckSequence(ctx, res, settings["daily_check_sequence_id"].String, gen)
	}
	return s.dailyCheckZones(ctx, res, gen)
}

func (s *Service) dailyCheckSequence(ctx context.Context, res *DailyCheckResult, idValue string, gen uint64) error {
	id, err := strconv.ParseInt(idValue, 10, 64)
	if err != nil || id <= 0 {
		res.Reason = "Keine Sequenz ausgewählt"
		return nil
	}
	seq, found, err := s.Store.Sequence(ctx, id)
	if err != nil {
		return err
	}
	if !found {
		res.Reason = "Sequenz nicht gefunden"
		return nil
	}
	res.SequenceRun = &SequenceRef{ID: seq.ID, Name: seq.Name}
	if skip, _ := s.weatherSkip(ctx); skip {
		s.skippedByWeather(res)
		return nil
	}
	run, err := s.startSequenceRun(ctx, id, control.KindDailyCheck,
		control.Trigger{Type: "daily_check", Source: "automatic_sequence"}, gen, res.RunID)
	if err != nil {
		return err
	}
	res.RunID = run.RunID
	st, err := s.Runner.Wait(ctx, run.RunID)
	if err != nil {
		return err
	}
	names := s.zoneNames(ctx)
	failed, ok := 0, 0
	for i, step := range st.Steps {
		z := DailyCheckZone{ID: step.ZoneID, Name: names[step.ZoneID], Error: stepError(step)}
		if stepRan(step) {
			z.Duration = stepMinutes(step)
			res.ZonesWatered = append(res.ZonesWatered, z)
			if z.Error != "" {
				failed++
			} else {
				ok++
			}
			continue
		}
		z.Reason = stepReason(step)
		if i < len(run.Steps) && run.Steps[i].Skip != "" {
			z.Reason = run.Steps[i].Skip
		} else {
			failed++
		}
		res.ZonesSkipped = append(res.ZonesSkipped, z)
	}
	res.Reason = fmt.Sprintf("Sequenz \"%s\" abgeschlossen: %d Zonen ok, %d Fehler", seq.Name, ok, failed)
	return nil
}

func (s *Service) zoneNames(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	rows, err := s.Store.Zones(ctx)
	if err != nil {
		s.logger().Error("database", "op", "zone names", "error", err)
		return out
	}
	for _, r := range rows {
		id, _ := r.Get("id")
		name, _ := r.Get("name")
		if n, ok := id.(int64); ok {
			out[n], _ = name.(string)
		}
	}
	return out
}

func (s *Service) dailyCheckZones(ctx context.Context, res *DailyCheckResult, gen uint64) error {
	zones, err := s.Store.EnabledZones(ctx)
	if err != nil {
		return err
	}
	scale, err := s.currentScale(ctx)
	if err != nil {
		return err
	}
	plan := dailyCheckZonesPlan(zones, scale, s.now(), s.maxAge(), s.moistureEnabled())
	water := plan.Watered()
	if len(water) > 0 {
		if skip, _ := s.weatherSkip(ctx); skip {
			for _, r := range plan.Results {
				reason := r.Skip
				if reason == "" {
					reason = weather.SkipReason
				}
				res.ZonesSkipped = append(res.ZonesSkipped, DailyCheckZone{ID: r.ZoneID, Name: r.Name, Reason: reason})
			}
			s.skippedByWeather(res)
			return nil
		}
	}
	var st control.RunStatus
	if len(plan.Steps) > 0 {
		t := control.Trigger{Type: "daily_check", Source: "automatic_zones"}
		id, err := s.Runner.StartRun(control.RunSpec{RunID: res.RunID, Kind: control.KindDailyCheck, Steps: plan.Steps,
			Pause: DailyCheckPause, Start: t, Stop: t, Generation: gen, Factor: &scale.Factor})
		if errors.Is(err, control.ErrAborted) {
			for _, r := range plan.Results {
				reason := r.Skip
				if reason == "" {
					reason = msgStoppedBeforeStart
				}
				res.ZonesSkipped = append(res.ZonesSkipped, DailyCheckZone{ID: r.ZoneID, Name: r.Name, Reason: reason})
			}
			return err
		}
		if err != nil {
			return err
		}
		res.RunID = id
		s.logger().Info("daily check run started", "run", id, "zones", len(plan.Steps), "factor", Percent(scale.Value)+"%", "factor_source", scale.Source)
		if st, err = s.Runner.Wait(ctx, id); err != nil {
			return err
		}
	}
	step, failed := 0, 0
	for _, r := range plan.Results {
		z := DailyCheckZone{ID: r.ZoneID, Name: r.Name}
		if r.Skip != "" {
			z.Reason = r.Skip
			res.ZonesSkipped = append(res.ZonesSkipped, z)
			continue
		}
		var ss control.StepStatus
		if step < len(st.Steps) {
			ss = st.Steps[step]
		}
		step++
		if z.Error = stepError(ss); z.Error != "" {
			failed++
		}
		if !stepRan(ss) {
			z.Reason = stepReason(ss)
			res.ZonesSkipped = append(res.ZonesSkipped, z)
			continue
		}
		z.Duration, z.Hint = stepMinutes(ss), r.Hint
		res.ZonesWatered = append(res.ZonesWatered, z)
	}
	res.Reason = fmt.Sprintf("%d Zonen bewässert, %d übersprungen", len(res.ZonesWatered), len(res.ZonesSkipped))
	if failed > 0 {
		// Only with failures, so that the text stays the one of the Node
		// backend otherwise (BE-02).
		res.Reason += fmt.Sprintf(", %d Fehler", failed)
	}
	return nil
}

// --- Moisture automation ---

// ErrNothingToWater: the automation found no zone to water.
var ErrNothingToWater = errors.New("keine Zone zu bewässern")
var ErrMoistureDisabled = errors.New("Bodenfeuchte ist deaktiviert")

// MoistureRun runs the moisture automation now (every six hours from the
// scheduler): the enabled zones with auto_water_enabled whose valid
// measurement is at or below the threshold, one after the other in one
// run (5 seconds between zones), with the decided duration adjusted to the
// season. Not under the winter lock, during a pause or if the weather
// forbids watering.
func (s *Service) MoistureRun(ctx context.Context) (Plan, string, error) {
	if !s.moistureEnabled() {
		return Plan{}, "", ErrMoistureDisabled
	}
	log := s.logger().With("automation", "moisture")
	gen := s.Runner.StopGeneration()
	zones, err := s.Store.EnabledZones(ctx)
	if err != nil {
		return Plan{}, "", err
	}
	factor, err := s.CurrentFactor(ctx)
	if err != nil {
		return Plan{}, "", err
	}
	scale := Seasonal(factor)
	plan := MoistureAutomation(zones, factor, s.now(), s.maxAge())
	for _, r := range plan.Results {
		if r.Skip != "" {
			log.Info("moisture automation: zone not watered", "zone", r.ZoneID, "name", r.Name, "reason", r.Skip)
		}
	}
	if len(plan.Steps) == 0 {
		log.Info("moisture automation: nothing to water")
		return plan, "", ErrNothingToWater
	}
	if on, err := s.winterLock(ctx); err != nil {
		return plan, "", err
	} else if on {
		log.Info("moisture automation skipped: winter lock")
		return plan, "", control.ErrWinterLock
	}
	if until, on, err := s.paused(ctx); err != nil {
		return plan, "", err
	} else if on {
		log.Info("moisture automation skipped: pause", "until", until.Format(time.RFC3339))
		return plan, "", ErrPaused
	}
	if skip, detail := s.weatherSkip(ctx); skip {
		log.Info("moisture automation skipped: weather", "reason", detail)
		return plan, "", fmt.Errorf("%s: %s", weather.SkipReason, detail)
	}
	t := control.Trigger{Type: "auto_water", Source: "moisture_based"}
	id, err := s.Runner.StartRun(control.RunSpec{Kind: control.KindMoisture, Steps: plan.Steps,
		Pause: SequencePause, Start: t, Stop: t, Generation: gen, Factor: &scale.Factor})
	if err != nil {
		return plan, "", err
	}
	log.Info("moisture automation started", "run", id, "zones", len(plan.Steps), "factor", Percent(factor)+"%")
	return plan, id, nil
}
