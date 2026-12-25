// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
)

type mqttSim struct {
	cm *autopaho.ConnectionManager
	st *state
	// replies holds the Tasmota answers in the order of the commands. One
	// goroutine publishes them, so an answer is never overtaken by the
	// answer to a later command, as on a real device. Publishing from the
	// receive callback itself would block paho's read loop on the PUBACK.
	replies chan reply
}

type reply struct {
	topic, payload string
}

// startMQTT connects to the broker, records every message (generic MQTT
// receiver) and answers Tasmota power commands.
func startMQTT(ctx context.Context, broker string, st *state) (*mqttSim, error) {
	u, err := url.Parse(broker)
	if err != nil {
		return nil, fmt.Errorf("DEVICESIM_MQTT_BROKER: %w", err)
	}
	m := &mqttSim{st: st, replies: make(chan reply, 1024)}
	go m.sendReplies(ctx)
	cfg := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{u},
		KeepAlive:                     20,
		CleanStartOnInitialConnection: true,
		ConnectRetryDelay:             time.Second,
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			go m.subscribe(ctx, cm)
		},
		OnConnectError: func(err error) { slog.Warn("mqtt connect failed", "err", err) },
		ClientConfig: paho.ClientConfig{
			ClientID: "devicesim",
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){
				func(pr paho.PublishReceived) (bool, error) {
					m.onMessage(ctx, pr.Packet)
					return true, nil
				},
			},
		},
	}
	cm, err := autopaho.NewConnection(ctx, cfg)
	if err != nil {
		return nil, err
	}
	m.cm = cm
	return m, nil
}

func (m *mqttSim) subscribe(ctx context.Context, cm *autopaho.ConnectionManager) {
	_, err := cm.Subscribe(ctx, &paho.Subscribe{Subscriptions: []paho.SubscribeOptions{
		// RetainAsPublished keeps the retain flag of live messages, so the
		// tests can check which status topics the backend retains.
		{Topic: "#", QoS: 1, RetainAsPublished: true},
	}})
	if err != nil {
		slog.Error("mqtt subscribe failed", "err", err)
		return
	}
	m.st.mu.Lock()
	m.st.mqttReady = true
	m.st.mu.Unlock()
	slog.Info("mqtt subscribed")
}

func (m *mqttSim) onMessage(ctx context.Context, p *paho.Publish) {
	payload := string(p.Payload)
	m.st.addMessage(mqttMessage{Time: time.Now().UTC(), Topic: p.Topic, Payload: payload, Retain: p.Retain})

	parts := strings.Split(p.Topic, "/")
	// Tasmota: cmnd/<device>/PulseTime<n> with "" (query); 15 minutes.
	if len(parts) == 3 && parts[0] == "cmnd" && strings.HasPrefix(parts[2], "PulseTime") && payload == "" {
		m.st.mu.Lock()
		mode := m.st.tasmotaMode[parts[1]]
		m.st.mu.Unlock()
		if mode != modeOffline && mode != modeSilent {
			m.reply(reply{"stat/" + parts[1] + "/RESULT", `{"` + parts[2] + `":{"Set":1000,"Remaining":0}}`})
		}
		return
	}
	// Tasmota: cmnd/<device>/POWER<n> with ON, OFF, TOGGLE or "" (query).
	if len(parts) != 3 || parts[0] != "cmnd" || !strings.HasPrefix(strings.ToUpper(parts[2]), "POWER") {
		return
	}
	device := parts[1]
	relay := strings.ToUpper(parts[2])
	if relay == "POWER" {
		relay = "POWER1"
	}
	key := device + "/" + relay

	m.st.mu.Lock()
	mode := m.st.tasmotaMode[device]
	if mode == modeOffline {
		m.st.mu.Unlock()
		return
	}
	cur := m.st.tasmotaPower[key]
	if cur == "" {
		cur = "OFF"
	}
	cmd := strings.ToUpper(strings.TrimSpace(payload))
	if mode == modeStuck {
		cmd = "" // the relay does not move; the device reports its old state
	}
	switch cmd {
	case "ON", "1":
		cur = "ON"
	case "OFF", "0":
		cur = "OFF"
	case "TOGGLE", "2":
		if cur == "ON" {
			cur = "OFF"
		} else {
			cur = "ON"
		}
	}
	m.st.tasmotaPower[key] = cur
	m.st.mu.Unlock()

	if mode == modeSilent {
		return
	}
	result, _ := json.Marshal(map[string]string{relay: cur})
	// Like Tasmota: RESULT first, then the POWER topic, both after the
	// answers to earlier commands.
	m.reply(reply{"stat/" + device + "/RESULT", string(result)})
	m.reply(reply{"stat/" + device + "/" + relay, cur})
}

// reply queues a Tasmota answer without blocking the receive callback.
func (m *mqttSim) reply(r reply) {
	select {
	case m.replies <- r:
	default:
		slog.Warn("mqtt reply queue full, answer dropped", "topic", r.topic)
	}
}

// sendReplies publishes the queued answers one after another.
func (m *mqttSim) sendReplies(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-m.replies:
			m.publish(ctx, r.topic, r.payload, false)
		}
	}
}

func (m *mqttSim) publish(ctx context.Context, topic, payload string, retain bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := m.cm.Publish(ctx, &paho.Publish{Topic: topic, QoS: 1, Retain: retain, Payload: []byte(payload)})
	if err != nil {
		slog.Warn("mqtt publish failed", "topic", topic, "err", err)
	}
	return err
}

func (m *mqttSim) disconnect(ctx context.Context) {
	_ = m.cm.Disconnect(ctx)
}
