// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package irrigation is the domain logic of the backend (plan 5.5): the
// watering decision from soil moisture (BE-05, E-06), the seasonal
// adjustment of durations (BE-06, E-07) and the plans of sequences, the
// daily check and the moisture automation, and running them (automation.go).
// Runs are executed by the run control (package control); the scheduler
// (package scheduler) triggers them at their times (plan 5.6).
package irrigation

import (
	"fmt"
	"math"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Pauses between two zones, as in the Node backend.
const (
	SequencePause   = 5 * time.Second
	DailyCheckPause = 60 * time.Second
)

// Seasonal adjustment (E-07).
const (
	// DefaultFactor applies if the factor of the month is missing.
	DefaultFactor = 1.0
	// MinFactor: below it no zone is watered; this includes 0 %.
	MinFactor = 0.1
	// MinMinutes: an adjusted duration below it is skipped.
	MinMinutes = 2
)

// Defaults of the Node backend for missing (NULL) zone values. Stored
// values are used as they are, 0 included (BE-05: no truthiness).
const (
	DefaultThreshold = 30
	DefaultOptimal   = 60
	DefaultMinutes   = 10
)

// MaxMoistureMinutes is the longest duration MoistureDecision decides on.
const MaxMoistureMinutes = 30

// DefaultMoistureMaxAge is the age after which a moisture measurement is
// stale.
const DefaultMoistureMaxAge = 24 * time.Hour

// Adjustment is a base duration after the seasonal adjustment.
type Adjustment struct {
	Base    int64   // minutes before the adjustment
	Factor  float64 // seasonal factor 0..1 or weather factor (#115)
	Minutes int64   // adjusted minutes; 0 if skipped
	Skip    string  // reason if the zone is not watered
}

// Percent formats a factor as percentage like the Node backend (0.85 -> 85).
func Percent(f float64) string { return fmt.Sprintf("%.0f", f*100) }

// roundJS is JavaScript Math.round for the non-negative durations here.
func roundJS(x float64) int64 { return int64(math.Floor(x + 0.5)) }

// Adjust applies the seasonal factor to a base duration in minutes (E-07):
// minutes = round(base * factor); a factor below 10 % (0 % included) or a
// result below 2 minutes skips the zone. The rule is the same for
// sequences, schedules, the daily check and the moisture automation.
func Adjust(base int64, factor float64) Adjustment {
	a := Adjustment{Base: base, Factor: factor}
	if factor < MinFactor {
		a.Skip = fmt.Sprintf("Saisonaler Faktor zu niedrig (%s%%)", Percent(factor))
		return a
	}
	m := max(1, roundJS(float64(base)*factor))
	if m < MinMinutes {
		a.Skip = fmt.Sprintf("Dauer zu kurz (%d Min < %d Min)", m, MinMinutes)
		return a
	}
	a.Minutes = m
	return a
}

// Sources of a factor.
const (
	SourceSeason  = "season"
	SourceWeather = "weather"
)

// Scale adjusts durations with the factor of a run (#115). A weather factor
// above 100 % extends a zone at most to its limit, PulseTimeReserve before its
// device closes the valve by itself.
type Scale struct {
	control.Factor
	Limits map[int64]int64 // minutes by zone ID; without an entry no limit
}

// Seasonal is the scale of a seasonal factor.
func Seasonal(factor float64) Scale {
	return Scale{Factor: control.Factor{Value: factor, Source: SourceSeason}}
}

func (s Scale) adjust(zoneID, base int64) Adjustment {
	a := Adjust(base, s.Value)
	if a.Skip != "" && s.Value < MinFactor && s.Source == SourceWeather {
		a.Skip = fmt.Sprintf("Wetterfaktor zu niedrig (%s%%)", Percent(s.Value))
	}
	if limit, ok := s.Limits[zoneID]; ok {
		a.Minutes = min(a.Minutes, max(base, limit))
	}
	return a
}

// SequenceSteps adjusts the steps of a sequence to the season or the
// weather, in their order. Skipped steps stay in the run with their reason.
func SequenceSteps(steps []store.SequenceStep, scale Scale) []control.Step {
	out := make([]control.Step, 0, len(steps))
	for _, st := range steps {
		a := scale.adjust(st.ZoneID, st.Duration)
		out = append(out, control.Step{ZoneID: st.ZoneID, Duration: time.Duration(a.Minutes) * time.Minute, Skip: a.Skip})
	}
	return out
}

// MoistureStatus tells whether a zone has a usable moisture measurement
// (BE-05). The API shows it as moisture_status.
type MoistureStatus string

// Moisture states.
const (
	MoistureValid    MoistureStatus = "valid"   // measured, 0..100, not older than the maximum age
	MoistureMissing  MoistureStatus = "missing" // no measurement received (also legacy values without origin)
	MoistureStale    MoistureStatus = "stale"   // older than the maximum age
	MoistureInvalid  MoistureStatus = "invalid" // stored value outside 0..100 or NULL
	MoistureDisabled MoistureStatus = "disabled"
)

// Moisture returns the state of the moisture of a zone at now. A value
// without time of measurement is missing, whatever it is: the 0 of new
// zones and of databases written by the Node backend is no measurement.
func Moisture(value *int64, updatedAt *time.Time, now time.Time, maxAge time.Duration) MoistureStatus {
	switch {
	case updatedAt == nil:
		return MoistureMissing
	case value == nil || *value < 0 || *value > 100:
		return MoistureInvalid
	case now.Sub(*updatedAt) > maxAge:
		return MoistureStale
	}
	return MoistureValid
}

func orDefault(p *int64, def int64) int64 {
	if p == nil {
		return def
	}
	return *p
}

// Decision is the watering decision for one zone.
type Decision struct {
	Water   bool
	Minutes int64 // before the seasonal adjustment
	Reason  string
	Status  MoistureStatus
}

// MoistureDecision decides from the moisture of a zone, as the moisture
// automation of the Node backend, without truthiness fallbacks (BE-05):
// at or above the optimum no watering, above the threshold no watering,
// otherwise 10 minutes plus 2 per 5 points below the optimum, at most 30.
// A moisture equal to the threshold waters. Without a valid measurement
// the zone is not watered: the automation has nothing to decide on.
func MoistureDecision(z store.AutomationZone, now time.Time, maxAge time.Duration) Decision {
	st := Moisture(z.Moisture, z.MoistureUpdatedAt, now, maxAge)
	if st != MoistureValid {
		return Decision{Status: st, Reason: "Keine gültige Feuchtigkeitsmessung (" + string(st) + ")"}
	}
	m := *z.Moisture
	threshold := orDefault(z.MoistureThreshold, DefaultThreshold)
	optimal := orDefault(z.MoistureOptimal, DefaultOptimal)
	switch {
	case m >= optimal:
		return Decision{Status: st, Reason: "Feuchtigkeit ausreichend"}
	case m > threshold:
		return Decision{Status: st, Reason: "Noch über Schwellwert"}
	}
	minutes := min(DefaultMinutes+(optimal-m)/5*2, MaxMoistureMinutes)
	return Decision{Water: true, Minutes: minutes, Status: st,
		Reason: fmt.Sprintf("Zu trocken (%d%%), kein Regen in Sicht", m)}
}

// ZoneResult is the outcome of an automation for one zone.
type ZoneResult struct {
	ZoneID  int64
	Name    string
	Minutes int64  // adjusted minutes if watered
	Skip    string // reason if not watered
	// Hint: watered without a valid moisture measurement (E-06).
	Hint   string
	Status MoistureStatus
}

// Plan is a planned automation run: the steps for the run control and the
// result per zone.
type Plan struct {
	Factor  float64
	Steps   []control.Step
	Results []ZoneResult
}

// Watered returns the zones that get a step.
func (p Plan) Watered() []ZoneResult {
	var out []ZoneResult
	for _, r := range p.Results {
		if r.Skip == "" {
			out = append(out, r)
		}
	}
	return out
}

// DailyCheckZones plans the daily check in single-zone mode over the
// enabled zones in their order (priority). A zone whose valid measurement
// is above its threshold is skipped. Without a valid or current
// measurement the zone is watered with its default duration and the result
// carries a hint (E-06). The default duration is adjusted to the season or
// the weather; a factor of 0 % waters no zone (BE-06, E-07).
func DailyCheckZones(zones []store.AutomationZone, scale Scale, now time.Time, maxAge time.Duration) Plan {
	return dailyCheckZonesPlan(zones, scale, now, maxAge, true)
}

func dailyCheckZonesPlan(zones []store.AutomationZone, scale Scale, now time.Time, maxAge time.Duration, enabled bool) Plan {
	p := Plan{Factor: scale.Value}
	for _, z := range zones {
		r := ZoneResult{ZoneID: z.ID, Name: z.Name}
		if enabled {
			r.Status = Moisture(z.Moisture, z.MoistureUpdatedAt, now, maxAge)
			threshold := orDefault(z.MoistureThreshold, DefaultThreshold)
			if r.Status == MoistureValid && *z.Moisture > threshold {
				r.Skip = fmt.Sprintf("Feuchtigkeit %d%% über Schwellwert %d%%", *z.Moisture, threshold)
				p.Results = append(p.Results, r)
				continue
			}
			if r.Status != MoistureValid {
				r.Hint = "Keine gültige Feuchtigkeitsmessung (" + string(r.Status) + "): Standarddauer"
			}
		} else {
			r.Status = MoistureDisabled
		}
		base := orDefault(z.DefaultDuration, DefaultMinutes)
		if base <= 0 {
			base = DefaultMinutes
		}
		a := scale.adjust(z.ID, base)
		r.Minutes, r.Skip = a.Minutes, a.Skip
		p.Results = append(p.Results, r)
		if a.Skip == "" {
			p.Steps = append(p.Steps, control.Step{ZoneID: z.ID, Duration: time.Duration(a.Minutes) * time.Minute})
		}
	}
	return p
}

// MoistureAutomation plans the moisture automation: zones with
// auto_water_enabled whose moisture decision waters, with the decided
// duration adjusted to the season (E-07). The weather factor does not apply:
// the measurement already contains rain and evapotranspiration (#115).
func MoistureAutomation(zones []store.AutomationZone, factor float64, now time.Time, maxAge time.Duration) Plan {
	p := Plan{Factor: factor}
	for _, z := range zones {
		if !z.AutoWaterEnabled {
			continue
		}
		d := MoistureDecision(z, now, maxAge)
		r := ZoneResult{ZoneID: z.ID, Name: z.Name, Status: d.Status}
		if !d.Water {
			r.Skip = d.Reason
			p.Results = append(p.Results, r)
			continue
		}
		a := Adjust(d.Minutes, factor)
		r.Minutes, r.Skip = a.Minutes, a.Skip
		p.Results = append(p.Results, r)
		if a.Skip == "" {
			p.Steps = append(p.Steps, control.Step{ZoneID: z.ID, Duration: time.Duration(a.Minutes) * time.Minute})
		}
	}
	return p
}
