// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

// Zone is what the dashboard reads of GET /api/zones.
type Zone struct {
	ID             int64            `json:"id"`
	Name           lenient[string]  `json:"name"`
	Active         flag             `json:"is_active"`
	ValveState     lenient[string]  `json:"valve_state"`
	ControlMethod  lenient[string]  `json:"control_method"`
	LoxoneOutput   lenient[string]  `json:"loxone_output"`
	TasmotaTopic   lenient[string]  `json:"tasmota_topic"`
	LastWatered    lenient[string]  `json:"last_watered"`
	Moisture       lenient[float64] `json:"moisture"`
	MoistureStatus lenient[string]  `json:"moisture_status"`
}

// hasValve and shown are the zone filter O-50; the wall panel and the setup
// use the same rule in static/zone-visibility.js.
func (z Zone) hasValve() bool {
	switch z.ControlMethod.V {
	case "loxone":
		return strings.TrimSpace(z.LoxoneOutput.V) != ""
	case "tasmota":
		return strings.TrimSpace(z.TasmotaTopic.V) != ""
	}
	return false
}

func (z Zone) uncertain() bool { return z.ValveState.V == "uncertain" }

// stoppable: a running zone, or one whose valve may still be open.
func (z Zone) stoppable() bool { return bool(z.Active) || z.uncertain() }

func (z Zone) shown() bool { return z.hasValve() || z.stoppable() }

func (z Zone) name(ctx context.Context) string {
	if z.Name.V != "" {
		return z.Name.V
	}
	return text(ctx, "zone") + " " + strconv.FormatInt(z.ID, 10)
}

// wateredText is the relative time of the last watering (3.3).
func (z Zone) wateredText(ctx context.Context, now time.Time) string {
	if z.LastWatered.V == "" {
		return text(ctx, "never")
	}
	at, ok := parseBackendTime(z.LastWatered.V, now.Location())
	if !ok {
		return noValue
	}
	hours := int(now.Sub(at) / time.Hour)
	switch {
	case hours < 1:
		return text(ctx, "just_now")
	case hours < 24:
		return text(ctx, "hours_ago", hours)
	}
	return text(ctx, "days_ago", hours/24)
}

func (z Zone) showsMoisture() bool { return z.MoistureStatus.V != "disabled" }

func (z Zone) moistureText(ctx context.Context) string {
	if !z.Moisture.OK || z.MoistureStatus.V == "missing" || z.MoistureStatus.V == "invalid" {
		return text(ctx, "not_reported")
	}
	value := "💧 " + formatValue(i18n.From(ctx), z.Moisture, "%")
	if z.MoistureStatus.V == "stale" {
		value += " · " + text(ctx, "stale")
	}
	return value
}

func (z Zone) action(ctx context.Context, action string) templ.Attributes {
	return templ.Attributes{
		"data-zone-action": action,
		"data-zone-id":     strconv.FormatInt(z.ID, 10),
		"data-zone-name":   z.name(ctx),
	}
}

// ZonesView is the zone section of the dashboard.
type ZonesView struct {
	State ViewState
	// Now is when the zones were read, in the time zone of the backend.
	Now    time.Time
	Zones  []Zone
	Winter bool
	Pause  automationPause
	Admin  bool
}

// automationPause is GET /api/settings/pause (#117): without a pause, and
// if it is unknown, both times are missing.
type automationPause struct {
	Active flag            `json:"active"`
	Start  lenient[string] `json:"start"`
	End    lenient[string] `json:"end"`
}

func (p automationPause) set() bool { return p.End.V != "" }

func (v ZonesView) pauseText(ctx context.Context) string {
	lang, loc := i18n.From(ctx), v.Now.Location()
	end := formatDateTime(lang, v.Pause.End.V, loc)
	if v.Pause.Active {
		return text(ctx, "pause_active", end)
	}
	return text(ctx, "pause_planned", formatDateTime(lang, v.Pause.Start.V, loc), end)
}

func (v ZonesView) pauseEndLabel(ctx context.Context) string {
	if v.Pause.Active {
		return text(ctx, "pause_stop")
	}
	return text(ctx, "pause_discard")
}

func (v ZonesView) visible() []Zone {
	return slices.DeleteFunc(slices.Clone(v.Zones), func(z Zone) bool { return !z.shown() })
}

func (v ZonesView) hiddenCount() int { return len(v.Zones) - len(v.visible()) }

func (v ZonesView) hiddenText(ctx context.Context) string {
	switch n := v.hiddenCount(); n {
	case 0:
		return ""
	case 1:
		return text(ctx, "hidden_zone", n)
	default:
		return text(ctx, "hidden_zones", n)
	}
}

func (v ZonesView) updatedText(ctx context.Context) string {
	if v.State != StateReady {
		return v.emptyText(ctx)
	}
	return text(ctx, "updated") + " " + v.Now.Format("15:04")
}

// emptyText replaces the zone cards when there are none to show.
func (v ZonesView) emptyText(ctx context.Context) string {
	switch {
	case v.State == StatePending:
		return text(ctx, "loading")
	case v.State == StateFailed:
		return text(ctx, "unavailable")
	case len(v.Zones) == 0:
		return text(ctx, "no_zones")
	case len(v.visible()) == 0:
		return text(ctx, "no_valve_zones")
	}
	return ""
}

// weatherData is what the viewer reads of GET /api/weather/complete. A
// value that the provider does not deliver stays unknown, never 0.
type weatherData struct {
	Current   lenient[weatherCurrent]  `json:"current"`
	Forecast  lenient[weatherForecast] `json:"forecast"`
	History   lenient[weatherHistory]  `json:"history"`
	Hourly    lenient[weatherHourly]   `json:"forecastHourly"`
	Location  lenient[string]          `json:"location"`
	Provider  lenient[string]          `json:"provider"`
	Timestamp lenient[string]          `json:"timestamp"`
}

type weatherCurrent struct {
	Temperature lenient[float64] `json:"temperature"`
	Humidity    lenient[float64] `json:"humidity"`
	WindSpeed   lenient[float64] `json:"windSpeed"`
	Description lenient[string]  `json:"description"`
	Condition   lenient[string]  `json:"condition"`
	Emoji       lenient[string]  `json:"emoji"`
	Icon        lenient[string]  `json:"icon"`
}

type weatherHistory struct {
	RainLast24h lenient[float64] `json:"rainLast24h"`
	RainLast48h lenient[float64] `json:"rainLast48h"`
}

type weatherHourly struct {
	Time          lenient[[]lenient[string]] `json:"time"`
	Precipitation hourlyValues               `json:"precipitation"`
	Probability   hourlyValues               `json:"precipitationProbability"`
	Temperature   hourlyValues               `json:"temperature"`
	Humidity      hourlyValues               `json:"humidity"`
	WindSpeed     hourlyValues               `json:"windSpeed"`
}

// hourlyValues shares its indices with the hourly times.
type hourlyValues struct {
	lenient[[]lenient[float64]]
}

func (h hourlyValues) at(i int) lenient[float64] {
	if i < len(h.V) {
		return h.V[i]
	}
	return lenient[float64]{}
}

type weatherForecast struct {
	RainAmountForecastMm lenient[float64]            `json:"rainAmountForecastMm"`
	RainAmountNext24h    lenient[float64]            `json:"rainAmountNext24h"`
	Daily                lenient[[]lenient[float64]] `json:"daily"`
	DailyPeriods         lenient[[]weatherPeriod]    `json:"dailyPeriods"`
}

type weatherPeriod struct {
	Start           lenient[string]  `json:"start"`
	End             lenient[string]  `json:"end"`
	Hours           lenient[float64] `json:"hours"`
	Available       flag             `json:"available"`
	RainProbability lenient[float64] `json:"rainProbability"`
}

// weatherStatus is what the viewer reads of GET /api/weather/status.
type weatherStatus struct {
	Restriction struct {
		Reason                    lenient[string]  `json:"reason"`
		RainForecastMm            lenient[float64] `json:"rainForecastMm"`
		RainThresholdMm           lenient[float64] `json:"rainThresholdMm"`
		TemperatureCelsius        lenient[float64] `json:"temperatureCelsius"`
		MinimumTemperatureCelsius lenient[float64] `json:"minimumTemperatureCelsius"`
		StaleAfter                lenient[string]  `json:"staleAfter"`
	} `json:"restriction"`
}

// irrigationFactor is what the viewer reads of
// GET /api/weather/irrigation-factor (#115).
type irrigationFactor struct {
	Enabled    flag             `json:"enabled"`
	Percentage lenient[float64] `json:"percentage"`
	Source     lenient[string]  `json:"source"`
	Fallback   lenient[string]  `json:"fallback"`
	Balance    struct {
		Days                 lenient[float64] `json:"days"`
		ReferenceMm          lenient[float64] `json:"referenceMm"`
		EvapotranspirationMm lenient[float64] `json:"evapotranspirationMm"`
		RainMm               lenient[float64] `json:"rainMm"`
	} `json:"balance"`
}

// WeatherView is the weather section of the dashboard.
type WeatherView struct {
	State  ViewState
	Data   weatherData
	Status weatherStatus
	Factor irrigationFactor
	Rain   rainConfig
	Loc    *time.Location
}

func orNoValue(value lenient[string]) string {
	if value.V == "" {
		return noValue
	}
	return value.V
}

func (v WeatherView) value(ctx context.Context, value lenient[float64], unit string) string {
	return formatValue(i18n.From(ctx), value, unit)
}

// missingText stands for weather data that are not there.
func (v WeatherView) missingText(ctx context.Context) string {
	switch v.State {
	case StatePending:
		return text(ctx, "loading")
	case StateFailed:
		return text(ctx, "unavailable")
	}
	return text(ctx, "forecast_unknown")
}

func (v WeatherView) updatedText(ctx context.Context) string {
	if v.State != StateReady {
		return v.missingText(ctx)
	}
	return text(ctx, "weather_updated") + ": " + formatDateTime(i18n.From(ctx), v.Data.Timestamp.V, v.Loc)
}

func (v WeatherView) icon() string {
	if v.Data.Current.V.Emoji.V != "" {
		return v.Data.Current.V.Emoji.V
	}
	return orNoValue(v.Data.Current.V.Icon)
}

// weatherConditions have a text wall.condition.<name>.
var weatherConditions = []string{
	"clear", "partly_cloudy", "cloudy", "fog", "drizzle", "rain", "snow", "thunderstorm", "unknown",
}

func (v WeatherView) description(ctx context.Context) string {
	current := v.Data.Current.V
	switch {
	case v.State == StatePending:
		return text(ctx, "loading")
	case v.State == StateFailed:
		return text(ctx, "no_weather")
	case current.Description.V != "":
		return current.Description.V
	case slices.Contains(weatherConditions, current.Condition.V):
		return i18n.Text(ctx, "wall.condition."+current.Condition.V)
	case current.Condition.V != "":
		return current.Condition.V
	}
	return text(ctx, "weather_unknown")
}

// rainWarning is empty below the threshold or without the values for the
// comparison (4.4).
func (v WeatherView) rainWarning(ctx context.Context) string {
	rain := v.Data.Forecast.V.RainAmountForecastMm
	if !rain.OK {
		rain = v.Data.Forecast.V.RainAmountNext24h
	}
	if v.State != StateReady || v.Rain.ThresholdMm == nil || !rain.OK || rain.V < *v.Rain.ThresholdMm {
		return ""
	}
	days := noValue
	if v.Rain.ForecastDays != nil {
		days = strconv.Itoa(int(*v.Rain.ForecastDays))
	}
	lang := i18n.From(ctx)
	return text(ctx, "rain_warning", formatNumber(lang, rain.V, true)+" mm", days,
		formatNumber(lang, *v.Rain.ThresholdMm, true)+" mm")
}

// ruleText explains the decision of the weather rules (BE-12).
func (v WeatherView) ruleText(ctx context.Context) string {
	rule := v.Status.Restriction
	switch rule.Reason.V {
	case "none":
		return text(ctx, "weather_healthy")
	case "rain":
		return text(ctx, "weather_rain", v.value(ctx, rule.RainForecastMm, " mm"), v.value(ctx, rule.RainThresholdMm, " mm"))
	case "temperature":
		return text(ctx, "weather_temperature", v.value(ctx, rule.TemperatureCelsius, " °C"),
			v.value(ctx, rule.MinimumTemperatureCelsius, " °C"))
	case "setup_incomplete", "invalid_settings":
		return text(ctx, "weather_setup")
	case "no_data", "invalid_data":
		return text(ctx, "weather_no_data")
	case "stale_data":
		return text(ctx, "weather_stale", formatDateTime(i18n.From(ctx), rule.StaleAfter.V, v.Loc))
	}
	return text(ctx, "weather_unknown")
}

// factorText explains how the irrigation factor came about (O-58).
func (v WeatherView) factorText(ctx context.Context) string {
	f := v.Factor
	switch {
	case f.Source.V == "weather":
		return text(ctx, "factor_weather", v.value(ctx, f.Balance.EvapotranspirationMm, " mm"), v.value(ctx, f.Balance.RainMm, " mm"),
			v.value(ctx, f.Balance.Days, ""), v.value(ctx, f.Balance.ReferenceMm, " mm"))
	case f.Fallback.V != "":
		return text(ctx, "factor_fallback") + " " + factorReason(ctx, f.Fallback.V)
	}
	return text(ctx, "factor_locked")
}

// factorReason says why the weather factor is not available.
func factorReason(ctx context.Context, reason string) string {
	switch reason {
	case "provider", "no_data", "stale_data", "incomplete":
		return text(ctx, "factor_reason_"+reason)
	}
	return reason
}

// forecastHours is the number of hourly values shown.
const forecastHours = 24

type rainHour struct {
	Clock                                               string
	Rain, Probability, Temperature, Humidity, WindSpeed lenient[float64]
}

// progress is the bar of an hour, up to 15 mm; without a value it stays
// indeterminate instead of showing 0.
func (r rainHour) progress(ctx context.Context) templ.Attributes {
	attrs := templ.Attributes{"aria-label": r.Clock + ": " + formatValue(i18n.From(ctx), r.Rain, " mm")}
	if r.Rain.OK {
		attrs["value"] = strconv.FormatFloat(min(r.Rain.V, 15), 'f', -1, 64)
	}
	return attrs
}

// hours are the first 24 entries with a valid time.
func (v WeatherView) hours() []rainHour {
	hourly := v.Data.Hourly.V
	times := hourly.Time.V
	var out []rainHour
	for i, value := range times[:min(len(times), forecastHours)] {
		at, ok := parseBackendTime(value.V, v.Loc)
		if !ok {
			continue
		}
		out = append(out, rainHour{
			Clock:       at.Format("15:04"),
			Rain:        hourly.Precipitation.at(i),
			Probability: hourly.Probability.at(i),
			Temperature: hourly.Temperature.at(i),
			Humidity:    hourly.Humidity.at(i),
			WindSpeed:   hourly.WindSpeed.at(i),
		})
	}
	return out
}

func (v WeatherView) rainSummary(ctx context.Context) string {
	hours := v.hours()
	if v.State != StateReady || len(hours) == 0 {
		return v.missingText(ctx)
	}
	sum, known := rainSum(hours)
	if known == 0 {
		return text(ctx, "forecast_unknown") + " · " + text(ctx, "rain_partial")
	}
	summary := text(ctx, "rain_sum") + ": " + formatNumber(i18n.From(ctx), sum, false) + " mm · " + text(ctx, rainClass(sum))
	if known < forecastHours {
		summary += " · " + text(ctx, "rain_partial")
	}
	return summary
}

// rainSum adds the known values; missing ones are never counted as 0.
func rainSum(hours []rainHour) (sum float64, known int) {
	for _, hour := range hours {
		if hour.Rain.OK {
			sum += hour.Rain.V
			known++
		}
	}
	return sum, known
}

// rainClass is the text for a 24-hour sum (4.4).
func rainClass(sum float64) string {
	switch {
	case sum < 0.5:
		return "rain_dry"
	case sum < 5:
		return "rain_light"
	case sum < 15:
		return "rain_moderate"
	}
	return "rain_heavy"
}

type periodCard struct{ Title, Range, Value string }

// periods are the rain probabilities (O-34): rolling 24-hour windows of the
// Go backend, or the unmarked daily values of the Node backend.
func (v WeatherView) periods(ctx context.Context) []periodCard {
	forecast := v.Data.Forecast.V
	var cards []periodCard
	if forecast.DailyPeriods.OK {
		periods := forecast.DailyPeriods.V
		for i, period := range periods[:min(len(periods), 3)] {
			card := periodCard{Title: text(ctx, "period_"+strconv.Itoa(i)), Value: text(ctx, "forecast_unknown")}
			if bool(period.Available) && period.RainProbability.OK {
				card.Value = v.value(ctx, period.RainProbability, " %")
			}
			if period.Hours.OK && period.Hours.V < 24 {
				card.Value += " · " + text(ctx, "rain_partial")
			}
			if period.Start.V != "" && period.End.V != "" {
				lang := i18n.From(ctx)
				card.Range = formatDateTime(lang, period.Start.V, v.Loc) + " – " + formatDateTime(lang, period.End.V, v.Loc)
			}
			cards = append(cards, card)
		}
		return cards
	}
	daily := forecast.Daily.V
	for i, probability := range daily[:min(len(daily), 3)] {
		card := periodCard{Title: text(ctx, "day_"+strconv.Itoa(i)), Value: text(ctx, "forecast_unknown")}
		if probability.OK {
			card.Value = v.value(ctx, probability, " %")
		}
		cards = append(cards, card)
	}
	return cards
}

// unmarkedDaily: the values need the note that they are not verified (4.4).
func (v WeatherView) unmarkedDaily() bool {
	return !v.Data.Forecast.V.DailyPeriods.OK && len(v.Data.Forecast.V.Daily.V) > 0
}

// RainView is the page of the 24-hour rain forecast (6.1).
type RainView struct {
	WeatherView
	// Now is when the forecast was read, separate from the time of the data.
	Now time.Time
}

func (v RainView) readText(ctx context.Context) string {
	if v.State != StateReady {
		return v.missingText(ctx)
	}
	return text(ctx, "updated") + ": " + v.Now.Format("15:04:05")
}

// noHoursText: some providers have no hourly values (6.1).
func (v RainView) noHoursText(ctx context.Context) string {
	if v.State != StateReady {
		return v.missingText(ctx)
	}
	return text(ctx, "no_hourly")
}

func (v RainView) sumText(ctx context.Context) string {
	sum, known := rainSum(v.hours())
	if known == 0 {
		return noValue
	}
	value := formatNumber(i18n.From(ctx), sum, true) + " mm"
	if known < forecastHours {
		value += " · " + text(ctx, "rain_partial")
	}
	return value
}

// analysis names sum, class, the first rain above 0.1 mm and the heaviest
// hour above 5 mm, with the times of the entries.
func (v RainView) analysis(ctx context.Context) string {
	hours := v.hours()
	if v.State != StateReady || len(hours) == 0 {
		return v.noHoursText(ctx)
	}
	title := text(ctx, "rain_analysis") + ": "
	sum, known := rainSum(hours)
	if known == 0 {
		return title + text(ctx, "no_hourly")
	}
	var first, heaviest rainHour
	for _, hour := range hours {
		if first.Clock == "" && hour.Rain.V > 0.1 {
			first = hour
		}
		if hour.Rain.V > heaviest.Rain.V {
			heaviest = hour
		}
	}
	lang := i18n.From(ctx)
	parts := []string{text(ctx, "rain_sum") + " " + formatNumber(lang, sum, true) + " mm", text(ctx, rainClass(sum))}
	if sum >= 0.5 && first.Clock != "" {
		parts = append(parts, text(ctx, "first_rain", first.Clock))
	}
	if heaviest.Rain.V > 5 {
		parts = append(parts, text(ctx, "heaviest_rain", formatNumber(lang, heaviest.Rain.V, true)+" mm", heaviest.Clock))
	}
	if known < forecastHours {
		parts = append(parts, text(ctx, "rain_partial"))
	}
	return title + strings.Join(parts, " · ")
}
