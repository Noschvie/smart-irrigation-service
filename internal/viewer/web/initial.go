// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"encoding/json"
	"sync"
)

// initialPaths are the backend answers that the script of a page reads
// first. The page carries them (O-53), so the script can show them before
// the browser paints. Every path must be open to the roles of the page
// (apiPermission).
var initialPaths = map[string][]string{
	"sequences": {"/api/sequences", "/api/zones"},
	"schedules": {"/api/schedules", "/api/sequences", "/api/scheduler/timezones"},
	"services":  {"/api/zones", "/api/weather/status", "/api/mqtt/status", "/api/settings/winter-mode"},
	"setup": {
		"/api/settings/config", "/api/sequences", "/api/settings/winter-mode", "/api/settings/daily-check",
		"/api/seasonal-factors", "/api/mqtt/status", "/api/zones", "/api/weather/irrigation-factor",
	},
}

// initialData reads the answers for a page in parallel. What fails or takes
// longer than pageWait is left out: the script then asks itself and shows
// the error.
func (h *handler) initialData(ctx context.Context, page string) map[string]json.RawMessage {
	ctx, cancel := context.WithTimeout(ctx, pageWait)
	defer cancel()
	data := map[string]json.RawMessage{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, path := range initialPaths[page] {
		wg.Go(func() {
			var answer json.RawMessage
			if err := h.readBackend(ctx, path, &answer); err != nil {
				h.Logger.Warn("reading the initial data of a page failed", "page", page, "path", path, "error", err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			data[path] = answer
		})
	}
	wg.Wait()
	return data
}
