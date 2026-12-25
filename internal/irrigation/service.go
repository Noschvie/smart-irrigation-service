// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package irrigation

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

// PulseTimeReserve is how much longer the PulseTime of a device should be
// than its longest run (#114, A2). The weather factor extends a zone at most
// up to this reserve.
const PulseTimeReserve = time.Minute

// ErrSequenceNotFound: the sequence does not exist.
var ErrSequenceNotFound = errors.New("Sequenz nicht gefunden")

// Runner starts runs; *control.Controller implements it.
type Runner interface {
	AcceptRun(spec control.RunSpec) (string, error)
	FinishCheck(id string, err error, reason string, result json.RawMessage)
	StartRun(spec control.RunSpec) (string, error)
	// Wait waits until a run has finished and returns its status.
	Wait(ctx context.Context, id string) (control.RunStatus, error)
	// StopGeneration returns the stop generation for RunSpec.Generation.
	StopGeneration() uint64
}

// Service starts sequences and the automations (daily check, schedules,
// moisture automation) through the run control with the adjustment to the
// season or the weather.
type Service struct {
	Store    *store.Store
	Runner   Runner
	Location *time.Location // time zone of the current month (E-08)
	Now      func() time.Time
	Logger   *slog.Logger
	// Weather decides whether the automations may water; nil: always.
	Weather Weather
	// Results receives the result of the daily check (MQTT); nil: none.
	Results ResultPublisher
	// MoistureMaxAge: older moisture measurements are stale (BE-05);
	// DefaultMoistureMaxAge if 0.
	MoistureMaxAge  time.Duration
	MoistureEnabled func() bool
	// WeatherFactor returns the settings and the water balance of the
	// weather factor (#115); nil: always the seasonal factor.
	WeatherFactor func() (appconfig.Evapotranspiration, weather.Balance)
	// PulseTime is after which time the Tasmota devices close a valve by
	// themselves; nil: no limit for the weather factor.
	PulseTime func() time.Duration
}

func (s *Service) moistureEnabled() bool {
	return s.MoistureEnabled == nil || s.MoistureEnabled()
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.New(slog.DiscardHandler)
}

// CurrentFactor returns the seasonal factor of the current month in the
// configured time zone; DefaultFactor if it is missing.
func (s *Service) CurrentFactor(ctx context.Context) (float64, error) {
	loc := s.Location
	if loc == nil {
		loc = time.UTC
	}
	f, err := s.Store.SeasonalFactor(ctx, int(s.now().In(loc).Month()))
	if err != nil {
		return 0, err
	}
	if f == nil {
		return DefaultFactor, nil
	}
	return *f, nil
}

// FactorStatus is the factor that applies now and how it came about.
type FactorStatus struct {
	control.Factor
	Season   float64
	Settings appconfig.Evapotranspiration
	Balance  weather.Balance
}

// CurrentFactorStatus returns the factor of sequences, schedules and the
// daily check: the weather factor if it is switched on and available, else
// the seasonal factor. A month below MinFactor stays locked (#115).
func (s *Service) CurrentFactorStatus(ctx context.Context) (FactorStatus, error) {
	season, err := s.CurrentFactor(ctx)
	if err != nil {
		return FactorStatus{}, err
	}
	st := FactorStatus{Factor: control.Factor{Value: season, Source: SourceSeason}, Season: season}
	if s.WeatherFactor == nil {
		return st, nil
	}
	st.Settings, st.Balance = s.WeatherFactor()
	switch {
	case !st.Settings.Enabled || season < MinFactor:
	case st.Balance.Available:
		st.Value, st.Source = st.Balance.Factor, SourceWeather
	default:
		st.Fallback = st.Balance.Reason
	}
	return st, nil
}

// currentScale is the factor of a run with the limits of the zones.
func (s *Service) currentScale(ctx context.Context) (Scale, error) {
	st, err := s.CurrentFactorStatus(ctx)
	if err != nil {
		return Scale{}, err
	}
	scale := Scale{Factor: st.Factor}
	if st.Fallback != "" {
		s.logger().Warn("weather factor not available, seasonal factor applies", "reason", st.Fallback)
	}
	if st.Source != SourceWeather {
		return scale, nil
	}
	s.logger().Info("weather factor", "factor", Percent(st.Value)+"%", "et0_mm", st.Balance.ET0Mm,
		"rain_mm", st.Balance.RainMm, "days", st.Settings.Days, "reference_mm", st.Settings.ReferenceMm)
	if s.PulseTime == nil {
		return scale, nil
	}
	zones, err := s.Store.TasmotaZoneTargets(ctx)
	if err != nil {
		return Scale{}, err
	}
	scale.Limits = map[int64]int64{}
	for _, z := range zones {
		if z.Method == store.MethodTasmota {
			scale.Limits[z.ID] = int64((s.PulseTime() - PulseTimeReserve) / time.Minute)
		}
	}
	return scale, nil
}

// SequenceRun is a started sequence.
type SequenceRun struct {
	RunID    string
	Sequence store.Sequence
	Factor   float64
	Steps    []control.Step
}

// StartSequence starts a sequence in the background: its steps in their
// order, adjusted to the season or the weather, with SequencePause between two zones.
// Skipped steps are part of the run with their reason. The winter lock is
// checked by the run control at every step.
func (s *Service) StartSequence(ctx context.Context, id int64, t control.Trigger) (SequenceRun, error) {
	return s.startSequence(ctx, id, control.KindSequence, t, s.Runner.StopGeneration())
}

// startSequence starts a sequence; gen is the stop generation read when
// the preparation began (control.RunSpec.Generation).
func (s *Service) startSequence(ctx context.Context, id int64, kind control.Kind, t control.Trigger, gen uint64) (SequenceRun, error) {
	return s.startSequenceRun(ctx, id, kind, t, gen, "")
}

func (s *Service) startSequenceRun(ctx context.Context, id int64, kind control.Kind, t control.Trigger, gen uint64, acceptedID string) (SequenceRun, error) {
	seq, found, err := s.Store.Sequence(ctx, id)
	if err != nil {
		return SequenceRun{}, err
	}
	if !found {
		return SequenceRun{}, ErrSequenceNotFound
	}
	scale, err := s.currentScale(ctx)
	if err != nil {
		return SequenceRun{}, err
	}
	steps := SequenceSteps(seq.Steps, scale)
	for i, st := range steps {
		if st.Skip == "" && st.Duration <= 0 {
			// Invalid step of a hand-edited database: never switch it on.
			steps[i].Skip = "Ungültige Zonen-Daten"
		}
	}
	runID, err := s.Runner.StartRun(control.RunSpec{
		RunID:      acceptedID,
		Kind:       kind,
		SequenceID: seq.ID,
		Steps:      steps,
		Pause:      SequencePause,
		Start:      t,
		Stop:       t,
		Generation: gen,
		Factor:     &scale.Factor,
	})
	if err != nil {
		return SequenceRun{}, err
	}
	s.logger().Info("sequence started", "sequence", seq.ID, "run", runID, "factor", Percent(scale.Value)+"%", "factor_source", scale.Source, "trigger", t.Source)
	for _, st := range steps {
		if st.Skip != "" {
			s.logger().Info("sequence step skipped", "sequence", seq.ID, "zone", st.ZoneID, "reason", st.Skip)
		}
	}
	return SequenceRun{RunID: runID, Sequence: seq, Factor: scale.Value, Steps: steps}, nil
}
