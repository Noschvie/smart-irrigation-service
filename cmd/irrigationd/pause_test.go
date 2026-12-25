// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// The status is published at the start, after a change or connect, and when
// the pause begins and ends; not on every look at it.
func TestPauseStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "irrigation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2027, 8, 1, 6, 0, 0, 0, time.UTC)
	clk := clock.NewFake(now)
	type message struct {
		active     bool
		start, end *time.Time
	}
	messages := make(chan message, 10)
	p := newPauseStatus(db, func(_ context.Context, active bool, start, end *time.Time) {
		messages <- message{active, start, end}
	}, time.UTC, slog.New(slog.DiscardHandler))
	p.clk = clk
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); p.run(runCtx) }()

	next := func(what string, active, period bool) {
		t.Helper()
		select {
		case m := <-messages:
			if m.active != active || (m.start != nil) != period || (m.end != nil) != period {
				t.Errorf("%s: %+v", what, m)
			}
		case <-ctx.Done():
			t.Fatalf("%s: no message", what)
		}
		if err := clk.WaitTimers(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	advance := func(d time.Duration) {
		t.Helper()
		if err := clk.WaitTimers(ctx, 1); err != nil {
			t.Fatal(err)
		}
		clk.Advance(d)
	}
	next("start", false, false)
	if err := db.SetPause(ctx, store.Pause{Start: now.Add(90 * time.Second), End: now.Add(100 * time.Second)}); err != nil {
		t.Fatal(err)
	}
	p.changed()
	next("planned", false, true)
	advance(time.Minute)
	advance(30 * time.Second)
	next("begin", true, true)
	advance(10 * time.Second)
	next("end", false, false)
	p.changed()
	next("connect", false, false)
	stop()
	<-done
	if len(messages) != 0 {
		t.Errorf("%d more messages", len(messages))
	}
}
