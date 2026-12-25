// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package control

import (
	"slices"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// Delays between two attempts to close the valves left open by an
// uncontrolled end of the backend (#114).
const (
	recoveryMinDelay = 5 * time.Second
	recoveryMaxDelay = 5 * time.Minute
)

// restartTrigger is the history trigger of closing a valve after a restart.
var restartTrigger = Trigger{Type: "system", Source: "backend_restart"}

// StartRecovery closes the valves that Recover found open, in the
// background and until every one is known to be off (#114). A failed or
// unconfirmed attempt is repeated with growing delays. ready tells whether
// a zone can be switched now (Tasmota needs the MQTT connection); nil means
// always. RecoverNow wakes the recovery when that changes. A valve that is
// started, stopped or reported off meanwhile is no longer touched.
func (c *Controller) StartRecovery(ready func(actuator.Zone) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || len(c.pendingRecovery()) == 0 {
		return
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.recoverLoop(ready)
	}()
}

// RecoverNow makes a running recovery try again at once.
func (c *Controller) RecoverNow() {
	select {
	case c.recoverWake <- struct{}{}:
	default:
	}
}

// pendingRecovery returns the zones still to be closed; mu must be held.
func (c *Controller) pendingRecovery() []int64 {
	var ids []int64
	for id, v := range c.valves {
		if v.recovering && v.owner == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (c *Controller) recoverLoop(ready func(actuator.Zone) bool) {
	delay := recoveryMinDelay
	for {
		pending, tried := c.recoverValves(ready)
		if pending == 0 {
			c.log.Info("no valve left open from before the restart")
			return
		}
		// Nothing could be tried: RecoverNow reports the connection.
		wait := delay
		if !tried {
			wait = recoveryMaxDelay
		}
		t := c.clk.NewTimer(wait)
		select {
		case <-t.C():
			if tried {
				delay = min(2*delay, recoveryMaxDelay)
			}
		case <-c.recoverWake:
			delay = recoveryMinDelay
		case <-c.recoverStop:
			t.Stop()
			return
		}
		t.Stop()
	}
}

// recoverValves tries once to close every pending valve. It returns how
// many are left and whether a command was attempted.
func (c *Controller) recoverValves(ready func(actuator.Zone) bool) (pending int, tried bool) {
	c.mu.Lock()
	ids := c.pendingRecovery()
	c.mu.Unlock()
	for _, id := range ids {
		if c.recoverValve(id, ready) {
			tried = true
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.pendingRecovery()), tried
}

func (c *Controller) recoverValve(id int64, ready func(actuator.Zone) bool) (tried bool) {
	ctx, cancel := c.switchCtx()
	defer cancel()
	current, found, err := c.o.Store.ZoneTarget(ctx, id)
	if err != nil {
		c.log.Error("database", "op", "zone target", "zone", id, "error", err)
		return true
	}

	c.switchMu.Lock()
	defer c.switchMu.Unlock()
	// The valve may have been started, stopped or reported off meanwhile.
	c.mu.Lock()
	v := c.valves[id]
	if c.closed || v == nil || !v.recovering || v.owner != nil {
		c.mu.Unlock()
		return false
	}
	z := stopTarget(v.zone, current, found)
	if z.Method == store.MethodLegacyMQTT {
		v.recovering = false
		c.mu.Unlock()
		c.log.Warn("valve left open before the restart cannot be closed", "zone", z.ID, "name", z.Name, "reason", ErrLegacyMQTT)
		return false
	}
	c.mu.Unlock()
	if ready != nil && !ready(z) {
		return false
	}

	res, err := c.switchOffLocked(z, restartTrigger)
	if err == nil && res.Feedback == actuator.Unconfirmed {
		err = &SwitchError{ZoneID: z.ID, ZoneName: z.Name, Err: ErrUnconfirmedOff}
	}
	if err == nil {
		c.log.Warn("valve left open before the restart closed", "zone", z.ID, "name", z.Name)
		return true
	}
	c.log.Error("valve left open before the restart not closed, trying again", "zone", z.ID, "name", z.Name, "error", err)
	c.mu.Lock()
	report := !v.recoveryFailed
	v.recoveryFailed = true
	c.mu.Unlock()
	if report { // clients are told once, not on every attempt
		c.fail(Failure{ZoneID: z.ID, ZoneName: z.Name, Phase: PhaseStop, Trigger: restartTrigger, Err: err})
	}
	return true
}
