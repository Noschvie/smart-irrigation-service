// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
"use strict";

const ZoneVisibility = (() => {
	function hasValve(zone) {
		const target = zone.control_method === "loxone" ? zone.loxone_output
			: zone.control_method === "tasmota" ? zone.tasmota_topic : null;
		return typeof target === "string" && target.trim().length > 0;
	}

	function isActive(zone) {
		return zone.is_active === true || zone.is_active === 1 || zone.is_active === "1";
	}

	function visible(zone) {
		return hasValve(zone) || isActive(zone) || zone.valve_state === "uncertain";
	}

	return { hasValve, isActive, visible };
})();

if (typeof module !== "undefined" && module.exports) module.exports = ZoneVisibility;
else globalThis.ZoneVisibility = ZoneVisibility;
