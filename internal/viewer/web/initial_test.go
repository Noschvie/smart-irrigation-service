// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
)

// initialAnswers reads the JSON block that a page carries.
func initialAnswers(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	_, rest, ok := strings.Cut(body, `<script id="initial-data" type="application/json">`)
	if !ok {
		t.Fatal("the page carries no initial data")
	}
	text, _, _ := strings.Cut(rest, "</script>")
	var answers map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &answers); err != nil {
		t.Fatalf("initial data %q: %v", text, err)
	}
	return answers
}

func TestPagesCarryInitialData(t *testing.T) {
	all := map[string]string{}
	for _, paths := range initialPaths {
		for _, path := range paths {
			all[path] = `{"from":"` + path + `"}`
		}
	}
	for page, paths := range initialPaths {
		b := newFakeBackend(t, all)
		res := get(t, b.handler("/irrigation", admin), "/irrigation/"+page)
		if res.code != http.StatusOK {
			t.Fatalf("%s: %d", page, res.code)
		}
		answers := initialAnswers(t, res.body)
		if len(answers) != len(paths) {
			t.Errorf("%s: %d answers, want %d", page, len(answers), len(paths))
		}
		for _, path := range paths {
			if string(answers[path]) != all[path] || b.calls[path] != 1 {
				t.Errorf("%s: %s = %s after %d calls", page, path, answers[path], b.calls[path])
			}
		}
	}
}

func TestInitialDataLeavesOutFailures(t *testing.T) {
	b := newFakeBackend(t, map[string]string{"/api/sequences": ""})
	answers := initialAnswers(t, get(t, b.handler("", admin), "/sequences").body)
	if _, ok := answers["/api/sequences"]; ok || string(answers["/api/zones"]) != `[]` {
		t.Errorf("answers = %s", answers)
	}
}

func TestInitialDataCannotLeaveItsScript(t *testing.T) {
	b := newFakeBackend(t, map[string]string{"/api/sequences": `[{"name":"</script><b>x</b>"}]`})
	body := get(t, b.handler("", admin), "/sequences").body
	if strings.Contains(body, "<b>x</b>") {
		t.Error("a name from the backend is not escaped")
	}
	var sequences []struct{ Name string }
	if err := json.Unmarshal(initialAnswers(t, body)["/api/sequences"], &sequences); err != nil || sequences[0].Name != "</script><b>x</b>" {
		t.Errorf("sequences = %v, %v", sequences, err)
	}
}

// A page must not show more than its role may read through /api.
func TestInitialPathsMatchTheAPIPermissions(t *testing.T) {
	for page, paths := range initialPaths {
		b := newFakeBackend(t, nil)
		for _, id := range []*auth.Identity{user, admin} {
			h := b.handler("", id)
			if get(t, h, "/"+page).code != http.StatusOK {
				continue
			}
			for _, path := range paths {
				if code := get(t, h, path).code; code == http.StatusForbidden || code == http.StatusNotFound {
					t.Errorf("%s as %v: %s is %d", page, id.Roles, path, code)
				}
			}
		}
	}
}
