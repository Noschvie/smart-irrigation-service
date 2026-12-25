// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package weather

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

// waterSeries are the hourly evapotranspiration and precipitation of a
// forecast answer including the past days. Value i is the sum of the hour
// that ends at start plus i hours; nil is a missing value.
type waterSeries struct {
	start time.Time
	et0   []*float64
	rain  []*float64
}

// Reasons of Balance.Reason if the balance is not available. The values are
// stable API.
const (
	BalanceProvider   = "provider"   // the provider delivers no evapotranspiration
	BalanceNoData     = "no_data"    // no successful weather update yet
	BalanceStaleData  = "stale_data" // the last update is older than OutageGrace
	BalanceIncomplete = "incomplete" // values are missing in the period
)

// Balance is the water demand of the last days (#115): evapotranspiration
// minus rain, related to the reference demand of the same period.
type Balance struct {
	Available bool
	Reason    string // why it is not available
	// From and To limit the period, To is the last full hour.
	From, To time.Time
	ET0Mm    float64
	RainMm   float64
	// Factor is limited to 0..MaxPercent only after the sums, so that
	// heavy rain counts over the whole period.
	Factor float64
}

// Balance returns the water balance of the last c.Days times 24 hours from
// the cached weather data. It never fetches.
func (s *Service) Balance(c appconfig.Evapotranspiration) Balance {
	now := s.now()
	s.mu.Lock()
	d, last := s.cache, s.lastSuccess
	s.mu.Unlock()
	switch {
	case d == nil || last.IsZero():
		return Balance{Reason: BalanceNoData}
	case now.Sub(last) >= OutageGrace:
		return Balance{Reason: BalanceStaleData}
	case d.water == nil:
		return Balance{Reason: BalanceProvider}
	}
	return d.water.balance(now, c)
}

func (w *waterSeries) balance(now time.Time, c appconfig.Evapotranspiration) Balance {
	hours := c.Days * 24
	end := int(now.Sub(w.start)/time.Hour) + 1 // exclusive
	et0, rain := window(w.et0, end-hours, end), window(w.rain, end-hours, end)
	if now.Before(w.start) || len(et0) < hours || len(rain) < hours {
		return Balance{Reason: BalanceIncomplete}
	}
	for i := range hours {
		if et0[i] == nil || rain[i] == nil {
			return Balance{Reason: BalanceIncomplete}
		}
	}
	to := w.start.Add(time.Duration(end-1) * time.Hour)
	b := Balance{Available: true, From: to.Add(-time.Duration(hours) * time.Hour), To: to, ET0Mm: sum(et0), RainMm: sum(rain)}
	b.Factor = (b.ET0Mm - b.RainMm) / (c.ReferenceMm * float64(c.Days))
	// Whole percent, so that the shown factor is the one applied.
	b.Factor = math.Round(max(0, min(b.Factor, float64(c.MaxPercent)/100))*100) / 100
	return b
}

// --- Reference value ---

// Reference is the mean daily evapotranspiration of the summer months at a
// location, the suggestion for appconfig.Evapotranspiration.ReferenceMm.
type Reference struct {
	Mm       float64
	FromYear int
	ToYear   int
}

const (
	referenceYears = 5
	// The archive lags some days behind (ERA5: five).
	archiveDelay = 7 * 24 * time.Hour
	// Of the 92 days per summer nearly all must have a value.
	minReferenceDays = referenceYears * 85
)

// ErrCoordinates: latitude or longitude is out of range.
var ErrCoordinates = errors.New("Ungültige Koordinaten")

// ReferenceEvapotranspiration reads the mean of June to August of the last
// five complete summers from the Open-Meteo archive.
func (s *Service) ReferenceEvapotranspiration(ctx context.Context, lat, lon float64) (Reference, error) {
	if !validCoordinates(lat, lon) {
		return Reference{}, ErrCoordinates
	}
	year := s.now().UTC().Add(-archiveDelay).Year()
	if s.now().UTC().Add(-archiveDelay).Month() < time.September {
		year--
	}
	ref := Reference{FromYear: year - referenceYears + 1, ToYear: year}
	q := url.Values{}
	q.Set("latitude", jsNumber(lat))
	q.Set("longitude", jsNumber(lon))
	q.Set("start_date", fmt.Sprintf("%d-06-01", ref.FromYear))
	q.Set("end_date", fmt.Sprintf("%d-08-31", ref.ToYear))
	q.Set("daily", "et0_fao_evapotranspiration")
	q.Set("timezone", "auto")
	var r struct {
		Daily struct {
			Time []string   `json:"time"`
			ET0  []*float64 `json:"et0_fao_evapotranspiration"`
		} `json:"daily"`
	}
	if err := s.getJSON(ctx, s.OpenMeteoArchiveURL+"/v1/archive?"+q.Encode(), requestTimeout, nil, &r); err != nil {
		return Reference{}, err
	}
	total, days := 0.0, 0
	for i, date := range r.Daily.Time {
		day, err := time.Parse("2006-01-02", date)
		v, _ := at(r.Daily.ET0, i)
		if err != nil || v == nil || day.Month() < time.June || day.Month() > time.August {
			continue
		}
		total += *v
		days++
	}
	if days < minReferenceDays {
		return Reference{}, errors.New("Das Archiv enthält zu wenige Verdunstungswerte")
	}
	ref.Mm = round1(total / float64(days))
	return ref, nil
}
