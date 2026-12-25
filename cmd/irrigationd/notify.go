// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/notify"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

// weatherWatchInterval is how often the notifications look for a weather
// outage or its end.
const weatherWatchInterval = time.Minute

// notifications turns events of the backend into messages (#116). The
// texts are German (C3). No method waits for the delivery.
type notifications struct {
	n      *notify.Notifier // nil: off
	events func() appconfig.Notifications
	db     *store.Store
	loc    *time.Location
	now    func() time.Time
	log    *slog.Logger

	// outageTold: the current weather outage was reported; used only by
	// watchWeather.
	outageTold bool
}

func (o *notifications) time(t time.Time) string {
	return t.In(o.loc).Format("02.01.2006 15:04")
}

// valve reports a failed or unconfirmed valve command.
func (o *notifications) valve(f control.Failure) {
	if !o.n.Configured() || !o.events().ValveFailure {
		return
	}
	title := "Ventilfehler: " + f.ZoneName
	var b strings.Builder
	switch f.Phase {
	case control.PhaseInterlock:
		title = fmt.Sprintf("Ventilfehler: %s nicht gestartet", f.ZoneName)
		fmt.Fprintf(&b, "%v.\n„%s“ ist möglicherweise noch offen. Bitte prüfen.", f.Err, f.BlockingZoneName)
	case control.PhaseStart:
		fmt.Fprintf(&b, "%v.\nDer Zustand des Ventils ist möglicherweise unklar. Bitte prüfen.", f.Err)
	default:
		fmt.Fprintf(&b, "%v.\nDas Ventil ist möglicherweise noch offen. Bitte prüfen.", f.Err)
	}
	fmt.Fprintf(&b, "\n\nAuslöser: %s\nZeit: %s", triggerName(f.Trigger.Type), o.time(f.At))
	o.n.Send(fmt.Sprintf("valve/%s/%d/%d", f.Phase, f.ZoneID, f.BlockingZoneID),
		notify.Message{Title: title, Body: b.String(), Type: notify.Failure})
}

// interrupted reports a run that the end of the backend interrupted.
func (o *notifications) interrupted(st control.RunStatus) {
	if !o.n.Configured() || !o.events().RunInterrupted {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	name := kindName(st.Kind)
	if st.SequenceID != 0 {
		seq, found, err := o.db.Sequence(ctx, st.SequenceID)
		if err != nil {
			o.log.Error("database", "op", "sequence of interrupted run", "error", err)
		} else if found {
			name += fmt.Sprintf(" (Sequenz %s)", seq.Name)
		}
	}
	var zones []string
	for _, s := range st.Steps {
		if s.State != control.StepInterrupted {
			continue
		}
		zone := fmt.Sprintf("Zone %d", s.ZoneID)
		if zt, found, err := o.db.ZoneTarget(ctx, s.ZoneID); err != nil {
			o.log.Error("database", "op", "zone of interrupted run", "error", err)
		} else if found {
			zone = zt.Name
		}
		zones = append(zones, zone)
	}
	body := fmt.Sprintf("Ein Neustart des Backends hat den Lauf unterbrochen. Er wird nicht fortgesetzt.\n\nLauf: %s\nBegonnen: %s",
		name, o.time(st.StartedAt))
	if len(zones) > 0 {
		body += "\nNicht oder nicht vollständig bewässert: " + strings.Join(zones, ", ")
	}
	o.n.Send("", notify.Message{Title: "Bewässerung durch Neustart unterbrochen", Body: body, Type: notify.Warning})
}

// DailyCheckResult implements irrigation.ResultPublisher.
func (o *notifications) DailyCheckResult(_ context.Context, result []byte, _ string, _, _ int, reason string) {
	if !o.n.Configured() || !o.events().DailyCheck {
		return
	}
	var res irrigation.DailyCheckResult
	if err := json.Unmarshal(result, &res); err != nil {
		o.log.Error("daily check result not readable", "error", err)
		return
	}
	m := notify.Message{Title: "Ergebnis des Daily-Checks", Type: notify.Info}
	var b strings.Builder
	b.WriteString(reason)
	for _, z := range res.ZonesWatered {
		fmt.Fprintf(&b, "\n- %s: %d min", z.Name, z.Duration)
		if z.Error != "" {
			fmt.Fprintf(&b, ", Fehler: %s", z.Error)
			m.Type = notify.Warning
		}
	}
	for _, z := range res.ZonesSkipped {
		fmt.Fprintf(&b, "\n- %s: nicht bewässert, %s", z.Name, z.Reason)
		if z.Error != "" {
			m.Type = notify.Warning
		}
	}
	m.Body = b.String()
	o.n.Send("", m)
}

// watchWeather reports once that the automations are suspended because
// weather data have been missing for two hours, and once that they are back.
// Under the winter lock and during a pause (#117) the automations do not
// run anyway: no message until they end.
func (o *notifications) watchWeather(ctx context.Context, clk clock.Clock, status func() weather.Status) {
	if !o.n.Configured() {
		return
	}
	for clock.Sleep(ctx, clk, weatherWatchInterval) == nil {
		o.checkWeather(ctx, status())
	}
}

func (o *notifications) checkWeather(ctx context.Context, st weather.Status) {
	switch {
	case st.Status == "suspended" && !o.outageTold:
		if !o.events().WeatherOutage {
			return
		}
		if wm, err := o.db.WinterMode(ctx); err != nil {
			o.log.Error("database", "op", "winter mode", "error", err)
			return
		} else if wm.Enabled {
			return
		}
		if p, err := o.db.Pause(ctx); err != nil {
			o.log.Error("database", "op", "pause", "error", err)
			return
		} else if p.Active(o.now()) {
			return
		}
		last := "seit dem Start des Backends keines"
		if st.LastSuccessfulUpdate != nil {
			if t, err := time.Parse(time.RFC3339, *st.LastSuccessfulUpdate); err == nil {
				last = o.time(t)
			}
		}
		o.outageTold = true
		o.n.Send("", notify.Message{Title: "Automatische Bewässerung ausgesetzt", Type: notify.Warning,
			Body: "Seit mindestens 2 Stunden gibt es keine aktuellen Wetterdaten. Bis sie wieder da sind, startet keine automatische Bewässerung. Manuelle Starts sind möglich.\n\nLetztes erfolgreiches Wetter-Update: " + last})
	case st.WeatherServiceAvailable && o.outageTold:
		o.outageTold = false
		if o.events().WeatherOutage {
			o.n.Send("", notify.Message{Title: "Wetterdaten wieder verfügbar", Type: notify.Success,
				Body: "Die Wetterdaten sind seit " + o.time(o.now()) + " wieder aktuell. Die Automatik richtet sich wieder nach den Wetterregeln."})
		}
	}
}

func kindName(k control.Kind) string {
	switch k {
	case control.KindManual:
		return "manueller Start"
	case control.KindSequence:
		return "Sequenzstart"
	case control.KindDailyCheck:
		return "Daily-Check"
	case control.KindMoisture:
		return "Feuchte-Automatik"
	case control.KindSchedule:
		return "Zeitplan"
	}
	return string(k)
}

func triggerName(t string) string {
	switch t {
	case "manual":
		return "manuell"
	case "schedule":
		return "Zeitplan"
	case "sequence":
		return "Sequenz"
	case "daily_check":
		return "Daily-Check"
	case "auto_water":
		return "Feuchte-Automatik"
	case "mqtt":
		return "MQTT-Befehl"
	case "system":
		return "Backend (Neustart oder Beenden)"
	}
	return t
}

// resultFanout passes the daily check result to several publishers.
type resultFanout []irrigation.ResultPublisher

func (f resultFanout) DailyCheckResult(ctx context.Context, result []byte, timestamp string, watered, skipped int, reason string) {
	for _, p := range f {
		p.DailyCheckResult(ctx, result, timestamp, watered, skipped, reason)
	}
}
