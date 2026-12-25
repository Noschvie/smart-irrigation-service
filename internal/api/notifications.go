// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"errors"
	"net/http"

	"github.com/Noschvie/smart-irrigation-service/internal/notify"
)

// notificationEvents reads the "notifications" object of POST
// /api/settings/config: at least one known event, each a boolean. Events
// that are not sent keep their value.
func notificationEvents(raw any) (map[string]bool, bool) {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return nil, false
	}
	events := map[string]bool{}
	for name, v := range m {
		switch name {
		case "valveFailure", "weatherOutage", "runInterrupted", "dailyCheck":
		default:
			return nil, false
		}
		on, ok := v.(bool)
		if !ok {
			return nil, false
		}
		events[name] = on
	}
	return events, true
}

// notificationTest sends a test notification once, without retries, and
// answers with its result (#116).
func (s *server) notificationTest(w http.ResponseWriter, r *http.Request) {
	err := s.Notifier.Test(r.Context(), notify.Message{
		Title: "Testnachricht der Bewässerung",
		Body:  "Die Benachrichtigung über Apprise funktioniert.\nGesendet am " + s.Now().In(s.Location).Format("02.01.2006 um 15:04 Uhr") + ".",
		Type:  notify.Info,
	})
	switch {
	case errors.Is(err, notify.ErrNotConfigured):
		failure(w, http.StatusBadRequest, err.Error())
	case err != nil:
		failure(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "Testnachricht gesendet"})
	}
}
