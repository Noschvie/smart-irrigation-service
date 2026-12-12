// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ZoneTarget is the control target of a zone: what the actuators need to
// switch its valve.
type ZoneTarget struct {
	ID            int64
	Name          string
	Method        string // loxone, tasmota, or a legacy value
	LoxoneOutput  string
	TasmotaTopic  string
	TasmotaRelay  int64 // 0 if not set
	MQTTTopic     string
	MQTTFormat    string
	MQTTRetain    bool
	Active        bool // is_active
	DefaultMinute int64
}

const zoneTargetCols = `id, name, control_method, loxone_output, tasmota_topic, tasmota_relay,
	mqtt_control_topic, mqtt_payload_format, mqtt_retain, is_active, default_duration`

func scanZoneTarget(sc interface{ Scan(...any) error }) (ZoneTarget, error) {
	var (
		z                                  ZoneTarget
		name, method, out, topic, mt, mfmt sql.NullString
		relay, retain, active, def         sql.NullInt64
	)
	if err := sc.Scan(&z.ID, &name, &method, &out, &topic, &relay, &mt, &mfmt, &retain, &active, &def); err != nil {
		return ZoneTarget{}, err
	}
	z.Name, z.Method, z.LoxoneOutput, z.TasmotaTopic = name.String, method.String, out.String, topic.String
	z.TasmotaRelay = relay.Int64
	z.MQTTTopic, z.MQTTFormat = mt.String, mfmt.String
	z.MQTTRetain = retain.Valid && retain.Int64 != 0
	z.Active = active.Valid && active.Int64 == 1
	z.DefaultMinute = def.Int64
	return z, nil
}

// ZoneTarget returns the control target of a zone.
func (s *Store) ZoneTarget(ctx context.Context, id int64) (ZoneTarget, bool, error) {
	z, err := scanZoneTarget(s.db.QueryRowContext(ctx, `SELECT `+zoneTargetCols+` FROM zones WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ZoneTarget{}, false, nil
	}
	if err != nil {
		return ZoneTarget{}, false, err
	}
	return z, true, nil
}

// ActiveZoneTargets returns the zones stored as active (is_active = 1).
func (s *Store) ActiveZoneTargets(ctx context.Context) ([]ZoneTarget, error) {
	return s.zoneTargets(ctx, `WHERE is_active = 1 ORDER BY id`)
}

// LegacyMQTTZoneTargets returns zones requiring manual reconfiguration.
func (s *Store) LegacyMQTTZoneTargets(ctx context.Context) ([]ZoneTarget, error) {
	return s.zoneTargets(ctx, `WHERE control_method = '`+MethodLegacyMQTT+`' ORDER BY id`)
}

// TasmotaZoneTargets returns the zones with a Tasmota topic.
func (s *Store) TasmotaZoneTargets(ctx context.Context) ([]ZoneTarget, error) {
	return s.zoneTargets(ctx, `WHERE tasmota_topic IS NOT NULL AND tasmota_topic != '' ORDER BY id`)
}

// ZonesByTasmota returns the zones switched by relay of the Tasmota device
// topic. A missing relay counts as relay 1.
func (s *Store) ZonesByTasmota(ctx context.Context, topic string, relay int64) ([]ZoneTarget, error) {
	if relay == 1 {
		return s.zoneTargets(ctx, `WHERE tasmota_topic = ? AND (tasmota_relay = 1 OR tasmota_relay IS NULL) ORDER BY id`, topic)
	}
	return s.zoneTargets(ctx, `WHERE tasmota_topic = ? AND tasmota_relay = ? ORDER BY id`, topic, relay)
}

func (s *Store) zoneTargets(ctx context.Context, where string, args ...any) ([]ZoneTarget, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+zoneTargetCols+` FROM zones `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ZoneTarget
	for rows.Next() {
		z, err := scanZoneTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// SetZoneActive stores the active flag of a zone. On the change from active
// to inactive last_watered becomes the current local time, as in the Node
// backend. A missing zone is not an error: it may have been deleted while
// its valve was switched off.
func (s *Store) SetZoneActive(ctx context.Context, id int64, active bool) error {
	if active {
		_, err := s.db.ExecContext(ctx, `UPDATE zones SET is_active = 1 WHERE id = ?`, id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE zones
		SET last_watered = CASE WHEN is_active = 1 THEN datetime('now','localtime') ELSE last_watered END,
		    is_active = 0
		WHERE id = ?`, id)
	return err
}

// HistoryEntry is one start or stop in the history.
type HistoryEntry struct {
	ZoneID        int64
	ZoneName      string
	Start         bool // action start, otherwise stop
	TriggerType   string
	TriggerSource string
	ControlMethod string
	Duration      int64 // minutes, start only
}

// WriteHistory adds a start or stop entry like the Node backend. The zone
// id is stored as NULL if the zone no longer exists.
func (s *Store) WriteHistory(ctx context.Context, h HistoryEntry) error {
	zoneID := any(h.ZoneID)
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM zones WHERE id = ?`, h.ZoneID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		zoneID = nil
	}
	tt, ts := orString(h.TriggerType, "manual"), orString(h.TriggerSource, "unknown")
	var err error
	if h.Start {
		d := h.Duration
		if d <= 0 {
			d = 10
		}
		_, err = s.db.ExecContext(ctx, `INSERT INTO history
			(zone_id, zone_name, action, trigger_type, trigger_source, duration, start_time, control_method)
			VALUES (?, ?, 'start', ?, ?, ?, datetime('now','localtime'), ?)`,
			zoneID, h.ZoneName, tt, ts, d, h.ControlMethod)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO history
			(zone_id, zone_name, action, trigger_type, trigger_source, end_time, control_method)
			VALUES (?, ?, 'stop', ?, ?, datetime('now','localtime'), ?)`,
			zoneID, h.ZoneName, tt, ts, h.ControlMethod)
	}
	return err
}

func orString(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Control methods of a zone.
const (
	MethodLoxone  = "loxone"
	MethodTasmota = "tasmota"
	// MethodLegacyMQTT is the removed generic MQTT control (PO decision
	// 2026-12-12). Zones may still carry it from the Node backend; they are
	// never switched and must be changed to loxone or tasmota.
	MethodLegacyMQTT = "mqtt"
)

// ZoneControl is the control part of a zone: method and target. Nil fields
// are not set (create) or not changed (update).
type ZoneControl struct {
	Method       *string
	LoxoneOutput *string
	TasmotaTopic *string
	TasmotaRelay *int64
}

// ValidationError is an invalid request; its text is meant for the client.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, a...)}
}

// validateControl checks that the method is known and its target is set
// (BE-03, E-05): a zone is never stored with a method it cannot be switched
// with.
func validateControl(method, loxoneOutput, tasmotaTopic string, relay int64) error {
	switch method {
	case "":
		return invalid("control_method fehlt (loxone oder tasmota)")
	case MethodLoxone:
		if strings.TrimSpace(loxoneOutput) == "" {
			return invalid("loxone_output fehlt für Steuerungsart loxone")
		}
	case MethodTasmota:
		if strings.TrimSpace(tasmotaTopic) == "" {
			return invalid("tasmota_topic fehlt für Steuerungsart tasmota")
		}
		if strings.ContainsAny(tasmotaTopic, "/+#") {
			return invalid("tasmota_topic darf weder / noch + oder # enthalten")
		}
		if relay < 1 || relay > 32 {
			return invalid("tasmota_relay muss zwischen 1 und 32 liegen")
		}
	default:
		return invalid("Unbekannte Steuerungsart %q (loxone oder tasmota)", method)
	}
	return nil
}

func deref[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// NewZone is a zone to create.
type NewZone struct {
	Name        string
	Position    any // stored as given; nil becomes "unbekannt" like in the Node backend
	LoxoneInput *string
	Control     ZoneControl
	DefaultMins *int64
}

// CreateZone validates and inserts a zone with its control method and
// target in one statement (BE-03) and returns the new id.
func (s *Store) CreateZone(ctx context.Context, z NewZone) (int64, error) {
	if strings.TrimSpace(z.Name) == "" {
		return 0, invalid("name fehlt")
	}
	c := z.Control
	method := deref(c.Method, "")
	relay := deref(c.TasmotaRelay, 1)
	if err := validateControl(method, deref(c.LoxoneOutput, ""), deref(c.TasmotaTopic, ""), relay); err != nil {
		return 0, err
	}
	position := z.Position
	if position == nil {
		position = "unbekannt"
	}
	nullable := func(p *string) any {
		if p == nil {
			return nil
		}
		return *p
	}
	cols := []string{"name", "position", "loxone_output", "loxone_input", "tasmota_topic", "tasmota_relay",
		"control_method", "moisture", "is_active"}
	args := []any{z.Name, position, nullable(c.LoxoneOutput), nullable(z.LoxoneInput), nullable(c.TasmotaTopic), relay,
		method, 0, 0}
	if z.DefaultMins != nil {
		cols = append(cols, "default_duration")
		args = append(args, *z.DefaultMins)
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO zones (`+strings.Join(cols, ", ")+`) VALUES (?`+
		strings.Repeat(", ?", len(cols)-1)+`)`, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateZoneControl changes method and target of a zone. The result is
// validated as a whole: switching to a method requires its target (BE-03).
// ErrNotFound if the zone does not exist.
func (s *Store) UpdateZoneControl(ctx context.Context, id int64, c ZoneControl) error {
	if c == (ZoneControl{}) {
		return invalid("Keine Felder zum Aktualisieren")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		cur, err := scanZoneTarget(tx.QueryRowContext(ctx, `SELECT `+zoneTargetCols+` FROM zones WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		relay := cur.TasmotaRelay
		if relay == 0 {
			relay = 1
		}
		method := deref(c.Method, cur.Method)
		relay = deref(c.TasmotaRelay, relay)
		if err := validateControl(method, deref(c.LoxoneOutput, cur.LoxoneOutput), deref(c.TasmotaTopic, cur.TasmotaTopic), relay); err != nil {
			return err
		}
		var sets []string
		var args []any
		add := func(col string, v any) {
			sets = append(sets, col+" = ?")
			args = append(args, v)
		}
		if c.Method != nil {
			add("control_method", *c.Method)
		}
		if c.LoxoneOutput != nil {
			add("loxone_output", *c.LoxoneOutput)
		}
		if c.TasmotaTopic != nil {
			add("tasmota_topic", *c.TasmotaTopic)
		}
		if c.TasmotaRelay != nil {
			add("tasmota_relay", *c.TasmotaRelay)
		}
		args = append(args, id)
		_, err = tx.ExecContext(ctx, `UPDATE zones SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
		return err
	})
}

// WriteSkippedZone records an automatic step that cannot be executed.
func (s *Store) WriteSkippedZone(ctx context.Context, z ZoneTarget, triggerType, triggerSource, reason string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO history
		(zone_id, zone_name, action, trigger_type, trigger_source, control_method)
		VALUES (?, ?, 'skipped', ?, ?, ?)`,
		z.ID, z.Name, orString(triggerType, "unknown"), orString(triggerSource, "unknown")+": "+reason, z.Method)
	return err
}

// DeleteZone deletes a zone; ErrNotFound if it does not exist.
func (s *Store) DeleteZone(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM zones WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
