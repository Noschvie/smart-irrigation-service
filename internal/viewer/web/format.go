// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Noschvie/smart-irrigation-service/internal/viewer/i18n"
)

// noValue stands for a value the backend did not report; it is never 0.
const noValue = "—"

// formatNumber rounds to one decimal and uses the decimal sign of the
// language; fixed keeps the decimal also for whole numbers.
func formatNumber(lang i18n.Lang, value float64, fixed bool) string {
	rounded := math.Round(value*10) / 10
	if rounded == 0 {
		rounded = 0 // no "-0"
	}
	precision := -1
	if fixed {
		precision = 1
	}
	text := strconv.FormatFloat(rounded, 'f', precision, 64)
	if lang == i18n.German {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

func formatValue(lang i18n.Lang, value lenient[float64], unit string) string {
	if !value.OK {
		return noValue
	}
	return formatNumber(lang, value.V, false) + unit
}

// backendTimes are the forms of the backend: RFC 3339, the times of the
// weather provider and SQLite's local time. Without an offset the time is
// in the zone of the backend, which is also that of the viewer (TZ).
var backendTimes = []string{
	time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02",
}

func parseBackendTime(value string, loc *time.Location) (time.Time, bool) {
	for _, layout := range backendTimes {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			return t.In(loc), true
		}
	}
	return time.Time{}, false
}

func formatDateTime(lang i18n.Lang, value string, loc *time.Location) string {
	t, ok := parseBackendTime(value, loc)
	if !ok {
		return noValue
	}
	if lang == i18n.German {
		return t.Format("02.01.06, 15:04")
	}
	return t.Format("02/01/2006, 15:04")
}
