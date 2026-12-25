// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// syncBuffer is a bytes.Buffer safe for the logger and the test.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.Reset()
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestRunVersionAndUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, func(string) string { return "" }, &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != "dev" {
		t.Errorf("version: %d %q", code, out.String())
	}
	if code := run([]string{"nope"}, func(string) string { return "" }, &out, &errOut); code != 2 {
		t.Errorf("unknown command: exit %d", code)
	}
	if code := run([]string{"a", "b"}, func(string) string { return "" }, &out, &errOut); code != 2 {
		t.Errorf("two arguments: exit %d", code)
	}
}

func TestHealthURL(t *testing.T) {
	for in, want := range map[string]string{
		":3000":          "http://127.0.0.1:3000/api/health",
		"0.0.0.0:3000":   "http://127.0.0.1:3000/api/health",
		"[::]:3000":      "http://127.0.0.1:3000/api/health",
		"10.0.0.5:8080":  "http://10.0.0.5:8080/api/health",
		"localhost:3000": "http://localhost:3000/api/health",
	} {
		if got := healthURL(in); got != want {
			t.Errorf("healthURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestServe starts the backend on a free port with a new database and
// configuration file, checks health, logs and healthcheck, and shuts it
// down gracefully.
func TestServe(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{
		"IRRIGATION_LISTEN_ADDR": "127.0.0.1:0",
		"IRRIGATION_DB_PATH":     filepath.Join(dir, "irrigation.db"),
		"IRRIGATION_CONFIG_FILE": filepath.Join(dir, "config.json"),
		"IRRIGATION_WS_PORT":     freePort(t),
		"IRRIGATION_TIMEZONE":    "Pacific/Auckland",
	}
	getenv := func(k string) string { return env[k] }
	db, err := store.Open(context.Background(), env["IRRIGATION_DB_PATH"])
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", env["IRRIGATION_DB_PATH"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`UPDATE zones SET control_method = 'mqtt' WHERE id IN (1, 2)`); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan int, 1)
	var out, errOut syncBuffer
	go func() { done <- serve(ctx, getenv, &out, &errOut, ready) }()

	var addr string
	select {
	case addr = <-ready:
	case code := <-done:
		t.Fatalf("serve exited with %d: %s%s", code, out.String(), errOut.String())
	case <-time.After(10 * time.Second):
		t.Fatal("backend did not start")
	}

	resp, err := http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	var health map[string]any
	json.NewDecoder(resp.Body).Decode(&health)
	resp.Body.Close()
	if resp.StatusCode != 200 || health["status"] != "healthy" {
		t.Errorf("health %d %v", resp.StatusCode, health)
	}

	if err := healthcheck(healthURL(addr), 3*time.Second); err != nil {
		t.Errorf("healthcheck: %v", err)
	}

	resp, err = http.Get("http://" + addr + "/api/scheduler/timezones")
	if err != nil {
		t.Fatal(err)
	}
	var zones map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&zones); err != nil {
		t.Error(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(zones) != 3 || zones["success"] != true ||
		zones["weekly_schedules"] != env["IRRIGATION_TIMEZONE"] || zones["daily_check"] != env["IRRIGATION_TIMEZONE"] {
		t.Errorf("scheduler timezones %d %v", resp.StatusCode, zones)
	}

	resp, err = http.Get("http://" + addr + "/api/logs?lines=50")
	if err != nil {
		t.Fatal(err)
	}
	var logs struct {
		Logs []string `json:"logs"`
	}
	json.NewDecoder(resp.Body).Decode(&logs)
	resp.Body.Close()
	joined := strings.Join(logs.Logs, "\n")
	if !strings.Contains(joined, "INFO  backend started") || !strings.Contains(joined, "INFO  application configuration loaded from database") {
		t.Errorf("logs %q", logs.Logs)
	}
	if count := strings.Count(joined, "Steuerungsart mqtt wird nicht mehr unterstützt"); count != 2 {
		t.Errorf("got %d legacy zone warnings: %s", count, joined)
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d: %s", code, out.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("backend did not stop")
	}
	// stdout holds JSON records only.
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if !json.Valid([]byte(line)) {
			t.Errorf("stdout line is not JSON: %q", line)
		}
	}
	if !strings.Contains(out.String(), `"msg":"backend stopped"`) {
		t.Errorf("no graceful stop in %s", out.String())
	}
}

func TestServeInvalidConfig(t *testing.T) {
	var out, errOut syncBuffer
	code := serve(context.Background(), func(k string) string {
		if k == "IRRIGATION_TIMEZONE" {
			return "Nowhere/Nothing"
		}
		return ""
	}, &out, &errOut, nil)
	// An error goes to stderr only (#95): the Docker syslog driver sends it
	// as err (3).
	if code != 1 || !strings.Contains(errOut.String(), `"level":"ERROR","msg":"invalid configuration"`) || out.String() != "" {
		t.Errorf("exit %d: stdout %q stderr %q", code, out.String(), errOut.String())
	}
}

func TestHealthcheckFails(t *testing.T) {
	if err := healthcheck("http://127.0.0.1:1/api/health", time.Second); err == nil {
		t.Error("healthcheck of a closed port succeeded")
	}
}

// freePort returns a TCP port that was free a moment ago.
func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}
