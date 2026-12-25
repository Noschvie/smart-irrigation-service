// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package actuator

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PulseTime is the time after which a Tasmota relay switches itself off,
// as reported by the device (#114). It is only read, never set.
type PulseTime struct {
	Device string
	Relay  int64
	After  time.Duration // 0: disabled, the relay stays on
}

// pulseDuration converts the value of a device: 1..111 are tenths of a
// second, from 112 on seconds plus 100.
func pulseDuration(set int64) time.Duration {
	switch {
	case set <= 0:
		return 0
	case set <= 111:
		return time.Duration(set) * 100 * time.Millisecond
	}
	return time.Duration(set-100) * time.Second
}

// ParsePulseTime parses the answer to PulseTime<n> on stat/<device>/RESULT:
// {"PulseTime1":{"Set":1000,"Remaining":0}}.
func ParsePulseTime(topic string, payload []byte) (PulseTime, bool) {
	parts := strings.Split(topic, "/")
	if len(parts) != 3 || parts[0] != "stat" || parts[1] == "" || parts[2] != "RESULT" {
		return PulseTime{}, false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(payload, &m) != nil {
		return PulseTime{}, false
	}
	for k, v := range m {
		n, ok := strings.CutPrefix(strings.ToUpper(k), "PULSETIME")
		if !ok {
			continue
		}
		relay, err := strconv.ParseInt(n, 10, 64)
		var value struct{ Set *int64 }
		if err != nil || relay < 1 || json.Unmarshal(v, &value) != nil || value.Set == nil {
			continue
		}
		return PulseTime{Device: parts[1], Relay: relay, After: pulseDuration(*value.Set)}, true
	}
	return PulseTime{}, false
}

type relayKey struct {
	device string
	relay  int64
}

// PulseTimes keeps the last PulseTime reported by every relay and passes
// reports to waiting queries. Report never blocks.
type PulseTimes struct {
	mu      sync.Mutex
	known   map[relayKey]time.Duration
	waiting map[chan time.Duration]relayKey
}

// NewPulseTimes returns an empty registry.
func NewPulseTimes() *PulseTimes {
	return &PulseTimes{known: map[relayKey]time.Duration{}, waiting: map[chan time.Duration]relayKey{}}
}

// Report stores p.
func (p *PulseTimes) Report(r PulseTime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := relayKey{r.Device, r.Relay}
	p.known[k] = r.After
	for c, want := range p.waiting {
		if want == k {
			select {
			case c <- r.After:
			default: // already answered
			}
		}
	}
}

// Known returns the last reported PulseTime of a relay.
func (p *PulseTimes) Known(device string, relay int64) (after time.Duration, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	after, ok = p.known[relayKey{device, relay}]
	return after, ok
}

// Query asks a relay for its PulseTime (empty payload to
// cmnd/<device>/PulseTime<relay>, which changes nothing) and waits up to
// timeout (0: TasmotaTimeout) for the answer.
func (p *PulseTimes) Query(ctx context.Context, pub Publisher, device string, relay int64, timeout time.Duration) (time.Duration, error) {
	if !pub.Connected() {
		return 0, ErrNotConnected
	}
	c := make(chan time.Duration, 1)
	p.mu.Lock()
	p.waiting[c] = relayKey{device, relay}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.waiting, c)
		p.mu.Unlock()
	}()
	pctx, cancel := context.WithTimeout(ctx, PublishTimeout)
	err := pub.Publish(pctx, fmt.Sprintf("cmnd/%s/PulseTime%d", device, relay), nil, 1, false)
	cancel()
	if err != nil {
		return 0, err
	}
	if timeout <= 0 {
		timeout = TasmotaTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case after := <-c:
		return after, nil
	case <-timer.C:
		return 0, ErrNoAnswer
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}
