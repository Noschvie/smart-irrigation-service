// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/appconfig"
)

// now of the recorded answers in testdata: 2026-06-10 12:00 in Vienna.
var testNow = time.Date(2026, 6, 10, 10, 0, 0, 0, time.UTC)

type fakeProviders struct {
	mu       sync.Mutex
	fail     bool
	requests []string
	files    map[string][]byte // replaces a file of testdata
}

func (f *fakeProviders) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		fail := f.fail
		f.requests = append(f.requests, r.URL.Path+"?"+r.URL.RawQuery)
		f.mu.Unlock()
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		var file string
		switch r.URL.Path {
		case "/v1/forecast":
			file = "open-meteo.json"
		case "/data/2.5/weather":
			file = "owm-weather.json"
		case "/data/2.5/forecast":
			file = "owm-forecast.json"
		case "/reverse":
			if r.Header.Get("User-Agent") != "LoxBerry-Irrigation" {
				t.Errorf("geocoding User-Agent %q", r.Header.Get("User-Agent"))
			}
			_, _ = w.Write([]byte(`{"address":{"town":"Testdorf","country":"Österreich"}}`))
			return
		default:
			http.NotFound(w, r)
			return
		}
		f.mu.Lock()
		b, ok := f.files[file]
		f.mu.Unlock()
		if !ok {
			var err error
			if b, err = os.ReadFile("testdata/" + file); err != nil {
				t.Fatal(err)
			}
		}
		_, _ = w.Write(b)
	})
}

type memLog struct {
	mu   sync.Mutex
	rows int
}

func (m *memLog) WriteWeatherLog(context.Context, float64, float64, float64, float64, string) error {
	m.mu.Lock()
	m.rows++
	m.mu.Unlock()
	return nil
}

func newTestService(t *testing.T, cfg appconfig.Config) (*Service, *fakeProviders, *time.Time, *memLog) {
	t.Helper()
	fp := &fakeProviders{}
	srv := httptest.NewServer(fp.handler(t))
	t.Cleanup(srv.Close)
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	now := testNow
	log := &memLog{}
	s := NewService(func() appconfig.Config { return cfg })
	s.OpenMeteoURL, s.OpenWeatherMapURL, s.NominatimURL = srv.URL, srv.URL, srv.URL
	s.Now = func() time.Time { return now }
	s.Location = loc
	s.Log = log
	return s, fp, &now, log
}

func config(provider string) appconfig.Config {
	c := appconfig.Default()
	c.Initialized = true
	c.Weather.Provider = provider
	c.Weather.APIKey = "secret-key"
	c.Weather.Location = appconfig.Location{Latitude: 48.2, Longitude: 16.38}
	return c
}

func TestOpenMeteoParse(t *testing.T) {
	s, fp, _, log := newTestService(t, config(OpenMeteo))
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	if !strings.Contains(fp.requests[0], "forecast_days=5") || !strings.Contains(fp.requests[0], "past_days=7") ||
		!strings.Contains(fp.requests[0], "precipitation_probability_max") {
		t.Errorf("request %s", fp.requests[0])
	}
	c := d.Current
	if c.Temperature != 21.4 || c.Humidity != 55 || c.WindSpeed != 12 || c.Code != 2 ||
		c.Description != "Teilweise bewölkt" || c.Condition != "partly_cloudy" || c.Emoji != "⛅" {
		t.Errorf("current %+v", c)
	}
	f := d.Forecast
	if f.RainAmountForecastMm != 2 || f.RainAmountNext24h != 2 || f.RainProbability != 70 || !f.WillRain {
		t.Errorf("forecast %+v", f)
	}
	if want := []float64{70, 40, 5, 5}; !equal(f.Daily, want) {
		t.Errorf("daily %v, want %v", f.Daily, want)
	}
	if d.History.RainLast24h != 2.4 || d.History.RainLast48h != 7.2 {
		t.Errorf("history %+v", d.History)
	}
	h := d.ForecastHourly
	if len(h.Time) != 24 || h.Time[0] != "2026-06-10T12:00" || len(h.Precipitation) != 24 {
		t.Errorf("hourly from %v (%d)", h.Time[:1], len(h.Time))
	}
	days := *d.DailyForecast
	if len(days) != 4 || days[0].Date != "2026-06-10" || days[0].TempMax != 23 || days[0].Emoji != "🌧️" {
		t.Errorf("daily forecast %+v", days)
	}
	if d.Location != "Testdorf" || d.Provider != OpenMeteo || d.Timestamp != "2026-06-10T10:00:00.000Z" {
		t.Errorf("location %q provider %q timestamp %q", d.Location, d.Provider, d.Timestamp)
	}
	if log.rows != 1 {
		t.Errorf("weather_log rows %d", log.rows)
	}
	// JSON shape as the Node backend.
	b, _ := json.Marshal(d)
	for _, k := range []string{`"forecastHourly":{"time":[`, `"dailyForecast":[{"date":"2026-06-10"`, `"history":{"rainLast24h":2.4`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("JSON lacks %s", k)
		}
	}
}

func TestOpenMeteoForecastDays(t *testing.T) {
	cfg := config(OpenMeteo)
	cfg.Weather.Rain.ForecastDays = 2
	s, fp, _, _ := newTestService(t, cfg)
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatal("no data")
	}
	if !strings.Contains(fp.requests[0], "forecast_days=5") {
		t.Errorf("request %s", fp.requests[0])
	}
	// Two days from now: the rain of today and tomorrow 03:00 (2.0 mm),
	// nothing more in the recorded answer.
	if d.Forecast.RainAmountForecastMm != 2 {
		t.Errorf("rain over two days %v", d.Forecast.RainAmountForecastMm)
	}
}

func TestOpenWeatherMapParse(t *testing.T) {
	s, fp, _, _ := newTestService(t, config(OpenWeatherMap))
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	if !strings.Contains(fp.requests[1], "cnt=24") || !strings.Contains(fp.requests[1], "appid=secret-key") {
		t.Errorf("forecast request %s", fp.requests[1])
	}
	c := d.Current
	if c.Temperature != 3.5 || c.Humidity != 87 || c.WindSpeed != 9 || c.Code != 500 ||
		c.Description != "leichter Regen" || c.Icon != "🌧️" || c.Condition != "rain" {
		t.Errorf("current %+v", c)
	}
	f := d.Forecast
	if f.RainProbability != 65 || !f.WillRain || f.RainAmountNext24h != 1.9 || f.RainAmountForecastMm != 1.85 {
		t.Errorf("forecast %+v", f)
	}
	if d.History != nil || d.ForecastHourly != nil || d.DailyForecast != nil || d.Location != "Wien" {
		t.Errorf("OpenWeatherMap extras %+v", d)
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), "history") || strings.Contains(string(b), "dailyForecast") {
		t.Errorf("JSON %s", b)
	}
}

func TestOpenWeatherMapWithoutKey(t *testing.T) {
	cfg := config(OpenWeatherMap)
	cfg.Weather.APIKey = ""
	s, _, _, _ := newTestService(t, cfg)
	if d := s.Fetch(context.Background()); d != nil {
		t.Fatal("data without API key")
	}
	if st := s.Status(); st.LastError == nil || *st.LastError != "OpenWeatherMap API Key fehlt" {
		t.Errorf("status %+v", st)
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEvaluateBoundaries(t *testing.T) {
	w := appconfig.Default().Weather // 2 mm, 1 day, 5 °C
	data := func(rain, temp float64) *Data {
		return &Data{Current: Current{Temperature: temp}, Forecast: Forecast{RainAmountForecastMm: rain}}
	}
	tests := []struct {
		name   string
		w      func(appconfig.Weather) appconfig.Weather
		d      *Data
		reason string
	}{
		{"dry and warm", nil, data(1.99, 20), ""},
		{"rain equal threshold blocks", nil, data(2, 20), "rain"},
		{"rain above threshold", nil, data(5, 20), "rain"},
		{"temperature equal minimum allowed", nil, data(0, 5), ""},
		{"temperature below minimum", nil, data(0, 4.9), "temperature"},
		{"rain checked before frost", nil, data(3, 0), "rain"},
		{"threshold 0 blocks always", func(w appconfig.Weather) appconfig.Weather { w.Rain.ThresholdMm = 0; return w }, data(0, 20), "rain"},
		{"days not whole", func(w appconfig.Weather) appconfig.Weather { w.Rain.ForecastDays = 1.5; return w }, data(0, 20), "invalid"},
		{"days above 5", func(w appconfig.Weather) appconfig.Weather { w.Rain.ForecastDays = 6; return w }, data(0, 20), "invalid"},
		{"negative threshold", func(w appconfig.Weather) appconfig.Weather { w.Rain.ThresholdMm = -1; return w }, data(0, 20), "invalid"},
		{"invalid settings before invalid data", func(w appconfig.Weather) appconfig.Weather { w.Rain.ForecastDays = 0; return w }, data(math.NaN(), 20), "invalid"},
		{"rain not finite", nil, data(math.NaN(), 20), "invalid_data"},
		{"temperature not finite", nil, data(0, math.Inf(-1)), "invalid_data"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cw := w
			if tc.w != nil {
				cw = tc.w(w)
			}
			r := Evaluate(cw, tc.d)
			if r.Reason != tc.reason || r.Allowed != (tc.reason == "") {
				t.Errorf("Evaluate = %+v, want reason %q", r, tc.reason)
			}
		})
	}
}

func TestCacheOutageAndStatus(t *testing.T) {
	s, fp, now, _ := newTestService(t, config(OpenMeteo))
	ctx := context.Background()
	if st := s.Status(); st.Status != "unavailable" || st.WeatherServiceAvailable {
		t.Errorf("before first fetch: %+v", st)
	}
	if s.Fetch(ctx) == nil {
		t.Fatal("no data")
	}
	n := len(fp.requests)
	s.Fetch(ctx)
	if len(fp.requests) != n {
		t.Errorf("second fetch within %s not from cache", CacheTTL)
	}
	st := s.Status()
	// 2.0 mm in the forecast >= threshold 2 mm: blocked.
	if st.Status != "healthy" || !st.WeatherServiceAvailable || st.AutomaticIrrigation != "blocked" || st.AutomaticIrrigationAllowed {
		t.Errorf("healthy: %+v", st)
	}

	// Provider fails: cached data are returned, status degraded.
	fp.mu.Lock()
	fp.fail = true
	fp.mu.Unlock()
	*now = now.Add(30 * time.Minute)
	if s.Fetch(ctx) == nil {
		t.Error("cached data not returned on failure")
	}
	st = s.Status()
	if st.Status != "degraded" || !st.WeatherServiceAvailable || st.LastError == nil || st.FailureDurationMinutes != 30 {
		t.Errorf("degraded: %+v", st)
	}
	// Two hours after the last success: suspended.
	*now = testNow.Add(OutageGrace)
	s.Fetch(ctx)
	st = s.Status()
	if st.Status != "suspended" || st.WeatherServiceAvailable || st.AutomaticIrrigation != "suspended" {
		t.Errorf("suspended: %+v", st)
	}
	if skip, _ := s.Check(ctx); !skip {
		t.Error("Check allows watering without current weather data")
	}

	s.ClearCache()
	if st := s.Status(); st.Status != "unavailable" || st.LastSuccessfulUpdate != nil {
		t.Errorf("after clear: %+v", st)
	}
}

func TestCheck(t *testing.T) {
	// OpenWeatherMap answer: 1.85 mm < 2 mm, but 3.5 °C < 5 °C.
	s, _, _, _ := newTestService(t, config(OpenWeatherMap))
	skip, detail := s.Check(context.Background())
	if !skip || !strings.Contains(detail, "Temperatur 3.5") {
		t.Errorf("Check = %v %q", skip, detail)
	}

	cfg := config(OpenWeatherMap)
	cfg.Weather.Temperature.MinimumCelsius = 3
	s, _, _, _ = newTestService(t, cfg)
	if skip, detail := s.Check(context.Background()); skip {
		t.Errorf("Check skips: %s", detail)
	}

	cfg.Initialized = false
	s, _, _, _ = newTestService(t, cfg)
	if skip, _ := s.Check(context.Background()); !skip {
		t.Error("Check allows watering before the setup")
	}
	if st := s.Status(); st.Status != "unavailable" {
		t.Errorf("status before setup %+v", st)
	}
}

// --- BE-12: reasons of the weather decision ---

func ptrEq(p *float64, want float64) bool { return p != nil && *p == want }

// TestStatusRestrictionRules: the Open-Meteo answer has 2.0 mm rain in the
// forecast and 21.4 °C.
func TestStatusRestrictionRules(t *testing.T) {
	tests := []struct {
		name       string
		mod        func(*appconfig.Config)
		reason     string
		automation string
	}{
		{"rain equal threshold", nil, ReasonRain, "blocked"},
		{"rain below threshold", func(c *appconfig.Config) { c.Weather.Rain.ThresholdMm = 2.01 }, ReasonNone, "allowed"},
		{"temperature equal minimum", func(c *appconfig.Config) {
			c.Weather.Rain.ThresholdMm = 5
			c.Weather.Temperature.MinimumCelsius = 21.4
		}, ReasonNone, "allowed"},
		{"temperature below minimum", func(c *appconfig.Config) {
			c.Weather.Rain.ThresholdMm = 5
			c.Weather.Temperature.MinimumCelsius = 21.5
		}, ReasonTemperature, "blocked"},
		{"rain before temperature", func(c *appconfig.Config) { c.Weather.Temperature.MinimumCelsius = 30 }, ReasonRain, "blocked"},
		{"days not whole", func(c *appconfig.Config) { c.Weather.Rain.ForecastDays = 1.5 }, ReasonInvalidSettings, "suspended"},
		{"negative threshold", func(c *appconfig.Config) { c.Weather.Rain.ThresholdMm = -1 }, ReasonInvalidSettings, "suspended"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config(OpenMeteo)
			if tc.mod != nil {
				tc.mod(&cfg)
			}
			s, _, _, _ := newTestService(t, cfg)
			if s.Fetch(context.Background()) == nil {
				t.Fatal("no data")
			}
			st := s.Status()
			r := st.Restriction
			if r.Reason != tc.reason || st.AutomaticIrrigation != tc.automation ||
				st.AutomaticIrrigationAllowed != (tc.reason == ReasonNone) || !st.WeatherServiceAvailable {
				t.Errorf("status %+v, want reason %s / %s", st, tc.reason, tc.automation)
			}
			if !ptrEq(r.RainForecastMm, 2) || !ptrEq(r.TemperatureCelsius, 21.4) ||
				!ptrEq(r.RainThresholdMm, cfg.Weather.Rain.ThresholdMm) ||
				!ptrEq(r.ForecastDays, cfg.Weather.Rain.ForecastDays) ||
				!ptrEq(r.MinimumTemperatureCelsius, cfg.Weather.Temperature.MinimumCelsius) {
				t.Errorf("values %+v", r)
			}
		})
	}
}

func TestStatusRestrictionAvailability(t *testing.T) {
	cfg := config(OpenMeteo)
	cfg.Weather.Rain.ThresholdMm = 5 // allowed with current data
	s, fp, now, _ := newTestService(t, cfg)
	ctx := context.Background()

	r := s.Status().Restriction
	if r.Reason != ReasonNoData || r.StaleAfter != nil || r.RainForecastMm != nil || r.TemperatureCelsius != nil ||
		!ptrEq(r.RainThresholdMm, 5) || r.OutageGraceMinutes != 120 {
		t.Errorf("before first fetch %+v", r)
	}
	fp.mu.Lock()
	fp.fail = true
	fp.mu.Unlock()
	s.Fetch(ctx)
	if st := s.Status(); st.Restriction.Reason != ReasonNoData || st.LastError == nil || st.AutomaticIrrigation != "suspended" {
		t.Errorf("failure without data %+v", st)
	}
	fp.mu.Lock()
	fp.fail = false
	fp.mu.Unlock()
	if s.Fetch(ctx) == nil {
		t.Fatal("no data")
	}
	st := s.Status()
	if st.Restriction.Reason != ReasonNone || st.Restriction.StaleAfter == nil ||
		*st.Restriction.StaleAfter != "2026-06-10T12:00:00.000Z" || st.AutomaticIrrigation != "allowed" {
		t.Errorf("fresh %+v", st)
	}

	// The two-hour limit: one second before it the data are current.
	*now = testNow.Add(OutageGrace - time.Second)
	if st := s.Status(); st.Restriction.Reason != ReasonNone || !st.WeatherServiceAvailable {
		t.Errorf("just before the limit %+v", st)
	}
	*now = testNow.Add(OutageGrace)
	st = s.Status()
	r = st.Restriction
	if r.Reason != ReasonStaleData || st.WeatherServiceAvailable || st.AutomaticIrrigation != "suspended" ||
		r.RainForecastMm != nil || r.TemperatureCelsius != nil || *r.StaleAfter != "2026-06-10T12:00:00.000Z" ||
		*st.LastSuccessfulUpdate != "2026-06-10T10:00:00.000Z" {
		t.Errorf("at the limit %+v", st)
	}

	s.ClearCache()
	if r := s.Status().Restriction; r.Reason != ReasonNoData || r.StaleAfter != nil {
		t.Errorf("after clear %+v", r)
	}
}

func TestStatusRestrictionSetupIncomplete(t *testing.T) {
	cfg := config(OpenMeteo)
	cfg.Weather.Rain.ThresholdMm = 5
	cfg.Initialized = false
	s, _, _, _ := newTestService(t, cfg)
	s.Fetch(context.Background())
	st := s.Status()
	if st.Restriction.Reason != ReasonSetupIncomplete || st.AutomaticIrrigation != "suspended" ||
		st.Restriction.RainForecastMm != nil {
		t.Errorf("status %+v", st)
	}
	b, _ := json.Marshal(st)
	for _, k := range []string{`"restriction":{"reason":"setup_incomplete","rainForecastMm":null,"temperatureCelsius":null,` +
		`"rainThresholdMm":5,"forecastDays":1,"minimumTemperatureCelsius":5,"staleAfter":"2026-06-10T12:00:00.000Z","outageGraceMinutes":120}`,
		`"automaticIrrigation":"suspended"`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("JSON %s lacks %s", b, k)
		}
	}
}

func TestTest(t *testing.T) {
	s, fp, _, log := newTestService(t, config(OpenWeatherMap))
	ctx := context.Background()
	valid := func() map[string]any {
		return map[string]any{
			"provider":    "openweathermap",
			"location":    map[string]any{"latitude": 48.2, "longitude": "16.38"},
			"rain":        map[string]any{"thresholdMm": 2.0, "forecastDays": 1.0},
			"temperature": map[string]any{"minimumCelsius": 5.0},
		}
	}
	d, err := s.Test(ctx, valid())
	if err != nil || d.Current.Temperature != 3.5 {
		t.Fatalf("Test = %+v, %v", d, err)
	}
	if !strings.Contains(fp.requests[0], "appid=secret-key") {
		t.Errorf("saved API key not used: %s", fp.requests[0])
	}
	if log.rows != 0 || s.Status().LastSuccessfulUpdate != nil {
		t.Error("Test changed the cache or wrote weather_log")
	}
	for name, mod := range map[string]func(map[string]any){
		"empty":          func(m map[string]any) { clear(m) },
		"no rain":        func(m map[string]any) { delete(m, "rain") },
		"latitude 91":    func(m map[string]any) { m["location"] = map[string]any{"latitude": 91.0, "longitude": 0.0} },
		"days 0":         func(m map[string]any) { m["rain"] = map[string]any{"thresholdMm": 2.0, "forecastDays": 0.0} },
		"bad provider":   func(m map[string]any) { m["provider"] = "nope" },
		"no temperature": func(m map[string]any) { delete(m, "temperature") },
	} {
		w := valid()
		mod(w)
		if _, err := s.Test(ctx, w); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// --- BE-09: periods of the rain probabilities ---

func fptr(v float64) *float64 { return &v }

func checkPeriods(t *testing.T, got []Period, want []Period) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("dailyPeriods %+v, want %d entries", got, len(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if w.Kind == "" {
			w.Kind = KindRolling24h
		}
		same := g.Start == w.Start && g.End == w.End && g.Kind == w.Kind && g.Hours == w.Hours && g.Available == w.Available &&
			(g.RainProbability == nil) == (w.RainProbability == nil) &&
			(g.RainProbability == nil || *g.RainProbability == *w.RainProbability)
		if !same {
			t.Errorf("dailyPeriods[%d] = %s, want %s", i, periodString(g), periodString(w))
		}
	}
}

func periodString(p Period) string {
	b, _ := json.Marshal(p)
	return string(b)
}

func TestOpenMeteoDailyPeriods(t *testing.T) {
	s, _, _, _ := newTestService(t, config(OpenMeteo))
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	// From 12:00: three full windows, the fourth ends with the answer
	// after 12 hours.
	checkPeriods(t, d.Forecast.DailyPeriods, []Period{
		{Start: "2026-06-10T12:00:00+02:00", End: "2026-06-11T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(70)},
		{Start: "2026-06-11T12:00:00+02:00", End: "2026-06-12T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(40)},
		{Start: "2026-06-12T12:00:00+02:00", End: "2026-06-13T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(5)},
		{Start: "2026-06-13T12:00:00+02:00", End: "2026-06-14T12:00:00+02:00", Hours: 12, Available: true, RainProbability: fptr(5)},
	})
	days := *d.DailyForecast
	var probs []any
	for _, day := range days {
		if day.PrecipitationProbabilityMax == nil {
			probs = append(probs, nil)
		} else {
			probs = append(probs, *day.PrecipitationProbabilityMax)
		}
	}
	if fmt.Sprint(probs) != "[70 40 <nil> 5]" {
		t.Errorf("dailyForecast precipitationProbabilityMax %v", probs)
	}
	b, _ := json.Marshal(d)
	for _, k := range []string{`"dailyPeriods":[{"start":"2026-06-10T12:00:00+02:00"`, `"precipitationProbabilityMax":null`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("JSON lacks %s", k)
		}
	}
}

// openMeteoAnswer builds an Open-Meteo answer from local midnight of day
// in steps of one hour (UTC), as with timezone=auto: the local times repeat
// or skip an hour at a DST change. prob gives the probability of hour i
// (nil: missing).
func openMeteoAnswer(t *testing.T, day time.Time, hours int, prob func(i int) *float64) []byte {
	t.Helper()
	loc := day.Location()
	times := make([]string, hours)
	probs := make([]*float64, hours)
	precip := make([]float64, hours)
	for i := range hours {
		times[i] = day.Add(time.Duration(i) * time.Hour).In(loc).Format("2006-01-02T15:04")
		probs[i] = prob(i)
	}
	var dates []string
	for d := day; d.Before(day.Add(time.Duration(hours) * time.Hour)); d = d.AddDate(0, 0, 1) {
		dates = append(dates, d.Format("2006-01-02"))
	}
	_, off := day.Zone()
	b, err := json.Marshal(map[string]any{
		"timezone": loc.String(), "utc_offset_seconds": off,
		"current": map[string]any{"weather_code": 1, "temperature_2m": 15, "relative_humidity_2m": 50, "wind_speed_10m": 3},
		"hourly": map[string]any{"time": times, "precipitation": precip, "precipitation_probability": probs,
			"weather_code": precip, "temperature_2m": precip, "relative_humidity_2m": precip, "wind_speed_10m": precip},
		"daily": map[string]any{"time": dates},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestOpenMeteoPeriodWithoutValues(t *testing.T) {
	s, fp, now, _ := newTestService(t, config(OpenMeteo))
	loc := s.Location
	day := time.Date(2026, 6, 8, 0, 0, 0, 0, loc)
	*now = time.Date(2026, 6, 10, 12, 0, 0, 0, loc)
	// No probabilities in the second window, and the answer ends with the
	// third: the fourth window has no entries at all.
	fp.files = map[string][]byte{"open-meteo.json": openMeteoAnswer(t, day, 48+12+24*3, func(i int) *float64 {
		if i >= 84 && i < 108 {
			return nil
		}
		return fptr(20)
	})}
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	checkPeriods(t, d.Forecast.DailyPeriods, []Period{
		{Start: "2026-06-10T12:00:00+02:00", End: "2026-06-11T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(20)},
		{Start: "2026-06-11T12:00:00+02:00", End: "2026-06-12T12:00:00+02:00"},
		{Start: "2026-06-12T12:00:00+02:00", End: "2026-06-13T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(20)},
		{Start: "2026-06-13T12:00:00+02:00", End: "2026-06-14T12:00:00+02:00"},
	})
	// The legacy array keeps 0 for a missing value.
	if want := []float64{20, 0, 20, 0}; !equal(d.Forecast.Daily, want) {
		t.Errorf("daily %v, want %v", d.Forecast.Daily, want)
	}
	b, _ := json.Marshal(d.Forecast.DailyPeriods[1])
	if !strings.Contains(string(b), `"available":false,"rainProbability":null`) {
		t.Errorf("JSON %s", b)
	}
}

func TestOpenMeteoPeriodsAcrossDST(t *testing.T) {
	s, fp, now, _ := newTestService(t, config(OpenMeteo))
	loc := s.Location
	// Summer time ends on 2026-10-25 at 03:00 local time.
	day := time.Date(2026, 10, 22, 0, 0, 0, 0, loc)
	*now = time.Date(2026, 10, 24, 12, 0, 0, 0, loc)
	fp.files = map[string][]byte{"open-meteo.json": openMeteoAnswer(t, day, 7*24, func(i int) *float64 { return fptr(float64(i % 50)) })}
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	p := d.Forecast.DailyPeriods
	if len(p) != 4 || p[0].Start != "2026-10-24T12:00:00+02:00" || p[0].End != "2026-10-25T11:00:00+01:00" ||
		p[1].Start != "2026-10-25T11:00:00+01:00" || p[0].Hours != 24 || p[3].Hours != 24 {
		t.Errorf("dailyPeriods %+v", p)
	}
	for i := range p {
		if !p[i].Available || *p[i].RainProbability != d.Forecast.Daily[i] {
			t.Errorf("dailyPeriods[%d] %s, daily %v", i, periodString(p[i]), d.Forecast.Daily)
		}
	}
}

func TestOpenWeatherMapDailyPeriods(t *testing.T) {
	s, _, _, _ := newTestService(t, config(OpenWeatherMap))
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	// The recorded answer has 8 entries from 13:00 UTC: seven in the first
	// window, the last one (10:00 UTC tomorrow) in the second, none in the
	// third. The placeholders of the legacy array stay.
	checkPeriods(t, d.Forecast.DailyPeriods, []Period{
		{Start: "2026-06-10T12:00:00+02:00", End: "2026-06-11T12:00:00+02:00", Hours: 21, Available: true, RainProbability: fptr(65)},
		{Start: "2026-06-11T12:00:00+02:00", End: "2026-06-12T12:00:00+02:00", Hours: 3, Available: true, RainProbability: fptr(10)},
		{Start: "2026-06-12T12:00:00+02:00", End: "2026-06-13T12:00:00+02:00"},
	})
	if want := []float64{65, 0, 0}; !equal(d.Forecast.Daily, want) {
		t.Errorf("daily %v, want %v", d.Forecast.Daily, want)
	}
}

func TestOpenWeatherMapLegacyValuesUnchanged(t *testing.T) {
	s, fp, _, _ := newTestService(t, config(OpenWeatherMap))
	// 24 entries every three hours from 13:00 UTC: dry for the configured
	// day, heavy rain after it.
	start := time.Date(2026, 6, 10, 13, 0, 0, 0, time.UTC)
	var list []map[string]any
	for i := range 24 {
		it := map[string]any{"dt": start.Add(time.Duration(3*i) * time.Hour).Unix(), "pop": 0.2,
			"weather": []any{map[string]any{"id": 800, "main": "Clear"}}}
		if i >= 8 {
			it["pop"] = 0.9
			it["rain"] = map[string]any{"3h": 5}
			it["weather"] = []any{map[string]any{"id": 500, "main": "Rain"}}
		}
		list = append(list, it)
	}
	b, _ := json.Marshal(map[string]any{"list": list})
	fp.files = map[string][]byte{"owm-forecast.json": b}
	d := s.Fetch(context.Background())
	if d == nil {
		t.Fatalf("no data: %+v", s.Status())
	}
	f := d.Forecast
	if f.RainProbability != 20 || f.WillRain || f.RainAmountNext24h != 0 || f.RainAmountForecastMm != 0 || !equal(f.Daily, []float64{20, 0, 0}) {
		t.Errorf("legacy values use entries after the configured day: %+v", f)
	}
	checkPeriods(t, f.DailyPeriods, []Period{
		{Start: "2026-06-10T12:00:00+02:00", End: "2026-06-11T12:00:00+02:00", Hours: 21, Available: true, RainProbability: fptr(20)},
		{Start: "2026-06-11T12:00:00+02:00", End: "2026-06-12T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(90)},
		{Start: "2026-06-12T12:00:00+02:00", End: "2026-06-13T12:00:00+02:00", Hours: 24, Available: true, RainProbability: fptr(90)},
	})
	if skip, detail := s.Check(context.Background()); !skip || !strings.Contains(detail, "Temperatur") {
		// 3.5 °C < 5 °C; rain after the configured day does not count.
		t.Errorf("Check = %v %q", skip, detail)
	}
}
