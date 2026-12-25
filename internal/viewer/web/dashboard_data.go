// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"
	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

const (
	// pageWait bounds how long the dashboard page waits for the backend.
	// What is missing by then appears as "loading" and is fetched by
	// dashboard.js.
	pageWait = time.Second
	// fragmentWait is the same for a fragment, below the server's write
	// timeout.
	fragmentWait = 10 * time.Second
	// statusWait bounds the weather status after waiting for the weather.
	statusWait = time.Second
	// weatherFetchTimeout bounds the weather request itself, which may
	// outlive the page that started it.
	weatherFetchTimeout = 30 * time.Second
)

// ViewState tells whether a section of a page has its data.
type ViewState string

const (
	StateReady ViewState = "ready"
	// StatePending: the backend has not answered in time; the browser asks
	// again at once.
	StatePending ViewState = "pending"
	StateFailed  ViewState = "failed"
)

func stateOf(err error) ViewState {
	switch {
	case err == nil:
		return StateReady
	case errors.Is(err, context.DeadlineExceeded):
		return StatePending
	}
	return StateFailed
}

// DashboardView is the data of the dashboard page.
type DashboardView struct {
	Zones   ZonesView
	Weather WeatherView
}

func (h *handler) loadDashboard(ctx context.Context, id *auth.Identity) DashboardView {
	var view DashboardView
	var wg sync.WaitGroup
	wg.Go(func() { view.Zones, _ = h.loadZones(ctx, id, pageWait) })
	wg.Go(func() { view.Weather = h.loadWeather(ctx, pageWait) })
	wg.Wait()
	return view
}

func (h *handler) loadZones(ctx context.Context, id *auth.Identity, wait time.Duration) (ZonesView, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	view := ZonesView{Admin: id.IsAdmin()}
	var zones []Zone
	var winter struct {
		Enabled flag `json:"enabled"`
	}
	var pause automationPause
	var zonesErr, winterErr, pauseErr error
	var wg sync.WaitGroup
	wg.Go(func() { zonesErr = h.readBackend(ctx, "/api/zones", &zones) })
	wg.Go(func() { winterErr = h.readBackend(ctx, "/api/settings/winter-mode", &winter) })
	wg.Go(func() { pauseErr = h.readBackend(ctx, "/api/settings/pause", &pause) })
	wg.Wait()
	h.logBackend("zones", zonesErr)
	h.logBackend("winter mode", winterErr)
	h.logBackend("pause", pauseErr)
	view.State = stateOf(zonesErr)
	view.Winter = winterErr == nil && bool(winter.Enabled)
	if pauseErr == nil {
		view.Pause = pause
	}
	view.Now = h.Now().In(h.Location)
	if zonesErr == nil {
		view.Zones = zones
	}
	return view, zonesErr
}

func (h *handler) loadWeather(ctx context.Context, wait time.Duration) WeatherView {
	view := WeatherView{Loc: h.Location}
	var wg sync.WaitGroup
	wg.Go(func() {
		waitCtx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		data, err := h.weather.get(waitCtx)
		view.Data, view.State = data, stateOf(err)
		// Read after the weather: a retrieval changes the status. The rule
		// status stays visible when the weather data are missing (BE-12).
		statusCtx, cancelStatus := context.WithTimeout(ctx, statusWait)
		defer cancelStatus()
		err = h.readBackend(statusCtx, "/api/weather/status", &view.Status)
		h.logBackend("weather status", err)
		err = h.readBackend(statusCtx, "/api/weather/irrigation-factor", &view.Factor)
		h.logBackend("irrigation factor", err)
	})
	wg.Go(func() {
		configCtx, cancel := context.WithTimeout(ctx, min(wait, dashboardConfigTimeout))
		defer cancel()
		config, err := h.loadRainConfig(configCtx)
		h.logBackend("rain configuration", err)
		view.Rain = config
	})
	wg.Wait()
	return view
}

// loadRain reads the same weather as the dashboard for the 24-hour view.
func (h *handler) loadRain(ctx context.Context, wait time.Duration) RainView {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	data, err := h.weather.get(ctx)
	return RainView{WeatherView: WeatherView{State: stateOf(err), Data: data, Loc: h.Location}, Now: h.Now().In(h.Location)}
}

// fetchWeather runs detached from any request (flight).
func (h *handler) fetchWeather(ctx context.Context) (weatherData, error) {
	var data weatherData
	err := h.readBackend(ctx, "/api/weather/complete", &data)
	if err != nil {
		h.Logger.Error("reading the weather for the dashboard failed", "error", err)
		if errors.Is(err, context.DeadlineExceeded) {
			// Failed for good, unlike a caller that stopped waiting.
			err = errors.New("the backend did not answer in time")
		}
	}
	return data, err
}

// logBackend reports a failed read; a request that the browser cancelled is
// no failure.
func (h *handler) logBackend(what string, err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		h.Logger.Error("reading the backend for the dashboard failed", "data", what, "error", err)
	}
}

// zonesFragment answers 502 without zones: the browser then keeps the last
// known state and shows the error.
func (h *handler) zonesFragment(w http.ResponseWriter, r *http.Request) {
	view, err := h.loadZones(r.Context(), identityFrom(r.Context()), fragmentWait)
	if err != nil {
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	h.render(w, r, http.StatusOK, dashboardZones(view))
}

func (h *handler) weatherFragment(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusOK, dashboardWeather(h.loadWeather(r.Context(), fragmentWait)))
}

func (h *handler) rainFragment(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, http.StatusOK, rainForecast(h.loadRain(r.Context(), fragmentWait)))
}

// text is a short form for view methods.
func text(ctx context.Context, key string, args ...any) string {
	return i18n.Text(ctx, "dashboard."+key, args...)
}
