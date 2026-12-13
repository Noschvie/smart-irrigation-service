// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"net/http"
	"strings"
	"testing"
)

func TestWallPanelAccessAndLocalization(t *testing.T) {
	for _, base := range basePaths {
		for _, identity := range []fixed{{admin}, {user}} {
			h := newHandler(base, identity)
			for _, lang := range []struct{ code, weather string }{{"de", "Aktuelles Wetter"}, {"en", "Current weather"}} {
				res := get(t, h, base+"/wall-panel", "Accept-Language", lang.code)
				for _, want := range []string{
					`<html lang="` + lang.code + `"`,
					`data-base="` + base + `"`,
					base + `/static/wall-panel.css`, base + `/static/zone-visibility.js`, base + `/static/wall-panel.js`,
					`action="` + base + `/auth/logout"`, `value="` + identity.id.CSRFToken + `"`,
					`id="panelData"`, `id="scheduleNote"`, `data-schedule-timezone=`, lang.weather,
				} {
					if res.code != http.StatusOK || !strings.Contains(res.body, want) {
						t.Errorf("base %q lang %s: %d missing %q", base, lang.code, res.code, want)
					}
				}
				if strings.Index(res.body, `/static/zone-visibility.js`) > strings.Index(res.body, `/static/wall-panel.js`) {
					t.Error("zone visibility must load before wall panel")
				}
				if strings.Contains(res.body, `class="app-shell"`) {
					t.Error("wall panel must not use the viewer shell")
				}
			}
		}
		if res := get(t, newHandler(base, fixed{norol}), base+"/wall-panel"); res.code != http.StatusForbidden {
			t.Errorf("roleless: %d", res.code)
		}
		h := NewHandler(Dependencies{Auth: anonymous{}, SignIn: signInStub{}, BasePath: base})
		if res := get(t, h, base+"/wall-panel"); res.code != http.StatusFound || !strings.Contains(res.header.Get("Location"), "/auth/login") {
			t.Errorf("anonymous: %d %q", res.code, res.header.Get("Location"))
		}
	}
}
