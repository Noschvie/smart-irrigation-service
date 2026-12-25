// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package scheduler triggers the automations at their wall-clock times in
// one IANA time zone (plan 5.6, E-02, E-08): weekly schedules, the daily
// check, the moisture automation and the weather update. It replaces
// node-cron with a small scheduler on the standard library.
//
// Daylight saving time: a time that does not exist on the day clocks go
// forward (02:30 in Europe/Vienna) runs at the same wall-clock offset
// after the gap (03:30); a time that occurs twice when clocks go back
// runs once, at its first occurrence. Runs that fall into a time the
// program was not running are not caught up.
package scheduler

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Spec computes the next due time of a job.
type Spec interface {
	// Next returns the first due time strictly after t.
	Next(t time.Time) time.Time
}

// Daily is due at Hour:Minute wall-clock time in Location on the given
// weekdays; no weekdays means every day.
type Daily struct {
	Hour, Minute int
	Weekdays     []time.Weekday
	Location     *time.Location
}

// WallTime returns the instant of the wall-clock time h:m on the day
// y-mo-d in loc. A time in a DST gap is moved forward by the gap (as
// time.Date does); an ambiguous time resolves to its first occurrence.
func WallTime(y int, mo time.Month, d, h, m int, loc *time.Location) time.Time {
	t := time.Date(y, mo, d, h, m, 0, 0, loc)
	// time.Date picks one of two instants for a repeated wall-clock time;
	// take the earlier one if it shows the same wall-clock time.
	for _, back := range []time.Duration{time.Hour, 30 * time.Minute} {
		e := t.Add(-back)
		if ey, emo, ed := e.Date(); ey == y && emo == mo && ed == d && e.Hour() == h && e.Minute() == m {
			return e
		}
	}
	return t
}

// Next implements Spec.
func (s Daily) Next(t time.Time) time.Time {
	loc := s.Location
	if loc == nil {
		loc = time.Local
	}
	lt := t.In(loc)
	y, mo, d := lt.Date()
	// Eight days cover every weekday once after today.
	for i := 0; i <= 8; i++ {
		day := time.Date(y, mo, d+i, 12, 0, 0, 0, loc)
		if len(s.Weekdays) > 0 && !slices.Contains(s.Weekdays, day.Weekday()) {
			continue
		}
		dy, dmo, dd := day.Date()
		if c := WallTime(dy, dmo, dd, s.Hour, s.Minute, loc); c.After(t) {
			return c
		}
	}
	return time.Time{}
}

// Every is due whenever the wall-clock minute of the day in Location is a
// multiple of Interval, counted from midnight: 20 minutes is "*/20 * * * *",
// 6 hours is "0 */6 * * *". Interval must divide 24 hours.
type Every struct {
	Interval time.Duration
	Location *time.Location
}

// Next implements Spec.
func (s Every) Next(t time.Time) time.Time {
	loc := s.Location
	if loc == nil {
		loc = time.Local
	}
	step := int(s.Interval / time.Minute)
	if step <= 0 {
		return time.Time{}
	}
	// Walk forward minute by minute in absolute time; at most one day.
	c := t.Truncate(time.Minute).Add(time.Minute)
	for range 24*60 + 120 {
		lc := c.In(loc)
		if (lc.Hour()*60+lc.Minute())%step == 0 {
			return c
		}
		c = c.Add(time.Minute)
	}
	return time.Time{}
}

// ParseTime parses "HH:MM" (00:00 to 23:59).
func ParseTime(s string) (hour, minute int, err error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if ok {
		hour, err = strconv.Atoi(h)
		if err == nil {
			minute, err = strconv.Atoi(m)
		}
	}
	if !ok || err != nil || len(h) > 2 || len(m) != 2 || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0, fmt.Errorf("ungültige Uhrzeit %q (HH:MM)", s)
	}
	return hour, minute, nil
}

// ParseWeekdays parses the days of a schedule: a JSON array of numbers 0
// (Sunday) to 6, as stored by the API.
func ParseWeekdays(days []int64) ([]time.Weekday, error) {
	out := make([]time.Weekday, 0, len(days))
	for _, d := range days {
		if d < 0 || d > 6 {
			return nil, fmt.Errorf("ungültiger Wochentag %d", d)
		}
		out = append(out, time.Weekday(d))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("keine Wochentage")
	}
	return out, nil
}
