// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Backup is the content of a JSON export (POST /api/backup/export):
// zones, sequences and schedules with every column, as the Node backend
// exports them. Sequence steps and schedule days are decoded arrays.
type Backup struct {
	Zones     []Row             `json:"zones"`
	Sequences []Row             `json:"sequences"`
	Schedules []Row             `json:"schedules"`
	Settings  map[string]string `json:"settings,omitempty"`
}

// Export reads zones (by id), sequences (newest first) and schedules (by
// time) in one read transaction.
func (s *Store) Export(ctx context.Context) (Backup, error) {
	var b Backup
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		if b.Zones, err = queryRows(ctx, tx, `SELECT `+s.selectList("zones", "")+` FROM zones ORDER BY id`); err != nil {
			return err
		}
		if b.Sequences, err = queryRows(ctx, tx, `SELECT `+s.selectList("sequences", "")+` FROM sequences ORDER BY created_at DESC`); err != nil {
			return err
		}
		b.Schedules, err = queryRows(ctx, tx, `SELECT `+s.selectList("schedules", "")+` FROM schedules ORDER BY time`)
		if err != nil {
			return err
		}
		b.Settings, err = readAppConfig(ctx, tx)
		delete(b.Settings, "app.schema_version")
		return err
	})
	if err != nil {
		return Backup{}, err
	}
	for i := range b.Sequences {
		b.Sequences[i].Set("zones", decodeArray(b.Sequences[i], "zones"))
	}
	for i := range b.Schedules {
		b.Schedules[i].Set("days", decodeArray(b.Schedules[i], "days"))
	}
	return b, nil
}

// decodeArray decodes a JSON array stored as text; anything else is an
// empty array, as in the Node backend.
func decodeArray(r Row, col string) []any {
	v, _ := r.Get(col)
	var text string
	switch x := v.(type) {
	case string:
		text = x
	case []byte:
		text = string(x)
	}
	var a []any
	if json.Unmarshal([]byte(text), &a) != nil || a == nil {
		return []any{}
	}
	return a
}

// importZoneColumns are the zone columns an import writes: those of the
// Node backend plus moisture_updated_at (BE-05). is_active is always 0:
// valve states are not restored from a backup.
var importZoneColumns = []string{
	"name", "position", "valve",
	"loxone_output", "loxone_input",
	"tasmota_topic", "tasmota_relay",
	"mqtt_control_topic", "mqtt_payload_format", "mqtt_retain",
	"control_method",
	"enabled", "priority", "default_duration",
	"moisture", "moisture_threshold", "moisture_optimal", "auto_water_enabled",
	"last_watered", "moisture_updated_at",
}

// ImportResult counts the entries of the imported lists.
type ImportResult struct {
	Zones, Sequences, Schedules int
}

// Import replaces zones, sequences and schedules with the given lists
// (decoded JSON objects of an export) in one transaction, keeping the ids.
// Zones that stay are updated in place, so their history keeps its zone
// reference; zones missing from the backup are deleted (their history
// entries keep the name, zone_id becomes NULL). Entries without id are
// skipped like in the Node backend. Invalid entries fail with a
// ValidationError before anything changes.
func (s *Store) Import(ctx context.Context, zones, sequences, schedules []map[string]any, settings map[string]string) (ImportResult, error) {
	res := ImportResult{Zones: len(zones), Sequences: len(sequences), Schedules: len(schedules)}
	var legacy []string
	for i, z := range zones {
		if method, ok := z["control_method"].(string); ok && method == MethodLegacyMQTT {
			legacy = append(legacy, fmt.Sprintf("%v (ID %v, zones[%d])", z["name"], z["id"], i))
		}
	}
	if len(legacy) > 0 {
		return res, invalid("Steuerungsart mqtt wird nicht mehr unterstützt: %s", strings.Join(legacy, ", "))
	}
	zoneIDs, err := importIDs("zones", zones)
	if err != nil {
		return res, err
	}
	seqIDs, err := importIDs("sequences", sequences)
	if err != nil {
		return res, err
	}
	if _, err := importIDs("schedules", schedules); err != nil {
		return res, err
	}
	for i, sq := range sequences {
		if v, ok := sq["zones"]; ok && v != nil {
			if _, ok := v.([]any); !ok {
				return res, invalid("sequences[%d].zones muss ein Array sein", i)
			}
		}
	}
	for i, sc := range schedules {
		if sc["id"] == nil || sc["sequence_id"] == nil {
			continue
		}
		id, ok := wholeNumber(sc["sequence_id"])
		if !ok || !slices.Contains(seqIDs, id) {
			return res, invalid("schedules[%d].sequence_id verweist auf keine Sequenz des Imports", i)
		}
	}

	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if settings != nil {
			if err := (&Tx{tx: tx}).SetAppConfig(ctx, settings); err != nil {
				return fmt.Errorf("application settings: %w", err)
			}
		}
		for _, q := range []string{`DELETE FROM schedules`, `DELETE FROM sequences`} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		// Zones not in the backup go first; the rest is updated in place.
		keep := make([]string, len(zoneIDs))
		for i, id := range zoneIDs {
			keep[i] = fmt.Sprint(id)
		}
		del := `DELETE FROM zones`
		if len(keep) > 0 {
			del += ` WHERE id NOT IN (` + strings.Join(keep, ",") + `)`
		}
		if _, err := tx.ExecContext(ctx, del); err != nil {
			return err
		}
		set := make([]string, len(importZoneColumns))
		for i, c := range importZoneColumns {
			set[i] = c + " = excluded." + c
		}
		zq := `INSERT INTO zones (id, ` + strings.Join(importZoneColumns, ", ") + `, is_active)
			VALUES (?` + strings.Repeat(", ?", len(importZoneColumns)) + `, 0)
			ON CONFLICT(id) DO UPDATE SET ` + strings.Join(set, ", ") + `, is_active = 0`
		for _, z := range zones {
			if z["id"] == nil {
				continue
			}
			args := []any{sqlArg(z["id"])}
			for _, c := range importZoneColumns {
				args = append(args, importArg(z[c]))
			}
			if _, err := tx.ExecContext(ctx, zq, args...); err != nil {
				return fmt.Errorf("zone %v: %w", z["id"], err)
			}
		}
		for _, sq := range sequences {
			if sq["id"] == nil {
				continue
			}
			steps, _ := sq["zones"].([]any)
			if steps == nil {
				steps = []any{}
			}
			stepsJSON, _ := json.Marshal(steps)
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO sequences (id, name, zones, created_at) VALUES (?, ?, ?, COALESCE(?, CURRENT_TIMESTAMP))`,
				sqlArg(sq["id"]), importArg(orValue(sq["name"], "")), string(stepsJSON), importArg(sq["created_at"])); err != nil {
				return fmt.Errorf("sequence %v: %w", sq["id"], err)
			}
		}
		for _, sc := range schedules {
			if sc["id"] == nil {
				continue
			}
			days := sc["days"]
			if a, ok := days.([]any); ok {
				b, _ := json.Marshal(a)
				days = string(b)
			} else if days == nil {
				days = "[]"
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO schedules (id, name, sequence_id, days, time, enabled, created_at)
				 VALUES (?, ?, ?, ?, ?, ?, COALESCE(?, CURRENT_TIMESTAMP))`,
				sqlArg(sc["id"]), importArg(orValue(sc["name"], "")), importArg(sc["sequence_id"]), importArg(days),
				importArg(orValue(sc["time"], "00:00")), importArg(orValue(sc["enabled"], 1.0)), importArg(sc["created_at"])); err != nil {
				return fmt.Errorf("schedule %v: %w", sc["id"], err)
			}
		}
		return nil
	})
	return res, err
}

// importIDs checks that every id is a positive whole number and unique and
// returns them; entries without id are skipped.
func importIDs(list string, entries []map[string]any) ([]int64, error) {
	var ids []int64
	for i, e := range entries {
		if e["id"] == nil {
			continue
		}
		id, ok := wholeNumber(e["id"])
		if !ok || id < 1 {
			return nil, invalid("%s[%d].id muss eine positive ganze Zahl sein", list, i)
		}
		if slices.Contains(ids, id) {
			return nil, invalid("%s[%d].id %d ist doppelt", list, i, id)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// wholeNumber accepts a JSON number without fraction.
func wholeNumber(v any) (int64, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		return 0, false
	}
	return int64(f), true
}

// importArg is sqlArg for imported values; objects and arrays are stored
// as JSON text.
func importArg(v any) any {
	switch v.(type) {
	case map[string]any, []any:
		b, _ := json.Marshal(v)
		return string(b)
	}
	return sqlArg(v)
}

// orValue is JavaScript v ?? def.
func orValue(v, def any) any {
	if v == nil {
		return def
	}
	return v
}

// ControlStat is the number of zones of one control method.
type ControlStat struct {
	ControlMethod *string `json:"control_method"`
	Count         int64   `json:"count"`
	EnabledCount  int64   `json:"enabled_count"`
}

// ZoneControlStats counts zones and enabled zones per control method.
func (s *Store) ZoneControlStats(ctx context.Context) ([]ControlStat, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT control_method, COUNT(*),
		COALESCE(SUM(CASE WHEN enabled = 1 THEN 1 ELSE 0 END), 0)
		FROM zones GROUP BY control_method ORDER BY control_method`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ControlStat{}
	for rows.Next() {
		var st ControlStat
		var m sql.NullString
		if err := rows.Scan(&m, &st.Count, &st.EnabledCount); err != nil {
			return nil, err
		}
		if m.Valid {
			st.ControlMethod = &m.String
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// ZoneIDs returns the ids of all zones.
func (s *Store) ZoneIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM zones ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// resetObjects are dropped by Reset, as in the Node backend
// (src/database/init.js resetDatabase); seasonal_factors stays.
var resetObjects = []string{
	"DROP TABLE IF EXISTS irrigation_runs",
	"DROP TABLE IF EXISTS automation_pause",
	"DROP VIEW IF EXISTS v_zone_overview",
	"DROP VIEW IF EXISTS v_history_summary",
	"DROP TABLE IF EXISTS schedules",
	"DROP TABLE IF EXISTS history",
	"DROP TABLE IF EXISTS sequences",
	"DROP TABLE IF EXISTS zones",
	"DROP TABLE IF EXISTS users",
	"DROP TABLE IF EXISTS settings",
	"DROP TABLE IF EXISTS weather_log",
	"DROP TABLE IF EXISTS winter_mode",
}

// Reset drops the tables of the Node backend's reset and creates them anew
// with their default rows (twelve zones, settings, winter mode). The
// seasonal factors stay, as in the Node backend.
func (s *Store) Reset(ctx context.Context) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, q := range resetObjects {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `PRAGMA user_version = 0`)
		return err
	})
	if err != nil {
		return fmt.Errorf("reset: %w", err)
	}
	if err := s.migrate(ctx); err != nil {
		return err
	}
	if err := s.ensureDefaults(ctx); err != nil {
		return err
	}
	return s.loadSelectLists(ctx)
}
