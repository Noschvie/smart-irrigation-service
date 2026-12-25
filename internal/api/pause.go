// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"net/http"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/scheduler"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Pause of the automations (#117): exactly one period, without effect on
// manual starts and running irrigation.

// A pause lasts at most ten days (product owner, 2026-12-25), so that a
// forgotten one does not dry out the garden. It may be planned up to
// maxPauseLead ahead, which catches a mistyped year.
const (
	maxPauseDays = 10
	maxPauseLead = 366 * 24 * time.Hour
)

const (
	msgPauseNotLoaded = "Pause konnte nicht geladen werden"
	msgPauseNotSaved  = "Pause konnte nicht gespeichert werden"
)

// pauseStatus is the pause as the API shows it. start and end are null
// without a pause or once it is over; a pause that has not begun yet has
// both with active false.
type pauseStatus struct {
	Active bool    `json:"active"`
	Start  *string `json:"start"`
	End    *string `json:"end"`
}

func (s *server) pauseStatus(p store.Pause) pauseStatus {
	now := s.Now()
	if p.Over(now) {
		return pauseStatus{}
	}
	start, end := p.Start.In(s.Location).Format(time.RFC3339), p.End.In(s.Location).Format(time.RFC3339)
	return pauseStatus{Active: p.Active(now), Start: &start, End: &end}
}

func (s *server) getPause(w http.ResponseWriter, r *http.Request) {
	p, err := s.Store.Pause(r.Context())
	if err != nil {
		s.Logger.Error("pause", "error", err)
		failure(w, http.StatusInternalServerError, msgPauseNotLoaded)
		return
	}
	writeJSON(w, http.StatusOK, s.pauseStatus(p))
}

// pauseTime reads a time with offset (RFC 3339) or a wall-clock time
// YYYY-MM-DDTHH:MM in the time zone of the backend, with the daylight
// saving rules of the scheduler.
func (s *server) pauseTime(body map[string]any, key string) (time.Time, error) {
	bad := errBadField(key + " muss ein Zeitpunkt sein, z. B. \"2027-08-03T06:00\" oder \"2027-08-03T06:00:00+02:00\"")
	str, ok := body[key].(string)
	if !ok {
		return time.Time{}, bad
	}
	if t, err := time.Parse(time.RFC3339, str); err == nil {
		return t, nil
	}
	t, err := time.Parse("2006-01-02T15:04", str)
	if err != nil {
		return time.Time{}, bad
	}
	return scheduler.WallTime(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), s.Location), nil
}

// pauseBody reads either hours from now on, or end with an optional start
// (missing, null or past: now).
func (s *server) pauseBody(body map[string]any) (store.Pause, error) {
	now := s.Now().Truncate(time.Second)
	if body["hours"] != nil {
		if body["start"] != nil || body["end"] != nil {
			return store.Pause{}, errBadField("Entweder hours oder start und end angeben")
		}
		h, ok := body["hours"].(float64)
		if !ok || h != float64(int64(h)) || h < 1 || h > maxPauseDays*24 {
			return store.Pause{}, errBadField("hours muss eine ganze Zahl von 1 bis 240 sein")
		}
		return store.Pause{Start: now, End: now.Add(time.Duration(h) * time.Hour)}, nil
	}
	if body["end"] == nil {
		return store.Pause{}, errBadField("hours oder end erforderlich")
	}
	end, err := s.pauseTime(body, "end")
	if err != nil {
		return store.Pause{}, err
	}
	start := now
	if body["start"] != nil {
		if start, err = s.pauseTime(body, "start"); err != nil {
			return store.Pause{}, err
		}
		if start.Before(now) {
			start = now
		}
	}
	switch {
	case !end.After(now):
		return store.Pause{}, errBadField("Das Ende der Pause muss in der Zukunft liegen")
	case !end.After(start):
		return store.Pause{}, errBadField("Das Ende der Pause muss nach dem Beginn liegen")
	case end.After(start.In(s.Location).AddDate(0, 0, maxPauseDays)):
		// Calendar days: the same wall-clock time also across a DST change.
		return store.Pause{}, errBadField("Die Pause darf höchstens 10 Tage dauern")
	case start.Sub(now) > maxPauseLead:
		return store.Pause{}, errBadField("Die Pause muss innerhalb von 366 Tagen beginnen")
	}
	return store.Pause{Start: start, End: end}, nil
}

// postPause sets the pause; it replaces a previous one.
func (s *server) postPause(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	p, err := s.pauseBody(body)
	if err == nil {
		err = s.Store.SetPause(r.Context(), p)
	}
	if isValidation(err) {
		failure(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		s.Logger.Error("pause not saved", "error", err)
		failure(w, http.StatusInternalServerError, msgPauseNotSaved)
		return
	}
	st := s.pauseStatus(p)
	s.Logger.Info("pause set", "start", p.Start.In(s.Location).Format(time.RFC3339), "end", p.End.In(s.Location).Format(time.RFC3339))
	s.pauseChanged()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Pause gespeichert", "pause": st})
}

// deletePause ends or cancels the pause; without one it succeeds, too.
func (s *server) deletePause(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.ClearPause(r.Context()); err != nil {
		s.Logger.Error("pause not removed", "error", err)
		failure(w, http.StatusInternalServerError, msgPauseNotSaved)
		return
	}
	s.Logger.Info("pause removed")
	s.pauseChanged()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Pause beendet", "pause": pauseStatus{}})
}

func (s *server) pauseChanged() {
	if s.OnPauseChanged != nil {
		s.OnPauseChanged()
	}
}
