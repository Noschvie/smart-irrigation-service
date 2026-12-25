// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Command irrigationd is the Go backend of Smart Irrigation. It replaces the
// Node backend step by step and keeps its REST API, database and
// configuration file (docs/BACKEND-IMPLEMENTIERUNGSPLAN.md).
//
// Usage:
//
//	irrigationd              run the backend
//	irrigationd healthcheck  check /api/health of a running backend (exit 0 or 1)
//	irrigationd version      print the version
//
// Operating and device connection settings come from environment variables
// IRRIGATION_* (see package config); weather settings stay in the JSON file.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // time zones also without tzdata in the image

	"github.com/Noschvie/smart-irrigation-service/internal/actuator"
	"github.com/Noschvie/smart-irrigation-service/internal/api"
	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/clock"
	"github.com/Noschvie/smart-irrigation-service/internal/config"
	"github.com/Noschvie/smart-irrigation-service/internal/control"
	"github.com/Noschvie/smart-irrigation-service/internal/irrigation"
	"github.com/Noschvie/smart-irrigation-service/internal/logbuf"
	"github.com/Noschvie/smart-irrigation-service/internal/logsplit"
	"github.com/Noschvie/smart-irrigation-service/internal/mqtt"
	"github.com/Noschvie/smart-irrigation-service/internal/notify"
	"github.com/Noschvie/smart-irrigation-service/internal/scheduler"
	"github.com/Noschvie/smart-irrigation-service/internal/store"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
	"github.com/Noschvie/smart-irrigation-service/internal/ws"
)

// version is set at build time: -ldflags "-X main.version=2026.12.09"
// (git tag vYYYY.MM.DD[.N] without the "v", see docs/RELEASE.md).
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	if len(args) > 1 {
		fmt.Fprintf(stderr, "too many arguments: %v\n", args)
		return 2
	}
	switch cmd {
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "healthcheck":
		cfg, err := config.Load(getenv)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if err := healthcheck(healthURL(cfg.ListenAddr), 3*time.Second); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serve(ctx, getenv, stdout, stderr, nil)
	default:
		fmt.Fprintf(stderr, "unknown command %q (healthcheck, version)\n", cmd)
		return 2
	}
}

// serve runs the backend until ctx is cancelled and then shuts down
// gracefully. Logs go as JSON to stdout, from ERROR on to stderr (#95), and
// into the ring buffer of GET /api/logs. ready, if not nil, receives the
// listen address.
func serve(ctx context.Context, getenv func(string) string, stdout, stderr io.Writer, ready chan<- string) int {
	cfg, err := config.Load(getenv)
	if err != nil {
		slog.New(logsplit.NewJSONHandler(stdout, stderr, nil)).Error("invalid configuration", "error", err)
		return 1
	}
	ring := logbuf.NewRing(logbuf.DefaultLines)
	logger := slog.New(logbuf.NewHandler(
		logsplit.NewJSONHandler(stdout, stderr, &slog.HandlerOptions{Level: cfg.LogLevel}), ring, cfg.Timezone))

	db, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		logger.Error("database", "path", cfg.DBPath, "error", err)
		return 1
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.Warn("database close", "error", err)
		} else {
			logger.Info("database closed")
		}
	}()
	if v, err := db.SchemaVersion(ctx); err == nil {
		logger.Info("database opened", "path", cfg.DBPath, "schema_version", v)
	}
	legacyZones, err := db.LegacyMQTTZoneTargets(ctx)
	if err != nil {
		logger.Error("database", "op", "legacy mqtt zones", "error", err)
		return 1
	}
	for _, z := range legacyZones {
		logger.Warn("Steuerungsart mqtt wird nicht mehr unterstützt", "zone", z.ID, "name", z.Name)
	}

	appCfg, res, err := appconfig.LoadDatabase(ctx, db, cfg.ConfigFile)
	if err != nil {
		logger.Error("application configuration", "error", err)
		return 1
	}
	appCfg.SetRuntimeSettings(cfg.Loxone, cfg.MQTT)
	if res.Migrated {
		logger.Warn("legacy configuration migrated into database", "device_settings_removed", res.DeviceSettingsRemoved,
			"legacy_file_removed", res.LegacyFileRemoved)
	} else {
		logger.Info("application configuration loaded from database")
	}

	// Notifications through Apprise (#116); off without an address.
	notifier := notify.New(notify.Options{URL: cfg.AppriseURL, Logger: logger.With("component", "notify")})
	if notifier.Configured() {
		logger.Info("notifications through Apprise enabled")
	} else {
		logger.Info("notifications off", "reason", config.EnvAppriseURL+" not set")
	}
	msgs := &notifications{n: notifier, events: func() appconfig.Notifications { return appCfg.Get().Notifications },
		db: db, loc: cfg.Timezone, now: time.Now, log: logger.With("component", "notify")}

	// Valves are switched only by the run control (plan 5.4). Tasmota
	// feedback reaches the waiting command first, then the valve state.
	feedback := actuator.NewFeedbackHub()
	hub := ws.NewHub(logger.With("component", "websocket"))
	var ctl *control.Controller
	var mq *mqtt.Client
	var in *inbound
	var pulse *pulseCheck
	var pause *pauseStatus
	var pulseChecked atomic.Bool // the check after the start is done
	moistureEnabled := func() bool { return appCfg.Get().MoistureEnabled }
	mq = mqtt.New(mqtt.Options{
		Logger:          logger.With("component", "mqtt"),
		Version:         version,
		MoistureEnabled: moistureEnabled,
		OnMessage:       func(ctx context.Context, m mqtt.Message) { in.handle(ctx, m) },
		OnStatus:        func(connected bool) { hub.Broadcast(ws.MQTTStatus(connected)) },
		WinterMode: func(ctx context.Context) (bool, error) {
			wm, err := db.WinterMode(ctx)
			return wm.Enabled, err
		},
		OnConnect: func(ctx context.Context) {
			pause.changed()
			ctl.RecoverNow()
			zs, err := db.TasmotaZoneTargets(ctx)
			if err != nil {
				logger.Error("database", "op", "tasmota zones", "error", err)
				return
			}
			targets := make([]actuator.Zone, len(zs))
			for i, z := range zs {
				targets[i] = control.ToZone(z)
			}
			mq.QueryTasmota(ctx, targets)
			if !pulseChecked.Load() && pulse.run(ctx) {
				pulseChecked.Store(true)
			}
		},
	})
	pause = newPauseStatus(db, mq.Pause, cfg.Timezone, logger.With("component", "automation"))
	loxone := &actuator.Loxone{Config: func() appconfig.Loxone { return appCfg.Get().Loxone }}
	pulseTimes := actuator.NewPulseTimes()
	pulse = &pulseCheck{db: db, pub: mq, times: pulseTimes, moistureEnabled: moistureEnabled,
		expected: func() time.Duration { return time.Duration(appCfg.Get().PulseTimeMinutes) * time.Minute },
		log:      logger.With("component", "tasmota")}
	ctl = control.New(control.Options{
		Store: db,
		Actuators: actuator.Set{
			store.MethodLoxone:  loxone,
			store.MethodTasmota: &actuator.Tasmota{Pub: mq, Feedback: feedback},
		},
		Logger: logger.With("component", "control"),
		Status: statusFanout{mq: mq, hub: hub, pulse: pulse},
		// Failed valve commands reach the WebSocket clients (BE-02).
		OnFailure: func(f control.Failure) {
			hub.Broadcast(zoneErrorEvent(f))
			msgs.valve(f)
		},
		OnUnconfirmed: msgs.valve,
		OnInterrupted: msgs.interrupted,
	})
	in = &inbound{db: db, ctl: ctl, feedback: feedback, pulseTimes: pulseTimes, hub: hub, base: mq.BaseTopic, now: time.Now,
		log: logger.With("component", "mqtt"), moistureEnabled: moistureEnabled}
	if err := ctl.Recover(ctx); err != nil {
		logger.Error("database", "op", "active zones", "error", err)
		return 1
	}
	if err := mq.Apply(ctx, appCfg.Get().MQTT); err != nil {
		logger.Error("MQTT not started", "error", err)
	}
	// Close valves left open by a crash (#114); Tasmota as soon as MQTT is
	// connected.
	ctl.StartRecovery(func(z actuator.Zone) bool { return z.Method != store.MethodTasmota || mq.Connected() })

	// Weather, automations and scheduler (plan 5.6).
	wx := weather.NewService(appCfg.Get)
	wx.Log = db
	wx.Location = cfg.Timezone
	wx.Logger = logger.With("component", "weather")
	irr := &irrigation.Service{Store: db, Runner: ctl, Location: cfg.Timezone, Logger: logger.With("component", "automation"),
		Weather: wx, Results: resultFanout{mq, msgs}, MoistureEnabled: moistureEnabled,
		WeatherFactor: func() (appconfig.Evapotranspiration, weather.Balance) {
			et := appCfg.Get().Evapotranspiration
			return et, wx.Balance(et)
		},
		PulseTime: func() time.Duration { return time.Duration(appCfg.Get().PulseTimeMinutes) * time.Minute }}
	sched := scheduler.New(nil, logger.With("component", "scheduler"))
	auto := &automations{sched: sched, db: db, irr: irr, wx: wx, pulse: pulse, loc: cfg.Timezone, log: logger.With("component", "scheduler")}
	auto.start(ctx)
	go msgs.watchWeather(ctx, clock.Real{}, wx.Status)
	pauseDone := make(chan struct{})
	pauseCtx, stopPause := context.WithCancel(ctx)
	go func() {
		defer close(pauseDone)
		pause.run(pauseCtx)
	}()
	defer func() { stopPause(); <-pauseDone }() // before the database closes
	go wx.Fetch(ctx)                            // initial weather data, as the Node backend

	handler := api.NewHandler(api.Options{
		Logger:             logger.With("component", "api"),
		Store:              db,
		Config:             appCfg,
		Logs:               ring,
		MQTT:               mq,
		Control:            ctl,
		Irrigation:         irr,
		Weather:            wx,
		Notifier:           notifier,
		OnSchedulesChanged: func() { auto.reload(context.Background()) },
		OnMoistureChanged: func() {
			auto.reload(context.Background())
			if err := mq.Apply(context.Background(), appCfg.Get().MQTT); err != nil {
				logger.Error("MQTT not reconfigured after moisture setting changed", "error", err)
			}
		},
		OnPauseChanged:     pause.changed,
		WSPort:             cfg.WSPort,
		Location:           cfg.Timezone,
		ScheduleLocation:   auto.loc,
		DailyCheckLocation: auto.loc,
		MaxRequestBytes:    cfg.MaxRequestBytes,
		TasmotaFeedback:    feedback,
		Loxone:             loxone,
		ExportDir:          cfg.ExportDir,
		DatabaseReset:      cfg.DatabaseReset,
	})
	wsSrv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.WSPort),
		Handler:           hub,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	wsLn, err := net.Listen("tcp", wsSrv.Addr)
	if err != nil {
		logger.Error("WebSocket server", "addr", wsSrv.Addr, "error", err)
		_ = sched.Close(ctx)
		_ = ctl.Close(ctx)
		notifier.Close(ctx)
		mq.Close(ctx)
		return 1
	}
	logger.Info("WebSocket server started", "addr", wsLn.Addr().String())
	go func() {
		if err := wsSrv.Serve(wsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("WebSocket server stopped", "error", err)
		}
	}()
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	code := 0
	if err := runServer(ctx, srv, cfg.ShutdownTimeout, logger, ready); err != nil {
		logger.Error("server stopped with error", "error", err)
		code = 1
	}
	// Stop the scheduler, abort every run and switch every valve off
	// before the connections close; the Node backend left open valves
	// running.
	closeCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := sched.Close(closeCtx); err != nil {
		logger.Warn("scheduler jobs still running on shutdown", "error", err)
	}
	if err := ctl.Close(closeCtx); err != nil {
		logger.Error("valves not switched off on shutdown", "error", err)
		code = 1
	}
	notifier.Close(closeCtx)
	hub.Close()
	_ = wsSrv.Shutdown(closeCtx)
	mq.Close(closeCtx)
	return code
}

// runServer serves until ctx is cancelled, then waits up to timeout for
// open requests.
func runServer(ctx context.Context, srv *http.Server, timeout time.Duration, logger *slog.Logger, ready chan<- string) error {
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	logger.Info("backend started", "version", version, "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr().String()
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down", "timeout", timeout.String())
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	logger.Info("backend stopped")
	return nil
}

// healthURL derives the URL of /api/health on the local host from the
// listen address: ":3000" and "0.0.0.0:3000" become
// "http://127.0.0.1:3000/api/health".
func healthURL(listenAddr string) string {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "http://" + listenAddr + "/api/health"
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/health"
}

// healthcheck is used by the container HEALTHCHECK; the runtime image has
// no curl.
func healthcheck(url string, timeout time.Duration) error {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: %s returned %s", url, resp.Status)
	}
	return nil
}
