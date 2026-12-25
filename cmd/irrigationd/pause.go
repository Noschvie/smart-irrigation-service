// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// pauseCheckInterval is the longest wait between two looks at the pause, so
// that a changed system time or a suspended host is noticed.
const pauseCheckInterval = time.Minute

// pauseStatus keeps the MQTT status of the pause (#117) current. The
// automations do not depend on it; they read the pause themselves.
type pauseStatus struct {
	db      *store.Store
	publish func(ctx context.Context, active bool, start, end *time.Time)
	loc     *time.Location
	clk     clock.Clock
	log     *slog.Logger
	// wake asks for a new look and for a message even without a change.
	wake chan struct{}
}

func newPauseStatus(db *store.Store, publish func(context.Context, bool, *time.Time, *time.Time), loc *time.Location, log *slog.Logger) *pauseStatus {
	return &pauseStatus{db: db, publish: publish, loc: loc, clk: clock.Real{}, log: log, wake: make(chan struct{}, 1)}
}

// changed makes run look at the pause and publish it at once: after a
// change by the API and after every connect. It never blocks.
func (p *pauseStatus) changed() {
	select {
	case p.wake <- struct{}{}:
	default: // a look is due already
	}
}

// run publishes the pause when it was changed, begins or ends, until ctx
// is done.
func (p *pauseStatus) run(ctx context.Context) {
	force, known, active := true, false, false
	for {
		wait := pauseCheckInterval
		pause, err := p.db.Pause(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			p.log.Error("pause not read for MQTT status", "error", err)
		default:
			now := p.clk.Now()
			on := pause.Active(now)
			if force || on != active {
				var start, end *time.Time
				if !pause.Over(now) {
					s, e := pause.Start.In(p.loc), pause.End.In(p.loc)
					start, end = &s, &e
				}
				p.publish(ctx, on, start, end)
			}
			if known && on != active || !known && on {
				if on {
					p.log.Info("pause began: no automatic irrigation", "until", pause.End.In(p.loc).Format(time.RFC3339))
				} else {
					p.log.Info("pause ended: automatic irrigation continues")
				}
			}
			force, known, active = false, true, on
			for _, at := range []time.Time{pause.Start, pause.End} {
				if d := at.Sub(now); d > 0 {
					wait = min(wait, d)
				}
			}
		}
		t := p.clk.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-p.wake:
			t.Stop()
			force = true
		case <-t.C():
		}
	}
}
