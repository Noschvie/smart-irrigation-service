// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package control is the run control of the backend (plan 5.4): the only
// place that switches valves. It owns the valve state, serialises start,
// stop and interlock, and runs every watering run (manual start, sequence,
// daily check, moisture automation) with its own id and context.
//
// Rules (BE-01, BE-02, E-03, E-04):
//
//   - At most one valve is open. Before a zone starts, every other valve
//     that is not known to be off is switched off (interlock). If that fails
//     or the device does not confirm it, the zone does not start.
//   - A failed command is an error for the caller. If switching on fails,
//     the controller tries to switch the valve off again.
//   - Requested and reported state are kept apart: a valve is "on" after a
//     delivered command or a device report, "uncertain" after a failed or
//     unconfirmed command. Only a delivered OFF or an OFF report makes it
//     known to be off.
//   - A start that takes the valve of a run over (interlock, or the same
//     zone) ends that run; the later start wins. A run in its pause owns no
//     valve and goes on; its next step ends the run that holds a valve then.
//   - Stopping a zone aborts the run that owns it (E-04); stop-all aborts
//     every run and switches every valve off that is not known to be off.
//     All waits are cancellable; a run that lost its valve never switches it
//     off later, so old timers cannot stop later runs.
//   - A device that closes the valve of a run by itself ends the step as
//     failed (PhaseDeviceOff); the run goes on with the next step (#114).
package control

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Trigger is recorded in the history: trigger_type and trigger_source.
type Trigger struct {
	Type   string
	Source string
}

// Kind of a run.
type Kind string

// Kinds of runs.
const (
	KindManual     Kind = "manual"
	KindSequence   Kind = "sequence"
	KindDailyCheck Kind = "daily_check"
	KindMoisture   Kind = "moisture"
	KindSchedule   Kind = "schedule"
)

// Step of a run: one zone for a duration. A step with Skip is not run: it
// is recorded as skipped with Skip as its reason (seasonal adjustment).
type Step struct {
	ZoneID   int64
	Duration time.Duration
	Skip     string
}

// RunSpec describes a run.
type RunSpec struct {
	// RunID resumes preparation registered by AcceptRun (daily check).
	RunID      string
	Kind       Kind
	SequenceID int64 // 0 if the run is not a sequence
	Steps      []Step
	// Pause between two steps.
	Pause time.Duration
	// Start and Stop are the history triggers of switching on and off.
	Start, Stop Trigger
	// Generation, if not 0, is the stop generation (StopGeneration) read
	// when the caller began to prepare the run, before slow checks such as
	// the weather. If a global stop has happened since, the run does not
	// start (ErrAborted): a stop also ends runs that were being prepared
	// (BE-01). Later, independently prepared runs are not affected.
	Generation uint64
	// Factor scaled the durations of the steps; nil without one.
	Factor *Factor
}

// Factor is the factor of the durations of a run (#115).
type Factor struct {
	Value  float64
	Source string // season or weather
	// Fallback is why the season applies although the weather factor is
	// switched on.
	Fallback string `json:",omitempty"`
}

// StepState is the state of one step.
type StepState string

// States of a step.
const (
	StepPending     StepState = "pending"
	StepRunning     StepState = "running"
	StepDone        StepState = "done"
	StepFailed      StepState = "failed"
	StepSkipped     StepState = "skipped"     // winter lock or Step.Skip
	StepInterrupted StepState = "interrupted" // valve taken over by another start; the run ends
	StepAborted     StepState = "aborted"
)

// StepStatus is the state of one step of a run.
type StepStatus struct {
	ZoneID       int64
	Duration     time.Duration
	State        StepState
	Feedback     string // none, confirmed or unconfirmed after switching on
	StopFeedback string // separate acknowledgement of switching off
	Error        string
	// Ran is how long the valve was open if the device closed it early (#114).
	Ran time.Duration `json:",omitempty"`
}

// RunState is the state of a run.
type RunState string

// States of a run.
const (
	RunAccepted        RunState = "accepted"
	RunRunning         RunState = "running"
	RunCompleted       RunState = "completed"
	RunAborted         RunState = "aborted"
	RunFailed          RunState = "failed" // no step ran (unless every step was planned as skipped)
	RunPartiallyFailed RunState = "partially_failed"
	RunInterrupted     RunState = "interrupted" // backend shutdown/restart; never resumed
)

// RunStatus is a snapshot of a run.
type RunStatus struct {
	ID         string
	Kind       Kind
	SequenceID int64
	State      RunState
	StartedAt  time.Time
	FinishedAt time.Time // zero while running
	Steps      []StepStatus
	Trigger    Trigger
	Factor     *Factor `json:",omitempty"`
	Reason     string
	Result     json.RawMessage `json:",omitempty"` // daily-check report, separate from execution/device state
	// ReportInterruption marks a run ended by a shutdown until the next
	// start has reported it (Options.OnInterrupted).
	ReportInterruption bool `json:",omitempty"`
}

// Errors of the controller.
var (
	ErrWinterLock   = errors.New("Wintersperre aktiv")
	ErrZoneNotFound = errors.New("Zone nicht gefunden")
	ErrAborted      = errors.New("Ablauf abgebrochen")
	ErrClosed       = errors.New("Ablaufsteuerung beendet")
	ErrInvalidRun   = errors.New("ungültiger Ablauf")
	ErrLegacyMQTT   = errors.New("Steuerungsart mqtt wird nicht mehr unterstützt")
	// ErrStopInProgress: a global stop is running; no run starts until it
	// has finished.
	ErrStopInProgress = errors.New("Globalstopp läuft, Start nicht möglich")
	// ErrUnconfirmedOff: the device did not confirm switching off.
	ErrUnconfirmedOff = errors.New("Abschalten vom Gerät nicht bestätigt")
	// ErrUnconfirmedOn: the device did not confirm switching on.
	ErrUnconfirmedOn = errors.New("Einschalten vom Gerät nicht bestätigt")
)

// SwitchError is a failed valve command.
type SwitchError struct {
	ZoneID    int64
	ZoneName  string
	On        bool
	Interlock bool // switching off another zone before a start failed
	Err       error
}

func (e *SwitchError) Error() string {
	switch {
	case e.Interlock:
		return fmt.Sprintf("Interlock: Zone %q konnte nicht ausgeschaltet werden: %v", e.ZoneName, e.Err)
	case e.On:
		return fmt.Sprintf("Zone %q konnte nicht eingeschaltet werden: %v", e.ZoneName, e.Err)
	default:
		return fmt.Sprintf("Zone %q konnte nicht ausgeschaltet werden: %v", e.ZoneName, e.Err)
	}
}

func (e *SwitchError) Unwrap() error { return e.Err }

// StatusPublisher publishes the zone status (MQTT status topics,
// WebSocket). It is only told a state that is known: a delivered command
// to a device without feedback, a confirmed command or a device report,
// never an unconfirmed command (BE-02).
type StatusPublisher interface {
	// ZoneStatus reports a zone switched by the controller.
	ZoneStatus(ctx context.Context, z actuator.Zone, on bool, t Trigger, minutes int64)
	// ZoneReported reports a state reported by the device itself
	// (Tasmota), also one that arrives after the command timed out.
	ZoneReported(ctx context.Context, z actuator.Zone, on bool)
}

// Phases of a failed valve command.
const (
	PhaseStart     = "start"     // switching the zone on failed
	PhaseStop      = "stop"      // switching the zone off failed or was not confirmed
	PhaseInterlock = "interlock" // another zone could not be switched off before the start
	// PhaseDeviceOff is no failed command: the device closed the valve
	// before the end of the step, e.g. after its PulseTime (#114).
	PhaseDeviceOff = "device_off"
)

// earlyOffTolerance: a device that switches off at most this long before the
// end of a step has not shortened it. A PulseTime equal to the duration ends
// slightly before the timer of the controller.
const earlyOffTolerance = 10 * time.Second

// deviceTrigger is the history trigger of a valve closed by its device.
var deviceTrigger = Trigger{Type: "device", Source: "tasmota"}

// EarlyOffError: the device closed the valve before the end of the step.
type EarlyOffError struct {
	Ran, Planned time.Duration
}

func (e *EarlyOffError) Error() string {
	return fmt.Sprintf("Vom Gerät nach %s von %s Minuten abgeschaltet", minSec(e.Ran), minSec(e.Planned))
}

// minSec formats d as minutes and seconds (15:00).
func minSec(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Failure is a failed valve command or an early end by the device, reported to Options.OnFailure so that
// clients learn of failures that no API caller sees, such as those of
// sequences, schedules and automations (BE-02).
type Failure struct {
	ZoneID   int64
	ZoneName string
	Phase    string
	// BlockingZoneID and BlockingZoneName name the zone that could not be
	// switched off (PhaseInterlock only).
	BlockingZoneID   int64
	BlockingZoneName string
	// RunID and Kind name the run of the command; empty for a stop
	// requested by a caller (zone stop, stop-all).
	RunID   string
	Kind    Kind
	Trigger Trigger
	Err     error
	At      time.Time
}

// Options of the controller.
type Options struct {
	Store     *store.Store
	Actuators actuator.Actuator
	Clock     clock.Clock     // nil: clock.Real
	Logger    *slog.Logger    // nil: discard
	Status    StatusPublisher // nil: none
	// OnFailure, if set, is called for every failed valve command, for an
	// unconfirmed switch-off at the end of a step and for a valve that its
	// device closed early. It may be called while valve commands are
	// serialised and must not block.
	OnFailure func(Failure)
	// OnUnconfirmed, if set, is called for a command that was delivered but
	// not confirmed by the device and is no Failure: a start, a zone stop or
	// a global stop. Err is ErrUnconfirmedOn or ErrUnconfirmedOff. It must
	// not block either.
	OnUnconfirmed func(Failure)
	// OnInterrupted, if set, is called by Recover for every run that the end
	// of the backend interrupted, once per run (#116).
	OnInterrupted func(RunStatus)
	// SwitchTimeout limits one valve command (default 15s).
	SwitchTimeout time.Duration
	// KeepFinished bounds the in-memory Wait cache (default 500).
	// The persistent API history always uses store's 30-day/500 limits.
	KeepFinished int
}

type valveState int

const (
	valveOn valveState = iota
	valveUncertain
)

// valve is a valve that is not known to be off.
type valve struct {
	zone    actuator.Zone // target it was switched with
	state   valveState
	owner   *run
	release chan struct{} // closed when owner loses the valve
	// opened and planned are the start and the duration of the owner's step.
	opened  time.Time
	planned time.Duration
	// deviceOff receives how long the valve was open when the device closed
	// it early; the valve is then no longer in Controller.valves.
	deviceOff chan time.Duration
	// closing: an OFF command is under way; an OFF report is its answer.
	closing bool
	// recovering: left open by an uncontrolled end of the backend and to be
	// closed by the recovery; recoveryFailed: a failure was reported.
	recovering, recoveryFailed bool
}

func (v *valve) releaseOwner() {
	if v.owner != nil {
		close(v.release)
		v.owner = nil
	}
}

type run struct {
	spec        RunSpec
	ctx         context.Context
	cancel      context.CancelFunc
	status      RunStatus // guarded by Controller.mu
	done        chan struct{}
	started     bool // execution has taken over from preparation; guarded by Controller.mu
	interrupted bool // active at backend shutdown
}

// Controller is the run control.
type Controller struct {
	o   Options
	log *slog.Logger
	clk clock.Clock

	switchMu sync.Mutex // serialises every valve command

	mu       sync.Mutex
	valves   map[int64]*valve
	runs     map[string]*run
	finished []RunStatus
	closed   bool
	stopGen  uint64 // counts global stops; starts at 1
	stopping int    // global stops in progress; no run starts meanwhile
	wg       sync.WaitGroup

	recoverWake chan struct{} // RecoverNow
	recoverStop chan struct{} // closed by Close
}

// New returns a controller.
func New(o Options) *Controller {
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.SwitchTimeout <= 0 {
		o.SwitchTimeout = 15 * time.Second
	}
	if o.KeepFinished <= 0 {
		o.KeepFinished = store.MaxFinishedRuns
	}
	return &Controller{
		o: o, log: o.Logger, clk: o.Clock,
		valves:  map[int64]*valve{},
		runs:    map[string]*run{},
		stopGen: 1,

		recoverWake: make(chan struct{}, 1),
		recoverStop: make(chan struct{}),
	}
}

// StopGeneration returns the current stop generation; every global stop
// (StopAll, Close) increments it. See RunSpec.Generation.
func (c *Controller) StopGeneration() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopGen
}

// Recover takes the zones stored as active as valves of unknown state, and
// those of steps that were running: their ON command may have been sent just
// before the end. Interlock and stop-all switch them off after a restart;
// StartRecovery does so without waiting for either.
func (c *Controller) Recover(ctx context.Context) error {
	records, err := c.o.Store.RunRecords(ctx, c.clk.Now())
	if err != nil {
		return err
	}
	running := map[int64]bool{}
	var interrupted []RunStatus
	for _, record := range records {
		var st RunStatus
		if err := json.Unmarshal(record.Snapshot, &st); err != nil {
			if record.FinishedAt != nil {
				continue
			}
			return fmt.Errorf("recover run %s: %w", record.ID, err)
		}
		if record.FinishedAt != nil {
			if st.ReportInterruption {
				st.ReportInterruption = false
				if err := c.saveStatus(st); err != nil {
					return err
				}
				interrupted = append(interrupted, st)
			}
			continue
		}
		st.State, st.FinishedAt, st.Reason = RunInterrupted, c.clk.Now(), "Backend-Neustart; nicht fortgesetzt"
		for i := range st.Steps {
			if s := &st.Steps[i]; s.State == StepPending || s.State == StepRunning {
				if s.State == StepRunning {
					running[s.ZoneID] = true
				}
				s.State = StepInterrupted
			}
		}
		if err := c.saveStatus(st); err != nil {
			return err
		}
		interrupted = append(interrupted, st)
	}
	if c.o.OnInterrupted != nil {
		for _, st := range interrupted {
			c.o.OnInterrupted(st)
		}
	}
	zs, err := c.o.Store.ActiveZoneTargets(ctx)
	if err != nil {
		return err
	}
	for _, zt := range zs {
		delete(running, zt.ID)
	}
	for id := range running {
		zt, found, err := c.o.Store.ZoneTarget(ctx, id)
		if err != nil {
			return err
		}
		if found {
			zs = append(zs, zt)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, zt := range zs {
		if _, ok := c.valves[zt.ID]; !ok {
			c.valves[zt.ID] = &valve{zone: ToZone(zt), state: valveUncertain, recovering: true}
		}
	}
	if len(zs) > 0 {
		c.log.Warn("valves possibly left open before the restart; state unknown until switched off", "zones", len(zs))
	}
	return nil
}

// ToZone converts a stored target.
func ToZone(zt store.ZoneTarget) actuator.Zone {
	return actuator.Zone{
		ID: zt.ID, Name: zt.Name, Method: zt.Method,
		LoxoneOutput: zt.LoxoneOutput, TasmotaTopic: zt.TasmotaTopic, TasmotaRelay: zt.TasmotaRelay,
	}
}

func newRunID() string {
	return rand.Text()
}

func (c *Controller) newRun(spec RunSpec, preparing bool) (*run, error) {
	if len(spec.Steps) == 0 && spec.Kind != KindDailyCheck {
		return nil, fmt.Errorf("%w: keine Schritte", ErrInvalidRun)
	}
	for _, s := range spec.Steps {
		if s.Duration <= 0 && s.Skip == "" {
			return nil, fmt.Errorf("%w: Dauer von Zone %d", ErrInvalidRun, s.ZoneID)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{spec: spec, ctx: ctx, cancel: cancel, done: make(chan struct{}), started: !preparing}
	r.status = RunStatus{
		ID: newRunID(), Kind: spec.Kind, SequenceID: spec.SequenceID,
		State: RunAccepted, StartedAt: c.clk.Now(), Trigger: spec.Start,
		Steps: []StepStatus{}, Factor: spec.Factor,
	}
	for _, s := range spec.Steps {
		st := StepStatus{ZoneID: s.ZoneID, Duration: s.Duration, State: StepPending}
		if s.Skip != "" {
			st.State, st.Error = StepSkipped, s.Skip
		}
		r.status.Steps = append(r.status.Steps, st)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		cancel()
		return nil, ErrClosed
	}
	if spec.Generation != 0 && spec.Generation != c.stopGen {
		cancel()
		c.log.Info("run not started: global stop during its preparation", "kind", spec.Kind, "sequence", spec.SequenceID)
		return nil, ErrAborted
	}
	if c.stopping > 0 {
		cancel()
		c.log.Info("run not started: global stop in progress", "kind", spec.Kind, "sequence", spec.SequenceID)
		return nil, ErrStopInProgress
	}
	if spec.RunID != "" {
		cancel()
		existing := c.runs[spec.RunID]
		if existing == nil || existing.ctx.Err() != nil {
			return nil, ErrAborted
		}
		if existing.started || existing.status.Kind != spec.Kind {
			return nil, ErrInvalidRun
		}
		existing.spec = spec
		existing.status.SequenceID = spec.SequenceID
		existing.status.Trigger = spec.Start
		existing.status.Steps = r.status.Steps
		existing.status.Factor = spec.Factor
		if err := c.saveStatus(existing.status); err != nil {
			return nil, err
		}
		existing.started = true
		return existing, nil
	}
	if err := c.saveStatus(r.status); err != nil {
		cancel()
		return nil, err
	}
	c.runs[r.status.ID] = r
	c.wg.Add(1)
	return r, nil
}

func (c *Controller) setStep(r *run, i int, state StepState, fb string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &r.status.Steps[i]
	s.State = state
	r.status.State = RunRunning
	if fb != "" {
		s.Feedback = fb
	}
	if err != nil {
		s.Error = err.Error()
	}
	c.persist(r.status)
}

func (c *Controller) saveStatus(st RunStatus) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	record := store.RunRecord{ID: st.ID, Snapshot: b}
	if !st.FinishedAt.IsZero() {
		record.FinishedAt = &st.FinishedAt
	}
	return c.o.Store.SaveRun(context.Background(), record, c.clk.Now())
}

func (c *Controller) persist(st RunStatus) {
	if err := c.saveStatus(st); err != nil {
		c.log.Error("persist run status", "run", st.ID, "state", st.State, "error", err)
	}
}

// AcceptRun records a daily check before slow preparation. Even checks
// that skip watering or are stopped during the weather check have an ID.
func (c *Controller) AcceptRun(spec RunSpec) (string, error) {
	if spec.Kind != KindDailyCheck || len(spec.Steps) != 0 || spec.RunID != "" {
		return "", ErrInvalidRun
	}
	r, err := c.newRun(spec, true)
	if err != nil {
		return "", err
	}
	return r.status.ID, nil
}

// FinishCheck stores the daily-check report, including skipped zones.
// Only preparation is finished here; StartRun owns execution/completion.
func (c *Controller) FinishCheck(id string, err error, reason string, result json.RawMessage) {
	c.mu.Lock()
	r := c.runs[id]
	if r == nil {
		records, readErr := c.o.Store.RunRecords(context.Background(), c.clk.Now())
		if readErr != nil {
			c.log.Error("read run for daily check report", "run", id, "error", readErr)
		}
		for _, record := range records {
			if record.ID == id {
				var st RunStatus
				if decodeErr := json.Unmarshal(record.Snapshot, &st); decodeErr != nil {
					c.log.Error("decode run for daily check report", "run", id, "error", decodeErr)
					break
				}
				if reason != "" && st.State == RunCompleted {
					st.Reason = reason
				}
				st.Result = slices.Clone(result)
				c.persist(st)
				for i := range c.finished {
					if c.finished[i].ID == id {
						c.finished[i] = cloneStatus(st)
					}
				}
				break
			}
		}
		c.mu.Unlock()
		return
	}
	if reason != "" && r.ctx.Err() == nil {
		r.status.Reason = reason
	}
	r.status.Result = slices.Clone(result)
	if r.started {
		c.persist(r.status)
		c.mu.Unlock()
		return
	}
	if err != nil {
		r.status.State = RunFailed
		r.status.Reason = err.Error()
		if errors.Is(err, context.Canceled) {
			r.interrupted = true
		}
		if errors.Is(err, ErrAborted) || errors.Is(err, ErrStopInProgress) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			r.cancel()
		}
	}
	c.mu.Unlock()
	c.finish(r)
}

// finish ends r; called once by its goroutine.
func (c *Controller) finish(r *run) {
	c.mu.Lock()
	if c.runs[r.status.ID] != r {
		c.mu.Unlock()
		return
	}
	aborted := r.ctx.Err() != nil
	if aborted {
		r.status.State = RunAborted
		if r.status.Reason == "" {
			r.status.Reason = ErrAborted.Error()
			for _, s := range r.status.Steps {
				if s.State == StepInterrupted {
					r.status.Reason = "Ventil durch spaeteren Start uebernommen"
					break
				}
			}
		}
		for i := range r.status.Steps {
			if s := &r.status.Steps[i]; s.State == StepPending || s.State == StepRunning {
				s.State = StepAborted
			}
		}
	} else if r.status.State != RunFailed {
		done, failed, skipped := 0, 0, 0
		for i, s := range r.status.Steps {
			switch s.State {
			case StepDone:
				done++
			case StepSkipped:
				if r.spec.Steps[i].Skip != "" {
					skipped++
				} else {
					failed++
				}
			default:
				failed++
			}
		}
		switch {
		case failed == 0 && (done > 0 || skipped == len(r.status.Steps)):
			r.status.State = RunCompleted
		case done > 0:
			r.status.State = RunPartiallyFailed
			r.status.Reason = "Mindestens ein Schritt fehlgeschlagen"
		default:
			r.status.State = RunFailed
			r.status.Reason = "Kein Schritt erfolgreich abgeschlossen"
		}
	}
	if r.interrupted {
		r.status.State = RunInterrupted
		r.status.Reason = "Backend-Shutdown; nicht fortgesetzt"
		r.status.ReportInterruption = true
		for i := range r.status.Steps {
			if r.status.Steps[i].State == StepAborted {
				r.status.Steps[i].State = StepInterrupted
			}
		}
	}
	r.status.FinishedAt = c.clk.Now()
	c.persist(r.status)
	delete(c.runs, r.status.ID)
	c.finished = append(c.finished, cloneStatus(r.status))
	if n := len(c.finished) - c.o.KeepFinished; n > 0 {
		c.finished = slices.Delete(c.finished, 0, n)
	}
	st := r.status
	c.mu.Unlock()
	r.cancel()
	close(r.done)
	c.wg.Done()
	c.log.Info("run finished", "run", st.ID, "kind", st.Kind, "state", st.State)
}

func cloneStatus(s RunStatus) RunStatus {
	s.Steps = slices.Clone(s.Steps)
	s.Result = slices.Clone(s.Result)
	return s
}

// StartResult is the result of a manual start.
type StartResult struct {
	RunID    string
	Feedback actuator.Feedback
}

// StartZone starts a zone for a duration (manual start). It returns when
// the valve is switched on, or with the error that prevented it; the stop
// after the duration runs in the background. A zone that already runs is
// restarted with the new duration.
func (c *Controller) StartZone(zoneID int64, d time.Duration, t Trigger) (StartResult, error) {
	r, err := c.newRun(RunSpec{Kind: KindManual, Steps: []Step{{ZoneID: zoneID, Duration: d}}, Start: t, Stop: t}, false)
	if err != nil {
		return StartResult{}, err
	}
	res, v, err := c.switchOn(r, 0)
	if err != nil {
		go c.finish(r)
		return StartResult{RunID: r.status.ID}, err
	}
	go c.execute(r, 0, v)
	return StartResult{RunID: r.status.ID, Feedback: res.Feedback}, nil
}

// StartRun starts a run in the background and returns its id.
func (c *Controller) StartRun(spec RunSpec) (string, error) {
	if len(spec.Steps) == 0 {
		return "", fmt.Errorf("%w: keine Schritte", ErrInvalidRun)
	}
	r, err := c.newRun(spec, false)
	if err != nil {
		return "", err
	}
	c.log.Info("run started", "run", r.status.ID, "kind", spec.Kind, "sequence", spec.SequenceID, "steps", len(spec.Steps))
	go c.execute(r, -1, nil)
	return r.status.ID, nil
}

// execute runs the steps of r. If first >= 0, step first is already
// switched on and v is its valve.
func (c *Controller) execute(r *run, first int, v *valve) {
	defer c.finish(r)
	c.mu.Lock()
	r.status.State = RunRunning
	c.persist(r.status)
	c.mu.Unlock()
	// attempted: an earlier step was switched on or tried; the pause
	// lies between two such steps, skipped steps get none.
	attempted := first >= 0
	for i := range r.spec.Steps {
		if i < first {
			continue
		}
		st := r.spec.Steps[i]
		if st.Skip != "" {
			ctx, cancel := c.switchCtx()
			zt, found, err := c.o.Store.ZoneTarget(ctx, st.ZoneID)
			if err != nil {
				c.log.Error("lookup skipped zone", "zone", st.ZoneID, "error", err)
			} else if found && zt.Method == store.MethodLegacyMQTT && r.spec.Kind != KindManual {
				c.dbErr("write skipped history", zt.ID, c.o.Store.WriteSkippedZone(ctx, zt, r.spec.Start.Type, r.spec.Start.Source, ErrLegacyMQTT.Error()))
			}
			cancel()
			continue
		}
		if i != first {
			if r.ctx.Err() != nil {
				return
			}
			pause := attempted
			attempted = true
			if pause && r.spec.Pause > 0 {
				if clock.Sleep(r.ctx, c.clk, r.spec.Pause) != nil {
					return
				}
			}
			var err error
			_, v, err = c.switchOn(r, i)
			if err != nil {
				if r.ctx.Err() != nil {
					return
				}
				continue
			}
		}
		timer := c.clk.NewTimer(st.Duration)
		select {
		case <-timer.C():
			c.switchOffOwned(r, i)
		case ran := <-v.deviceOff:
			timer.Stop()
			c.deviceClosed(r, i, v.zone, ran)
		case <-v.release:
			// Another start took the valve over: this run ends.
			timer.Stop()
			c.setStep(r, i, StepInterrupted, "", nil)
			r.cancel()
			return
		case <-r.ctx.Done():
			// The stopper (StopZone, StopAll, Close) switches the valve off.
			timer.Stop()
			return
		}
	}
}

func (c *Controller) switchCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), c.o.SwitchTimeout)
}

// deviceClosed ends step i of r, whose valve the device closed after ran.
func (c *Controller) deviceClosed(r *run, i int, z actuator.Zone, ran time.Duration) {
	err := &EarlyOffError{Ran: ran, Planned: r.spec.Steps[i].Duration}
	c.log.Warn("device closed the valve before the end of the step", "zone", z.ID, "name", z.Name,
		"run", r.status.ID, "ran", ran.Round(time.Second).String(), "planned", err.Planned.String())
	ctx, cancel := c.switchCtx()
	defer cancel()
	c.dbErr("write history", z.ID, c.o.Store.WriteHistory(ctx, store.HistoryEntry{
		ZoneID: z.ID, ZoneName: z.Name, TriggerType: deviceTrigger.Type, TriggerSource: deviceTrigger.Source, ControlMethod: z.Method,
	}))
	c.mu.Lock()
	r.status.Steps[i].Ran = ran
	c.mu.Unlock()
	c.setStep(r, i, StepFailed, "", err)
	c.fail(c.runFailure(r, z, PhaseDeviceOff, r.spec.Start, err))
}

// switchOn switches step i of r on, after the interlock.
func (c *Controller) switchOn(r *run, i int) (actuator.Result, *valve, error) {
	st := r.spec.Steps[i]
	c.setStep(r, i, StepRunning, "", nil)
	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	if r.ctx.Err() != nil {
		c.setStep(r, i, StepAborted, "", ErrAborted)
		return actuator.Result{}, nil, ErrAborted
	}
	ctx, cancel := c.switchCtx()
	defer cancel()

	wm, err := c.o.Store.WinterMode(ctx)
	if err != nil {
		c.setStep(r, i, StepFailed, "", err)
		return actuator.Result{}, nil, err
	}
	if wm.Enabled {
		c.setStep(r, i, StepSkipped, "", ErrWinterLock)
		return actuator.Result{}, nil, ErrWinterLock
	}
	zt, ok, err := c.o.Store.ZoneTarget(ctx, st.ZoneID)
	if err == nil && !ok {
		err = ErrZoneNotFound
	}
	if err != nil {
		c.setStep(r, i, StepFailed, "", err)
		return actuator.Result{}, nil, err
	}
	z := ToZone(zt)
	if z.Method == store.MethodLegacyMQTT {
		c.setStep(r, i, StepSkipped, "", ErrLegacyMQTT)
		if r.spec.Kind != KindManual {
			c.dbErr("write skipped history", z.ID, c.o.Store.WriteSkippedZone(ctx, zt, r.spec.Start.Type, r.spec.Start.Source, ErrLegacyMQTT.Error()))
		}
		c.log.Warn("zone skipped", "zone", z.ID, "name", z.Name, "reason", ErrLegacyMQTT)
		return actuator.Result{}, nil, ErrLegacyMQTT
	}

	// Interlock: every other valve must be known to be off first (BE-02).
	for _, other := range c.openValves(z.ID) {
		res, err := c.switchOffLocked(other, Trigger{Type: r.spec.Start.Type, Source: "interlock"})
		if err == nil && res.Feedback == actuator.Unconfirmed {
			err = ErrUnconfirmedOff
		}
		if err != nil {
			serr := &SwitchError{ZoneID: other.ID, ZoneName: other.Name, Interlock: true, Err: err}
			c.log.Error("interlock failed, zone not started", "zone", z.ID, "open_zone", other.ID, "error", err)
			c.setStep(r, i, StepFailed, "", serr)
			f := c.runFailure(r, z, PhaseInterlock, r.spec.Start, serr)
			f.BlockingZoneID, f.BlockingZoneName = other.ID, other.Name
			c.fail(f)
			return actuator.Result{}, nil, serr
		}
	}

	res, err := c.o.Actuators.Switch(ctx, z, true)
	if err != nil {
		serr := &SwitchError{ZoneID: z.ID, ZoneName: z.Name, On: true, Err: err}
		c.log.Error("switching on failed", "zone", z.ID, "method", z.Method, "error", err)
		// The command may have reached the device: switch off again.
		if _, offErr := c.switchOffLocked(z, Trigger{Type: r.spec.Start.Type, Source: "start_failed"}); offErr != nil {
			c.log.Error("switching off after failed start failed; valve state unknown", "zone", z.ID, "error", offErr)
		}
		c.setStep(r, i, StepFailed, "", serr)
		c.fail(c.runFailure(r, z, PhaseStart, r.spec.Start, serr))
		return actuator.Result{}, nil, serr
	}

	v := &valve{zone: z, state: valveOn, owner: r, release: make(chan struct{}),
		opened: c.clk.Now(), planned: st.Duration, deviceOff: make(chan time.Duration, 1)}
	if res.Feedback == actuator.Unconfirmed {
		v.state = valveUncertain
	}
	c.mu.Lock()
	if prev := c.valves[z.ID]; prev != nil {
		prev.releaseOwner()
	}
	c.valves[z.ID] = v
	c.mu.Unlock()

	if res.Feedback != actuator.Unconfirmed {
		c.dbErr("set zone active", z.ID, c.o.Store.SetZoneActive(ctx, z.ID, true))
	}
	minutes := int64(st.Duration / time.Minute)
	c.dbErr("write history", z.ID, c.o.Store.WriteHistory(ctx, store.HistoryEntry{
		ZoneID: z.ID, ZoneName: z.Name, Start: true, TriggerType: r.spec.Start.Type,
		TriggerSource: r.spec.Start.Source, ControlMethod: z.Method, Duration: minutes,
	}))
	if c.o.Status != nil && res.Feedback != actuator.Unconfirmed {
		c.o.Status.ZoneStatus(ctx, z, true, r.spec.Start, minutes)
	}
	c.log.Info("zone on", "zone", z.ID, "name", z.Name, "method", z.Method, "run", r.status.ID,
		"kind", r.spec.Kind, "minutes", minutes, "feedback", res.Feedback.String())
	c.setStep(r, i, StepRunning, res.Feedback.String(), nil)
	if res.Feedback == actuator.Unconfirmed {
		c.unconfirmed(c.runFailure(r, z, PhaseStart, r.spec.Start, ErrUnconfirmedOn))
	}

	// Stopped while switching on: do not leave the valve open.
	if r.ctx.Err() != nil {
		if _, err := c.switchOffLocked(z, r.spec.Stop); err != nil {
			c.log.Error("switching off after stop during start failed", "zone", z.ID, "error", err)
		}
		c.setStep(r, i, StepAborted, "", ErrAborted)
		return actuator.Result{}, nil, ErrAborted
	}
	return res, v, nil
}

// openValves returns the targets of the valves not known to be off, except
// zone id.
func (c *Controller) openValves(except int64) []actuator.Zone {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []actuator.Zone
	for id, v := range c.valves {
		if id != except {
			out = append(out, v.zone)
		}
	}
	slices.SortFunc(out, func(a, b actuator.Zone) int { return int(a.ID - b.ID) })
	return out
}

// fail reports f to Options.OnFailure.
func (c *Controller) fail(f Failure) {
	if c.o.OnFailure == nil {
		return
	}
	f.At = c.clk.Now()
	c.o.OnFailure(f)
}

// unconfirmed reports f to Options.OnUnconfirmed.
func (c *Controller) unconfirmed(f Failure) {
	if c.o.OnUnconfirmed == nil {
		return
	}
	f.At = c.clk.Now()
	c.o.OnUnconfirmed(f)
}

// runFailure is a failure of a command of run r.
func (c *Controller) runFailure(r *run, z actuator.Zone, phase string, t Trigger, err error) Failure {
	return Failure{ZoneID: z.ID, ZoneName: z.Name, Phase: phase, RunID: r.status.ID, Kind: r.spec.Kind, Trigger: t, Err: err}
}

func (c *Controller) dbErr(op string, zone int64, err error) {
	if err != nil {
		c.log.Error("database", "op", op, "zone", zone, "error", err)
	}
}

// switchOffLocked switches z off; switchMu must be held. The owner of the
// valve loses it. Only a delivered OFF without pending confirmation makes
// the valve known to be off.
func (c *Controller) switchOffLocked(z actuator.Zone, t Trigger) (actuator.Result, error) {
	ctx, cancel := c.switchCtx()
	defer cancel()
	c.mu.Lock()
	if v := c.valves[z.ID]; v != nil {
		v.closing = true
	}
	c.mu.Unlock()
	res, err := c.o.Actuators.Switch(ctx, z, false)
	c.mu.Lock()
	v := c.valves[z.ID]
	if v != nil {
		v.closing = false
	}
	if v != nil && !(err != nil && actuator.NotSent(err)) {
		v.releaseOwner()
	}
	switch {
	case err != nil && actuator.NotSent(err):
		// Nothing was sent: the valve keeps its state.
	case err != nil, res.Feedback == actuator.Unconfirmed:
		if v == nil {
			c.valves[z.ID] = &valve{zone: z, state: valveUncertain}
		} else {
			v.state = valveUncertain
		}
	default:
		delete(c.valves, z.ID)
	}
	c.mu.Unlock()
	if err != nil {
		c.log.Error("switching off failed", "zone", z.ID, "method", z.Method, "error", err)
		return res, &SwitchError{ZoneID: z.ID, ZoneName: z.Name, Err: err}
	}
	if res.Feedback != actuator.Unconfirmed {
		c.dbErr("set zone inactive", z.ID, c.o.Store.SetZoneActive(ctx, z.ID, false))
	}
	// The recovery repeats an unconfirmed command until it is confirmed;
	// only then it belongs into the history.
	if t != restartTrigger || res.Feedback != actuator.Unconfirmed {
		c.dbErr("write history", z.ID, c.o.Store.WriteHistory(ctx, store.HistoryEntry{
			ZoneID: z.ID, ZoneName: z.Name, TriggerType: t.Type, TriggerSource: t.Source, ControlMethod: z.Method,
		}))
	}
	if c.o.Status != nil && res.Feedback != actuator.Unconfirmed {
		c.o.Status.ZoneStatus(ctx, z, false, t, 0)
	}
	c.log.Info("zone off", "zone", z.ID, "name", z.Name, "method", z.Method, "trigger", t.Source,
		"feedback", res.Feedback.String())
	return res, nil
}

// switchOffOwned ends step i of r after its duration, if r still owns the
// valve.
func (c *Controller) switchOffOwned(r *run, i int) {
	st := r.spec.Steps[i]
	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	c.mu.Lock()
	v := c.valves[st.ZoneID]
	owned := v != nil && v.owner == r
	var z actuator.Zone
	if owned {
		z = v.zone
	}
	c.mu.Unlock()
	if !owned {
		c.setStep(r, i, StepInterrupted, "", nil)
		r.cancel()
		return
	}
	res, err := c.switchOffLocked(z, r.spec.Stop)
	if err == nil {
		c.mu.Lock()
		r.status.Steps[i].StopFeedback = res.Feedback.String()
		c.mu.Unlock()
	}
	if err == nil && res.Feedback == actuator.Unconfirmed {
		err = &SwitchError{ZoneID: z.ID, ZoneName: z.Name, Err: ErrUnconfirmedOff}
	}
	if err != nil {
		c.setStep(r, i, StepFailed, "", err)
		c.fail(c.runFailure(r, z, PhaseStop, r.spec.Stop, err))
		return
	}
	c.setStep(r, i, StepDone, "", nil)
}

// StopZone stops a zone: it aborts the run that owns the zone (E-04) and
// switches the valve off, also if the controller does not know it as open.
func (c *Controller) StopZone(ctx context.Context, zoneID int64, t Trigger) (actuator.Result, error) {
	zt, found, err := c.o.Store.ZoneTarget(ctx, zoneID)
	if err != nil {
		return actuator.Result{}, err
	}
	before := c.cancelOwner(zoneID)
	var after *run
	res, err := func() (actuator.Result, error) {
		c.switchMu.Lock()
		defer c.switchMu.Unlock()
		// A start that was in progress has registered its run by now.
		after = c.cancelOwner(zoneID)
		c.mu.Lock()
		v := c.valves[zoneID]
		c.mu.Unlock()
		var z actuator.Zone
		switch {
		case v != nil:
			z = stopTarget(v.zone, zt, found) // the target the valve was switched with
		case found:
			z = ToZone(zt)
		default:
			return actuator.Result{}, ErrZoneNotFound
		}
		res, err := c.switchOffLocked(z, t)
		if err != nil {
			c.fail(Failure{ZoneID: z.ID, ZoneName: z.Name, Phase: PhaseStop, Trigger: t, Err: err})
		} else if res.Feedback == actuator.Unconfirmed {
			c.unconfirmed(Failure{ZoneID: z.ID, ZoneName: z.Name, Phase: PhaseStop, Trigger: t, Err: ErrUnconfirmedOff})
		}
		return res, err
	}()
	if waitErr := c.waitStopped(ctx, []*run{before, after}); err == nil {
		err = waitErr
	}
	return res, err
}

// stopTarget returns the target to switch a known valve off with: the one
// it was switched with, so that a changed target never leaves the old valve
// open. A valve remembered with the removed generic MQTT control cannot be
// switched with that target; once the zone has been changed to loxone or
// tasmota, the current target is used, so that the valve can be closed and
// stops blocking other starts.
func stopTarget(remembered actuator.Zone, current store.ZoneTarget, found bool) actuator.Zone {
	if remembered.Method == store.MethodLegacyMQTT && found && current.Method != store.MethodLegacyMQTT {
		return ToZone(current)
	}
	return remembered
}

func (c *Controller) cancelOwner(zoneID int64) *run {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.valves[zoneID]; v != nil && v.owner != nil {
		v.owner.status.Reason = fmt.Sprintf("Zone %d gestoppt", zoneID)
		v.owner.cancel()
		return v.owner
	}
	return nil
}

// Wait only outside switchMu: a cancelled run may still be waiting for
// that mutex before it can observe cancellation and finish.
func (c *Controller) waitStopped(ctx context.Context, runs []*run) error {
	for _, r := range runs {
		if r == nil {
			continue
		}
		c.mu.Lock()
		preparing := !r.started
		c.mu.Unlock()
		if preparing {
			c.finish(r)
		}
		select {
		case <-r.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// ZoneError is a zone that could not be switched off.
type ZoneError struct {
	ZoneID int64
	Err    error
}

// StopAllResult is the result of StopAll.
type StopAllResult struct {
	// ZonesStopped is the number of zones an OFF command was delivered to.
	ZonesStopped int
	// RunsStopped is the number of aborted runs other than manual starts
	// (sequences, daily check, automation).
	RunsStopped int
	// Unconfirmed lists zones whose device did not confirm OFF.
	Unconfirmed []int64
	// Failed lists zones whose OFF command failed.
	Failed []ZoneError
}

// StopAll aborts every run, including runs still being prepared (see
// RunSpec.Generation), and switches off every valve that is not known to
// be off, including zones stored as active (BE-01). While it runs, every
// start is rejected with ErrStopInProgress. It does not disable later
// runs: schedules and automations prepared after it start normally.
func (c *Controller) StopAll(ctx context.Context, t Trigger) (StopAllResult, error) {
	var res StopAllResult
	var stopped []*run
	c.mu.Lock()
	c.stopGen++
	c.stopping++
	defer func() {
		c.mu.Lock()
		c.stopping--
		c.mu.Unlock()
	}()
	for _, r := range c.runs {
		stopped = append(stopped, r)
		if r.ctx.Err() == nil {
			r.status.Reason = "Globalstopp (" + t.Source + ")"
			r.cancel()
			if r.spec.Kind != KindManual {
				res.RunsStopped++
			}
		}
	}
	c.mu.Unlock()

	err := func() error {
		c.switchMu.Lock()
		defer c.switchMu.Unlock()
		stored, err := c.o.Store.ActiveZoneTargets(ctx)
		if err != nil {
			return err
		}
		targets := map[int64]actuator.Zone{}
		current := map[int64]store.ZoneTarget{}
		for _, zt := range stored {
			targets[zt.ID] = ToZone(zt)
			current[zt.ID] = zt
		}
		c.mu.Lock()
		for id, v := range c.valves {
			zt, ok := current[id]
			targets[id] = stopTarget(v.zone, zt, ok)
		}
		c.mu.Unlock()
		ids := make([]int64, 0, len(targets))
		for id := range targets {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			r, err := c.switchOffLocked(targets[id], t)
			if err != nil {
				res.Failed = append(res.Failed, ZoneError{ZoneID: id, Err: err})
				c.fail(Failure{ZoneID: id, ZoneName: targets[id].Name, Phase: PhaseStop, Trigger: t, Err: err})
				continue
			}
			res.ZonesStopped++
			if r.Feedback == actuator.Unconfirmed {
				res.Unconfirmed = append(res.Unconfirmed, id)
				c.unconfirmed(Failure{ZoneID: id, ZoneName: targets[id].Name, Phase: PhaseStop, Trigger: t, Err: ErrUnconfirmedOff})
			}
		}
		c.log.Info("stop all", "zones_stopped", res.ZonesStopped, "runs_stopped", res.RunsStopped,
			"unconfirmed", len(res.Unconfirmed), "failed", len(res.Failed))
		return nil
	}()
	if waitErr := c.waitStopped(ctx, stopped); err == nil {
		err = waitErr
	}
	return res, err
}

// DeviceFeedback takes a state reported by a Tasmota device: the zones on
// that relay are stored as active or inactive and the valve state follows
// the report. An OFF that the controller did not request ends the step of the
// run that owns the valve (#114). It never waits for a valve command. It
// returns the zones of the relay.
func (c *Controller) DeviceFeedback(ctx context.Context, rep actuator.Report) []store.ZoneTarget {
	zs, err := c.o.Store.ZonesByTasmota(ctx, rep.Device, rep.Relay)
	if err != nil {
		c.log.Error("database", "op", "zones by tasmota", "error", err)
		return nil
	}
	for _, zt := range zs {
		c.dbErr("set zone active from feedback", zt.ID, c.o.Store.SetZoneActive(ctx, zt.ID, rep.On))
		c.mu.Lock()
		v := c.valves[zt.ID]
		switch {
		case rep.On && v == nil:
			c.valves[zt.ID] = &valve{zone: ToZone(zt), state: valveOn}
		case rep.On:
			v.state = valveOn
		case v != nil && c.closedEarly(v, rep):
			v.deviceOff <- c.clk.Now().Sub(v.opened)
			delete(c.valves, zt.ID)
		case v != nil && v.owner == nil:
			delete(c.valves, zt.ID)
		}
		c.mu.Unlock()
		c.log.Debug("tasmota feedback", "zone", zt.ID, "device", rep.Device, "relay", rep.Relay, "on", rep.On)
		if c.o.Status != nil {
			c.o.Status.ZoneReported(ctx, ToZone(zt), rep.On)
		}
	}
	return zs
}

// closedEarly reports whether the OFF report rep means that the device closed
// the valve of a run by itself and too early; mu must be held. The valve must
// have been known to be on: after an unconfirmed ON the report may be older
// than the command. The zone may have got another relay since the start.
func (c *Controller) closedEarly(v *valve, rep actuator.Report) bool {
	return v.owner != nil && !v.closing && v.state == valveOn &&
		v.zone.Method == store.MethodTasmota && v.zone.TasmotaTopic == rep.Device && v.zone.Relay() == rep.Relay &&
		v.opened.Add(v.planned).Sub(c.clk.Now()) > earlyOffTolerance
}

// Valve states reported by ValveState (GET /api/zones, BE-02).
const (
	ValveOn        = "on"        // switched on by a delivered or confirmed command, or reported on
	ValveOff       = "off"       // not known to be open
	ValveUncertain = "uncertain" // state unknown: failed or unconfirmed command, or active after a restart
)

// ValveStates returns the state of every valve that is not known to be
// off; zones missing from the map are ValveOff.
func (c *Controller) ValveStates() map[int64]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[int64]string, len(c.valves))
	for id, v := range c.valves {
		if v.state == valveUncertain {
			out[id] = ValveUncertain
		} else {
			out[id] = ValveOn
		}
	}
	return out
}

// Forget drops the valve state of a deleted zone and aborts its run. The
// caller has tried to switch it off; an unconfirmed valve of a zone that no
// longer exists must not block the interlock of the other zones.
func (c *Controller) Forget(zoneID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.valves[zoneID]; v != nil {
		if v.owner != nil {
			v.owner.cancel()
		}
		v.releaseOwner()
		delete(c.valves, zoneID)
		c.log.Warn("valve state of deleted zone dropped", "zone", zoneID)
	}
}

// Runs returns the active runs and the last finished ones, oldest first.
func (c *Controller) Runs() []RunStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]RunStatus, 0, len(c.finished)+len(c.runs))
	for _, s := range c.finished {
		out = append(out, cloneStatus(s))
	}
	var active []RunStatus
	for _, r := range c.runs {
		active = append(active, cloneStatus(r.status))
	}
	slices.SortFunc(active, func(a, b RunStatus) int { return a.StartedAt.Compare(b.StartedAt) })
	return append(out, active...)
}

// Wait waits until run id has finished and returns its status.
func (c *Controller) Wait(ctx context.Context, id string) (RunStatus, error) {
	c.mu.Lock()
	r, ok := c.runs[id]
	if !ok {
		defer c.mu.Unlock()
		for _, s := range c.finished {
			if s.ID == id {
				return cloneStatus(s), nil
			}
		}
		return RunStatus{}, fmt.Errorf("Ablauf %s unbekannt", id)
	}
	c.mu.Unlock()
	select {
	case <-r.done:
	case <-ctx.Done():
		return RunStatus{}, ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneStatus(r.status), nil
}

// OpenZones returns the zones that are not known to be off.
func (c *Controller) OpenZones() []int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]int64, 0, len(c.valves))
	for id := range c.valves {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Close rejects new runs, aborts every run and switches every valve off
// (the Node backend left valves open on shutdown), then waits for the run
// goroutines until ctx is done.
func (c *Controller) Close(ctx context.Context) error {
	c.mu.Lock()
	if !c.closed {
		close(c.recoverStop)
	}
	c.closed = true
	for _, r := range c.runs {
		r.interrupted = true
	}
	c.mu.Unlock()
	res, err := c.StopAll(ctx, Trigger{Type: "system", Source: "shutdown"})
	done := make(chan struct{})
	go func() { c.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if len(res.Failed) > 0 {
		return fmt.Errorf("%d Zonen konnten nicht ausgeschaltet werden", len(res.Failed))
	}
	return nil
}
