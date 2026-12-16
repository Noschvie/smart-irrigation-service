// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func appCSS(t *testing.T) string {
	t.Helper()
	b, err := staticFiles.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wallPanelCSS(t *testing.T) string {
	t.Helper()
	b, err := staticFiles.ReadFile("static/wall-panel.css")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWallPanelIpadLayoutAndTouchTargets(t *testing.T) {
	css := wallPanelCSS(t)
	for _, want := range []string{
		`src: url("geist-latin.woff2")`,
		`font-family: var(--font-sans), ui-sans-serif, system-ui, sans-serif;`,
		`grid-template-columns: repeat(2, minmax(0, 1fr));`,
		`grid-template-columns: repeat(4, minmax(0, 1fr));`,
		`@media (min-width: 601px) and (max-width: 1023px)`,
		`max-height: none;`,
		`overflow-y: visible;`,
		`height: 100dvh;`,
		`overflow-x: hidden;`,
	} {
		if !strings.Contains(css, want) {
			t.Errorf("wall panel styles lack %q", want)
		}
	}

	start := strings.Index(css, ".wall-actions a, .wall-actions button, .session-link {")
	if start < 0 {
		t.Fatal("wall panel action styles missing")
	}
	rule := css[start:]
	rule = rule[:strings.Index(rule, "}")]
	for _, want := range []string{"min-width: 44px;", "min-height: 44px;", "border-radius: 7px;"} {
		if !strings.Contains(rule, want) {
			t.Errorf("wall panel action styles lack %q", want)
		}
	}
}

// cssRules returns the declarations of all rules with exactly this selector.
func cssRules(t *testing.T, css, selector string) string {
	t.Helper()
	var out strings.Builder
	for _, m := range regexp.MustCompile(`(?m)^\s*`+regexp.QuoteMeta(selector)+`\s*\{([^}]*)\}`).FindAllStringSubmatch(css, -1) {
		out.WriteString(m[1])
	}
	if out.Len() == 0 {
		t.Fatalf("rule %q missing", selector)
	}
	return out.String()
}

// In narrow cards (iPad landscape, four cards) temperatures, times and
// amounts must not wrap inside a value or overlap the next column.
func TestWallPanelNarrowCardRows(t *testing.T) {
	css := wallPanelCSS(t)
	for selector, wants := range map[string][]string{
		".panel":            {"container-type: inline-size;"},
		".d-item":           {"display: grid;", `"icon date temps precip"`, `"icon date temps wind"`},
		".d-item .d-temps":  {"grid-area: temps;", "overflow-wrap: normal;"},
		".d-item .d-precip": {"white-space: nowrap;"},
		".d-item .d-wind":   {"white-space: nowrap;"},
		".h-item .h-time":   {"white-space: nowrap;"},
		".h-item":           {"display: grid;", `"time icon temp rain"`, `"time icon temp wind"`, "padding: 5px 8px;"},
		".h-item .h-temp":   {"font-size: 0.8125rem;"},
		".h-item .h-icon":   {"font-size: 1.1rem;"},
		".schedule-time":    {"white-space: nowrap;", "min-width: 2.5rem;"},
		".schedule-dur":     {"white-space: nowrap;"},
		".zone-moisture":    {"white-space: nowrap;"},
	} {
		rule := cssRules(t, css, selector)
		for _, want := range wants {
			if !strings.Contains(rule, want) {
				t.Errorf("%s lacks %q", selector, want)
			}
		}
	}
	if !strings.Contains(css, "@container (min-width: 18rem)") {
		t.Error("wide cards must keep one line per day")
	}
	if strings.Contains(css, "width: 36px") {
		t.Error("schedule time must not have a fixed width")
	}
}

// Every font size in app.css is a --fs-* token (11.4: sizes are kept as
// central tokens), so a view cannot drift from the type scale.
func TestCSSFontSizesUseTokens(t *testing.T) {
	css := appCSS(t)
	decl := regexp.MustCompile(`(?m)(?:^|[;{\s])(font-size|font)\s*:\s*([^;}]+)`)
	for _, m := range decl.FindAllStringSubmatch(css, -1) {
		prop, value := m[1], strings.TrimSpace(m[2])
		if value == "inherit" {
			continue
		}
		if prop == "font-size" && !regexp.MustCompile(`^var\(--fs-[a-z0-9-]+\)$`).MatchString(value) {
			t.Errorf("font-size: %s is not a --fs-* token", value)
		}
		if prop == "font" && !strings.Contains(value, "var(--fs-") {
			t.Errorf("font: %s has no --fs-* size", value)
		}
	}
}

// themeTokens reads the color custom properties of the light (:root) and
// dark ([data-theme="dark"]) blocks.
func themeTokens(t *testing.T) (light, dark map[string]string) {
	t.Helper()
	css := appCSS(t)
	block := func(selector string) map[string]string {
		start := strings.Index(css, selector+" {")
		if start < 0 {
			t.Fatalf("no %s block", selector)
		}
		end := strings.Index(css[start:], "\n}")
		tokens := map[string]string{}
		for _, m := range regexp.MustCompile(`--([a-z0-9-]+):\s*(#[0-9a-fA-F]{6})\b`).FindAllStringSubmatch(css[start:start+end], -1) {
			tokens[m[1]] = strings.ToLower(m[2])
		}
		return tokens
	}
	light, dark = block(":root"), block(`[data-theme="dark"]`)
	for k, v := range light {
		if _, ok := dark[k]; !ok {
			dark[k] = v // tokens without a dark value apply to both themes
		}
	}
	return light, dark
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	var c [3]float64
	for i := range c {
		v, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			t.Fatalf("color %s: %v", hex, err)
		}
		s := float64(v) / 255
		if s <= 0.04045 {
			c[i] = s / 12.92
		} else {
			c[i] = math.Pow((s+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrast(t *testing.T, a, b string) float64 {
	la, lb := luminance(t, a), luminance(t, b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// The color pairs of the shell and the shared components meet the minimum
// contrast in both themes (11.4, V06): text 4.5:1, control borders, focus
// ring and states shown only visually 3:1. Disabled controls are exempt.
func TestCSSContrastInBothThemes(t *testing.T) {
	text := [][2]string{
		{"ink", "canvas"}, {"ink", "surface"}, {"ink", "surface-soft"}, {"ink", "surface-3"},
		{"muted", "canvas"}, {"muted", "surface"}, {"muted", "surface-soft"},
		{"subtle", "surface"}, {"subtle", "surface-soft"},
		{"accent", "surface"}, {"accent", "canvas"}, {"accent", "surface-soft"},
		{"on-accent", "accent"},                                                 // primary button
		{"good", "good-soft"}, {"warning", "warning-soft"}, {"bad", "bad-soft"}, // badges, danger button
		{"bad", "surface"}, {"bad", "surface-soft"}, // field errors
	}
	ui := [][2]string{
		{"control-border", "surface"}, {"control-border", "surface-soft"}, // inputs, secondary buttons
		{"accent", "canvas"}, {"accent", "surface"}, {"accent", "surface-soft"}, // focus ring
		{"bad", "surface-soft"}, // danger button and invalid input border
	}
	light, dark := themeTokens(t)
	for name, theme := range map[string]map[string]string{"light": light, "dark": dark} {
		check := func(pairs [][2]string, min float64) {
			for _, p := range pairs {
				fg, bg := theme[p[0]], theme[p[1]]
				if fg == "" || bg == "" {
					t.Errorf("%s: token --%s or --%s missing", name, p[0], p[1])
					continue
				}
				if r := contrast(t, fg, bg); r < min {
					t.Errorf("%s: --%s on --%s is %.2f:1, want at least %.1f:1", name, p[0], p[1], r, min)
				}
			}
		}
		check(text, 4.5)
		check(ui, 3)
	}
}

// Below 75rem every control is at least 44 px high and inputs use 16 px
// text (V03); buttons are never narrower than high.
func TestCSSTouchTargets(t *testing.T) {
	css := appCSS(t)
	touch := css[strings.Index(css, "@media (max-width: 74.99rem)"):]
	touch = touch[:strings.Index(touch, "\n}")]
	for _, want := range []string{"--ctl: 44px", ".field input, .field select, .field textarea { font-size: var(--fs-input-touch); }"} {
		if !strings.Contains(touch, want) {
			t.Errorf("touch rules lack %q", want)
		}
	}
	if !strings.Contains(css, "--fs-input-touch: 16px") {
		t.Error("--fs-input-touch is not 16px")
	}
	button := css[strings.Index(css, ".button {"):]
	button = button[:strings.Index(button, "}")]
	for _, want := range []string{"min-width: var(--ctl)", "min-height: var(--ctl)"} {
		if !strings.Contains(button, want) {
			t.Errorf(".button lacks %q", want)
		}
	}
}

func TestShellScrollsContentWithoutOuterScrollbar(t *testing.T) {
	css := appCSS(t)
	for _, want := range []string{
		".app-shell { display: flex; height: 100vh;",
		"@supports (height: 100dvh) {",
		".app-shell { height: 100dvh; }",
		"html { scrollbar-width: none; }",
		"html::-webkit-scrollbar, .main-content::-webkit-scrollbar { display: none; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("shell scrolling rules lack %q", want)
		}
	}

	start := strings.Index(css, ".main-content {")
	if start < 0 {
		t.Fatal("main scrolling rules missing")
	}
	main := css[start:]
	main = main[:strings.Index(main, "}")]
	for _, want := range []string{
		"min-height: 0;",
		"flex: 1 1 auto;",
		"overflow-y: auto;",
		"scrollbar-width: none;",
	} {
		if !strings.Contains(main, want) {
			t.Errorf("main scrolling rules lack %q", want)
		}
	}
}

func TestDashboardZoneGridCanShrinkWithinPanel(t *testing.T) {
	css := appCSS(t)
	for _, selector := range []string{".dashboard .panel", ".zone-grid"} {
		start := strings.Index(css, selector+" {")
		if start < 0 {
			t.Fatalf("no %s rule", selector)
		}
		rule := css[start:]
		rule = rule[:strings.Index(rule, "}")]
		if !strings.Contains(rule, "min-width: 0;") {
			t.Errorf("%s must be allowed to shrink within its grid", selector)
		}
	}
}

func TestDashboardZoneCardsAreCompact(t *testing.T) {
	css := appCSS(t)
	for _, want := range []string{
		"minmax(min(100%, 14rem), 1fr)",
		".zone-card { display: grid; min-width: 0; gap: var(--space-2); padding: var(--space-3);",
		".zone-card-row { display: flex;",
		".zone-facts > span + span::before",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("compact zone styles lack %q", want)
		}
	}
}
