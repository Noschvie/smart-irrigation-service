// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"time"
)

const dashboardConfigTimeout = 5 * time.Second

type dashboardRainConfig struct {
	ThresholdMm  *float64 `json:"thresholdMm"`
	ForecastDays *float64 `json:"forecastDays"`
}

type dashboardWeatherConfig struct {
	Rain                dashboardRainConfig `json:"rain"`
	RainAmountThreshold *float64            `json:"rainAmountThreshold"`
}

type dashboardBackendConfig struct {
	Weather  dashboardWeatherConfig `json:"weather"`
	Moisture struct {
		Enabled *bool `json:"enabled"`
	} `json:"moisture"`
}

// rainConfig is the part of the backend configuration that both roles may
// see (O-11, O-32); nil means unknown and never leads to a rain warning.
type rainConfig struct {
	ThresholdMm     *float64 `json:"rainThresholdMm"`
	ForecastDays    *float64 `json:"forecastDays"`
	MoistureEnabled bool     `json:"moistureEnabled"`
}

// loadRainConfig reads the backend's configuration server-side because
// irrigation-users may not read the full setup.
func (h *handler) loadRainConfig(ctx context.Context) (rainConfig, error) {
	var config dashboardBackendConfig
	if err := h.readBackend(ctx, "/api/settings/config", &config); err != nil {
		return rainConfig{}, err
	}
	threshold := config.Weather.Rain.ThresholdMm
	if threshold == nil {
		threshold = config.Weather.RainAmountThreshold
	}
	if !validDashboardNumber(threshold) || *threshold < 0 {
		threshold = nil
	}
	days := config.Weather.Rain.ForecastDays
	if !validDashboardNumber(days) || *days < 1 || *days > 5 || math.Trunc(*days) != *days {
		days = nil
	}
	return rainConfig{
		ThresholdMm:     threshold,
		ForecastDays:    days,
		MoistureEnabled: config.Moisture.Enabled == nil || *config.Moisture.Enabled,
	}, nil
}

// dashboardWeatherConfig exposes the rain threshold, forecast horizon and
// moisture switch to GUI users (O-32); the help page reads it.
func (h *handler) dashboardWeatherConfig(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dashboardConfigTimeout)
	defer cancel()
	config, err := h.loadRainConfig(ctx)
	if err != nil {
		h.Logger.Error("loading dashboard weather configuration failed", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(config); err != nil {
		h.Logger.Error("writing dashboard weather configuration failed", "error", err)
	}
}

func validDashboardNumber(value *float64) bool {
	return value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0)
}
