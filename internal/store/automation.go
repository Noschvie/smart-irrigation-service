// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Queries of plan step 5: zone settings, moisture, sequences and schedules.

// ZoneSettings are the settings of PUT /api/zones/{id}. Nil fields are not
// changed.
type ZoneSettings struct {
	Name              *string
	MoistureThreshold *int64
	MoistureOptimal   *int64
	AutoWaterEnabled  *bool
	DefaultDuration   *int64
}

// UpdateZoneSettings validates and stores the settings of a zone. The
// thresholds are checked together with the stored values: 0 <= threshold
// <= optimal <= 100 (BE-05: 0 is a valid value, never replaced by a
// default). ErrNotFound if the zone does not exist.
func (s *Store) UpdateZoneSettings(ctx context.Context, id int64, z ZoneSettings) error {
	if z == (ZoneSettings{}) {
		return invalid("Keine Felder zum Aktualisieren")
	}
	if z.Name != nil && strings.TrimSpace(*z.Name) == "" {
		return invalid("name darf nicht leer sein")
	}
	if z.DefaultDuration != nil && *z.DefaultDuration <= 0 {
		return invalid("default_duration muss größer als 0 sein")
	}
	for _, v := range []*int64{z.MoistureThreshold, z.MoistureOptimal} {
		if v != nil && (*v < 0 || *v > 100) {
			return invalid("moisture_threshold und moisture_optimal müssen zwischen 0 und 100 liegen")
		}
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var threshold, optimal sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT moisture_threshold, moisture_optimal FROM zones WHERE id = ?`, id).
			Scan(&threshold, &optimal)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		thKnown := z.MoistureThreshold != nil || threshold.Valid
		opKnown := z.MoistureOptimal != nil || optimal.Valid
		th, op := deref(z.MoistureThreshold, threshold.Int64), deref(z.MoistureOptimal, optimal.Int64)
		if (z.MoistureThreshold != nil || z.MoistureOptimal != nil) && thKnown && opKnown && th > op {
			return invalid("moisture_threshold darf nicht größer als moisture_optimal sein")
		}
		var sets []string
		var args []any
		add := func(col string, v any) {
			sets = append(sets, col+" = ?")
			args = append(args, v)
		}
		if z.Name != nil {
			add("name", *z.Name)
		}
		if z.MoistureThreshold != nil {
			add("moisture_threshold", *z.MoistureThreshold)
		}
		if z.MoistureOptimal != nil {
			add("moisture_optimal", *z.MoistureOptimal)
		}
		if z.AutoWaterEnabled != nil {
			add("auto_water_enabled", boolInt(*z.AutoWaterEnabled))
		}
		if z.DefaultDuration != nil {
			add("default_duration", *z.DefaultDuration)
		}
		args = append(args, id)
		_, err = tx.ExecContext(ctx, `UPDATE zones SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
		return err
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SetZoneMoisture stores a moisture measurement of a zone and when it was
// received (BE-05). It returns the name of the zone; found is false if the
// zone does not exist.
func (s *Store) SetZoneMoisture(ctx context.Context, id int64, moisture int64, at time.Time) (name string, found bool, err error) {
	if moisture < 0 || moisture > 100 {
		return "", false, invalid("Feuchtigkeit muss zwischen 0 und 100 liegen")
	}
	var n sql.NullString
	err = s.db.QueryRowContext(ctx, `UPDATE zones SET moisture = ?, moisture_updated_at = ? WHERE id = ? RETURNING name`,
		moisture, at.UTC().Format(time.RFC3339), id).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return n.String, err == nil, err
}

// AutomationZone is what the automations need of a zone.
type AutomationZone struct {
	ID                int64
	Name              string
	Moisture          *int64     // nil if NULL
	MoistureUpdatedAt *time.Time // nil if no measurement was received
	MoistureThreshold *int64     // nil if NULL
	MoistureOptimal   *int64     // nil if NULL
	AutoWaterEnabled  bool
	DefaultDuration   *int64 // nil if NULL
}

// EnabledZones returns the enabled zones ordered by priority, highest
// first, as the daily check of the Node backend reads them.
func (s *Store) EnabledZones(ctx context.Context) ([]AutomationZone, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, moisture, moisture_updated_at, moisture_threshold,
		moisture_optimal, auto_water_enabled, default_duration
		FROM zones WHERE enabled = 1 ORDER BY priority DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AutomationZone
	for rows.Next() {
		var (
			z                         AutomationZone
			name, updated             sql.NullString
			moist, th, op, auto, dflt sql.NullInt64
		)
		if err := rows.Scan(&z.ID, &name, &moist, &updated, &th, &op, &auto, &dflt); err != nil {
			return nil, err
		}
		z.Name = name.String
		z.Moisture, z.MoistureThreshold, z.MoistureOptimal, z.DefaultDuration =
			nullInt(moist), nullInt(th), nullInt(op), nullInt(dflt)
		z.AutoWaterEnabled = auto.Valid && auto.Int64 != 0
		if updated.Valid {
			if t, err := time.Parse(time.RFC3339, updated.String); err == nil {
				z.MoistureUpdatedAt = &t
			}
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

func nullInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	return &n.Int64
}

// ZoneExists reports whether a zone exists.
func (s *Store) ZoneExists(ctx context.Context, id int64) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM zones WHERE id = ?`, id).Scan(&n)
	return n > 0, err
}

// SequenceStep is one step of a sequence: a zone for a number of minutes.
type SequenceStep struct {
	ZoneID   int64 `json:"zone_id"`
	Duration int64 `json:"duration"`
}

// Sequence is a stored sequence.
type Sequence struct {
	ID    int64
	Name  string
	Steps []SequenceStep
}

// validateSequence checks name and steps; every zone must exist.
func validateSequence(ctx context.Context, tx *sql.Tx, name string, steps []SequenceStep) error {
	if strings.TrimSpace(name) == "" || len(steps) == 0 {
		return invalid("Name und Zonen erforderlich")
	}
	for _, st := range steps {
		if st.ZoneID <= 0 || st.Duration < 1 {
			return invalid("Ungültige Zonen-Daten")
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM zones WHERE id = ?`, st.ZoneID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return invalid("Zone %d nicht gefunden", st.ZoneID)
		}
	}
	return nil
}

// CreateSequence validates and stores a sequence; the steps are stored as
// JSON array in their order.
func (s *Store) CreateSequence(ctx context.Context, name string, steps []SequenceStep) (int64, error) {
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := validateSequence(ctx, tx, name, steps); err != nil {
			return err
		}
		js, err := json.Marshal(steps)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO sequences (name, zones) VALUES (?, ?)`, name, string(js))
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateSequence replaces name and steps of a sequence; ErrNotFound if it
// does not exist.
func (s *Store) UpdateSequence(ctx context.Context, id int64, name string, steps []SequenceStep) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := validateSequence(ctx, tx, name, steps); err != nil {
			return err
		}
		js, err := json.Marshal(steps)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE sequences SET name = ?, zones = ? WHERE id = ?`, name, string(js), id)
		if err != nil {
			return err
		}
		return affected(res)
	})
}

// DeleteSequence deletes a sequence; its schedules go with it (foreign key
// ON DELETE CASCADE, as in the Node backend). ErrNotFound if it does not
// exist.
func (s *Store) DeleteSequence(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sequences WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

func affected(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Sequence returns a sequence with its steps. Steps that are not objects
// with numeric zone_id and duration (hand-edited databases) are kept with
// zero values; running them fails or skips them.
func (s *Store) Sequence(ctx context.Context, id int64) (Sequence, bool, error) {
	var (
		seq   Sequence
		name  sql.NullString
		zones sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, name, zones FROM sequences WHERE id = ?`, id).Scan(&seq.ID, &name, &zones)
	if errors.Is(err, sql.ErrNoRows) {
		return Sequence{}, false, nil
	}
	if err != nil {
		return Sequence{}, false, err
	}
	seq.Name = name.String
	var raw []map[string]any
	if err := json.Unmarshal([]byte(zones.String), &raw); err != nil {
		return Sequence{}, false, invalid("Sequenz %d: zones ist kein JSON-Array: %v", id, err)
	}
	for _, m := range raw {
		st := SequenceStep{}
		if v, ok := m["zone_id"].(float64); ok {
			st.ZoneID = int64(v)
		}
		if v, ok := m["duration"].(float64); ok {
			st.Duration = int64(v)
		}
		seq.Steps = append(seq.Steps, st)
	}
	return seq, true, nil
}

// ScheduleFields are the fields of a schedule. Nil fields are not set
// (create: column default) or not changed (update).
type ScheduleFields struct {
	Name       *string // nil stores NULL
	NameSet    bool    // name was sent (update; null clears it)
	SequenceID *int64
	Days       *string // JSON array of weekdays 0..6 (0 = Sunday)
	Time       *string // HH:MM
	Enabled    *bool
}

// ValidateDays checks a days value: a JSON array of distinct weekdays 0..6
// (0 = Sunday, cron numbering) with at least one entry.
func ValidateDays(days string) error {
	var d []int
	if err := json.Unmarshal([]byte(days), &d); err != nil || len(d) == 0 {
		return invalid("days muss ein JSON-Array mit Wochentagen 0 bis 6 sein, z. B. \"[1,3,5]\"")
	}
	seen := map[int]bool{}
	for _, v := range d {
		if v < 0 || v > 6 || seen[v] {
			return invalid("days muss ein JSON-Array mit Wochentagen 0 bis 6 sein, z. B. \"[1,3,5]\"")
		}
		seen[v] = true
	}
	return nil
}

// ValidateTime checks a time of day HH:MM (00:00 to 23:59).
func ValidateTime(t string) error {
	if _, err := time.Parse("15:04", t); err != nil || len(t) != 5 {
		return invalid("time muss eine Uhrzeit HH:MM sein")
	}
	return nil
}

func (s *Store) validateSchedule(ctx context.Context, tx *sql.Tx, f ScheduleFields) error {
	if f.Days != nil {
		if err := ValidateDays(*f.Days); err != nil {
			return err
		}
	}
	if f.Time != nil {
		if err := ValidateTime(*f.Time); err != nil {
			return err
		}
	}
	if f.SequenceID != nil {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sequences WHERE id = ?`, *f.SequenceID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return invalid("Sequenz %d nicht gefunden", *f.SequenceID)
		}
	}
	return nil
}

func scheduleName(f ScheduleFields) any {
	if f.Name == nil {
		return nil
	}
	return *f.Name
}

// CreateSchedule validates and stores a schedule. Sequence, days and time
// are required; enabled defaults to 1.
func (s *Store) CreateSchedule(ctx context.Context, f ScheduleFields) (int64, error) {
	if f.SequenceID == nil || f.Days == nil || f.Time == nil {
		return 0, invalid("Fehlende Daten")
	}
	enabled := true
	if f.Enabled != nil {
		enabled = *f.Enabled
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.validateSchedule(ctx, tx, f); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO schedules (name, sequence_id, days, time, enabled) VALUES (?, ?, ?, ?, ?)`,
			scheduleName(f), *f.SequenceID, *f.Days, *f.Time, boolInt(enabled))
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateSchedule changes the given fields of a schedule; ErrNotFound if it
// does not exist.
func (s *Store) UpdateSchedule(ctx context.Context, id int64, f ScheduleFields) error {
	if !f.NameSet && f.SequenceID == nil && f.Days == nil && f.Time == nil && f.Enabled == nil {
		return invalid("Keine Daten zum Aktualisieren")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedules WHERE id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if err := s.validateSchedule(ctx, tx, f); err != nil {
			return err
		}
		var sets []string
		var args []any
		add := func(col string, v any) {
			sets = append(sets, col+" = ?")
			args = append(args, v)
		}
		if f.NameSet {
			add("name", scheduleName(f))
		}
		if f.SequenceID != nil {
			add("sequence_id", *f.SequenceID)
		}
		if f.Days != nil {
			add("days", *f.Days)
		}
		if f.Time != nil {
			add("time", *f.Time)
		}
		if f.Enabled != nil {
			add("enabled", boolInt(*f.Enabled))
		}
		args = append(args, id)
		_, err := tx.ExecContext(ctx, `UPDATE schedules SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
		return err
	})
}

// DeleteSchedule deletes a schedule; ErrNotFound if it does not exist.
func (s *Store) DeleteSchedule(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return affected(res)
}

// ScheduleSequence returns the sequence id and name of a schedule, as
// stored; found is false if the schedule does not exist.
func (s *Store) ScheduleSequence(ctx context.Context, id int64) (seqID int64, name string, found bool, err error) {
	var sid sql.NullInt64
	var n sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT sequence_id, name FROM schedules WHERE id = ?`, id).Scan(&sid, &n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return sid.Int64, n.String, true, nil
}

// LongestSequenceSteps returns the longest duration in minutes of every
// zone over the steps of all sequences. Unreadable sequences are left out.
func (s *Store) LongestSequenceSteps(ctx context.Context) (map[int64]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT zones FROM sequences`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var zones sql.NullString
		if err := rows.Scan(&zones); err != nil {
			return nil, err
		}
		var steps []struct {
			ZoneID   float64 `json:"zone_id"`
			Duration float64 `json:"duration"`
		}
		if json.Unmarshal([]byte(zones.String), &steps) != nil {
			continue
		}
		for _, st := range steps {
			id := int64(st.ZoneID)
			out[id] = max(out[id], int64(st.Duration))
		}
	}
	return out, rows.Err()
}
