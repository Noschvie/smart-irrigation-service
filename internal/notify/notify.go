// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package notify sends notifications through an Apprise API server (#116).
// The backend only posts a short HTTP message; the recipients (mail, chat)
// and their credentials are configured in Apprise.
//
// Sending runs apart from the irrigation: Send never blocks, and an
// unreachable server only leads to log entries.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/clock"
)

// Repetition of a failed delivery (#116, C4) and throttling.
const (
	Retries    = 3
	RetryDelay = 2 * time.Minute
	// RepeatWindow: messages with the same key within this time after the
	// first one are counted and summarised in one message at its end.
	RepeatWindow = time.Hour
	// Timeout of one request; Apprise answers after it has delivered. It is
	// shorter than the write timeout of the viewer (30 s), which forwards
	// the test message.
	Timeout = 20 * time.Second
	// maxPending bounds the messages being delivered at the same time.
	maxPending = 50
)

// Type of a message, as defined by Apprise.
type Type string

// Message types.
const (
	Info    Type = "info"
	Success Type = "success"
	Warning Type = "warning"
	Failure Type = "failure"
)

// Message is one notification.
type Message struct {
	Title string
	Body  string
	Type  Type
}

// Errors of a delivery. They never contain the address, which may hold
// credentials or a configuration key.
var (
	ErrNotConfigured = errors.New("Benachrichtigung ist nicht eingerichtet (IRRIGATION_APPRISE_URL)")
	ErrUnreachable   = errors.New("Apprise ist nicht erreichbar")
	ErrTimeout       = errors.New("Apprise antwortet nicht rechtzeitig")
	ErrTarget        = errors.New("Apprise konnte mindestens ein Ziel nicht erreichen")
)

// Options of a Notifier.
type Options struct {
	// URL is the notify address of the Apprise API server; empty turns
	// notifications off.
	URL    string
	Client *http.Client
	Clock  clock.Clock  // nil: clock.Real
	Logger *slog.Logger // nil: discard
}

// Notifier delivers messages. A nil Notifier is not configured.
type Notifier struct {
	o   Options
	log *slog.Logger

	ctx    context.Context // done: no further retry
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	pending int
	repeats map[string]*repeat
}

type repeat struct {
	count int
	last  Message
}

// New returns a notifier, or nil without a URL.
func New(o Options) *Notifier {
	if o.URL == "" {
		return nil
	}
	if o.Client == nil {
		o.Client = &http.Client{}
	}
	if o.Clock == nil {
		o.Clock = clock.Real{}
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Notifier{o: o, log: o.Logger, ctx: ctx, cancel: cancel, repeats: map[string]*repeat{}}
}

// Configured reports whether an Apprise address is set.
func (n *Notifier) Configured() bool { return n != nil }

// Send delivers m in the background and returns at once. Messages with the
// same key are throttled (RepeatWindow); an empty key is never throttled.
func (n *Notifier) Send(key string, m Message) {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		n.log.Warn("notification dropped: backend is stopping", "title", m.Title)
		return
	}
	if key != "" {
		if r := n.repeats[key]; r != nil {
			r.count++
			r.last = m
			return
		}
		n.repeats[key] = &repeat{}
		n.wg.Add(1)
		go n.summarise(key)
	}
	n.start(m)
}

// start delivers m on its own goroutine; mu must be held.
func (n *Notifier) start(m Message) {
	if n.pending >= maxPending {
		n.log.Error("notification dropped: too many undelivered messages", "title", m.Title)
		return
	}
	n.pending++
	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		n.deliver(m)
		n.mu.Lock()
		n.pending--
		n.mu.Unlock()
	}()
}

// summarise reports the messages of key held back in every window until one
// passes without any.
func (n *Notifier) summarise(key string) {
	defer n.wg.Done()
	for {
		if clock.Sleep(n.ctx, n.o.Clock, RepeatWindow) != nil {
			return
		}
		n.mu.Lock()
		r := n.repeats[key]
		if r.count == 0 || n.closed {
			delete(n.repeats, key)
			n.mu.Unlock()
			return
		}
		m := r.last
		m.Body += fmt.Sprintf("\n\nWiederholungen in der letzten Stunde: %d. Oben steht die letzte.", r.count)
		r.count = 0
		n.start(m)
		n.mu.Unlock()
	}
}

// deliver tries once and repeats a failure Retries times.
func (n *Notifier) deliver(m Message) {
	for attempt := 1; ; attempt++ {
		// Not n.ctx: a request that has begun is finished on shutdown.
		err := n.post(context.Background(), m)
		if err == nil {
			n.log.Info("notification sent", "title", m.Title, "attempt", attempt)
			return
		}
		if attempt > Retries {
			n.log.Error("notification not delivered, given up", "title", m.Title, "attempts", attempt, "error", err)
			return
		}
		n.log.Warn("notification not delivered, trying again", "title", m.Title, "attempt", attempt,
			"retry_in", RetryDelay.String(), "error", err)
		if clock.Sleep(n.ctx, n.o.Clock, RetryDelay) != nil {
			n.log.Error("notification not delivered: backend is stopping", "title", m.Title, "attempts", attempt)
			return
		}
	}
}

// Test sends m once and waits for the result.
func (n *Notifier) Test(ctx context.Context, m Message) error {
	if n == nil {
		return ErrNotConfigured
	}
	err := n.post(ctx, m)
	if err != nil {
		n.log.Warn("test notification not delivered", "error", err)
		return err
	}
	n.log.Info("test notification sent")
	return nil
}

func (n *Notifier) post(ctx context.Context, m Message) error {
	body, err := json.Marshal(map[string]string{
		"title": m.Title, "body": m.Body, "type": string(m.Type), "format": "text",
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.o.URL, bytes.NewReader(body))
	if err != nil {
		return ErrUnreachable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := n.o.Client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return ErrTimeout
		}
		// url.Error repeats the address; keep only its cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusFailedDependency:
		return ErrTarget
	}
	// Also 204: Apprise knows no recipients for the configuration key.
	return fmt.Errorf("Apprise antwortet mit HTTP %d", resp.StatusCode)
}

// Close ends waiting retries and waits for requests that have begun until
// ctx is done.
func (n *Notifier) Close(ctx context.Context) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.closed = true
	n.mu.Unlock()
	n.cancel()
	done := make(chan struct{})
	go func() { n.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		n.log.Warn("notifications still being sent on shutdown")
	}
}
