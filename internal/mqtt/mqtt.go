// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package mqtt is the broker connection of the backend (paho autopaho, as in
// PMSS), with the topics of the Node backend:
//
//	stat/+/+                      Tasmota state (every device, not only those known at connect time)
//	tele/+/SENSOR                 Tasmota sensors (moisture)
//	<base>/moisture/zone/<id>     moisture of a zone in percent
//	<base>/command/zone/<id>      start or stop a zone
//	<base>/status/system          Online/Offline, retained; Offline is the last will
//	<base>/status/zone/<id>       ON/OFF, retained
//	<base>/status/winter-mode     active/inactive, retained
//	<base>/status/pause           active/inactive, retained
//	<base>/status/daily-check     result of the daily check (JSON), retained
//	<base>/detail/...             details, retained
//
// Reconnects are automatic (autopaho, every 5 seconds); subscriptions and
// the system status are renewed after every connect.
package mqtt

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
)

// Message is a received MQTT message.
type Message struct {
	Topic   string
	Payload []byte
}

// Options of the client.
type Options struct {
	Logger *slog.Logger
	// OnMessage receives every message, in order, on one goroutine; it may
	// block (database writes) without stalling the connection.
	OnMessage func(ctx context.Context, m Message)
	// OnConnect runs after every (re)connect and subscription, on its own
	// goroutine; it may publish.
	OnConnect func(ctx context.Context)
	// OnStatus is called when the connection comes up (after the
	// subscriptions) or goes down.
	OnStatus func(connected bool)
	// WinterMode returns the winter lock for the system status published
	// after every connect; nil: not published.
	WinterMode func(ctx context.Context) (bool, error)
	// Version is published as <base>/detail/system/version.
	Version string
	// Now returns the time of status messages.
	Now             func() time.Time
	MoistureEnabled func() bool
}

// System status payloads.
const (
	Online  = "Online"
	Offline = "Offline"
)

// Client is the broker connection. The zero value is not usable; use New.
type Client struct {
	o         Options
	connected atomic.Bool

	applyMu   sync.Mutex
	mu        sync.Mutex
	cm        *autopaho.ConnectionManager
	cancel    context.CancelFunc
	baseTopic string
	gen       atomic.Uint64 // connection generation; callbacks of older ones are ignored

	msgs chan Message
	stop chan struct{}
	done chan struct{}
}

// New returns a client that is not connected; Apply connects it.
func New(o Options) *Client {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	c := &Client{o: o, msgs: make(chan Message, 256), stop: make(chan struct{}), done: make(chan struct{}),
		baseTopic: appconfig.DefaultBaseTopic}
	go c.dispatch()
	return c
}

func (c *Client) dispatch() {
	defer close(c.done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for {
		select {
		case m := <-c.msgs:
			if c.o.OnMessage != nil {
				c.o.OnMessage(ctx, m)
			}
		case <-c.stop:
			return
		}
	}
}

// Connected reports whether the broker connection is up.
func (c *Client) Connected() bool { return c.connected.Load() }

// BaseTopic returns the base topic of the status topics.
func (c *Client) BaseTopic() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.baseTopic
}

// Apply stops the current connection and, if MQTT is enabled, connects with
// cfg. The connection is established and kept in the background; Apply
// fails only for an invalid configuration.
func (c *Client) Apply(ctx context.Context, cfg appconfig.MQTT) error {
	c.applyMu.Lock()
	defer c.applyMu.Unlock()
	c.disconnect(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.baseTopic = cfg.BaseTopic
	if c.baseTopic == "" {
		c.baseTopic = appconfig.DefaultBaseTopic
	}
	if !cfg.Enabled {
		c.o.Logger.Info("MQTT disabled")
		return nil
	}
	u, err := url.Parse(cfg.Broker)
	if err != nil || u.Host == "" {
		return fmt.Errorf("ungültige Broker-Adresse %q", cfg.Broker)
	}
	idb := make([]byte, 4)
	_, _ = rand.Read(idb)
	clientID := appconfig.DefaultBaseTopic + "_" + hex.EncodeToString(idb)
	log := c.o.Logger
	gen := c.gen.Add(1)
	connCtx, cancel := context.WithCancel(context.Background())
	acfg := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{u},
		KeepAlive:                     60,
		CleanStartOnInitialConnection: true,
		ConnectRetryDelay:             5 * time.Second,
		ConnectTimeout:                30 * time.Second,
		ConnectUsername:               cfg.Username,
		WillMessage: &paho.WillMessage{
			Topic: c.baseTopic + "/status/system", Payload: []byte(Offline), QoS: 1, Retain: true,
		},
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			log.Info("MQTT connected", "broker", u.Redacted())
			go c.onUp(connCtx, cm, gen)
		},
		OnConnectionDown: func() bool {
			if c.gen.Load() == gen {
				c.connected.Store(false)
				if c.o.OnStatus != nil {
					c.o.OnStatus(false)
				}
			}
			log.Warn("MQTT connection lost")
			return true
		},
		OnConnectError: func(err error) { log.Warn("MQTT connect failed", "broker", u.Redacted(), "error", err) },
		ClientConfig: paho.ClientConfig{
			ClientID: clientID,
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){
				func(pr paho.PublishReceived) (bool, error) {
					m := Message{Topic: pr.Packet.Topic, Payload: pr.Packet.Payload}
					select {
					case c.msgs <- m:
					case <-connCtx.Done():
					}
					return true, nil
				},
			},
		},
	}
	if cfg.Username != "" {
		acfg.ConnectPassword = []byte(cfg.Password)
	}
	cm, err := autopaho.NewConnection(connCtx, acfg)
	if err != nil {
		cancel()
		return err
	}
	c.cm, c.cancel = cm, cancel
	log.Info("MQTT connecting", "broker", u.Redacted(), "client_id", clientID)
	return nil
}

// Subscriptions returns the topic filters the client subscribes to.
func Subscriptions(base string) []paho.SubscribeOptions {
	return subscriptions(base, true)
}

func subscriptions(base string, moistureEnabled bool) []paho.SubscribeOptions {
	out := []paho.SubscribeOptions{
		// Tasmota state of every device: feedback works also for devices
		// added after the connect (finding NEW-01 of the Node backend).
		{Topic: "stat/+/+", QoS: 0},
	}
	if moistureEnabled {
		out = append(out, paho.SubscribeOptions{Topic: "tele/+/SENSOR", QoS: 0},
			paho.SubscribeOptions{Topic: base + "/moisture/zone/+", QoS: 1})
	}
	out = append(out, paho.SubscribeOptions{Topic: base + "/command/zone/+", QoS: 1})
	return out
}

func (c *Client) onUp(ctx context.Context, cm *autopaho.ConnectionManager, gen uint64) {
	sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	enabled := c.o.MoistureEnabled == nil || c.o.MoistureEnabled()
	_, err := cm.Subscribe(sctx, &paho.Subscribe{Subscriptions: subscriptions(c.BaseTopic(), enabled)})
	if err != nil {
		c.o.Logger.Error("MQTT subscribe failed", "error", err)
	}
	if c.gen.Load() != gen || ctx.Err() != nil {
		return
	}
	c.connected.Store(true)
	c.publishSystemStatus(ctx)
	if c.o.OnStatus != nil {
		c.o.OnStatus(true)
	}
	if c.o.OnConnect != nil {
		c.o.OnConnect(ctx)
	}
}

// publishRetained publishes a retained QoS 1 message and logs a failure.
func (c *Client) publishRetained(ctx context.Context, topic, payload string) {
	pctx, cancel := context.WithTimeout(ctx, actuator.PublishTimeout)
	defer cancel()
	if err := c.Publish(pctx, topic, []byte(payload), 1, true); err != nil {
		c.o.Logger.Warn("MQTT publish failed", "topic", topic, "error", err)
	}
}

// publishSystemStatus publishes Online, version, connect time and the
// winter lock, retained, as the Node backend after every connect.
func (c *Client) publishSystemStatus(ctx context.Context) {
	base := c.BaseTopic()
	c.publishRetained(ctx, base+"/status/system", Online)
	version := c.o.Version
	if version == "" {
		version = "dev"
	}
	c.publishRetained(ctx, base+"/detail/system/version", version)
	c.publishRetained(ctx, base+"/detail/system/uptime", fmt.Sprint(c.o.Now().UnixMilli()))
	if c.o.WinterMode != nil {
		on, err := c.o.WinterMode(ctx)
		if err != nil {
			c.o.Logger.Error("winter mode not read for MQTT status", "error", err)
			return
		}
		c.WinterMode(ctx, on)
	}
}

// WinterMode publishes <base>/status/winter-mode (active/inactive),
// retained. Without a connection it does nothing.
func (c *Client) WinterMode(ctx context.Context, enabled bool) {
	if !c.Connected() {
		return
	}
	state := "inactive"
	if enabled {
		state = "active"
	}
	c.publishRetained(ctx, c.BaseTopic()+"/status/winter-mode", state)
}

// Pause publishes <base>/status/pause (active/inactive) and the period as
// JSON to <base>/detail/pause, both retained (#117). start and end are
// null without a pause. Without a connection it does nothing.
func (c *Client) Pause(ctx context.Context, active bool, start, end *time.Time) {
	if !c.Connected() {
		return
	}
	state := "inactive"
	if active {
		state = "active"
	}
	detail, _ := json.Marshal(map[string]any{"active": active, "start": start, "end": end})
	base := c.BaseTopic()
	c.publishRetained(ctx, base+"/status/pause", state)
	c.publishRetained(ctx, base+"/detail/pause", string(detail))
}

// DailyCheckResult publishes the result of the daily check as JSON to
// <base>/status/daily-check and its details to
// <base>/detail/daily-check/{timestamp,zones-watered,zones-skipped,reason},
// all retained. Without a connection it does nothing.
func (c *Client) DailyCheckResult(ctx context.Context, result []byte, timestamp string, watered, skipped int, reason string) {
	if !c.Connected() {
		return
	}
	base := c.BaseTopic()
	c.publishRetained(ctx, base+"/status/daily-check", string(result))
	c.publishRetained(ctx, base+"/detail/daily-check/timestamp", timestamp)
	c.publishRetained(ctx, base+"/detail/daily-check/zones-watered", fmt.Sprint(watered))
	c.publishRetained(ctx, base+"/detail/daily-check/zones-skipped", fmt.Sprint(skipped))
	c.publishRetained(ctx, base+"/detail/daily-check/reason", reason)
}

func (c *Client) disconnect(ctx context.Context) {
	c.mu.Lock()
	cm, cancel := c.cm, c.cancel
	c.cm, c.cancel = nil, nil
	c.gen.Add(1)
	c.mu.Unlock()
	if cm == nil {
		return
	}
	if c.connected.Swap(false) && c.o.OnStatus != nil {
		c.o.OnStatus(false)
	}
	dctx, dcancel := context.WithTimeout(ctx, 2*time.Second)
	defer dcancel()
	_ = cm.Disconnect(dctx)
	cancel()
	c.o.Logger.Info("MQTT disconnected")
}

// Close publishes Offline as system status (the last will covers only an
// unexpected loss of the connection), disconnects and stops message
// delivery.
func (c *Client) Close(ctx context.Context) {
	if c.Connected() {
		c.publishRetained(ctx, c.BaseTopic()+"/status/system", Offline)
	}
	c.disconnect(ctx)
	select {
	case <-c.stop:
	default:
		close(c.stop)
	}
	<-c.done
}

// Publish sends a message and, for QoS 1, waits for the acknowledgement.
func (c *Client) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	c.mu.Lock()
	cm := c.cm
	c.mu.Unlock()
	if cm == nil || !c.Connected() {
		return actuator.ErrNotConnected
	}
	_, err := cm.Publish(ctx, &paho.Publish{Topic: topic, QoS: qos, Retain: retain, Payload: payload})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("keine Bestätigung vom Broker: %w", err)
		}
		return err
	}
	return nil
}

// QueryTasmota asks the relays of the given devices for their state (empty
// payload to cmnd/<topic>/POWER<n>); the answers arrive as feedback.
func (c *Client) QueryTasmota(ctx context.Context, zones []actuator.Zone) {
	seen := map[string]bool{}
	for _, z := range zones {
		if strings.TrimSpace(z.TasmotaTopic) == "" {
			continue
		}
		topic := fmt.Sprintf("cmnd/%s/POWER%d", z.TasmotaTopic, z.Relay())
		if seen[topic] {
			continue
		}
		seen[topic] = true
		pctx, cancel := context.WithTimeout(ctx, actuator.PublishTimeout)
		if err := c.Publish(pctx, topic, nil, 1, false); err != nil {
			c.o.Logger.Warn("Tasmota state query failed", "topic", topic, "error", err)
		}
		cancel()
	}
	c.o.Logger.Info("Tasmota state queried", "relays", len(seen))
}

// ZoneStatus publishes <base>/status/zone/<id> (ON/OFF) and, on start,
// <base>/detail/zone/<id> as JSON, both retained, like the Node backend.
// Without a connection it does nothing.
func (c *Client) ZoneStatus(ctx context.Context, z actuator.Zone, on bool, t control.Trigger, minutes int64) {
	if !c.Connected() {
		return
	}
	base := c.BaseTopic()
	state := "OFF"
	if on {
		state = "ON"
	}
	ctx, cancel := context.WithTimeout(ctx, actuator.PublishTimeout)
	defer cancel()
	topic := fmt.Sprintf("%s/status/zone/%d", base, z.ID)
	if err := c.Publish(ctx, topic, []byte(state), 1, true); err != nil {
		c.o.Logger.Warn("MQTT status publish failed", "topic", topic, "error", err)
		return
	}
	if !on {
		return
	}
	if minutes <= 0 {
		minutes = 10
	}
	detail, _ := json.Marshal(map[string]any{
		"zone_id":        z.ID,
		"zone_name":      z.Name,
		"status":         "ON",
		"control_method": z.Method,
		"trigger_type":   orDefault(t.Type, "manual"),
		"trigger_source": orDefault(t.Source, "unknown"),
		"duration":       minutes,
		"timestamp":      c.o.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})
	topic = fmt.Sprintf("%s/detail/zone/%d", base, z.ID)
	if err := c.Publish(ctx, topic, detail, 1, true); err != nil {
		c.o.Logger.Warn("MQTT status publish failed", "topic", topic, "error", err)
	}
}

// ZoneReported publishes <base>/status/zone/<id> (ON/OFF, retained) for a
// state reported by the device itself (Tasmota feedback), so that the
// status topic follows a confirmation that arrives after the command timed
// out (BE-02). Without a connection it does nothing.
func (c *Client) ZoneReported(ctx context.Context, z actuator.Zone, on bool) {
	if !c.Connected() {
		return
	}
	state := "OFF"
	if on {
		state = "ON"
	}
	ctx, cancel := context.WithTimeout(ctx, actuator.PublishTimeout)
	defer cancel()
	topic := fmt.Sprintf("%s/status/zone/%d", c.BaseTopic(), z.ID)
	if err := c.Publish(ctx, topic, []byte(state), 1, true); err != nil {
		c.o.Logger.Warn("MQTT status publish failed", "topic", topic, "error", err)
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
