// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/control"
)

type runStepView struct {
	ZoneID          int64             `json:"zone_id"`
	DurationSeconds float64           `json:"duration_seconds"`
	State           control.StepState `json:"state"`
	StartFeedback   string            `json:"start_feedback"`
	StopFeedback    string            `json:"stop_feedback"`
	DeviceConfirmed bool              `json:"device_confirmed"`
	Error           string            `json:"error,omitempty"`
}

// runFactorView is the factor that scaled the durations (#115).
type runFactorView struct {
	Value    float64 `json:"value"`
	Source   string  `json:"source"`
	Fallback string  `json:"fallback,omitempty"`
}

type runView struct {
	ID              string           `json:"id"`
	Kind            control.Kind     `json:"kind"`
	SequenceID      int64            `json:"sequence_id,omitempty"`
	State           control.RunState `json:"state"`
	TriggerType     string           `json:"trigger_type"`
	TriggerSource   string           `json:"trigger_source"`
	StartedAt       time.Time        `json:"started_at"`
	FinishedAt      *time.Time       `json:"finished_at"`
	CurrentZoneID   *int64           `json:"current_zone_id"`
	CurrentStep     *int             `json:"current_step"`
	DeviceConfirmed bool             `json:"device_confirmed"`
	Reason          string           `json:"reason,omitempty"`
	Factor          *runFactorView   `json:"factor,omitempty"`
	Steps           []runStepView    `json:"steps"`
	Result          json.RawMessage  `json:"result,omitempty"`
}

func viewRun(st control.RunStatus) runView {
	v := runView{
		ID: st.ID, Kind: st.Kind, SequenceID: st.SequenceID, State: st.State,
		TriggerType: st.Trigger.Type, TriggerSource: st.Trigger.Source,
		StartedAt: st.StartedAt, Reason: st.Reason, Steps: []runStepView{},
	}
	if string(st.Result) != "null" {
		v.Result = st.Result
	}
	if st.Factor != nil {
		v.Factor = &runFactorView{st.Factor.Value, st.Factor.Source, st.Factor.Fallback}
	}
	if !st.FinishedAt.IsZero() {
		v.FinishedAt = &st.FinishedAt
	}
	executed, confirmed := 0, true
	for i, s := range st.Steps {
		deviceConfirmed := s.State == control.StepDone && s.Feedback == "confirmed" && s.StopFeedback == "confirmed"
		v.Steps = append(v.Steps, runStepView{
			ZoneID: s.ZoneID, DurationSeconds: s.Duration.Seconds(), State: s.State,
			StartFeedback: s.Feedback, StopFeedback: s.StopFeedback,
			DeviceConfirmed: deviceConfirmed, Error: s.Error,
		})
		if s.State == control.StepRunning && st.FinishedAt.IsZero() {
			zoneID, index := s.ZoneID, i
			v.CurrentZoneID, v.CurrentStep = &zoneID, &index
		}
		if s.State != control.StepSkipped {
			executed++
			confirmed = confirmed && deviceConfirmed
		}
	}
	v.DeviceConfirmed = st.State == control.RunCompleted && executed > 0 && confirmed
	return v
}

// runs is a complete reconnect snapshot, not an event stream or valve state.
func (s *server) runs(w http.ResponseWriter, r *http.Request) {
	records, err := s.Store.RunRecords(r.Context(), s.Now())
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	runs := []runView{}
	for _, record := range records {
		var st control.RunStatus
		if err := json.Unmarshal(record.Snapshot, &st); err != nil {
			s.internalError(w, r, err, true)
			return
		}
		runs = append(runs, viewRun(st))
	}
	slices.SortFunc(runs, func(a, b runView) int {
		if n := b.StartedAt.Compare(a.StartedAt); n != 0 {
			return n
		}
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	if id := r.PathValue("id"); id != "" {
		for _, run := range runs {
			if run.ID == id {
				writeJSON(w, http.StatusOK, map[string]any{"success": true, "run": run})
				return
			}
		}
		failure(w, http.StatusNotFound, "Ablauf nicht gefunden")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "runs": runs})
}
