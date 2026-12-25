// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/actuator/actuatortest"
	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

func TestBackupExport(t *testing.T) {
	e := newEnv(t)
	seq := expect(t, e.do("POST", "/api/sequences", map[string]any{
		"name": "S", "zones": []any{map[string]any{"zone_id": 1, "duration": 5}},
	}), 200).object(t)["id"]
	expect(t, e.do("POST", "/api/schedules", map[string]any{
		"name": "P", "sequence_id": seq, "days": []any{1, 3}, "time": "06:00", "enabled": 1,
	}), 200)

	o := expect(t, e.do("POST", "/api/backup/export", nil), 200).object(t)
	want := filepath.Join(e.opts.ExportDir, "export_2026-07-31T22-30-00-000Z.json")
	if o["success"] != true || o["saved_to"] != want {
		t.Fatalf("export %v, want saved_to %s", o, want)
	}
	raw, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\n  \"app\": \"smart-irrigation\"") {
		t.Errorf("file not indented like JSON.stringify(x, null, 2):\n%.200s", raw)
	}
	var file struct {
		ExportedAt string `json:"exported_at"`
		App        string `json:"app"`
		Data       struct {
			Zones     []map[string]any  `json:"zones"`
			Sequences []map[string]any  `json:"sequences"`
			Schedules []map[string]any  `json:"schedules"`
			Settings  map[string]string `json:"settings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file.ExportedAt != "2026-07-31T22:30:00.000Z" || len(file.Data.Zones) != 12 ||
		len(file.Data.Sequences) != 1 || len(file.Data.Schedules) != 1 {
		t.Fatalf("export content %+v", file)
	}
	if _, ok := file.Data.Sequences[0]["zones"].([]any); !ok {
		t.Errorf("sequence zones not an array: %v", file.Data.Sequences[0])
	}
	if d, ok := file.Data.Schedules[0]["days"].([]any); !ok || len(d) != 2 {
		t.Errorf("schedule days not an array: %v", file.Data.Schedules[0])
	}
	if _, ok := file.Data.Zones[0]["moisture_updated_at"]; !ok {
		t.Errorf("zone columns incomplete: %v", file.Data.Zones[0])
	}
	if file.Data.Settings["app.weather.api_key"] != "owm-key" ||
		file.Data.Settings["app.initialized"] != "true" || file.Data.Settings["app.schema_version"] != "" {
		t.Errorf("application settings not backed up as expected: %v", file.Data.Settings)
	}
	if info, err := os.Stat(want); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Errorf("backup permissions %v expose secrets", info.Mode().Perm())
	}

	r := expect(t, e.do("POST", "/api/backup/export?download=1", nil), 200)
	if cd := r.header.Get("Content-Disposition"); cd != `attachment; filename="export_2026-07-31T22-30-00-000Z.json"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	if r.object(t)["app"] != "smart-irrigation" {
		t.Errorf("download body %s", r.body)
	}
	if left, _ := filepath.Glob(filepath.Join(e.opts.ExportDir, ".export-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestBackupExportDirectoryError(t *testing.T) {
	e := newEnv(t)
	// A file where the directory should be.
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, nil, 0o600)
	o := e.opts
	o.ExportDir = filepath.Join(blocker, "exports")
	h := NewHandler(o)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/backup/export", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"success":false`) {
		t.Errorf("export into a file: %d %s", rec.Code, rec.Body)
	}
}

// exportData returns data of an export as the import expects it.
func (e *env) exportData() map[string]any {
	e.t.Helper()
	return expect(e.t, e.do("POST", "/api/backup/export?download=1", nil), 200).object(e.t)
}

func TestBackupMoistureSetting(t *testing.T) {
	e := newEnv(t)
	var changes int
	e.opts.OnMoistureChanged = func() { changes++ }
	e.h = NewHandler(e.opts)
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": false}}), 200)
	backup := e.exportData()
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": true}}), 200)
	expect(t, e.do("POST", "/api/backup/import", backup), 200)
	if e.cfg.Get().MoistureEnabled || changes != 3 {
		t.Fatalf("import did not restore or reload moisture setting: %v, changes %d", e.cfg.Get().MoistureEnabled, changes)
	}
	reloaded, _, err := appconfig.LoadDatabase(context.Background(), e.db, "")
	if err != nil || reloaded.Get().MoistureEnabled {
		t.Fatalf("setting not persisted: %+v, %v", reloaded, err)
	}
	data := backup["data"].(map[string]any)
	delete(data["settings"].(map[string]any), "app.moisture.enabled")
	expect(t, e.do("POST", "/api/backup/import", backup), 200)
	if !e.cfg.Get().MoistureEnabled {
		t.Fatal("old backup must default to enabled")
	}
}

func TestBackupImportRoundTrip(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	seq := expect(t, e.do("POST", "/api/sequences", map[string]any{
		"name": "S", "zones": []any{map[string]any{"zone_id": 2, "duration": 5}},
	}), 200).object(t)["id"]
	expect(t, e.do("POST", "/api/schedules", map[string]any{
		"name": "P", "sequence_id": seq, "days": []any{1}, "time": "06:00", "enabled": 1,
	}), 200)
	if err := e.db.WriteHistory(ctx, store.HistoryEntry{ZoneID: 2, ZoneName: "Zone 2", Start: true, Duration: 5}); err != nil {
		t.Fatal(err)
	}
	backup := e.exportData()

	// Change everything, then restore.
	expect(t, e.do("POST", "/api/settings/config", map[string]any{
		"weather": map[string]any{"provider": "openweathermap", "apiKey": "changed-key",
			"location":    map[string]any{"latitude": 10, "longitude": 20},
			"rain":        map[string]any{"thresholdMm": 7, "forecastDays": 2},
			"temperature": map[string]any{"minimumCelsius": 8}},
	}), 200)
	expect(t, e.do("PUT", "/api/zones/2", map[string]any{"name": "renamed"}), 200)
	expect(t, e.do("DELETE", fmt.Sprintf("/api/sequences/%v", seq), nil), 200)
	data := backup["data"].(map[string]any)
	zones := data["zones"].([]any)
	// Zone 12 is left out of the backup; zone 3 claims to be active.
	data["zones"] = zones[:11]
	zones[2].(map[string]any)["is_active"] = 1
	reloads := e.reloads.Load()

	o := expect(t, e.do("POST", "/api/backup/import", backup), 200).object(t)
	imp := o["imported"].(map[string]any)
	if o["success"] != true || o["mode"] != "replace" || imp["zones"] != 11.0 || imp["sequences"] != 1.0 || imp["schedules"] != 1.0 {
		t.Fatalf("import %v", o)
	}
	if e.reloads.Load() != reloads+1 {
		t.Error("scheduler not reloaded after import")
	}
	if got := e.cfg.Get().Weather; got.APIKey != "owm-key" || got.Location.Latitude != 48.2 ||
		got.Rain.ThresholdMm != 2 || got.Temperature.MinimumCelsius != 5 {
		t.Errorf("application settings not restored from backup: %+v", got)
	}
	if e.zoneField(2, "name") != "Zone 2" {
		t.Error("zone 2 not restored")
	}
	if e.zoneField(3, "is_active") != 0.0 {
		t.Error("is_active restored from the backup")
	}
	expect(t, e.do("GET", "/api/zones/12", nil), 404)
	if n := len(expect(t, e.do("GET", "/api/zones", nil), 200).array(t)); n != 11 {
		t.Errorf("%d zones, want 11", n)
	}
	seqs := expect(t, e.do("GET", "/api/sequences", nil), 200).array(t)
	if len(seqs) != 1 || seqs[0]["id"] != seq {
		t.Errorf("sequences %v", seqs)
	}
	sch := expect(t, e.do("GET", "/api/schedules", nil), 200).array(t)
	if len(sch) != 1 || sch[0]["sequence_id"] != seq || sch[0]["time"] != "06:00" {
		t.Errorf("schedules %v", sch)
	}
	// The history keeps its zone reference (the Node backend lost it).
	h := expect(t, e.do("GET", "/api/history?zone_id=2", nil), 200).array(t)
	if len(h) != 1 || h[0]["zone_id"] != 2.0 {
		t.Errorf("history of zone 2 %v", h)
	}
}

func TestBackupImportInvalid(t *testing.T) {
	e := newEnv(t)
	valid := func() map[string]any {
		return map[string]any{"data": map[string]any{"zones": []any{}, "sequences": []any{}, "schedules": []any{}}}
	}
	cases := map[string]func(m map[string]any){
		"no data":                func(m map[string]any) { delete(m, "data") },
		"zones missing":          func(m map[string]any) { delete(m["data"].(map[string]any), "zones") },
		"schedules not an array": func(m map[string]any) { m["data"].(map[string]any)["schedules"] = "x" },
		"entry not an object":    func(m map[string]any) { m["data"].(map[string]any)["zones"] = []any{1} },
		"settings not object":    func(m map[string]any) { m["data"].(map[string]any)["settings"] = "invalid" },
		"settings invalid": func(m map[string]any) {
			m["data"].(map[string]any)["settings"] = map[string]any{
				"app.initialized": "true", "app.weather.provider": "unknown",
			}
		},
		"id not a number": func(m map[string]any) {
			m["data"].(map[string]any)["zones"] = []any{map[string]any{"id": "a", "name": "x"}}
		},
		"duplicate id": func(m map[string]any) {
			m["data"].(map[string]any)["zones"] = []any{map[string]any{"id": 1, "name": "x"}, map[string]any{"id": 1, "name": "y"}}
		},
		"legacy mqtt": func(m map[string]any) {
			m["data"].(map[string]any)["zones"] = []any{map[string]any{"id": 1, "name": "x", "control_method": "mqtt"}}
		},
		"steps not an array": func(m map[string]any) {
			m["data"].(map[string]any)["sequences"] = []any{map[string]any{"id": 1, "name": "x", "zones": "1,2"}}
		},
		"schedule without its sequence": func(m map[string]any) {
			m["data"].(map[string]any)["schedules"] = []any{map[string]any{"id": 1, "sequence_id": 9, "days": []any{}, "time": "05:00"}}
		},
	}
	for name, mutate := range cases {
		body := valid()
		mutate(body)
		o := expect(t, e.do("POST", "/api/backup/import", body), 400).object(t)
		if o["success"] != false || !strings.HasPrefix(o["error"].(string), "Ungültiges JSON") {
			t.Errorf("%s: %v", name, o)
		}
	}
	// Nothing changed.
	if n := len(expect(t, e.do("GET", "/api/zones", nil), 200).array(t)); n != 12 {
		t.Errorf("%d zones after rejected imports", n)
	}
}

func TestBackupImportListsAllLegacyZonesWithoutChanges(t *testing.T) {
	e := newEnv(t)
	backup := map[string]any{"data": map[string]any{
		"zones": []any{
			map[string]any{"id": 101, "name": "Beet", "control_method": "mqtt"},
			map[string]any{"id": 102, "name": "Hecke", "control_method": "mqtt"},
		},
		"sequences": []any{}, "schedules": []any{},
	}}
	o := expect(t, e.do("POST", "/api/backup/import", backup), 400).object(t)
	msg, ok := o["error"].(string)
	if !ok || !strings.Contains(msg, "Beet") || !strings.Contains(msg, "101") || !strings.Contains(msg, "Hecke") || !strings.Contains(msg, "102") {
		t.Fatalf("missing zones in error: %v", o)
	}
	if zones := expect(t, e.do("GET", "/api/zones", nil), 200).array(t); len(zones) != 12 {
		t.Fatalf("import modified zones: %v", zones)
	}
}

func TestBackupImportWhileRunning(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	id := e.createLoxoneZone("VI_1")
	backup := e.exportData()
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/start", id), map[string]any{"duration": 3}), 200)
	o := expect(t, e.do("POST", "/api/backup/import", backup), 409).object(t)
	if o["success"] != false {
		t.Errorf("import while running: %v", o)
	}
	expect(t, e.do("POST", fmt.Sprintf("/api/zones/%d/stop", id), nil), 200)
	expect(t, e.do("POST", "/api/backup/import", backup), 200)
}

func TestDatabaseResetRoute(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("POST", "/api/database/reset", nil), 404)

	o := e.opts
	o.DatabaseReset = true
	e.h = NewHandler(o)
	expect(t, e.do("PUT", "/api/zones/1", map[string]any{"name": "x"}), 200)
	expect(t, e.do("PUT", "/api/seasonal-factors/7", map[string]any{"factor": 0.5}), 200)
	reloads := e.reloads.Load()
	r := expect(t, e.do("POST", "/api/database/reset", nil), 200).object(t)
	if r["success"] != true {
		t.Fatalf("reset %v", r)
	}
	if e.zoneField(1, "name") != "Zone 1" || e.reloads.Load() != reloads+1 {
		t.Error("database not reset")
	}
	// Seasonal factors stay, as in the Node backend.
	for _, f := range expect(t, e.do("GET", "/api/seasonal-factors", nil), 200).array(t) {
		if f["month"] == 7.0 && f["factor"] != 0.5 {
			t.Errorf("seasonal factor reset: %v", f)
		}
	}
	// The schema is complete again (columns of later migrations included).
	if _, ok := expect(t, e.do("GET", "/api/zones/1", nil), 200).object(t)["moisture_updated_at"]; !ok {
		t.Error("migrations not applied after reset")
	}
}

func TestZoneControlStats(t *testing.T) {
	act := actuatortest.New()
	e := newEnvWith(t, act)
	e.createLoxoneZone("VI_1")
	o := expect(t, e.do("GET", "/api/zones/control-stats", nil), 200).object(t)
	if o["success"] != true || o["mqtt_required"] != true || o["mqtt_connected"] != false {
		t.Fatalf("control-stats %v", o)
	}
	got := map[string][2]float64{}
	for _, s := range o["stats"].([]any) {
		m := s.(map[string]any)
		got[m["control_method"].(string)] = [2]float64{m["count"].(float64), m["enabled_count"].(float64)}
	}
	if got["tasmota"] != [2]float64{12, 12} || got["loxone"] != [2]float64{1, 1} {
		t.Errorf("stats %v", got)
	}
}

func TestZoneControlStatsLegacyMQTTDoesNotRequireBroker(t *testing.T) {
	e := newEnv(t)
	raw, err := sql.Open("sqlite", e.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE zones SET control_method = 'mqtt'`); err != nil {
		t.Fatal(err)
	}
	o := expect(t, e.do("GET", "/api/zones/control-stats", nil), 200).object(t)
	if o["mqtt_required"] != false {
		t.Fatalf("legacy MQTT must not require broker: %v", o)
	}
}

func TestSetupTestConnection(t *testing.T) {
	status := http.StatusOK
	var gotPath, gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser, _, _ = r.BasicAuth()
		w.WriteHeader(status)
	}))
	defer srv.Close()
	e := newEnv(t)
	e.cfg.Update(func(c *appconfig.Config) error {
		c.Loxone = appconfig.Loxone{Host: strings.TrimPrefix(srv.URL, "http://"), Username: "admin", Password: "pw"}
		return nil
	})
	o := expect(t, e.do("POST", "/api/setup/test-connection", nil), 200).object(t)
	if o["success"] != true || gotPath != "/dev/cfg/api" || gotUser != "admin" {
		t.Fatalf("test-connection %v, path %s, user %s", o, gotPath, gotUser)
	}
	// A host with scheme, as the Node backend accepts it.
	e.cfg.Update(func(c *appconfig.Config) error { c.Loxone.Host = srv.URL + "/"; return nil })
	expect(t, e.do("POST", "/api/setup/test-connection", nil), 200)

	for code, msg := range map[int]string{401: "Ungültige Zugangsdaten", 500: "Miniserver antwortete mit Status 500"} {
		status = code
		o = expect(t, e.do("POST", "/api/setup/test-connection", nil), 200).object(t)
		if o["success"] != false || !strings.HasPrefix(o["error"].(string), msg) {
			t.Errorf("status %d: %v", code, o)
		}
	}
	srv.Close()
	o = expect(t, e.do("POST", "/api/setup/test-connection", nil), 200).object(t)
	if o["success"] != false || !strings.Contains(o["error"].(string), "nicht erreichbar") {
		t.Errorf("unreachable: %v", o)
	}
	e.cfg.Update(func(c *appconfig.Config) error { c.Loxone.Password = ""; return nil })
	o = expect(t, e.do("POST", "/api/setup/test-connection", nil), 400).object(t)
	if o["success"] != false {
		t.Errorf("incomplete: %v", o)
	}
}

func TestMQTTTestRoute(t *testing.T) {
	e := newEnv(t)
	o := expect(t, e.do("POST", "/api/mqtt/test", map[string]any{"sensor": "ct", "value": 42}), 503).object(t)
	if o["success"] != false || o["error"] != "MQTT nicht verbunden" {
		t.Errorf("not connected: %v", o)
	}
	e.mqtt.connected = true
	for _, body := range []map[string]any{{}, {"sensor": ""}, {"sensor": "ct"}} {
		o := expect(t, e.do("POST", "/api/mqtt/test", body), 400).object(t)
		if _, ok := o["success"]; ok || o["error"] == nil {
			t.Errorf("%v: %v", body, o)
		}
	}
	o = expect(t, e.do("POST", "/api/mqtt/test", map[string]any{"sensor": "ct", "value": 42}), 200).object(t)
	if o["success"] != true || o["topic"] != "irrigation/sensors/ct/moisture" || o["value"] != 42.0 {
		t.Errorf("test: %v", o)
	}
	if m := e.mqtt.messages(); len(m) != 1 || m[0] != (published{"irrigation/sensors/ct/moisture", "42", false}) {
		t.Errorf("published %v", m)
	}
}

func TestMQTTClearRetained(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("POST", "/api/mqtt/clear-retained", nil), 503)
	e.mqtt.connected = true
	o := expect(t, e.do("POST", "/api/mqtt/clear-retained", nil), 200).object(t)
	// 7 system topics, status and detail of 12 zones.
	if o["success"] != true || o["cleared"] != 31.0 {
		t.Fatalf("clear-retained %v", o)
	}
	m := e.mqtt.messages()
	if len(m) != 31 || m[0] != (published{"irrigation/status/system", "", true}) ||
		m[30] != (published{"irrigation/detail/zone/12", "", true}) {
		t.Errorf("published %v", m)
	}
}

func TestTasmotaTestRoute(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("POST", "/api/tasmota/test", map[string]any{"topic": "probe"}), 503)
	e.mqtt.connected = true
	// The simulated device answers on relay 3 only.
	e.mqtt.onPublish = func(p published) {
		if p.topic == "cmnd/probe/POWER3" {
			for _, r := range actuator.ParseStat("stat/probe/POWER3", []byte("ON")) {
				e.opts.TasmotaFeedback.Report(r)
			}
		}
	}
	o := expect(t, e.do("POST", "/api/tasmota/test", map[string]any{"topic": "probe", "relay": "3"}), 200).object(t)
	if o["success"] != true || o["topic"] != "probe" || o["current_state"] != "ON" {
		t.Errorf("probe: %v", o)
	}
	if m := e.mqtt.messages(); len(m) != 1 || m[0] != (published{"cmnd/probe/POWER3", "", false}) {
		t.Errorf("published %v", m)
	}
	o = expect(t, e.do("POST", "/api/tasmota/test", map[string]any{"topic": "probe"}), 400).object(t)
	if o["success"] != false || o["error"] != "Timeout - Keine Antwort" {
		t.Errorf("silent relay: %v", o)
	}
	expect(t, e.do("POST", "/api/tasmota/test", map[string]any{}), 400)
	expect(t, e.do("POST", "/api/tasmota/test", map[string]any{"topic": "probe", "relay": -1}), 400)
}

func TestTasmotaQueryAll(t *testing.T) {
	e := newEnv(t)
	expect(t, e.do("POST", "/api/tasmota/query-all", nil), 503)
	e.mqtt.connected = true
	e.mqtt.queried = make(chan []actuator.Zone, 1)
	o := expect(t, e.do("POST", "/api/tasmota/query-all", nil), 200).object(t)
	if o["success"] != true {
		t.Fatalf("query-all %v", o)
	}
	select {
	case zs := <-e.mqtt.queried:
		if len(zs) != 12 || zs[0].TasmotaTopic != "Power1" {
			t.Errorf("queried %v", zs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no query")
	}
}

func TestNoLegacyPagesAndHeaders(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{
		"/", "/index.html", "/setup.html", "/rain-forecast.html",
		"/wall-panel", "/wall-panel/", "/wall-panel/index.html",
		"/static/favicon.ico", "/docs/swagger-ui.html", "/docs/openapi.yaml",
	} {
		for _, method := range []string{"GET", "HEAD"} {
			t.Run(method+" "+path, func(t *testing.T) {
				expect(t, e.do(method, path, nil), http.StatusNotFound)
			})
		}
	}
	expect(t, e.do("GET", "/missing.html", nil), 404)
	expect(t, e.do("POST", "/", nil), 404)
	expect(t, e.do("POST", "/api/does-not-exist", nil), 404)
	expect(t, e.do("DELETE", "/api/health", nil), 404)

	r := expect(t, e.do("GET", "/api/health", nil), 200)
	for k, v := range map[string]string{"Access-Control-Allow-Origin": "*", "X-Content-Type-Options": "nosniff", "X-Frame-Options": "SAMEORIGIN"} {
		if r.header.Get(k) != v {
			t.Errorf("%s: %q", k, r.header.Get(k))
		}
	}
	req := httptest.NewRequest("OPTIONS", "/api/zones/1", nil)
	req.Header.Set("Origin", "http://viewer")
	req.Header.Set("Access-Control-Request-Method", "PUT")
	req.Header.Set("Access-Control-Request-Headers", "content-type")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Headers") != "content-type" ||
		!strings.Contains(rec.Header().Get("Access-Control-Allow-Methods"), "PUT") {
		t.Errorf("preflight: %d %v", rec.Code, rec.Header())
	}
}

func TestPulseTimeSetting(t *testing.T) {
	e := newEnv(t)
	value := func() any {
		t.Helper()
		return expect(t, e.do("GET", "/api/settings/config", nil), 200).object(t)["tasmota"].(map[string]any)["pulseTimeMinutes"]
	}
	post := func(v any, status int) {
		t.Helper()
		expect(t, e.do("POST", "/api/settings/config", map[string]any{"tasmota": v}), status)
	}
	if v := value(); v != 15.0 {
		t.Fatalf("default %v, want 15", v)
	}
	initialized := e.cfg.Get().Initialized
	post(map[string]any{"pulseTimeMinutes": 20}, 200)
	if v := value(); v != 20.0 || e.cfg.Get().Initialized != initialized {
		t.Fatalf("saved %v, initialized %v", v, e.cfg.Get().Initialized)
	}
	for _, v := range []any{nil, 15, map[string]any{}, map[string]any{"pulseTimeMinutes": "15"}, map[string]any{"pulseTimeMinutes": 0},
		map[string]any{"pulseTimeMinutes": 1.5}, map[string]any{"pulseTimeMinutes": 1081}} {
		post(v, 400)
	}
	// Other settings leave the value alone.
	expect(t, e.do("POST", "/api/settings/config", map[string]any{"moisture": map[string]any{"enabled": true}}), 200)
	if v := value(); v != 20.0 {
		t.Fatalf("value %v after other changes, want 20", v)
	}
}
