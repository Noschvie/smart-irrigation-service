// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package actuator switches zone valves: Loxone over HTTP, Tasmota over MQTT
// with device feedback (plan 5.4, BE-02, E-03). Every
// actuator returns success, failure or, for devices with feedback,
// unconfirmed; a timeout is never taken as a confirmation.
package actuator

import (
	"context"
	"errors"
	"fmt"
)

// Zone is the control target of a zone.
type Zone struct {
	ID           int64
	Name         string
	Method       string // loxone, tasmota or a legacy value
	LoxoneOutput string
	TasmotaTopic string
	TasmotaRelay int64 // 0 means relay 1
}

// Relay returns the Tasmota relay number (1 if not set).
func (z Zone) Relay() int64 {
	if z.TasmotaRelay <= 0 {
		return 1
	}
	return z.TasmotaRelay
}

// Feedback tells what is known about the device after a successful command.
type Feedback int

const (
	// NoFeedback: the device type does not report its state (Loxone).
	// The command was delivered; the valve state is the
	// requested one, not a reported one.
	NoFeedback Feedback = iota
	// Confirmed: the device reported the requested state.
	Confirmed
	// Unconfirmed: the device reports its state but did not do so in time.
	// The command was sent; the actual state is unknown.
	Unconfirmed
)

func (f Feedback) String() string {
	switch f {
	case Confirmed:
		return "confirmed"
	case Unconfirmed:
		return "unconfirmed"
	default:
		return "none"
	}
}

// Result of a successful command.
type Result struct {
	Feedback Feedback
}

// Actuator switches the valve of a zone. A returned error means the command
// failed or the device reported the opposite state; the valve state is then
// unknown.
type Actuator interface {
	Switch(ctx context.Context, z Zone, on bool) (Result, error)
}

// Errors of the actuators.
var (
	// ErrNoTarget: the zone has no target for its control method.
	ErrNoTarget = errors.New("kein Steuerungsziel konfiguriert")
	// ErrNotConfigured: the control method is not configured (Loxone host).
	ErrNotConfigured = errors.New("Steuerung nicht konfiguriert")
	// ErrNotConnected: the MQTT broker is not connected.
	ErrNotConnected = errors.New("MQTT nicht verbunden")
	// ErrUnknownMethod: the zone has no known control method.
	ErrUnknownMethod = errors.New("unbekannte Steuerungsart")
)

// NotSent reports whether err means that no command left the backend, so
// the valve kept its previous state.
func NotSent(err error) bool {
	return errors.Is(err, ErrNoTarget) || errors.Is(err, ErrNotConfigured) ||
		errors.Is(err, ErrNotConnected) || errors.Is(err, ErrUnknownMethod)
}

// Publisher publishes MQTT messages; implemented by the MQTT client.
type Publisher interface {
	Connected() bool
	Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
}

// Set selects the actuator by the control method of the zone.
type Set map[string]Actuator

// Switch switches z with the actuator of its control method.
func (s Set) Switch(ctx context.Context, z Zone, on bool) (Result, error) {
	a, ok := s[z.Method]
	if !ok {
		return Result{}, fmt.Errorf("%w %q", ErrUnknownMethod, z.Method)
	}
	return a.Switch(ctx, z, on)
}

func onOff(on bool) string {
	if on {
		return "ON"
	}
	return "OFF"
}
