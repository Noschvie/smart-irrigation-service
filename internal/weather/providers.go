// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

// Settings are the weather settings of one fetch.
type Settings struct {
	Provider     string
	APIKey       string
	Latitude     float64
	Longitude    float64
	ForecastDays int // 1..5
}

const requestTimeout = 10 * time.Second

func (s *Service) getJSON(ctx context.Context, u string, timeout time.Duration, header http.Header, v any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	for k, vs := range header {
		req.Header[k] = vs
	}
	resp, err := s.client().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			// The URL may contain the API key.
			err = ue.Err
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v); err != nil {
		return fmt.Errorf("ungültige Antwort: %w", err)
	}
	return nil
}

// --- Open-Meteo ---

type omResponse struct {
	Timezone         string `json:"timezone"`
	UTCOffsetSeconds *int   `json:"utc_offset_seconds"`
	Current          struct {
		WeatherCode *float64 `json:"weather_code"`
		Temperature *float64 `json:"temperature_2m"`
		Humidity    *float64 `json:"relative_humidity_2m"`
		WindSpeed   *float64 `json:"wind_speed_10m"`
	} `json:"current"`
	Hourly struct {
		Time                     []string   `json:"time"`
		WeatherCode              []*float64 `json:"weather_code"`
		Temperature              []*float64 `json:"temperature_2m"`
		Humidity                 []*float64 `json:"relative_humidity_2m"`
		WindSpeed                []*float64 `json:"wind_speed_10m"`
		Precipitation            []*float64 `json:"precipitation"`
		PrecipitationProbability []*float64 `json:"precipitation_probability"`
		ET0                      []*float64 `json:"et0_fao_evapotranspiration"`
	} `json:"hourly"`
	Daily struct {
		Time          []string   `json:"time"`
		WeatherCode   []*float64 `json:"weather_code"`
		TempMax       []*float64 `json:"temperature_2m_max"`
		TempMin       []*float64 `json:"temperature_2m_min"`
		Precipitation []*float64 `json:"precipitation_sum"`
		WindSpeedMax  []*float64 `json:"wind_speed_10m_max"`
		RainProbMax   []*float64 `json:"precipitation_probability_max"`
	} `json:"daily"`
}

func num(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func at[T any](s []T, i int) (T, bool) {
	var zero T
	if i < 0 || i >= len(s) {
		return zero, false
	}
	return s[i], true
}

// window returns s[from:to] clamped like Array.prototype.slice.
func window[T any](s []T, from, to int) []T {
	from = max(0, min(from, len(s)))
	to = max(from, min(to, len(s)))
	return s[from:to]
}

func sum(s []*float64) float64 {
	var t float64
	for _, v := range s {
		t += num(v)
	}
	return t
}

// maxFinite is the maximum of the present values, 0 if none.
func maxFinite(s []*float64) float64 {
	m, found := 0.0, false
	for _, v := range s {
		if v != nil && (!found || *v > m) {
			m, found = *v, true
		}
	}
	return m
}

// probWindow is the maximum of the present probabilities and their number.
func probWindow(s []*float64) (float64, int) {
	m, n := 0.0, 0
	for _, v := range s {
		if v != nil {
			if n == 0 || *v > m {
				m = *v
			}
			n++
		}
	}
	return m, n
}

// location of the local times of the answer (timezone=auto).
func (r omResponse) location(fallback *time.Location) *time.Location {
	if r.Timezone != "" {
		if loc, err := time.LoadLocation(r.Timezone); err == nil {
			return loc
		}
	}
	if r.UTCOffsetSeconds != nil {
		return time.FixedZone("", *r.UTCOffsetSeconds)
	}
	return fallback
}

func (s *Service) fetchOpenMeteo(ctx context.Context, st Settings) (*Data, error) {
	q := url.Values{}
	q.Set("latitude", jsNumber(st.Latitude))
	q.Set("longitude", jsNumber(st.Longitude))
	q.Set("current", "weather_code,temperature_2m,relative_humidity_2m,wind_speed_10m")
	q.Set("hourly", "weather_code,temperature_2m,relative_humidity_2m,wind_speed_10m,precipitation,precipitation_probability,et0_fao_evapotranspiration")
	q.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,wind_speed_10m_max,precipitation_probability_max")
	// The water balance looks back up to seven times 24 hours (#115).
	q.Set("past_days", fmt.Sprint(appconfig.MaxEvapotranspirationDays))
	// One day more than the four rolling windows need, so that the fourth
	// window has 24 hours at any time of day (BE-09). dailyForecast keeps
	// the former number of days.
	q.Set("forecast_days", fmt.Sprint(max(st.ForecastDays+1, 5)))
	q.Set("timezone", "auto")
	var r omResponse
	if err := s.getJSON(ctx, s.OpenMeteoURL+"/v1/forecast?"+q.Encode(), requestTimeout, nil, &r); err != nil {
		return nil, err
	}
	if r.Current.Temperature == nil || r.Hourly.Time == nil || r.Hourly.Precipitation == nil || r.Hourly.PrecipitationProbability == nil {
		return nil, errors.New("Ungültige Open-Meteo-Antwort: Pflichtfelder fehlen")
	}
	now := s.now()
	loc := r.location(s.location())
	start := slices.IndexFunc(r.Hourly.Time, func(v string) bool {
		t, err := time.ParseInLocation("2006-01-02T15:04", v, loc)
		return err == nil && !t.Before(now)
	})
	hours := st.ForecastDays * 24
	forecast := window(r.Hourly.Precipitation, start, start+hours)
	if start < 0 || len(forecast) < hours || slices.Contains(forecast, nil) {
		return nil, errors.New("Ungültige Open-Meteo-Antwort: Niederschlagswerte fehlen")
	}

	probs := r.Hourly.PrecipitationProbability
	// The windows count hourly entries; Open-Meteo answers in steps of one
	// hour, so 24 entries are 24 hours also across a DST change.
	first, _ := time.ParseInLocation("2006-01-02T15:04", r.Hourly.Time[start], loc)
	var rainDays [4]float64
	periods := make([]Period, len(rainDays))
	for d := range rainDays {
		w := window(probs, start+24*d, start+24*(d+1))
		rainDays[d] = maxFinite(w)
		m, n := probWindow(w)
		periods[d] = newPeriod(first.Add(time.Duration(24*d)*time.Hour), n, m, s.location())
	}
	precip := r.Hourly.Precipitation
	next24 := sum(window(precip, start, start+24))
	// The history covers the two calendar days before today.
	midnight := max(0, slices.IndexFunc(r.Hourly.Time, func(v string) bool {
		return strings.HasPrefix(v, now.In(loc).Format("2006-01-02"))
	}))
	var water *waterSeries
	if r.Hourly.ET0 != nil {
		water = &waterSeries{start: first.Add(-time.Duration(start) * time.Hour), et0: r.Hourly.ET0, rain: precip}
	}

	code := int(num(r.Current.WeatherCode))
	info := wmo(code)
	cond, emoji := normalize(code, OpenMeteo)

	days := []Day{}
	today := now.In(s.location()).Format("2006-01-02")
	maxDays := max(st.ForecastDays+1, 4)
	for i, date := range r.Daily.Time {
		if date < today || len(days) == maxDays {
			continue
		}
		wc, _ := at(r.Daily.WeatherCode, i)
		tmin, _ := at(r.Daily.TempMin, i)
		tmax, _ := at(r.Daily.TempMax, i)
		ps, _ := at(r.Daily.Precipitation, i)
		wind, _ := at(r.Daily.WindSpeedMax, i)
		var probMax *float64
		if p, _ := at(r.Daily.RainProbMax, i); p != nil {
			v := roundJS(*p)
			probMax = &v
		}
		days = append(days, Day{
			Date:          date,
			TempMin:       round1(num(tmin)),
			TempMax:       round1(num(tmax)),
			Precipitation: round1(num(ps)),
			WindSpeedMax:  roundJS(num(wind)),
			WeatherCode:   int(num(wc)),
			Emoji:         wmo(int(num(wc))).icon,

			PrecipitationProbabilityMax: probMax,
		})
	}

	return &Data{
		Current: Current{
			Temperature: *r.Current.Temperature,
			Humidity:    num(r.Current.Humidity),
			Description: info.description,
			Icon:        info.icon,
			Code:        code,
			WindSpeed:   roundJS(num(r.Current.WindSpeed)),
			Condition:   cond,
			Emoji:       emoji,
		},
		Forecast: Forecast{
			RainProbability:      roundJS(rainDays[0]),
			WillRain:             rainDays[0] >= 50,
			RainAmountNext24h:    round1(next24),
			RainAmountForecastMm: sum(forecast),
			Daily:                []float64{roundJS(rainDays[0]), roundJS(rainDays[1]), roundJS(rainDays[2]), roundJS(rainDays[3])},
			DailyPeriods:         periods,
		},
		// As the Node backend: yesterday and the two past days.
		History: &History{
			RainLast24h: round1(sum(window(precip, midnight-24, midnight))),
			RainLast48h: round1(sum(window(precip, midnight-48, midnight))),
		},
		ForecastHourly: &Hourly{
			Time:                     window(r.Hourly.Time, start, start+24),
			Temperature:              window(r.Hourly.Temperature, start, start+24),
			Humidity:                 window(r.Hourly.Humidity, start, start+24),
			WindSpeed:                window(r.Hourly.WindSpeed, start, start+24),
			Precipitation:            window(r.Hourly.Precipitation, start, start+24),
			PrecipitationProbability: window(r.Hourly.PrecipitationProbability, start, start+24),
			WeatherCode:              window(r.Hourly.WeatherCode, start, start+24),
		},
		DailyForecast: &days,
		Location:      s.locationName(ctx, st.Latitude, st.Longitude),
		Timestamp:     isoTime(now),
		Provider:      OpenMeteo,
		water:         water,
	}, nil
}

// --- OpenWeatherMap ---

type owmWeather struct {
	ID          *float64 `json:"id"`
	Main        string   `json:"main"`
	Description *string  `json:"description"`
}

type owmCurrent struct {
	Weather []owmWeather `json:"weather"`
	Main    struct {
		Temp     *float64 `json:"temp"`
		Humidity *float64 `json:"humidity"`
	} `json:"main"`
	Wind struct {
		Speed *float64 `json:"speed"`
	} `json:"wind"`
	Name string `json:"name"`
}

type owmForecast struct {
	List []struct {
		Dt      *float64     `json:"dt"`
		Pop     *float64     `json:"pop"`
		Weather []owmWeather `json:"weather"`
		Rain    struct {
			H3 *float64 `json:"3h"`
		} `json:"rain"`
		Snow struct {
			H3 *float64 `json:"3h"`
		} `json:"snow"`
	} `json:"list"`
}

func (s *Service) fetchOpenWeatherMap(ctx context.Context, st Settings) (*Data, error) {
	if st.APIKey == "" {
		return nil, errors.New("OpenWeatherMap API Key fehlt")
	}
	q := url.Values{}
	q.Set("lat", jsNumber(st.Latitude))
	q.Set("lon", jsNumber(st.Longitude))
	q.Set("appid", st.APIKey)
	q.Set("units", "metric")
	q.Set("lang", "de")
	var cur owmCurrent
	if err := s.getJSON(ctx, s.OpenWeatherMapURL+"/data/2.5/weather?"+q.Encode(), requestTimeout, nil, &cur); err != nil {
		return nil, err
	}
	if cur.Main.Temp == nil {
		return nil, errors.New("Ungültige OpenWeatherMap-Antwort: aktuelle Temperatur fehlt")
	}
	// The legacy values use the entries of the configured days; at least
	// three days are fetched for the three rolling windows (BE-09).
	legacy := min(st.ForecastDays*8, 40)
	q.Set("cnt", fmt.Sprint(max(legacy, 24)))
	var fc owmForecast
	if err := s.getJSON(ctx, s.OpenWeatherMapURL+"/data/2.5/forecast?"+q.Encode(), requestTimeout, nil, &fc); err != nil {
		return nil, err
	}
	if len(fc.List) == 0 {
		return nil, errors.New("Ungültige OpenWeatherMap-Antwort: Niederschlagsprognose fehlt")
	}
	for _, it := range fc.List {
		if it.Dt == nil {
			return nil, errors.New("Ungültige OpenWeatherMap-Antwort: Forecast-Zeitstempel fehlen")
		}
	}

	now := s.now()
	in24h := now.Add(24 * time.Hour)
	end := now.Add(time.Duration(st.ForecastDays) * 24 * time.Hour)
	var maxProb, next24, total float64
	willRain := false
	for _, it := range fc.List[:min(legacy, len(fc.List))] {
		if it.Pop != nil && *it.Pop != 0 {
			maxProb = math.Max(maxProb, *it.Pop*100)
		}
		if len(it.Weather) > 0 && it.Weather[0].Main == "Rain" {
			willRain = true
		}
		t := time.UnixMilli(int64(*it.Dt * 1000))
		if !t.Before(now) && !t.After(end) {
			amount := num(it.Rain.H3) + num(it.Snow.H3)
			total += amount
			if !t.After(in24h) {
				next24 += amount
			}
		}
	}

	// Three rolling windows from now; an entry belongs to the window of its
	// time and stands for three hours.
	start := now.Truncate(time.Second)
	periods := make([]Period, 3)
	for d := range periods {
		from := start.Add(time.Duration(24*d) * time.Hour)
		to := from.Add(24 * time.Hour)
		m, n := 0.0, 0
		for _, it := range fc.List {
			t := time.UnixMilli(int64(*it.Dt * 1000))
			if it.Pop == nil || t.Before(from) || !t.Before(to) {
				continue
			}
			if n == 0 || *it.Pop*100 > m {
				m = *it.Pop * 100
			}
			n++
		}
		periods[d] = newPeriod(from, min(3*n, 24), m, s.location())
	}

	c := Current{Temperature: *cur.Main.Temp, Humidity: num(cur.Main.Humidity), Icon: "❓",
		WindSpeed: roundJS(num(cur.Wind.Speed) * 3.6)}
	if len(cur.Weather) > 0 {
		w := cur.Weather[0]
		c.Code = int(num(w.ID))
		if w.Description != nil {
			c.Description = *w.Description
		}
		c.Icon = owmIcon(c.Code)
	}
	c.Condition, c.Emoji = normalize(c.Code, OpenWeatherMap)
	location := cur.Name
	if location == "" {
		location = "Standort"
	}
	s.logger().Info("weather updated", "provider", OpenWeatherMap, "temperature", c.Temperature, "rain_probability", roundJS(maxProb))
	return &Data{
		Current: c,
		Forecast: Forecast{
			RainProbability:      roundJS(maxProb),
			WillRain:             willRain,
			RainAmountNext24h:    round1(next24),
			RainAmountForecastMm: total,
			Daily:                []float64{roundJS(maxProb), 0, 0},
			DailyPeriods:         periods,
		},
		Location:  location,
		Timestamp: isoTime(now),
		Provider:  OpenWeatherMap,
	}, nil
}

// --- Reverse geocoding (Nominatim) ---

const (
	geoTTL     = 7 * 24 * time.Hour
	geoTimeout = 5 * time.Second
)

type geoEntry struct {
	name    string
	expires time.Time
}

// locationName returns the place of a location, cached for seven days per
// coordinates rounded to four decimals; "Standort" if it is unknown.
func (s *Service) locationName(ctx context.Context, lat, lon float64) string {
	key := fmt.Sprintf("%.4f,%.4f", lat, lon)
	now := s.now()
	s.mu.Lock()
	e, ok := s.geo[key]
	s.mu.Unlock()
	if ok && e.expires.After(now) {
		return e.name
	}
	name := "Standort"
	q := url.Values{}
	q.Set("lat", jsNumber(lat))
	q.Set("lon", jsNumber(lon))
	q.Set("format", "json")
	q.Set("accept-language", "de")
	var r struct {
		Address map[string]any `json:"address"`
	}
	err := s.getJSON(ctx, s.NominatimURL+"/reverse?"+q.Encode(), geoTimeout,
		http.Header{"User-Agent": {"LoxBerry-Irrigation"}}, &r)
	if err != nil {
		s.logger().Warn("reverse geocoding failed, using default", "error", err)
	} else {
		for _, k := range []string{"city", "town", "village", "suburb"} {
			if v, _ := r.Address[k].(string); v != "" {
				name = v
				break
			}
		}
	}
	s.mu.Lock()
	if s.geo == nil {
		s.geo = map[string]geoEntry{}
	}
	s.geo[key] = geoEntry{name: name, expires: now.Add(geoTTL)}
	s.mu.Unlock()
	return name
}
