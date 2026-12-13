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

	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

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
// moisture automation) through the run control with the seasonal
// adjustment of the current month.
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

// SequenceRun is a started sequence.
type SequenceRun struct {
	RunID    string
	Sequence store.Sequence
	Factor   float64
	Steps    []control.Step
}

// StartSequence starts a sequence in the background: its steps in their
// order, adjusted to the season, with SequencePause between two zones.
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
	factor, err := s.CurrentFactor(ctx)
	if err != nil {
		return SequenceRun{}, err
	}
	steps := SequenceSteps(seq.Steps, factor)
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
	})
	if err != nil {
		return SequenceRun{}, err
	}
	s.logger().Info("sequence started", "sequence", seq.ID, "run", runID, "factor", Percent(factor)+"%", "trigger", t.Source)
	for _, st := range steps {
		if st.Skip != "" {
			s.logger().Info("sequence step skipped", "sequence", seq.ID, "zone", st.ZoneID, "reason", st.Skip)
		}
	}
	return SequenceRun{RunID: runID, Sequence: seq, Factor: factor, Steps: steps}, nil
}
