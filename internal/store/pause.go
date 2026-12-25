// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Pause is the period without automatic irrigation (#117): from Start up
// to, but not including, End. The zero value means no pause.
type Pause struct {
	Start, End time.Time
}

// Active reports whether the pause covers now.
func (p Pause) Active(now time.Time) bool { return !now.Before(p.Start) && now.Before(p.End) }

// Over reports whether there is no pause at now or later.
func (p Pause) Over(now time.Time) bool { return !now.Before(p.End) }

// Pause returns the stored pause, which may be over; the zero value
// without one.
func (s *Store) Pause(ctx context.Context) (Pause, error) {
	var start, end int64
	err := s.db.QueryRowContext(ctx, `SELECT starts_at, ends_at FROM automation_pause WHERE id = 1`).Scan(&start, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return Pause{}, nil
	}
	if err != nil {
		return Pause{}, err
	}
	return Pause{Start: time.Unix(start, 0), End: time.Unix(end, 0)}, nil
}

// SetPause stores the pause in whole seconds and replaces the previous one.
func (s *Store) SetPause(ctx context.Context, p Pause) error {
	if p.End.Unix() <= p.Start.Unix() {
		return invalid("Das Ende der Pause muss nach dem Beginn liegen")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO automation_pause (id, starts_at, ends_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET starts_at = excluded.starts_at, ends_at = excluded.ends_at`, p.Start.Unix(), p.End.Unix())
	return err
}

// ClearPause removes the pause, if any.
func (s *Store) ClearPause(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM automation_pause`)
	return err
}
