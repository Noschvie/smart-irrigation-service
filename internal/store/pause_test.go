// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"testing"
	"time"
)

func TestPause(t *testing.T) {
	s, path := openTemp(t)
	ctx := context.Background()
	if p, err := s.Pause(ctx); err != nil || p != (Pause{}) || !p.Over(time.Now()) || p.Active(time.Now()) {
		t.Fatalf("new database: %+v %v", p, err)
	}
	start := time.Date(2027, 8, 3, 6, 0, 0, 0, time.UTC)
	if err := s.SetPause(ctx, Pause{Start: start, End: start}); err == nil {
		t.Error("empty period stored")
	}
	for _, days := range []int{2, 7} { // the second replaces the first
		if err := s.SetPause(ctx, Pause{Start: start, End: start.AddDate(0, 0, days)}); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err := Open(ctx, path) // survives a restart
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Pause(ctx)
	end := start.AddDate(0, 0, 7)
	if err != nil || !p.Start.Equal(start) || !p.End.Equal(end) {
		t.Fatalf("after restart: %+v %v", p, err)
	}
	for _, tc := range []struct {
		at           time.Time
		active, over bool
	}{
		{start.Add(-time.Second), false, false}, {start, true, false}, {end.Add(-time.Second), true, false}, {end, false, true},
	} {
		if p.Active(tc.at) != tc.active || p.Over(tc.at) != tc.over {
			t.Errorf("%s: active %t over %t", tc.at, p.Active(tc.at), p.Over(tc.at))
		}
	}
	if err := s.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Pause(ctx); err != nil || p != (Pause{}) {
		t.Errorf("after reset: %+v %v", p, err)
	}
	if err := s.SetPause(ctx, Pause{Start: start, End: end}); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearPause(ctx); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Pause(ctx); p != (Pause{}) {
		t.Errorf("after clear: %+v", p)
	}
}
