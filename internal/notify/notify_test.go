// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/clock"
)

// apprise is a fake Apprise API server.
type apprise struct {
	mu     sync.Mutex
	status []int // answers in order, then 200
	got    chan map[string]string
}

func (a *apprise) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var m map[string]string
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
		json.NewDecoder(r.Body).Decode(&m) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	a.mu.Lock()
	code := http.StatusOK
	if len(a.status) > 0 {
		code, a.status = a.status[0], a.status[1:]
	}
	a.mu.Unlock()
	w.WriteHeader(code)
	a.got <- m
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type testEnv struct {
	t    *testing.T
	a    *apprise
	clk  *clock.Fake
	n    *Notifier
	logs *lockedBuffer
}

func newEnv(t *testing.T, status ...int) *testEnv {
	t.Helper()
	e := &testEnv{t: t, a: &apprise{status: status, got: make(chan map[string]string, 20)},
		clk: clock.NewFake(time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)), logs: &lockedBuffer{}}
	srv := httptest.NewServer(e.a)
	t.Cleanup(srv.Close)
	e.n = New(Options{URL: srv.URL + "/notify/secret-key", Clock: e.clk, Logger: slog.New(slog.NewTextHandler(e.logs, nil))})
	t.Cleanup(func() { e.n.Close(context.Background()) })
	return e
}

func (e *testEnv) next() map[string]string {
	e.t.Helper()
	select {
	case m := <-e.a.got:
		return m
	case <-time.After(5 * time.Second):
		e.t.Fatal("no request")
		return nil
	}
}

func (e *testEnv) none() {
	e.t.Helper()
	select {
	case m := <-e.a.got:
		e.t.Fatalf("unexpected request %v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

func (e *testEnv) timers(n int) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.clk.WaitTimers(ctx, n); err != nil {
		e.t.Fatalf("%d timers: %v", n, err)
	}
}

func (e *testEnv) waitLog(text string) {
	e.t.Helper()
	for range 500 {
		if strings.Contains(e.logs.String(), text) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.t.Fatalf("no log %q in %s", text, e.logs.String())
}

func TestSend(t *testing.T) {
	e := newEnv(t)
	e.n.Send("", Message{Title: "T", Body: "Tür <1>", Type: Failure})
	if m := e.next(); m["title"] != "T" || m["body"] != "Tür <1>" || m["type"] != "failure" || m["format"] != "text" {
		t.Errorf("message %v", m)
	}
	e.waitLog("notification sent")
	if e.clk.Pending() != 0 {
		t.Error("retry after success")
	}
}

// C4: after the first failure three retries, two minutes apart, then the
// message is dropped and logged.
func TestRetries(t *testing.T) {
	e := newEnv(t, 500, 424, 503, 424, 200)
	e.n.Send("", Message{Title: "T"})
	e.next()
	for range Retries {
		e.timers(1)
		e.clk.Advance(RetryDelay - time.Second)
		e.none()
		e.clk.Advance(time.Second)
		e.next()
	}
	e.waitLog("given up")
	if e.clk.Pending() != 0 {
		t.Error("more than three retries")
	}
	if !strings.Contains(e.logs.String(), "attempts=4") || strings.Contains(e.logs.String(), "secret-key") {
		t.Errorf("logs %s", e.logs.String())
	}
}

func TestRetrySucceeds(t *testing.T) {
	e := newEnv(t, 503)
	e.n.Send("", Message{Title: "T"})
	e.next()
	e.timers(1)
	e.clk.Advance(RetryDelay)
	e.next()
	e.waitLog("attempt=2")
}

func TestThrottling(t *testing.T) {
	e := newEnv(t)
	e.n.Send("zone/1", Message{Title: "A", Body: "first"})
	e.next()
	e.n.Send("zone/1", Message{Title: "A", Body: "second"})
	e.n.Send("zone/1", Message{Title: "A", Body: "third"})
	e.none()
	e.n.Send("zone/2", Message{Title: "B"}) // another key
	if m := e.next(); m["title"] != "B" {
		t.Errorf("message %v", m)
	}
	e.timers(2)
	e.clk.Advance(RepeatWindow)
	if m := e.next(); !strings.HasPrefix(m["body"], "third") || !strings.Contains(m["body"], "Wiederholungen in der letzten Stunde: 2.") {
		t.Errorf("summary %v", m)
	}
	// A quiet window ends the throttling.
	e.timers(1)
	e.clk.Advance(RepeatWindow)
	for range 500 {
		e.n.mu.Lock()
		left := len(e.n.repeats)
		e.n.mu.Unlock()
		if left == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.n.Send("zone/1", Message{Title: "A", Body: "later"})
	if m := e.next(); m["body"] != "later" {
		t.Errorf("message %v", m)
	}
}

// Send must not wait for the server: valve commands are serialised while it
// is called.
func TestSendDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	logs := &lockedBuffer{}
	n := New(Options{URL: srv.URL, Logger: slog.New(slog.NewTextHandler(logs, nil))})
	start := time.Now()
	for range maxPending + 5 {
		n.Send("", Message{Title: "T"})
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Send took %s", d)
	}
	if got := strings.Count(logs.String(), "too many undelivered"); got != 5 {
		t.Errorf("%d messages dropped, want 5", got)
	}
	// Close gives up at the end of its context.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	n.Close(ctx)
}

func TestCloseEndsRetries(t *testing.T) {
	e := newEnv(t, 500)
	e.n.Send("k", Message{Title: "T"})
	e.next()
	e.timers(2)
	e.n.Close(context.Background())
	if !strings.Contains(e.logs.String(), "backend is stopping") {
		t.Errorf("logs %s", e.logs.String())
	}
	e.n.Send("", Message{Title: "late"})
	e.none()
}

func TestTestMessage(t *testing.T) {
	e := newEnv(t, 200, 424, 204)
	ctx := context.Background()
	if err := e.n.Test(ctx, Message{Title: "T"}); err != nil {
		t.Error(err)
	}
	if err := e.n.Test(ctx, Message{Title: "T"}); !errors.Is(err, ErrTarget) {
		t.Errorf("424: %v", err)
	}
	if err := e.n.Test(ctx, Message{Title: "T"}); err == nil || !strings.Contains(err.Error(), "204") {
		t.Errorf("204: %v", err)
	}
	if e.clk.Pending() != 0 {
		t.Error("a test is not repeated")
	}
	down := New(Options{URL: "http://user:pw@127.0.0.1:1/notify/secret-key"})
	if err := down.Test(ctx, Message{}); !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "pw") {
		t.Errorf("unreachable: %v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	n := New(Options{})
	if n.Configured() {
		t.Error("configured without a URL")
	}
	n.Send("k", Message{Title: "T"})
	if err := n.Test(context.Background(), Message{}); !errors.Is(err, ErrNotConfigured) {
		t.Error(err)
	}
	n.Close(context.Background())
}
