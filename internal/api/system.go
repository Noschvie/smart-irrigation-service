// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
)

// msgBusy rejects import and reset while valves may be open.
const msgBusy = "Während einer laufenden Bewässerung nicht möglich; zuerst alle Zonen stoppen"

// busy reports whether a run is active or a valve is not known to be off.
func (s *server) busy() bool {
	if s.Control == nil {
		return false
	}
	if len(s.Control.OpenZones()) > 0 {
		return true
	}
	for _, r := range s.Control.Runs() {
		if r.State == control.RunRunning || r.State == control.RunAccepted {
			return true
		}
	}
	return false
}

// backupExport writes zones, sequences, schedules and application settings as a JSON file into
// the export directory and reports its path; with ?download=1 the export
// itself is the answer (Node backend: routes/backup.js).
func (s *server) backupExport(w http.ResponseWriter, r *http.Request) {
	b, err := s.Store.Export(r.Context())
	if err != nil {
		s.internalError(w, r, err, true)
		return
	}
	delete(b.Settings, "app.schema_version")
	exportedAt := s.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	data := map[string]any{
		"exported_at": exportedAt,
		"app":         "smart-irrigation",
		"data":        b,
	}
	fileName := "export_" + strings.NewReplacer(":", "-", ".", "-").Replace(exportedAt) + ".json"
	path := filepath.Join(s.ExportDir, fileName)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		s.internalError(w, r, err, true)
		return
	}
	if err := writeExport(s.ExportDir, path, bytes.TrimSuffix(buf.Bytes(), []byte("\n"))); err != nil {
		s.internalError(w, r, err, true)
		return
	}
	s.Logger.Info("export written", "path", path, "zones", len(b.Zones), "sequences", len(b.Sequences),
		"schedules", len(b.Schedules))
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
		writeJSON(w, http.StatusOK, data)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "saved_to": path})
}

// writeExport writes the file via a temporary file, so that a partial
// export never carries the final name.
func writeExport(dir, path string, data []byte) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("export directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".export-*.json")
	if err != nil {
		return fmt.Errorf("export file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("export file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("export file: %w", err)
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return fmt.Errorf("export file: %w", err)
	}
	return os.Rename(tmp.Name(), path)
}

// backupImport replaces zones, sequences and schedules with those of an
// export. The lists data.zones, data.sequences and data.schedules must be
// arrays; a missing list would otherwise delete everything of its kind.
func (s *server) backupImport(w http.ResponseWriter, r *http.Request) {
	body, status, err := readBody(r)
	if err != nil {
		failure(w, status, err.Error())
		return
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		failure(w, http.StatusBadRequest, "Ungültiges JSON: data fehlt")
		return
	}
	lists := map[string][]map[string]any{}
	for _, name := range []string{"zones", "sequences", "schedules"} {
		arr, ok := data[name].([]any)
		if !ok {
			failure(w, http.StatusBadRequest, fmt.Sprintf("Ungültiges JSON: data.%s muss ein Array sein", name))
			return
		}
		entries := make([]map[string]any, len(arr))
		for i, e := range arr {
			m, ok := e.(map[string]any)
			if !ok {
				failure(w, http.StatusBadRequest, fmt.Sprintf("Ungültiges JSON: data.%s[%d] muss ein Objekt sein", name, i))
				return
			}
			entries[i] = m
		}
		lists[name] = entries
	}
	var appSettings map[string]string
	if raw, present := data["settings"]; present {
		values, ok := raw.(map[string]any)
		if !ok {
			failure(w, http.StatusBadRequest, "Ungültiges JSON: data.settings muss ein Objekt sein")
			return
		}
		appSettings = make(map[string]string, len(values))
		for key, value := range values {
			text, ok := value.(string)
			if !ok {
				failure(w, http.StatusBadRequest, fmt.Sprintf("Ungültiges JSON: data.settings.%s muss eine Zeichenkette sein", key))
				return
			}
			appSettings[key] = text
		}
		if _, err := appconfig.FromSettings(appSettings); err != nil {
			failure(w, http.StatusBadRequest, "Ungültiges JSON: Anwendungseinstellungen: "+err.Error())
			return
		}
	}
	if s.busy() {
		failure(w, http.StatusConflict, msgBusy)
		return
	}
	res, err := s.Store.Import(r.Context(), lists["zones"], lists["sequences"], lists["schedules"], appSettings)
	var ve *store.ValidationError
	switch {
	case errors.As(err, &ve):
		failure(w, http.StatusBadRequest, "Ungültiges JSON: "+ve.Msg)
		return
	case err != nil:
		s.Logger.Error("import failed", "error", err)
		failure(w, http.StatusInternalServerError, "Datenbank-Transaktion fehlgeschlagen: "+err.Error())
		return
	}
	if appSettings != nil {
		if err := s.Config.ReplaceFromSettings(appSettings); err != nil {
			s.internalError(w, r, err, false)
			return
		}
		if s.OnMoistureChanged != nil {
			s.OnMoistureChanged()
		}
	}
	if s.OnSchedulesChanged != nil {
		s.OnSchedulesChanged()
	}
	s.Logger.Info("import done", "zones", res.Zones, "sequences", res.Sequences, "schedules", res.Schedules)
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"mode":    "replace",
		"imported": map[string]any{
			"zones":     res.Zones,
			"sequences": res.Sequences,
			"schedules": res.Schedules,
		},
	})
}

// databaseReset drops and recreates the tables; registered only with
// IRRIGATION_DATABASE_RESET=true.
func (s *server) databaseReset(w http.ResponseWriter, r *http.Request) {
	if s.busy() {
		failure(w, http.StatusConflict, msgBusy)
		return
	}
	if err := s.Store.Reset(r.Context()); err != nil {
		s.internalError(w, r, err, false)
		return
	}
	if s.OnSchedulesChanged != nil {
		s.OnSchedulesChanged()
	}
	s.Logger.Warn("database reset")
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Datenbank zurückgesetzt und neu initialisiert"})
}

// zoneControlStats counts the zones per control method.
func (s *server) zoneControlStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.Store.ZoneControlStats(r.Context())
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	required := false
	for _, st := range stats {
		if st.ControlMethod != nil && *st.ControlMethod == store.MethodTasmota && st.Count > 0 {
			required = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"stats":          stats,
		"mqtt_required":  required,
		"mqtt_connected": s.MQTT.Connected(),
	})
}

// setupTestConnection checks the Loxone access supplied through environment
// variables at backend startup.
func (s *server) setupTestConnection(w http.ResponseWriter, r *http.Request) {
	lox := s.Loxone
	if lox == nil {
		lox = &actuator.Loxone{Config: func() appconfig.Loxone { return s.Config.Get().Loxone }}
	}
	err := lox.Check(r.Context())
	switch {
	case errors.Is(err, actuator.ErrNotConfigured):
		failure(w, http.StatusBadRequest, "Loxone Zugangsdaten sind nicht vollständig konfiguriert.")
	case err != nil:
		s.Logger.Warn("Loxone connection test failed", "error", err)
		failure(w, http.StatusOK, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"success": true})
	}
}
