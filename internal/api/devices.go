// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
)

// mqttTest publishes a test moisture value on <base>/sensors/<sensor>/moisture.
func (s *server) mqttTest(w http.ResponseWriter, r *http.Request) {
	if !s.Config.Get().MoistureEnabled {
		errorOnly(w, http.StatusConflict, "Bodenfeuchte ist deaktiviert")
		return
	}
	body, status, err := readBody(r)
	if err != nil {
		errorOnly(w, status, err.Error())
		return
	}
	if !truthy(body["sensor"]) {
		errorOnly(w, http.StatusBadRequest, "sensor erforderlich")
		return
	}
	value, ok := body["value"]
	if !ok {
		errorOnly(w, http.StatusBadRequest, "value erforderlich")
		return
	}
	topic := s.MQTT.BaseTopic() + "/sensors/" + jsString(body["sensor"]) + "/moisture"
	ctx, cancel := context.WithTimeout(r.Context(), actuator.PublishTimeout)
	defer cancel()
	if err := s.MQTT.Publish(ctx, topic, []byte(jsString(value)), 1, false); err != nil {
		s.mqttFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "topic": topic, "value": value})
}

// mqttFailure answers 503 without connection, else 500.
func (s *server) mqttFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, actuator.ErrNotConnected) {
		failure(w, http.StatusServiceUnavailable, actuator.ErrNotConnected.Error())
		return
	}
	s.Logger.Error("MQTT publish failed", "error", err)
	failure(w, http.StatusInternalServerError, err.Error())
}

// mqttClearRetained deletes the retained status messages of the backend:
// system, winter mode, pause, daily check, version, uptime and per zone status and
// detail.
func (s *server) mqttClearRetained(w http.ResponseWriter, r *http.Request) {
	if !s.MQTT.Connected() {
		failure(w, http.StatusServiceUnavailable, actuator.ErrNotConnected.Error())
		return
	}
	ids, err := s.Store.ZoneIDs(r.Context())
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	base := s.MQTT.BaseTopic()
	topics := []string{
		base + "/status/system",
		base + "/status/winter-mode",
		base + "/status/pause",
		base + "/detail/pause",
		base + "/status/daily-check",
		base + "/detail/system/version",
		base + "/detail/system/uptime",
	}
	for _, id := range ids {
		topics = append(topics, fmt.Sprintf("%s/status/zone/%d", base, id), fmt.Sprintf("%s/detail/zone/%d", base, id))
	}
	for _, t := range topics {
		ctx, cancel := context.WithTimeout(r.Context(), actuator.PublishTimeout)
		err := s.MQTT.Publish(ctx, t, nil, 1, true)
		cancel()
		if err != nil {
			s.mqttFailure(w, err)
			return
		}
	}
	s.Logger.Info("retained messages cleared", "count", len(topics))
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "cleared": len(topics)})
}

// tasmotaTest asks a Tasmota device for the state of a relay; the device
// need not belong to a zone.
func (s *server) tasmotaTest(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	if !s.MQTT.Connected() {
		failure(w, http.StatusServiceUnavailable, actuator.ErrNotConnected.Error())
		return
	}
	if !truthy(body["topic"]) {
		failure(w, http.StatusBadRequest, "Topic erforderlich")
		return
	}
	topic := jsString(body["topic"])
	relay, ok := parseIntJS(jsString(body["relay"]))
	if !ok || relay == 0 {
		relay = 1
	}
	if relay < 1 {
		failure(w, http.StatusBadRequest, "relay muss eine positive Zahl sein")
		return
	}
	on, err := actuator.Probe(r.Context(), s.MQTT, s.TasmotaFeedback, topic, relay, s.TasmotaTimeout)
	if err != nil {
		failure(w, http.StatusBadRequest, err.Error())
		return
	}
	state := "OFF"
	if on {
		state = "ON"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "message": "Tasmota Device gefunden", "topic": topic, "current_state": state,
	})
}

// tasmotaQueryAll asks every Tasmota relay of the zones for its state in
// the background; the answers arrive as feedback (zone state, WebSocket).
func (s *server) tasmotaQueryAll(w http.ResponseWriter, r *http.Request) {
	if !s.MQTT.Connected() {
		failure(w, http.StatusServiceUnavailable, actuator.ErrNotConnected.Error())
		return
	}
	zs, err := s.Store.TasmotaZoneTargets(r.Context())
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	targets := make([]actuator.Zone, len(zs))
	for i, z := range zs {
		targets[i] = control.ToZone(z)
	}
	go s.MQTT.QueryTasmota(context.WithoutCancel(r.Context()), targets)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Status-Abfrage gestartet"})
}
