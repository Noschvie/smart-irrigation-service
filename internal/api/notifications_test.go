// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Noschvie/smart-irrigation-service/internal/notify"
)

func TestNotificationSettings(t *testing.T) {
	e := newEnv(t)
	value := func() any {
		t.Helper()
		return expect(t, e.do("GET", "/api/settings/config", nil), 200).object(t)["notifications"]
	}
	want := map[string]any{"configured": false, "valveFailure": true, "weatherOutage": true, "runInterrupted": true, "dailyCheck": false}
	if v := value(); !reflect.DeepEqual(v, want) {
		t.Fatalf("defaults %v", v)
	}
	post := func(v any, status int) {
		t.Helper()
		expect(t, e.do("POST", "/api/settings/config", map[string]any{"notifications": v}), status)
	}
	post(map[string]any{"dailyCheck": true, "valveFailure": false}, 200)
	want["dailyCheck"], want["valveFailure"] = true, false
	if v := value(); !reflect.DeepEqual(v, want) {
		t.Fatalf("saved %v", v)
	}
	for _, v := range []any{nil, true, map[string]any{}, map[string]any{"dailyCheck": 1}, map[string]any{"configured": true},
		map[string]any{"dailyCheck": false, "other": true}} {
		post(v, 400)
	}
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": true}}), 200)
	if v := value(); !reflect.DeepEqual(v, want) {
		t.Fatalf("changed by another setting: %v", v)
	}
}

func TestNotificationTest(t *testing.T) {
	e := newEnv(t)
	if r := expect(t, e.do("POST", "/api/notifications/test", nil), 400).object(t); r["success"] != false {
		t.Errorf("not configured: %v", r)
	}
	status := http.StatusOK
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	o := e.opts
	o.Notifier = notify.New(notify.Options{URL: srv.URL + "/notify/secret-key"})
	e.h = NewHandler(o)
	if r := expect(t, e.do("POST", "/api/notifications/test", nil), 200).object(t); r["success"] != true {
		t.Errorf("answer %v", r)
	}
	if !strings.Contains(got["body"], "01.08.2026 um 00:30 Uhr") {
		t.Errorf("message %v", got)
	}
	status = http.StatusFailedDependency
	if r := expect(t, e.do("POST", "/api/notifications/test", nil), 502).object(t); r["success"] != false || r["error"] != notify.ErrTarget.Error() {
		t.Errorf("answer %v", r)
	}
	// Neither the address nor its key leave the backend.
	if r := e.do("GET", "/api/settings/config", nil); !strings.Contains(string(r.body), `"configured":true`) || strings.Contains(string(r.body), "secret-key") {
		t.Errorf("config %s", r.body)
	}
}
