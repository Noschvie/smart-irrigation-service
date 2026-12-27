// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package ws is the WebSocket server of the backend on its own port
// (IRRIGATION_WS_PORT, GUI specification 8.1). It only broadcasts: every
// event goes as one JSON text message to every connected client, in the
// format of the Node backend: {"type":"zone_update","data":{...}},
// {"type":"moisture_update","data":{...}}, {"type":"mqtt_status",
// "connected":true}; the Go backend adds {"type":"zone_error","data":{...}}
// for failed valve commands (BE-02). Messages from clients are ignored.
package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// queue is the number of messages buffered per client; a client that falls
// further behind is disconnected.
const queue = 64

// writeTimeout limits one write to a client.
var writeTimeout = 10 * time.Second

type client struct {
	send chan []byte
	conn *websocket.Conn
}

// Hub accepts WebSocket clients and broadcasts to them.
type Hub struct {
	log *slog.Logger

	mu      sync.Mutex
	clients map[*client]struct{}
	closed  bool
	wg      sync.WaitGroup
}

// NewHub returns a hub without clients.
func NewHub(log *slog.Logger) *Hub {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Hub{log: log, clients: map[*client]struct{}{}}
}

// Clients returns the number of connected clients.
func (h *Hub) Clients() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// Broadcast sends v as JSON to every client. It never blocks.
func (h *Hub) Broadcast(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		h.log.Error("WebSocket message not encoded", "error", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- b:
		default:
			h.log.Warn("WebSocket client too slow, disconnected")
			h.remove(c)
			go c.conn.Close(websocket.StatusPolicyViolation, "too slow")
		}
	}
}

// remove drops c; h.mu must be held.
func (h *Hub) remove(c *client) {
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
}

// ServeHTTP accepts a WebSocket connection on any path. Like the Node
// backend it accepts every origin: the GUI is served from the API port.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c := &client{send: make(chan []byte, queue), conn: conn}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = conn.Close(websocket.StatusGoingAway, "shutting down")
		return
	}
	h.clients[c] = struct{}{}
	h.wg.Add(1)
	h.mu.Unlock()
	defer h.wg.Done()
	h.log.Info("WebSocket client connected", "remote", r.RemoteAddr)

	// Reading detects the close of the client; its messages are ignored.
	ctx := conn.CloseRead(context.Background())
	defer func() {
		h.mu.Lock()
		h.remove(c)
		h.mu.Unlock()
		_ = conn.CloseNow()
		h.log.Debug("WebSocket client disconnected", "remote", r.RemoteAddr)
	}()
	for {
		select {
		case b, ok := <-c.send:
			if !ok {
				_ = conn.Close(websocket.StatusGoingAway, "")
				return
			}
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// Close disconnects every client and rejects new ones.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	for c := range h.clients {
		h.remove(c)
	}
	h.mu.Unlock()
	h.wg.Wait()
}

// Event payloads of the Node backend.

// ZoneUpdate is {"type":"zone_update","data":data}.
func ZoneUpdate(data map[string]any) map[string]any {
	return map[string]any{"type": "zone_update", "data": data}
}

// MoistureUpdate is {"type":"moisture_update","data":{zone_id, zone_name,
// moisture, timestamp}}.
func MoistureUpdate(zoneID int64, zoneName string, moisture float64, at time.Time) map[string]any {
	return map[string]any{"type": "moisture_update", "data": map[string]any{
		"zone_id": zoneID, "zone_name": zoneName, "moisture": moisture,
		"timestamp": at.UTC().Format("2006-01-02T15:04:05.000Z"),
	}}
}

// ZoneError is {"type":"zone_error","data":data}: a failed valve command
// (BE-02) or a valve closed early by its device (#114). It is an addition of the Go backend; the Node backend never
// reported failures.
func ZoneError(data map[string]any) map[string]any {
	return map[string]any{"type": "zone_error", "data": data}
}

// MQTTStatus is {"type":"mqtt_status","connected":connected}.
func MQTTStatus(connected bool) map[string]any {
	return map[string]any{"type": "mqtt_status", "connected": connected}
}
