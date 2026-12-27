// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strconv"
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
	title, kind := "Ventilfehler: "+f.ZoneName, notify.Failure
	var b strings.Builder
	switch f.Phase {
	case control.PhaseInterlock:
		title = fmt.Sprintf("Ventilfehler: %s nicht gestartet", f.ZoneName)
		fmt.Fprintf(&b, "%v.\n„%s“ ist möglicherweise noch offen. Bitte prüfen.", f.Err, f.BlockingZoneName)
	case control.PhaseStart:
		fmt.Fprintf(&b, "%v.\nDer Zustand des Ventils ist möglicherweise unklar. Bitte prüfen.", f.Err)
	case control.PhaseDeviceOff:
		title, kind = f.ZoneName+": vorzeitig vom Gerät abgeschaltet", notify.Warning
		fmt.Fprintf(&b, "%v.\nDie Zone hat weniger Wasser bekommen als geplant. Mögliche Ursachen: PulseTime am Gerät zu kurz oder Relais von Hand ausgeschaltet.", f.Err)
	default:
		fmt.Fprintf(&b, "%v.\nDas Ventil ist möglicherweise noch offen. Bitte prüfen.", f.Err)
	}
	fmt.Fprintf(&b, "\n\nAuslöser: %s\nZeit: %s", triggerName(f.Trigger.Type), o.time(f.At))
	o.n.Send(fmt.Sprintf("valve/%s/%d/%d", f.Phase, f.ZoneID, f.BlockingZoneID),
		notify.Message{Title: title, Body: b.String(), Type: kind})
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
	o.n.Send("", o.dailyCheck(res, reason))
}

// dailyCheck words the result: the title says what happened, the body why.
func (o *notifications) dailyCheck(res irrigation.DailyCheckResult, reason string) notify.Message {
	m := notify.Message{Type: notify.Info}
	outcome, text := "nicht bewässert", reason
	switch n := len(res.ZonesWatered); {
	case res.Weather != nil:
		var attention bool
		outcome, text, attention = o.weatherSkip(*res.Weather)
		outcome = "nicht bewässert, " + outcome
		if attention {
			m.Type = notify.Warning
		}
	case res.WinterMode:
		outcome = "nicht bewässert, Wintersperre"
	case res.PausedUntil != "":
		outcome = "nicht bewässert, Pause"
		if t, err := time.Parse(time.RFC3339, res.PausedUntil); err == nil {
			text = "Die Automatik pausiert bis " + o.time(t) + "."
		}
	case strings.HasPrefix(reason, "Fehler: "):
		outcome = "fehlgeschlagen"
		m.Type = notify.Warning
	case n == 1:
		outcome = "1 Zone bewässert"
	case n > 1:
		outcome = fmt.Sprintf("%d Zonen bewässert", n)
	}

	var b strings.Builder
	b.WriteString(text)
	failed := false
	for _, z := range res.ZonesWatered {
		fmt.Fprintf(&b, "\n- %s: %d min", z.Name, z.Duration)
		if z.Error != "" {
			fmt.Fprintf(&b, ", Fehler: %s", z.Error)
			failed = true
		}
	}
	// Zones skipped for the same reason share a line.
	var reasons []string
	names := map[string][]string{}
	for _, z := range res.ZonesSkipped {
		if _, ok := names[z.Reason]; !ok {
			reasons = append(reasons, z.Reason)
		}
		names[z.Reason] = append(names[z.Reason], z.Name)
		failed = failed || z.Error != ""
	}
	for _, r := range reasons {
		fmt.Fprintf(&b, "\n- %s: nicht bewässert", strings.Join(names[r], ", "))
		if r != weather.SkipReason { // explained above
			b.WriteString(", " + r)
		}
	}
	if failed {
		outcome += ", mit Fehlern"
		m.Type = notify.Warning
	}
	m.Title, m.Body = "Daily-Check: "+outcome, b.String()
	return m
}

// weatherSkip explains in a few words and in full why the weather rules
// skipped the watering; attention: not the weather is the reason, but
// missing data or the settings.
func (o *notifications) weatherSkip(r weather.StatusRestriction) (short, text string, attention bool) {
	switch r.Reason {
	case weather.ReasonRain:
		period := "in den nächsten 24 Stunden"
		if r.ForecastDays != nil && *r.ForecastDays > 1 {
			period = fmt.Sprintf("in den nächsten %s Tagen", decimal(r.ForecastDays))
		}
		return "Regen erwartet", fmt.Sprintf("Erwarteter Regen %s: %s mm. Ab %s mm wird nicht bewässert.",
			period, decimal(r.RainForecastMm), decimal(r.RainThresholdMm)), false
	case weather.ReasonTemperature:
		return "zu kalt", fmt.Sprintf("Aktuelle Temperatur: %s °C. Unter %s °C wird nicht bewässert.",
			decimal(r.TemperatureCelsius), decimal(r.MinimumTemperatureCelsius)), false
	case weather.ReasonNoData, weather.ReasonStaleData:
		text = "Es gibt keine aktuellen Wetterdaten."
		if r.StaleAfter != nil {
			if t, err := time.Parse(time.RFC3339, *r.StaleAfter); err == nil {
				text += " Letztes erfolgreiches Wetter-Update: " + o.time(t.Add(-time.Duration(r.OutageGraceMinutes)*time.Minute)) + "."
			}
		}
		return "Wetterdaten fehlen", text, true
	case weather.ReasonInvalidData:
		return "Wetterdaten ungültig", "Der Wetterdienst hat keine brauchbaren Werte für Regen oder Temperatur geliefert.", true
	case weather.ReasonInvalidSettings:
		return "Wetterregeln ungültig", "Die Wetterregeln in den Einstellungen sind ungültig. Bitte prüfen.", true
	case weather.ReasonSetupIncomplete:
		return "Einrichtung unvollständig", "Die Einrichtung ist nicht abgeschlossen. Bitte in den Einstellungen abschließen.", true
	}
	return "Wetter", weather.SkipReason, false
}

// decimal formats a value of the weather rules with at most one decimal.
func decimal(v *float64) string {
	if v == nil {
		return "?"
	}
	return strings.ReplaceAll(strconv.FormatFloat(math.Round(*v*10)/10, 'f', -1, 64), ".", ",")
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
