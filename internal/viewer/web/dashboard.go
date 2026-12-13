// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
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

// dashboardWeatherConfig exposes the rain threshold, forecast horizon and
// moisture switch to GUI users. The backend's public configuration is fetched
// server-side because irrigation-users may not read the full setup.
func (h *handler) dashboardWeatherConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	target, err := dashboardConfigURL(h.BackendURL)
	if err != nil {
		h.Logger.Error("dashboard weather configuration URL is invalid", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), dashboardConfigTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		h.Logger.Error("creating dashboard weather configuration request failed", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	client := &http.Client{
		Timeout: dashboardConfigTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		h.Logger.Error("loading dashboard weather configuration failed", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		h.Logger.Error("dashboard weather configuration request returned an error", "status", response.StatusCode)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		h.Logger.Error("reading dashboard weather configuration failed", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	var config dashboardBackendConfig
	if err := json.Unmarshal(body, &config); err != nil {
		h.Logger.Error("decoding dashboard weather configuration failed", "error", err)
		writeAPIError(w, r, http.StatusBadGateway, "api.error.backend", h.Logger)
		return
	}
	threshold := config.Weather.Rain.ThresholdMm
	if threshold == nil {
		threshold = config.Weather.RainAmountThreshold
	}
	if !validDashboardNumber(threshold) {
		threshold = nil
	}
	days := config.Weather.Rain.ForecastDays
	if !validDashboardNumber(days) || *days < 1 || *days > 5 || math.Trunc(*days) != *days {
		days = nil
	}
	if threshold != nil && *threshold < 0 {
		threshold = nil
	}
	moistureEnabled := true
	if config.Moisture.Enabled != nil {
		moistureEnabled = *config.Moisture.Enabled
	}
	if err := json.NewEncoder(w).Encode(map[string]any{
		"rainThresholdMm": threshold,
		"forecastDays":    days,
		"moistureEnabled": moistureEnabled,
	}); err != nil {
		h.Logger.Error("writing dashboard weather configuration failed", "error", err)
	}
}

func dashboardConfigURL(backendURL string) (string, error) {
	target, err := url.Parse(backendURL)
	if err != nil || target.Host == "" || target.User != nil ||
		(target.Scheme != "http" && target.Scheme != "https") ||
		target.RawQuery != "" || target.ForceQuery || target.Fragment != "" ||
		strings.ContainsAny(backendURL, "?#") ||
		(target.Path != "" && target.Path != "/") {
		return "", errors.New("backend URL must be an HTTP(S) origin")
	}
	target.Path = "/api/settings/config"
	return target.String(), nil
}

func validDashboardNumber(value *float64) bool {
	return value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0)
}
