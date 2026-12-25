// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"reflect"
	"testing"
)

// The clock of the tests stands at 2026-08-01 00:30 in Vienna.
func TestPauseRoutes(t *testing.T) {
	e := newEnv(t)
	changes := 0
	e.opts.OnPauseChanged = func() { changes++ }
	e.h = NewHandler(e.opts)
	const path = "/api/settings/pause"
	none := map[string]any{"active": false, "start": nil, "end": nil}
	check := func(got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	check(expect(t, e.do("GET", path, nil), 200).object(t), none)

	for _, tc := range []struct {
		name       string
		body       map[string]any
		active     bool
		start, end string
	}{
		{"hours", map[string]any{"hours": 48}, true, "2026-08-01T00:30:00+02:00", "2026-08-03T00:30:00+02:00"},
		{"local period", map[string]any{"start": "2026-08-03T06:00", "end": "2026-08-10T06:00"}, false,
			"2026-08-03T06:00:00+02:00", "2026-08-10T06:00:00+02:00"},
		{"with offset", map[string]any{"start": "2026-08-03T04:00:00Z", "end": "2026-08-10T04:00:00Z"}, false,
			"2026-08-03T06:00:00+02:00", "2026-08-10T06:00:00+02:00"},
		{"without start", map[string]any{"start": nil, "end": "2026-08-02T00:00"}, true,
			"2026-08-01T00:30:00+02:00", "2026-08-02T00:00:00+02:00"},
		{"past start means now", map[string]any{"start": "2026-07-01T00:00", "end": "2026-08-02T00:00"}, true,
			"2026-08-01T00:30:00+02:00", "2026-08-02T00:00:00+02:00"},
		// The local clock stays the same across the end of summer time;
		// a repeated time is its first occurrence.
		{"end of summer time", map[string]any{"start": "2026-10-24T06:00", "end": "2026-10-26T06:00"}, false,
			"2026-10-24T06:00:00+02:00", "2026-10-26T06:00:00+01:00"},
		{"ten days across the end of summer time", map[string]any{"start": "2026-10-20T06:00", "end": "2026-10-30T06:00"}, false,
			"2026-10-20T06:00:00+02:00", "2026-10-30T06:00:00+01:00"},
		{"most hours", map[string]any{"hours": 240}, true, "2026-08-01T00:30:00+02:00", "2026-08-11T00:30:00+02:00"},
		{"repeated hour", map[string]any{"start": "2026-10-24T06:00", "end": "2026-10-25T02:30"}, false,
			"2026-10-24T06:00:00+02:00", "2026-10-25T02:30:00+02:00"},
		{"skipped hour", map[string]any{"start": "2027-03-27T06:00", "end": "2027-03-28T02:30"}, false,
			"2027-03-27T06:00:00+01:00", "2027-03-28T03:30:00+02:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := map[string]any{"active": tc.active, "start": tc.start, "end": tc.end}
			o := expect(t, e.do("POST", path, tc.body), 200).object(t)
			if o["success"] != true || !reflect.DeepEqual(o["pause"], any(want)) {
				t.Errorf("POST %v, want %v", o, want)
			}
			if got := expect(t, e.do("GET", path, nil), 200).object(t); !reflect.DeepEqual(got, want) {
				t.Errorf("GET %v, want %v", got, want)
			}
		})
	}
	check(changes, 10)

	before := expect(t, e.do("GET", path, nil), 200).object(t)
	for _, body := range []any{
		map[string]any{}, map[string]any{"hours": 0}, map[string]any{"hours": 1.5}, map[string]any{"hours": "24"}, map[string]any{"hours": 241},
		map[string]any{"hours": 24, "end": "2026-08-02T00:00"}, map[string]any{"start": "2026-08-02T00:00"},
		map[string]any{"end": "2026-07-31T00:00"}, map[string]any{"end": "morgen"}, map[string]any{"end": 5},
		map[string]any{"start": 5, "end": "2026-08-02T00:00"},
		map[string]any{"start": "2026-08-10T06:00", "end": "2026-08-03T06:00"},
		map[string]any{"start": "2026-08-03T06:00", "end": "2026-08-13T06:01"},
		map[string]any{"end": "2206-08-02T00:00"}, map[string]any{"start": "2028-08-01T00:00", "end": "2028-08-02T00:00"},
	} {
		if o := expect(t, e.do("POST", path, body), 400).object(t); o["success"] != false || o["error"] == "" {
			t.Errorf("%v: %v", body, o)
		}
	}
	check(expect(t, e.do("GET", path, nil), 200).object(t), before)
	check(changes, 10)

	for range 2 { // ending twice is no error
		check(expect(t, e.do("DELETE", path, nil), 200).object(t)["pause"], any(none))
	}
	check(expect(t, e.do("GET", path, nil), 200).object(t), none)
}
