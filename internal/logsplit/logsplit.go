// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package logsplit writes JSON log records to two streams by level (#95).
// The Docker syslog logging driver knows only stdout (sent as info, 6) and
// stderr (sent as err, 3). Records at ERROR and above go to stderr so that
// the phylax-syslog-service shows real errors as errors; DEBUG, INFO and
// WARN go to stdout. The exact level stays in the JSON field "level".
package logsplit

import (
	"context"
	"io"
	"log/slog"
)

// Threshold is the lowest level written to the error stream.
const Threshold = slog.LevelError

// Handler passes records below Threshold to out and the others to errOut.
type Handler struct {
	out    slog.Handler
	errOut slog.Handler
}

// NewJSONHandler returns a handler that writes JSON records below ERROR to
// out and records at ERROR and above to errOut. opts (level, attribute
// rewriting) apply to both streams.
func NewJSONHandler(out, errOut io.Writer, opts *slog.HandlerOptions) *Handler {
	return &Handler{
		out:    slog.NewJSONHandler(out, opts),
		errOut: slog.NewJSONHandler(errOut, opts),
	}
}

// Enabled reports whether the level is logged; both streams share opts.
func (h *Handler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.out.Enabled(ctx, l)
}

// Handle writes the record to the stream for its level.
func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= Threshold {
		return h.errOut.Handle(ctx, r)
	}
	return h.out.Handle(ctx, r)
}

// WithAttrs returns a handler with the attributes on both streams.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &Handler{out: h.out.WithAttrs(attrs), errOut: h.errOut.WithAttrs(attrs)}
}

// WithGroup returns a handler with the group on both streams.
func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{out: h.out.WithGroup(name), errOut: h.errOut.WithGroup(name)}
}
