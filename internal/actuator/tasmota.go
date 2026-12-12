// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PublishTimeout limits the wait for the broker's acknowledgement.
const PublishTimeout = 5 * time.Second

// TasmotaTimeout is how long Tasmota waits for the device's feedback, as in
// the Node backend.
const TasmotaTimeout = 3 * time.Second

// Tasmota switches a relay of a Tasmota device: cmnd/<topic>/POWER<n> with
// ON or OFF, QoS 1. The device answers on stat/<topic>/RESULT and
// stat/<topic>/POWER<n>; the answer arrives through the FeedbackHub.
type Tasmota struct {
	Pub      Publisher
	Feedback *FeedbackHub
	Timeout  time.Duration // 0: TasmotaTimeout
}

// Switch publishes the command and waits for the device to report the
// requested state. Without an answer in time the result is Unconfirmed; if
// the device keeps reporting the opposite state, Switch fails.
func (t *Tasmota) Switch(ctx context.Context, z Zone, on bool) (Result, error) {
	if strings.TrimSpace(z.TasmotaTopic) == "" {
		return Result{}, fmt.Errorf("Tasmota: %w", ErrNoTarget)
	}
	if !t.Pub.Connected() {
		return Result{}, ErrNotConnected
	}
	relay := z.Relay()
	w := t.Feedback.watch(z.TasmotaTopic, relay)
	defer t.Feedback.unwatch(w)

	pctx, cancel := context.WithTimeout(ctx, PublishTimeout)
	err := t.Pub.Publish(pctx, fmt.Sprintf("cmnd/%s/POWER%d", z.TasmotaTopic, relay), []byte(onOff(on)), 1, false)
	cancel()
	if err != nil {
		return Result{}, fmt.Errorf("Tasmota: %w", err)
	}

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = TasmotaTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	opposite := false
	for {
		select {
		case state := <-w.c:
			if state == on {
				return Result{Feedback: Confirmed}, nil
			}
			// May be a state report sent before the command arrived; keep
			// waiting for the requested state.
			opposite = true
		case <-timer.C:
			if opposite {
				return Result{}, fmt.Errorf("Tasmota: Gerät meldet weiterhin %s", onOff(!on))
			}
			return Result{Feedback: Unconfirmed}, nil
		case <-ctx.Done():
			return Result{Feedback: Unconfirmed}, nil
		}
	}
}

// ErrNoAnswer: the device did not answer a state query in time.
var ErrNoAnswer = errors.New("Timeout - Keine Antwort")

// Probe asks relay of a Tasmota device for its state (empty payload to
// cmnd/<device>/POWER<relay>, as the Node backend's device test) and waits
// up to timeout (0: TasmotaTimeout) for the answer. The device need not
// belong to a zone.
func Probe(ctx context.Context, pub Publisher, hub *FeedbackHub, device string, relay int64, timeout time.Duration) (on bool, err error) {
	if !pub.Connected() {
		return false, ErrNotConnected
	}
	if relay < 1 {
		relay = 1
	}
	w := hub.watch(device, relay)
	defer hub.unwatch(w)
	pctx, cancel := context.WithTimeout(ctx, PublishTimeout)
	err = pub.Publish(pctx, fmt.Sprintf("cmnd/%s/POWER%d", device, relay), nil, 1, false)
	cancel()
	if err != nil {
		return false, err
	}
	if timeout <= 0 {
		timeout = TasmotaTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case on = <-w.c:
		return on, nil
	case <-timer.C:
		return false, ErrNoAnswer
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// Report is a state reported by a Tasmota device.
type Report struct {
	Device string
	Relay  int64
	On     bool
}

var powerKey = regexp.MustCompile(`^POWER(\d*)$`)

func relayOf(key string) (int64, bool) {
	m := powerKey.FindStringSubmatch(key)
	if m == nil {
		return 0, false
	}
	if m[1] == "" {
		return 1, true
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	return n, err == nil && n > 0
}

func parseState(s string) (on, ok bool) {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "ON", "1":
		return true, true
	case "OFF", "0":
		return false, true
	}
	return false, false
}

// ParseStat parses a Tasmota state message: stat/<device>/POWER<n> with ON
// or OFF, or stat/<device>/RESULT with POWER<n> keys. Other messages give
// no reports.
func ParseStat(topic string, payload []byte) []Report {
	parts := strings.Split(topic, "/")
	if len(parts) != 3 || parts[0] != "stat" || parts[1] == "" {
		return nil
	}
	device := parts[1]
	if parts[2] == "RESULT" {
		var m map[string]json.RawMessage
		if json.Unmarshal(payload, &m) != nil {
			return nil
		}
		var out []Report
		for k, v := range m {
			relay, ok := relayOf(k)
			if !ok {
				continue
			}
			var s string
			if json.Unmarshal(v, &s) != nil {
				continue
			}
			if on, ok := parseState(s); ok {
				out = append(out, Report{Device: device, Relay: relay, On: on})
			}
		}
		return out
	}
	relay, ok := relayOf(parts[2])
	if !ok {
		return nil
	}
	on, ok := parseState(string(payload))
	if !ok {
		return nil
	}
	return []Report{{Device: device, Relay: relay, On: on}}
}

// FeedbackHub distributes device reports to the Tasmota commands waiting for
// them. Report never blocks, so it can run in the MQTT receive path.
type FeedbackHub struct {
	mu       sync.Mutex
	watchers map[*watcher]struct{}
}

type watcher struct {
	device string
	relay  int64
	c      chan bool
}

// NewFeedbackHub returns an empty hub.
func NewFeedbackHub() *FeedbackHub {
	return &FeedbackHub{watchers: map[*watcher]struct{}{}}
}

func (f *FeedbackHub) watch(device string, relay int64) *watcher {
	w := &watcher{device: device, relay: relay, c: make(chan bool, 8)}
	f.mu.Lock()
	f.watchers[w] = struct{}{}
	f.mu.Unlock()
	return w
}

func (f *FeedbackHub) unwatch(w *watcher) {
	f.mu.Lock()
	delete(f.watchers, w)
	f.mu.Unlock()
}

// Report passes r to every command waiting for its device and relay.
func (f *FeedbackHub) Report(r Report) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for w := range f.watchers {
		if w.device == r.Device && w.relay == r.Relay {
			select {
			case w.c <- r.On:
			default: // the waiter has enough reports
			}
		}
	}
}
