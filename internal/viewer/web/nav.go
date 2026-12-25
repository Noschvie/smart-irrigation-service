// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

package web

import "github.com/Noschvie/smart-irrigation-service/internal/viewer/auth"

// Page is one view of the viewer. The pages are grouped in the top bar
// (docs/WEB-GUI-SPEZIFIKATION.md, 11.2, O-01); the pages of the current
// group appear in a second row.
type Page struct {
	// Key names the page; its title is the text "page.<Key>".
	Key string
	// Path below the base path.
	Path string
	// Group is the key of the group; its label is "nav.group.<Group>".
	Group string
	// AdminOnly pages are reserved for irrigation-admins (11.10): hidden in
	// the navigation of irrigation-users and answered with 403.
	AdminOnly bool
	// Step of docs/WEB-GUI-IMPLEMENTIERUNGSPLAN.md that builds the view;
	// 0 for views added after the plan.
	Step int
}

// TitleKey is the language file key of the page title.
func (p Page) TitleKey() string { return "page." + p.Key }

// pages lists every view in navigation order.
var pages = []Page{
	{Key: "dashboard", Path: "/", Group: "overview", Step: 6},
	{Key: "rain", Path: "/rain", Group: "overview", Step: 6},
	{Key: "runs", Path: "/runs", Group: "overview"},
	{Key: "sequences", Path: "/sequences", Group: "planning", Step: 7},
	{Key: "schedules", Path: "/schedules", Group: "planning", Step: 7},
	{Key: "setup", Path: "/setup", Group: "settings", AdminOnly: true, Step: 7},
	{Key: "services", Path: "/services", Group: "system", Step: 8},
	{Key: "logs", Path: "/logs", Group: "system", AdminOnly: true, Step: 8},
	{Key: "wallpanel", Path: "/wall-panel", Group: "system", Step: 9},
	{Key: "help", Path: "/help", Group: "help", Step: 8},
	{Key: "apidocs", Path: "/api-docs", Group: "help", AdminOnly: true, Step: 8},
}

// groups lists the group keys in the order of the top bar.
var groups = []string{"overview", "planning", "settings", "system", "help"}

// NavGroup is a group of the top bar with the pages the user may open.
type NavGroup struct {
	Key   string
	Pages []Page
}

// LabelKey is the language file key of the group label.
func (g NavGroup) LabelKey() string { return "nav.group." + g.Key }

// Path is the target of the group link: its first visible page.
func (g NavGroup) Path() string { return g.Pages[0].Path }

// visible reports whether the user may open the page.
func (p Page) visible(id *auth.Identity) bool {
	return id.HasAccess() && (!p.AdminOnly || id.IsAdmin())
}

// navigation returns the groups with the pages the user may open; groups
// without such a page are left out (irrigation-users see no Settings).
func navigation(id *auth.Identity) []NavGroup {
	var out []NavGroup
	for _, key := range groups {
		group := NavGroup{Key: key}
		for _, p := range pages {
			if p.Group == key && p.visible(id) {
				group.Pages = append(group.Pages, p)
			}
		}
		if len(group.Pages) > 0 {
			out = append(out, group)
		}
	}
	return out
}
