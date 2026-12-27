// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/mqtt"
	"github.com/Noschvie/smart-irrigation-service/internal/scheduler"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
	"github.com/Noschvie/smart-irrigation-service/internal/ws"
)

// Intervals of the Node backend (node-cron "*/20 * * * *", "0 */6 * * *").
const (
	weatherInterval  = 20 * time.Minute
	moistureInterval = 6 * time.Hour
)

// Job names.
const (
	jobWeather        = "weather"
	jobMoisture       = "moisture"
	jobDailyCheck     = "daily_check"
	jobPulseTime      = "tasmota_pulse_time"
	jobSchedulePrefix = "schedule_"
)

// automations registers the jobs of the scheduler (plan 5.6): weekly
// schedules, the daily check, the moisture automation and the weather
// update, all in the time zone IRRIGATION_TIMEZONE (E-08).
type automations struct {
	mu    sync.Mutex
	sched *scheduler.Scheduler
	db    *store.Store
	irr   *irrigation.Service
	wx    *weather.Service
	pulse *pulseCheck // nil: no PulseTime check
	loc   *time.Location
	log   *slog.Logger
}

// start registers the fixed jobs and loads schedules and daily check.
func (a *automations) start(ctx context.Context) {
	a.sched.Set(scheduler.Job{Name: jobWeather, Spec: scheduler.Every{Interval: weatherInterval, Location: a.loc},
		Run: func(ctx context.Context, _ time.Time) { a.wx.Fetch(ctx) }})
	if a.pulse != nil {
		a.sched.Set(scheduler.Job{Name: jobPulseTime, Spec: scheduler.Daily{Hour: pulseTimeHour, Location: a.loc},
			Run: func(ctx context.Context, _ time.Time) { a.pulse.run(ctx) }})
	}
	a.reload(ctx)
}

// reload registers the enabled schedules and the daily check again; the
// API calls it after every change.
func (a *automations) reload(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	enabled := a.irr.MoistureEnabled == nil || a.irr.MoistureEnabled()
	if enabled && !slices.Contains(a.sched.Names(jobMoisture), jobMoisture) {
		a.sched.Set(scheduler.Job{Name: jobMoisture, Spec: scheduler.Every{Interval: moistureInterval, Location: a.loc},
			Run: func(ctx context.Context, _ time.Time) {
				if _, _, err := a.irr.MoistureRun(ctx); err != nil && !errors.Is(err, irrigation.ErrNothingToWater) {
					a.log.Info("moisture automation not started", "reason", err)
				}
			}})
	} else if !enabled {
		a.sched.Remove(jobMoisture)
	}
	schedules, err := a.db.EnabledSchedules(ctx)
	if err != nil {
		a.log.Error("schedules not loaded", "error", err)
		return
	}
	keep := map[string]bool{}
	for _, st := range schedules {
		name := fmt.Sprintf("%s%d", jobSchedulePrefix, st.ID)
		spec, err := scheduleSpec(st, a.loc)
		if err != nil {
			a.log.Error("schedule not registered", "schedule", st.ID, "error", err)
			continue
		}
		keep[name] = true
		id := st.ID
		a.sched.Set(scheduler.Job{Name: name, Spec: spec, Run: func(ctx context.Context, _ time.Time) {
			if _, err := a.irr.RunSchedule(ctx, id); err != nil {
				a.log.Info("schedule did not start", "schedule", id, "reason", err)
			}
		}})
		a.log.Info("schedule registered", "schedule", st.ID, "time", st.Time, "days", st.Days, "timezone", a.loc.String())
	}
	for _, name := range a.sched.Names(jobSchedulePrefix) {
		if !keep[name] {
			a.sched.Remove(name)
		}
	}
	a.log.Info("schedules loaded", "active", len(keep))

	settings, err := a.db.Settings(ctx, "daily_check_%")
	if err != nil {
		a.log.Error("daily check settings not loaded", "error", err)
		return
	}
	if settings["daily_check_enabled"].String != "1" {
		a.sched.Remove(jobDailyCheck)
		a.log.Info("daily check disabled")
		return
	}
	at := settings["daily_check_time"].String
	if at == "" {
		at = "04:00"
	}
	h, m, err := scheduler.ParseTime(at)
	if err != nil {
		a.sched.Remove(jobDailyCheck)
		a.log.Error("daily check not scheduled", "error", err)
		return
	}
	a.sched.Set(scheduler.Job{Name: jobDailyCheck, Spec: scheduler.Daily{Hour: h, Minute: m, Location: a.loc},
		Run: func(ctx context.Context, _ time.Time) { a.irr.DailyCheck(ctx) }})
	a.log.Info("daily check scheduled", "time", at, "timezone", a.loc.String())
}

func scheduleSpec(st store.ScheduleTime, loc *time.Location) (scheduler.Spec, error) {
	h, m, err := scheduler.ParseTime(st.Time)
	if err != nil {
		return nil, err
	}
	var days []int64
	if err := json.Unmarshal([]byte(st.Days), &days); err != nil {
		return nil, fmt.Errorf("ungültige Wochentage %q", st.Days)
	}
	wd, err := scheduler.ParseWeekdays(days)
	if err != nil {
		return nil, err
	}
	return scheduler.Daily{Hour: h, Minute: m, Weekdays: wd, Location: loc}, nil
}

// statusFanout passes the zone status of the run control to MQTT and the
// WebSocket clients.
type statusFanout struct {
	mq    *mqtt.Client
	hub   *ws.Hub
	pulse *pulseCheck
}

func (f statusFanout) ZoneStatus(ctx context.Context, z actuator.Zone, on bool, t control.Trigger, minutes int64) {
	f.mq.ZoneStatus(ctx, z, on, t, minutes)
	if on {
		f.pulse.started(z, minutes)
	}
	c := map[string]any{"trigger_type": t.Type, "trigger_source": t.Source}
	if on {
		c["duration"] = minutes
	}
	f.hub.Broadcast(ws.ZoneUpdate(map[string]any{
		"zone_id": z.ID, "is_active": on, "control_method": z.Method, "context": c,
	}))
}

// ZoneReported passes a state reported by the device to MQTT. The
// WebSocket clients get it from the inbound handler (tasmota_feedback).
func (f statusFanout) ZoneReported(ctx context.Context, z actuator.Zone, on bool) {
	f.mq.ZoneReported(ctx, z, on)
}

// zoneErrorEvent is the WebSocket event of a failed valve command (BE-02)
// or of a valve closed early by its device (#114).
func zoneErrorEvent(f control.Failure) map[string]any {
	d := map[string]any{
		"zone_id":        f.ZoneID,
		"zone_name":      f.ZoneName,
		"phase":          f.Phase,
		"error":          f.Err.Error(),
		"trigger_type":   f.Trigger.Type,
		"trigger_source": f.Trigger.Source,
		"timestamp":      f.At.UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	if f.RunID != "" {
		d["run_id"] = f.RunID
		d["run_kind"] = string(f.Kind)
	}
	if f.Phase == control.PhaseInterlock {
		d["blocking_zone_id"] = f.BlockingZoneID
		d["blocking_zone_name"] = f.BlockingZoneName
	}
	if f.Phase == control.PhaseDeviceOff { // the text names no zone
		d["error"] = fmt.Sprintf("Zone %q: %v", f.ZoneName, f.Err)
	}
	return ws.ZoneError(d)
}

// manualMinutes is the duration of a start by MQTT command, as in the
// Node backend.
const manualMinutes = 10

// inbound handles the received MQTT messages: Tasmota state, moisture
// values, Tasmota sensors and zone commands.
type inbound struct {
	db              *store.Store
	ctl             *control.Controller
	feedback        *actuator.FeedbackHub
	pulseTimes      *actuator.PulseTimes
	hub             *ws.Hub
	base            func() string
	now             func() time.Time
	log             *slog.Logger
	moistureEnabled func() bool
}

func (in *inbound) handle(ctx context.Context, m mqtt.Message) {
	if reps := actuator.ParseStat(m.Topic, m.Payload); len(reps) > 0 {
		for _, rep := range reps {
			in.feedback.Report(rep)
			for _, z := range in.ctl.DeviceFeedback(ctx, rep) {
				in.hub.Broadcast(ws.ZoneUpdate(map[string]any{
					"zone_id": z.ID, "zone_name": z.Name, "is_active": rep.On, "source": "tasmota_feedback",
					"timestamp": in.now().UTC().Format("2006-01-02T15:04:05.000Z"),
				}))
			}
		}
		return
	}
	if pt, ok := actuator.ParsePulseTime(m.Topic, m.Payload); ok {
		in.pulseTimes.Report(pt)
		return
	}
	base := in.base()
	if id, v, ok := mqtt.ParseMoisture(base, m); ok {
		if in.moistureEnabled == nil || in.moistureEnabled() {
			in.moisture(ctx, id, v)
		}
		return
	}
	if device, v, ok := mqtt.ParseSensor(m); ok {
		if in.moistureEnabled == nil || in.moistureEnabled() {
			in.sensor(ctx, device, v)
		}
		return
	}
	if id, cmd, ok := mqtt.ParseCommand(base, m); ok {
		in.command(id, cmd)
	} else if strings.HasPrefix(m.Topic, base+"/command/zone/") {
		in.log.Warn("unknown MQTT zone command ignored", "topic", m.Topic, "command", cmd)
	}
}

// percent rounds a moisture value like Math.round.
func percent(v float64) int64 { return int64(math.Floor(v + 0.5)) }

func (in *inbound) moisture(ctx context.Context, id int64, v float64) {
	m := percent(v)
	name, found, err := in.db.SetZoneMoisture(ctx, id, m, in.now())
	switch {
	case err != nil:
		in.log.Warn("moisture ignored", "zone", id, "value", v, "error", err)
	case !found:
		in.log.Debug("moisture of unknown zone ignored", "zone", id)
	default:
		in.log.Debug("moisture", "zone", id, "value", m)
		in.hub.Broadcast(ws.MoistureUpdate(id, name, float64(m), in.now()))
	}
}

func (in *inbound) sensor(ctx context.Context, device string, v float64) {
	m := percent(v)
	zs, err := in.db.SetMoistureByTasmota(ctx, device, m, in.now())
	if err != nil {
		in.log.Warn("Tasmota moisture ignored", "device", device, "value", v, "error", err)
		return
	}
	for _, z := range zs {
		in.hub.Broadcast(ws.MoistureUpdate(z.ID, z.Name, float64(m), in.now()))
	}
	if len(zs) > 0 {
		in.log.Debug("Tasmota moisture", "device", device, "value", m, "zones", len(zs))
	}
}

func (in *inbound) command(id int64, cmd string) {
	t := control.Trigger{Type: "mqtt", Source: "mqtt_command"}
	in.log.Info("MQTT zone command", "zone", id, "command", cmd)
	// Commands run on their own goroutine: a start waits for the valve
	// (Tasmota feedback), which arrives through this message loop.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var err error
		if cmd == mqtt.CommandStart {
			_, err = in.ctl.StartZone(id, manualMinutes*time.Minute, t)
		} else {
			_, err = in.ctl.StopZone(ctx, id, t)
		}
		if err != nil {
			in.log.Error("MQTT zone command failed", "zone", id, "command", cmd, "error", err)
		}
	}()
}
