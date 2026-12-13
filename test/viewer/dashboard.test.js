// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/dashboard.js"), "utf8");
const ZoneVisibility = require("../../internal/viewer/web/static/zone-visibility.js");

class Events {
	constructor() { this.listeners = {}; }
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	removeEventListener(type, fn) { this.listeners[type] = (this.listeners[type] || []).filter(item => item !== fn); }
	dispatch(type, event = {}) { for (const fn of this.listeners[type] || []) fn(event); }
}

class Element extends Events {
	constructor(tag = "div", dataset = {}) {
		super();
		this.tagName = tag.toUpperCase();
		this.dataset = dataset;
		this.children = [];
		this.attributes = {};
		this._text = "";
		this.hidden = false;
		this.disabled = false;
		this.className = "";
		this.classList = { contains: () => false };
	}
	append(...nodes) { this.children.push(...nodes); }
	replaceChildren(...nodes) { this.children = nodes; this._text = ""; }
	setAttribute(key, value) { this.attributes[key] = String(value); }
	removeAttribute(key) { delete this.attributes[key]; }
	get textContent() { return this._text + this.children.map(node => node.textContent).join(""); }
	set textContent(value) { this._text = String(value); this.children = []; }
	get childElementCount() { return this.children.length; }
	matches(selector) {
		if (selector === "button") return this.tagName === "BUTTON";
		if (selector === "[data-zone-action]") return Boolean(this.dataset.zoneAction);
		if (selector === "[data-global-stop-confirm]") return Object.hasOwn(this.dataset, "globalStopConfirm");
		if (selector === "[data-dialog-open]") return Boolean(this.dataset.dialogOpen);
		return false;
	}
	closest(selector) { return this.matches(selector) ? this : null; }
	contains(target) { return this === target || this.children.some(child => child.contains(target)); }
	querySelectorAll(selector) {
		return this.children.flatMap(child => [
			...(child.matches(selector) ? [child] : []),
			...child.querySelectorAll(selector),
		]);
	}
	querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
	focus() { this.ownerDocument.activeElement = this; }
}

class WebSocket extends Events {
	static OPEN = 1;
	static CONNECTING = 0;
	constructor() { super(); this.readyState = WebSocket.CONNECTING; }
	close() { this.readyState = 3; this.dispatch("close", { code: 1000 }); }
}

const baseLabels = {
	labelError: "Request failed",
	labelLoading: "Loading",
	labelUnavailable: "Unavailable",
	labelStale: "Stale",
	labelConnected: "Connected",
	labelDisconnected: "Disconnected",
	labelUpdated: "Updated",
	labelZone: "Zone",
	labelActive: "Active",
	labelInactive: "Inactive",
	labelNoZones: "No zones",
	labelNoValveZones: "No zone with a valve",
	labelHiddenZone: "%d zone hidden",
	labelHiddenZones: "%d zones hidden",
	labelStart: "Start",
	labelStop: "Stop",
	labelStarting: "Starting",
	labelStopping: "Stopping",
	labelLastWatered: "Last watered",
	labelNever: "Never",
	labelJustNow: "Just now",
	labelHoursAgo: "%d hours ago",
	labelDaysAgo: "%d days ago",
	labelMoisture: "Moisture",
	labelNotReported: "Not reported",
	labelStopResult: "%d zones and %d sequences stopped",
	labelStopNone: "No active zones or sequences",
	labelStopFailed: "Stop failed",
	labelZoneFailed: "Zone action failed",
	labelWinterActive: "Winter lock active",
	labelWeatherUnknown: "Weather status unknown",
	labelWeatherHealthy: "Weather rules report no restriction",
	labelWeatherDegraded: "Weather degraded",
	labelWeatherUnavailable: "Weather unavailable",
	labelWeatherSuspended: "Weather suspended",
	labelWeatherUpdated: "Weather updated",
	labelWeatherSetup: "Weather setup incomplete",
	labelWeatherNoData: "No weather data",
	labelWeatherStale: "Weather stale since %s",
	labelWeatherRain: "Rain %s >= %s",
	labelWeatherTemperature: "Temperature %s below %s",
	labelWeatherRulesOnly: "Weather rules only",
	labelRainWarning: "Rain warning %s in %s days (threshold %s)",
	labelRainSum: "Total",
	labelRainDry: "Dry",
	labelRainLight: "Light rain",
	labelRainModerate: "Moderate rain",
	labelRainHeavy: "Heavy rain",
	labelRainPartial: "partial data",
	labelForecastUnknown: "Not reported",
	labelHumidity: "Humidity",
	labelWind: "Wind",
	labelProvider: "Provider",
	labelMqttConnected: "Connected",
	labelMqttDisconnected: "Disconnected",
	labelMqttDisabled: "Disabled",
	labelWinterEnabled: "Active",
	labelWinterDisabled: "Inactive",
	labelForecastEmpty: "Hourly data unavailable",
	labelNoWeather: "Weather unavailable",
	labelCsrf: "csrf-test",
	labelRain24: "Rain 24 h",
	labelRain48: "Rain 48 h",
	labelWeatherTitle: "Weather",
	labelNext24h: "Next 24 hours",
	labelPeriodForecast: "Forecast period",
	wallConditionClear: "Clear",
	wallConditionPartlyCloudy: "Partly cloudy",
	wallConditionCloudy: "Cloudy",
	wallConditionFog: "Fog",
	wallConditionDrizzle: "Drizzle",
	wallConditionRain: "Rain",
	wallConditionSnow: "Snow",
	wallConditionThunderstorm: "Thunderstorm",
	wallConditionUnknown: "Unknown",
	labelWeatherOk: "Available",
	labelWeatherRefreshed: "Weather reloaded",
	labelWeatherRefreshFailed: "Weather refresh failed",
	labelValveUncertain: "Valve unclear",
	labelStartAccepted: "Start request for %s accepted.",
	labelStopAccepted: "Stop request for %s accepted.",
	labelDeviceConfirmed: "Device confirmed.",
	labelDeviceUnconfirmed: "Device did not confirm.",
	labelWinterLocked: "Start blocked by winter lock.",
	labelStopUnconfirmed: "Unconfirmed: zones %s.",
	labelStopFailedZones: "Not switched off: zones %s.",
	labelPeriod0: "Next 24 h",
	labelPeriod1: "24–48 h",
	labelPeriod2: "48–72 h",
	labelDay0: "Today",
	labelDay1: "Tomorrow",
	labelDay2: "Day after tomorrow",
};

function response(data, status = 200) {
	return { status, ok: status >= 200 && status < 300, json: async () => data };
}

function setup({ missingFinalRain = false, routes = {}, admin = false } = {}) {
	const root = new Element("div", { base: "", locale: "en", ...baseLabels });
	const nodes = new Map();
	const add = (selector, tag = "div", dataset = {}) => {
		const node = new Element(tag, dataset);
		node.ownerDocument = document;
		nodes.set(selector, node);
		root.append(node);
		return node;
	};
	const document = new Events();
	document.hidden = false;
	document.activeElement = new Element("body");
	document.body = new Element("body");
	document.body.ownerDocument = document;
	document.createElement = tag => {
		const node = new Element(tag);
		node.ownerDocument = document;
		return node;
	};
	const dialog = add("#stop-all-dialog");
	dialog.close = () => { dialog.closed = true; };
	for (const name of ["rest", "websocket", "weather", "mqtt", "winter"]) {
		add(`[data-status="${name}"]`, "span", { status: name });
	}
	for (const selector of [
		"[data-zone-list]", "[data-zone-updated]", "[data-feedback]",
		"[data-weather-icon]", "[data-weather-temperature]", "[data-weather-description]",
		"[data-weather-location]", "[data-weather-humidity]", "[data-weather-wind]",
		"[data-weather-rain-24]", "[data-weather-rain-48]", "[data-weather-provider]",
		"[data-weather-updated]", "[data-weather-rule]", "[data-rain-warning]",
		"[data-rain-summary]", "[data-hourly-bars]", "[data-daily-periods]",
		"[data-daily-hint]",
	]) add(selector);
	if (admin) {
		add("[data-hidden-zones]");
		add("[data-hidden-zones-count]", "span");
	}
	root.querySelector = selector => nodes.get(selector) || Element.prototype.querySelector.call(root, selector);
	root.querySelectorAll = selector => Element.prototype.querySelectorAll.call(root, selector);
	document.querySelector = selector => selector === ".dashboard[data-base]" ? root : null;

	const calls = [];
	const fetch = async (url, options = {}) => {
		calls.push({ url, options });
		const key = `${options.method || "GET"} ${url}`;
		if (routes[key]) return routes[key]();
		if (url === "/api/zones" && options.method !== "POST") {
			return response([{ id: 1, name: "Bed", is_active: 0, control_method: "loxone", loxone_output: "IrrigationValve1", moisture: 0 }]);
		}
		if (url === "/dashboard/weather-config") return response({ rainThresholdMm: 2, forecastDays: 1 });
		if (url === "/api/weather/complete") {
			const now = Date.now();
			return response({
				current: { temperature: 18, humidity: 45, windSpeed: 3, condition: "clear", emoji: "☀️" },
				forecast: { rainAmountForecastMm: 3, dailyPeriods: [] },
				forecastHourly: {
					time: Array.from({ length: 24 }, (_, i) => new Date(now + i * 3600000).toISOString()),
					precipitation: Array.from({ length: 24 }, (_, i) => missingFinalRain && i === 23 ? null : 0.2),
				},
				location: "Test garden",
				provider: "test",
				timestamp: new Date(now).toISOString(),
			});
		}
		if (url === "/api/weather/status") {
			return response({ status: "healthy", restriction: { reason: "rain", rainForecastMm: 3, rainThresholdMm: 2 } });
		}
		if (url === "/api/mqtt/status") return response({ enabled: true, connected: true });
		if (url === "/api/settings/winter-mode") return response({ enabled: false });
		if (url === "/api/zones/1/start") return response({ success: true });
		if (url === "/api/weather/refresh") return response({ success: true, message: "Wetterdaten aktualisiert" });
		if (url === "/api/operations/stop-all") return response({ success: true, zones_stopped: 1, sequences_stopped: 0 });
		throw new Error(`unexpected request ${url}`);
	};

	const location = { href: "http://viewer/", pathname: "/", search: "", assign() {} };
	let timer = 0;
	const timeouts = [];
	const window = Object.assign(new Events(), {
		location,
		matchMedia: () => ({ matches: false }),
		setInterval: () => ++timer,
		clearInterval() {},
		setTimeout: (fn, delay) => { timeouts.push({ fn, delay }); return ++timer; },
		clearTimeout() {},
	});
	const sockets = [];
	class TrackedWebSocket extends WebSocket {
		constructor(...args) { super(...args); sockets.push(this); }
	}
	vm.runInNewContext(source, {
		document, window, fetch, WebSocket: TrackedWebSocket, Element, URL, Intl, Date,
		Number, String, Set, Error, console, Promise, Array, Boolean, Object, JSON, Math, ZoneVisibility,
	});
	return { root, nodes, calls, document, sockets, timeouts };
}

async function settle() {
	for (let i = 0; i < 30; i++) await new Promise(resolve => setImmediate(resolve));
}

test("valve visibility uses the specified method and nonempty target, with safety exceptions", () => {
	for (const zone of [
		{ control_method: "loxone", loxone_output: "V1" },
		{ control_method: "tasmota", tasmota_topic: "garden", tasmota_relay: 0 },
	]) assert.equal(ZoneVisibility.hasValve(zone), true);
	for (const zone of [
		{}, { control_method: null }, { control_method: "mqtt", loxone_output: "V1", tasmota_topic: "garden" },
		{ control_method: "unknown", loxone_output: "V1" }, { control_method: "loxone", loxone_output: "  " },
		{ control_method: "tasmota", tasmota_topic: null }, { control_method: "tasmota", loxone_output: "V1" },
	]) {
		assert.equal(ZoneVisibility.hasValve(zone), false);
		assert.equal(ZoneVisibility.visible(zone), false);
		for (const active of [true, 1, "1"]) assert.equal(ZoneVisibility.visible({ ...zone, is_active: active }), true);
		assert.equal(ZoneVisibility.visible({ ...zone, valve_state: "uncertain" }), true);
	}
	assert.equal(ZoneVisibility.visible({ is_active: "0" }), false);
});

test("admin sees only actually hidden zones; safety exceptions remain stoppable", async () => {
	const zones = [
		{ id: 1, name: "Configured", control_method: "loxone", loxone_output: "V1" },
		{ id: 2, name: "Legacy", control_method: "mqtt" },
		{ id: 3, name: "Missing", control_method: "tasmota", tasmota_topic: "" },
		{ id: 4, name: "Running", is_active: "1" },
		{ id: 5, name: "Uncertain", is_active: 0, valve_state: "uncertain" },
	];
	const { nodes, sockets } = setup({ admin: true, routes: { "GET /api/zones": () => response(zones) } });
	await settle();
	const list = nodes.get("[data-zone-list]");
	assert.deepEqual(list.children.map(card => card.children[0].children[0].textContent), ["Configured", "Running", "Uncertain"]);
	assert.equal(nodes.get("[data-hidden-zones]").hidden, false);
	assert.equal(nodes.get("[data-hidden-zones-count]").textContent, "2 zones hidden");
	assert.equal(list.children[1].querySelector("[data-zone-action]").dataset.zoneAction, "stop");
	assert.equal(list.children[2].querySelector("[data-zone-action]").dataset.zoneAction, "stop");
	sockets.at(-1).dispatch("message", { data: JSON.stringify({ type: "zone_update", data: { zone_id: 4, is_active: 0 } }) });
	assert.equal(nodes.get("[data-hidden-zones-count]").textContent, "3 zones hidden");
});

test("empty states distinguish no zones from hidden zones for both roles", async () => {
	for (const admin of [false, true]) {
		for (const [zones, expected] of [[[], "No zones"], [[{ id: 1, control_method: "mqtt" }], "No zone with a valve"]]) {
			const { nodes } = setup({ admin, routes: { "GET /api/zones": () => response(zones) } });
			await settle();
			assert.equal(nodes.get("[data-zone-list]").textContent, expected);
			if (admin) {
				assert.equal(nodes.get("[data-hidden-zones]").hidden, zones.length === 0);
				if (zones.length) assert.equal(nodes.get("[data-hidden-zones-count]").textContent, "1 zone hidden");
			} else assert.equal(nodes.has("[data-hidden-zones]"), false);
		}
	}
});

test("zone focus survives live redraws and moves to the list if a safety exception disappears", async () => {
	const { nodes, sockets, document } = setup({ routes: {
		"GET /api/zones": () => response([{ id: 1, name: "Legacy", is_active: 1 }]),
	} });
	await settle();
	const list = nodes.get("[data-zone-list]");
	list.querySelector("[data-zone-action]").focus();
	const socket = sockets.at(-1);
	socket.dispatch("message", { data: JSON.stringify({ type: "moisture_update", data: { zone_id: 1, moisture: 10 } }) });
	assert.equal(document.activeElement.dataset.zoneId, "1");
	socket.dispatch("message", { data: JSON.stringify({ type: "zone_update", data: { zone_id: 1, is_active: 0 } }) });
	assert.equal(document.activeElement, list);
});

test("pending zone actions retain keyboard focus and do not send twice", async () => {
	let finish;
	const { root, nodes, calls, document } = setup({ routes: {
		"POST /api/zones/1/start": () => new Promise(resolve => { finish = resolve; }),
	} });
	await settle();
	const list = nodes.get("[data-zone-list]");
	list.querySelector("[data-zone-action]").focus();
	root.dispatch("click", { target: document.activeElement });
	const pending = list.querySelector("[data-zone-action]");
	assert.equal(document.activeElement, pending);
	assert.equal(pending.attributes["aria-disabled"], "true");
	root.dispatch("click", { target: pending });
	assert.equal(calls.filter(call => call.url === "/api/zones/1/start").length, 1);
	finish(response({ success: true }));
	await settle();
	assert.equal(document.activeElement, list.querySelector("[data-zone-action]"));
	assert.equal(document.activeElement.attributes["aria-disabled"], undefined);
});

test("dashboard loads zones and weather data with explicit status and rain warning", async () => {
	const { nodes } = setup();
	await settle();
	assert.match(nodes.get("[data-zone-list]").textContent, /Bed/);
	assert.match(nodes.get("[data-zone-list]").textContent, /0%/);
	assert.match(nodes.get("[data-weather-description]").textContent, /Clear/);
	assert.equal(nodes.get("[data-weather-provider]").textContent, "test");
	assert.equal(nodes.get("[data-rain-warning]").hidden, false);
	assert.match(nodes.get("[data-rain-summary]").textContent, /Total: 4\.8 mm/);
	assert.equal(nodes.get('[data-status="rest"]').textContent, "Connected");
	assert.equal(nodes.get('[data-status="weather"]').textContent, "Available");
	assert.equal(nodes.get("[data-weather-rule]").textContent, "Rain 3 mm >= 2 mm");
	assert.match(nodes.get("[data-rain-warning]").textContent, /3\.0 mm in 1 days \(threshold 2\.0 mm\)/);
	assert.equal(nodes.get('[data-status="mqtt"]').textContent, "Connected");
	assert.equal(nodes.get('[data-status="winter"]').textContent, "Inactive");
});

test("missing hourly rain stays unavailable and marks the total partial", async () => {
	const { nodes } = setup({ missingFinalRain: true });
	await settle();
	assert.match(nodes.get("[data-rain-summary]").textContent, /4\.6 mm.*partial data/);
	const bars = nodes.get("[data-hourly-bars]").children;
	assert.equal(bars[23].children[2].textContent, "—");
});

test("zone and global stop actions use CSRF and the specified endpoints", async () => {
	const { root, nodes, calls } = setup();
	await settle();
	const zoneButton = nodes.get("[data-zone-list]").querySelector("[data-zone-action]");
	assert.equal(zoneButton.dataset.zoneAction, "start");
	root.dispatch("click", { target: zoneButton });
	await settle();
	const start = calls.find(call => call.url === "/api/zones/1/start");
	assert.equal(start.options.method, "POST");
	assert.equal(start.options.body, "{}");
	assert.equal(start.options.headers["X-CSRF-Token"], "csrf-test");

	const stopButton = new Element("button", { globalStopConfirm: "" });
	root.dispatch("click", { target: stopButton });
	await settle();
	const stop = calls.find(call => call.url === "/api/operations/stop-all");
	assert.equal(stop.options.method, "POST");
	assert.equal(stop.options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(nodes.get("#stop-all-dialog").closed, true);
});

test("rolling forecast windows: missing values are not 0 %, short windows are partial", async () => {
	const forecast = {
		rainAmountForecastMm: 0,
		dailyPeriods: [
			{ start: "2026-12-09T10:00:00Z", end: "2026-12-10T10:00:00Z", hours: 24, available: true, rainProbability: 40 },
			{ start: "2026-12-10T10:00:00Z", end: "2026-12-11T10:00:00Z", hours: 24, available: false, rainProbability: null },
			{ start: "2026-12-11T10:00:00Z", end: "2026-12-12T04:00:00Z", hours: 18, available: true, rainProbability: 0 },
		],
	};
	const { nodes } = setup({ routes: { "GET /api/weather/complete": () => response({ current: {}, forecast }) } });
	await settle();
	const cards = nodes.get("[data-daily-periods]").children;
	assert.equal(cards.length, 3);
	assert.equal(cards[0].children[0].textContent, "Next 24 h");
	assert.match(cards[0].textContent, /40 %/);
	assert.match(cards[1].textContent, /24–48 h.*Not reported/);
	assert.doesNotMatch(cards[1].textContent, /0 %/);
	assert.match(cards[2].textContent, /0 % · partial data/);
	assert.equal(nodes.get("[data-daily-hint]").hidden, true);
});

test("without dailyPeriods (Node backend) the unmarked daily values carry a note", async () => {
	const { nodes } = setup({ routes: {
		"GET /api/weather/complete": () => response({ current: {}, forecast: { daily: [30, 0, 0] } }),
	} });
	await settle();
	const cards = nodes.get("[data-daily-periods]").children;
	assert.deepEqual(cards.map(card => card.children[0].textContent), ["Today", "Tomorrow", "Day after tomorrow"]);
	assert.equal(nodes.get("[data-daily-hint]").hidden, false);
});

test("weather failure keeps the rule status of the backend and shows no warning", async () => {
	const { nodes } = setup({ routes: {
		"GET /api/weather/complete": () => response({ success: false, error: "Weather data not available" }, 503),
		"GET /api/weather/status": () => response({ status: "unavailable", restriction: { reason: "no_data" } }),
	} });
	await settle();
	assert.equal(nodes.get('[data-status="weather"]').textContent, "Weather unavailable");
	assert.equal(nodes.get("[data-weather-rule]").textContent, "No weather data");
	assert.equal(nodes.get("[data-weather-description]").textContent, "Weather unavailable");
	assert.equal(nodes.get("[data-rain-warning]").hidden, true);
});

test("an uncertain valve is marked on the zone card", async () => {
	const { nodes } = setup({ routes: {
		"GET /api/zones": () => response([{ id: 4, name: "Lawn", is_active: 0, valve_state: "uncertain" }, { id: 9, name: "Hedge", is_active: 1, valve_state: "on" }]),
	} });
	await settle();
	const list = nodes.get("[data-zone-list]");
	assert.equal(list.children.length, 2);
	assert.match(list.children[0].textContent, /Lawn.*Valve unclear/);
	assert.doesNotMatch(list.children[1].textContent, /Valve unclear/);
	assert.equal(list.children[1].querySelector("[data-zone-action]").dataset.zoneAction, "stop");
});

test("dashboard hides control targets and labels compact facts for assistive technology", async () => {
	const { nodes } = setup({ routes: {
		"GET /api/zones": () => response([
			{ id: 1, name: "Bed", control_method: "tasmota", tasmota_topic: "garden", tasmota_relay: 2 },
			{ id: 2, name: "Lawn", control_method: "loxone", loxone_output: "IrrigationValve3" },
		]),
	} });
	await settle();
	const cards = nodes.get("[data-zone-list]").children;
	assert.doesNotMatch(cards.map(card => card.textContent).join(" "), /Tasmota|garden|Relay|Loxone|IrrigationValve3/);
	const facts = cards[0].children[1].children[0].children;
	assert.equal(facts[0].attributes["aria-label"], "Last watered: Never");
	assert.equal(facts[1].attributes["aria-label"], "Moisture: Not reported");
});

test("start feedback: accepted is not confirmed, winter lock 423 is no success", async () => {
	let answer = () => response({ success: true, confirmed: false });
	const { root, nodes, calls } = setup({ routes: { "POST /api/zones/1/start": () => answer() } });
	await settle();
	const button = () => nodes.get("[data-zone-list]").querySelector("[data-zone-action]");
	root.dispatch("click", { target: button() });
	await settle();
	const feedback = nodes.get("[data-feedback]");
	assert.equal(feedback.textContent, "Start request for Bed accepted. Device did not confirm.");
	assert.match(feedback.className, /is-error/);

	answer = () => response({ success: false, error: "Wintersperre aktiv", message: "Bewässerung gesperrt" }, 423);
	root.dispatch("click", { target: button() });
	await settle();
	assert.equal(feedback.textContent, "Start blocked by winter lock.");
	assert.equal(calls.filter(call => call.url === "/api/zones/1/start").length, 2, "no automatic retry");
});

test("global stop reports unconfirmed and failed zones", async () => {
	let answer = () => response({ success: true, zones_stopped: 2, sequences_stopped: 1, unconfirmed_zones: [3] });
	const { root, nodes } = setup({ routes: { "POST /api/operations/stop-all": () => answer() } });
	await settle();
	const stopButton = new Element("button", { globalStopConfirm: "" });
	root.dispatch("click", { target: stopButton });
	await settle();
	const feedback = nodes.get("[data-feedback]");
	assert.equal(feedback.textContent, "2 zones and 1 sequences stopped Unconfirmed: zones 3.");

	answer = () => response({ success: false, error: "1 Zonen konnten nicht ausgeschaltet werden", zones_stopped: 1, sequences_stopped: 0, failed_zones: [{ zone_id: 5, error: "timeout" }] }, 502);
	root.dispatch("click", { target: stopButton });
	await settle();
	assert.match(feedback.textContent, /^Stop failed: .* 1 zones and 0 sequences stopped Not switched off: zones 5\.$/);
});

test("manual weather refresh posts with CSRF and reloads the complete data", async () => {
	const { root, calls, nodes } = setup();
	await settle();
	const before = calls.filter(call => call.url === "/api/weather/complete").length;
	const button = new Element("button", { weatherRefresh: "" });
	button.matches = selector => selector === "button" || selector === "[data-weather-refresh]";
	root.dispatch("click", { target: button });
	await settle();
	const refresh = calls.find(call => call.url === "/api/weather/refresh");
	assert.equal(refresh.options.method, "POST");
	assert.equal(refresh.options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(calls.filter(call => call.url === "/api/weather/complete").length, before + 1);
	assert.equal(nodes.get("[data-feedback]").textContent, "Weather reloaded");
	assert.equal(button.disabled, false);
});

test("mqtt_status events reload the MQTT status from REST", async () => {
	const { calls, sockets } = setup();
	await settle();
	const before = calls.filter(call => call.url === "/api/mqtt/status").length;
	sockets.at(-1).dispatch("message", { data: JSON.stringify({ type: "mqtt_status", connected: false }) });
	await settle();
	assert.equal(calls.filter(call => call.url === "/api/mqtt/status").length, before + 1);
});

test("live zone events update by ID; a closed connection reconnects after 5 s with a REST sync", async () => {
	const { nodes, calls, sockets, timeouts } = setup({ routes: {
		"GET /api/zones": () => response([{ id: 7, name: "Bed", is_active: 0, control_method: "loxone", loxone_output: "V7" }, { id: 12, name: "Lawn", is_active: 0, moisture: null, control_method: "tasmota", tasmota_topic: "lawn" }]),
	} });
	await settle();
	const socket = sockets.at(-1);
	socket.readyState = 1;
	socket.dispatch("message", { data: JSON.stringify({ type: "zone_update", data: { zone_id: 12, is_active: true } }) });
	socket.dispatch("message", { data: JSON.stringify({ type: "moisture_update", data: { zone_id: 7, moisture: 0 } }) });
	socket.dispatch("message", { data: JSON.stringify({ type: "zone_update", data: { zone_id: 99, is_active: true } }) });
	const cards = nodes.get("[data-zone-list]").children;
	assert.match(cards[1].textContent, /Lawn.*Active/);
	assert.match(cards[0].textContent, /0%/, "0 is a moisture value, not missing");

	const zoneLoads = calls.filter(call => call.url === "/api/zones").length;
	socket.dispatch("close", { code: 1013 });
	await settle();
	assert.equal(nodes.get('[data-status="websocket"]').textContent, "Disconnected");
	assert.equal(calls.filter(call => call.url === "/api/zones").length, zoneLoads + 1);
	const retry = timeouts.find(item => item.delay === 5000);
	assert.ok(retry, "reconnect scheduled after 5 s");
	retry.fn();
	assert.notEqual(sockets.at(-1), socket);
});

test("invalid zone responses show an error", async () => {
	const { nodes } = setup({ routes: {
		"GET /api/zones": () => response({ zones: [] }),
	} });
	await settle();
	assert.match(nodes.get("[data-feedback]").className, /is-error/);
	assert.equal(nodes.get('[data-status="rest"]').textContent, "Unavailable");
	assert.equal(nodes.get("[data-zone-list]").attributes["aria-busy"], "false");
});

test("disabled moisture is hidden even for a queued moisture event", async () => {
	const { nodes, sockets } = setup({ routes: {
		"GET /api/zones": () => response([{ id: 7, name: "Bed", is_active: 0, moisture: 42, moisture_status: "disabled", control_method: "loxone", loxone_output: "V7" }]),
	} });
	await settle();
	const socket = sockets.at(-1);
	socket.dispatch("message", { data: JSON.stringify({ type: "moisture_update", data: { zone_id: 7, moisture: 21 } }) });
	assert.doesNotMatch(nodes.get("[data-zone-list]").children[0].textContent, /42%|21%|Moisture/);
});
