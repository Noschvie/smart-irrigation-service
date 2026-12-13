// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package logsplit

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func lines(t *testing.T, b *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("no JSON line %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

func TestSplitByLevel(t *testing.T) {
	var out, errOut bytes.Buffer
	log := slog.New(NewJSONHandler(&out, &errOut, &slog.HandlerOptions{Level: slog.LevelDebug}))
	log.Debug("d")
	log.Info("i")
	log.Warn("w")
	log.Error("e")
	log.Log(t.Context(), slog.LevelError+4, "e4")

	var gotOut, gotErr []string
	for _, m := range lines(t, &out) {
		gotOut = append(gotOut, m["level"].(string)+":"+m["msg"].(string))
	}
	for _, m := range lines(t, &errOut) {
		gotErr = append(gotErr, m["level"].(string)+":"+m["msg"].(string))
	}
	if strings.Join(gotOut, ",") != "DEBUG:d,INFO:i,WARN:w" {
		t.Errorf("stdout %v", gotOut)
	}
	if strings.Join(gotErr, ",") != "ERROR:e,ERROR+4:e4" {
		t.Errorf("stderr %v", gotErr)
	}
}

func TestLevelOptionAppliesToBoth(t *testing.T) {
	var out, errOut bytes.Buffer
	lv := new(slog.LevelVar)
	lv.Set(slog.LevelError + 1)
	log := slog.New(NewJSONHandler(&out, &errOut, &slog.HandlerOptions{Level: lv}))
	log.Info("i")
	log.Error("e")
	if out.Len() != 0 || errOut.Len() != 0 {
		t.Errorf("records below the level were written: %q %q", out.String(), errOut.String())
	}
	lv.Set(slog.LevelInfo)
	log.Debug("d")
	log.Info("i")
	if got := lines(t, &out); len(got) != 1 || got[0]["msg"] != "i" {
		t.Errorf("stdout %v", got)
	}
}

func TestAttrsAndGroupsOnBothStreams(t *testing.T) {
	var out, errOut bytes.Buffer
	log := slog.New(NewJSONHandler(&out, &errOut, nil)).With("svc", "x").WithGroup("g")
	log.Info("i", "k", 1)
	log.Error("e", "k", 2)
	for name, b := range map[string]*bytes.Buffer{"stdout": &out, "stderr": &errOut} {
		got := lines(t, b)
		if len(got) != 1 || got[0]["svc"] != "x" {
			t.Fatalf("%s %v", name, got)
		}
		if g, ok := got[0]["g"].(map[string]any); !ok || g["k"] == nil {
			t.Errorf("%s group missing: %v", name, got[0])
		}
	}
}
