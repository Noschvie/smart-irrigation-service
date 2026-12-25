// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package api

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
	"github.com/Noschvie/smart-irrigation-service/internal/weather"
)

// The weather factor of the durations (#115).

// parseEvapotranspiration reads the settings of POST /api/settings/config;
// all four values are required.
func parseEvapotranspiration(raw any) (appconfig.Evapotranspiration, error) {
	m, _ := raw.(map[string]any)
	enabled, ok := m["enabled"].(bool)
	if !ok {
		return appconfig.Evapotranspiration{}, errors.New("enabled muss ein Boolean sein")
	}
	whole := func(key string) int {
		if v, ok := m[key].(float64); ok && v == math.Trunc(v) && math.Abs(v) < 1e6 {
			return int(v)
		}
		return -1 // refused by Validate
	}
	reference, _ := m["referenceMm"].(float64)
	e := appconfig.Evapotranspiration{Enabled: enabled, Days: whole("days"), ReferenceMm: reference, MaxPercent: whole("maxPercent")}
	return e, e.Validate()
}

type irrigationFactorView struct {
	Enabled      bool        `json:"enabled"`
	Factor       float64     `json:"factor"`
	Percentage   float64     `json:"percentage"`
	Source       string      `json:"source"`
	Fallback     *string     `json:"fallback"`
	SeasonFactor float64     `json:"seasonFactor"`
	Balance      balanceView `json:"balance"`
}

// balanceView shows the balance also while the weather factor is switched
// off, so that it can be judged before; without data its values are null.
type balanceView struct {
	Available            bool     `json:"available"`
	Reason               *string  `json:"reason"`
	Days                 int      `json:"days"`
	ReferenceMm          float64  `json:"referenceMm"`
	MaxPercent           int      `json:"maxPercent"`
	From                 *string  `json:"from"`
	To                   *string  `json:"to"`
	EvapotranspirationMm *float64 `json:"evapotranspirationMm"`
	RainMm               *float64 `json:"rainMm"`
	Factor               *float64 `json:"factor"`
}

func stringOrNil(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func (s *server) irrigationFactor(w http.ResponseWriter, r *http.Request) {
	st, err := s.Irrigation.CurrentFactorStatus(r.Context())
	if err != nil {
		s.internalError(w, r, err, false)
		return
	}
	b := balanceView{Available: st.Balance.Available, Reason: stringOrNil(st.Balance.Reason),
		Days: st.Settings.Days, ReferenceMm: st.Settings.ReferenceMm, MaxPercent: st.Settings.MaxPercent}
	if b.Available {
		round := func(v float64) *float64 { v = math.Round(v*100) / 100; return &v }
		instant := func(t time.Time) *string { v := t.In(s.Location).Format(time.RFC3339); return &v }
		b.From, b.To = instant(st.Balance.From), instant(st.Balance.To)
		b.EvapotranspirationMm, b.RainMm, b.Factor = round(st.Balance.ET0Mm), round(st.Balance.RainMm), round(st.Balance.Factor)
	}
	writeJSON(w, http.StatusOK, irrigationFactorView{
		Enabled: st.Settings.Enabled, Factor: math.Round(st.Value*100) / 100, Percentage: float64(roundJS(st.Value * 100)),
		Source: st.Source, Fallback: stringOrNil(st.Fallback), SeasonFactor: st.Season, Balance: b,
	})
}

// referenceEvapotranspiration suggests the reference value for the location
// of the query or, without one, the saved location.
func (s *server) referenceEvapotranspiration(w http.ResponseWriter, r *http.Request) {
	loc := s.Config.Get().Weather.Location
	lat, lon := loc.Latitude, loc.Longitude
	if q := r.URL.Query(); q.Has("latitude") || q.Has("longitude") {
		var latErr, lonErr error
		lat, latErr = strconv.ParseFloat(q.Get("latitude"), 64)
		lon, lonErr = strconv.ParseFloat(q.Get("longitude"), 64)
		if latErr != nil || lonErr != nil {
			failure(w, http.StatusBadRequest, weather.ErrCoordinates.Error())
			return
		}
	}
	ref, err := s.Weather.ReferenceEvapotranspiration(r.Context(), lat, lon)
	switch {
	case errors.Is(err, weather.ErrCoordinates):
		failure(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		s.Logger.Error("reference evapotranspiration", "error", err)
		failure(w, http.StatusBadGateway, "Referenzwert konnte nicht abgerufen werden")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "referenceMm": ref.Mm,
		"fromYear": ref.FromYear, "toYear": ref.ToYear})
}
