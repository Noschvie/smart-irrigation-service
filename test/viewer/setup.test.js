// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Request contracts of the settings page (plan step 7, A10 to A18).

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const model = require("../../internal/viewer/web/static/setup.js");

const weather = {
	provider: "open-meteo", apiKey: "secret", latitude: "48.7", longitude: "16.65",
	thresholdMm: "2", forecastDays: "1", minimumCelsius: "5",
};

test("settings links select only an existing tab by fragment", () => {
	const tabs = ["system", "zones", "weather", "sensors", "irrigation", "maintenance"].map(setupTab => ({ dataset: { setupTab } }));
	assert.equal(model.tabFromHash(tabs, "#zones"), tabs[1]);
	assert.equal(model.tabFromHash(tabs, "#unknown"), undefined);
	assert.equal(model.tabFromHash(tabs, ""), undefined);
});

function setupPage(hash = "") {
	const ids = ["system", "zones", "weather", "sensors", "irrigation", "maintenance"];
	const element = () => ({
		dataset: {}, listeners: {}, hidden: false, attributes: {},
		addEventListener(type, fn) { this.listeners[type] = fn; },
		setAttribute(name, value) { this.attributes[name] = value; },
		focus() { this.focused = true; },
		querySelector() { return null; },
	});
	const tabs = ids.map(id => Object.assign(element(), { dataset: { setupTab: id } }));
	const panels = ids.map(id => Object.assign(element(), { dataset: { setupPanel: id }, hidden: id !== "system" }));
	const controls = new Map();
	const getControl = selector => {
		if (!controls.has(selector)) controls.set(selector, element());
		return controls.get(selector);
	};
	const root = {
		dataset: { base: "", csrf: "", stopFirst: "Stop" }, isConnected: true,
		querySelector(selector) {
			if (selector === '[data-setup-panel="zones"]') return panels[1];
			return getControl(selector);
		},
		querySelectorAll(selector) {
			if (selector === "[data-setup-tab]") return tabs;
			if (selector === "[data-setup-panel]") return panels;
			if (selector === "[data-control-edit]") return [edit];
			return [];
		},
	};
	const page = { root };
	const edit = Object.assign(element(), { dataset: { controlEdit: "1" } });
	const docListeners = {};
	const doc = { hidden: false, querySelector: () => page.root, addEventListener(type, fn) { docListeners[type] = fn; } };
	const listeners = {};
	const loc = { hash, pathname: "/setup", search: "?source=test" };
	let timer;
	let requests = 0;
	let timers = 0;
	const win = {
		location: loc,
		history: { state: { existing: true }, replaceState(state, unused, value) {
			assert.deepEqual(state, { existing: true });
			loc.hash = value;
		} },
		addEventListener(type, fn) { listeners[type] = fn; },
		removeEventListener(type) { delete listeners[type]; },
		setInterval(fn, ms) { assert.equal(ms, 10000); timer = fn; return ++timers; },
		clearInterval() {},
	};
	const fetch = async url => {
		if (url !== "/api/zones") return new Promise(() => {});
		requests++;
		return { ok: true, status: 200, json: async () => [{ id: 1, is_active: 1 }] };
	};
	const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/setup.js"), "utf8");
	vm.runInNewContext(source, { document: doc, window: win, location: loc, fetch, CSS: { escape: value => value } });
	return { tabs, panels, controls, doc, loc, listeners, edit, tick: () => timer(), requests: () => requests, page, docListeners, timers: () => timers };
}

test("six setup tabs support keyboard navigation, fragments and reload", () => {
	const page = setupPage("#zones");
	const selected = () => page.tabs.findIndex(tab => tab.attributes["aria-selected"] === "true");
	const key = (index, key) => {
		let prevented = false;
		page.tabs[index].listeners.keydown({ key, preventDefault() { prevented = true; } });
		assert.equal(prevented, true);
	};
	assert.equal(selected(), 1);
	assert.equal(page.panels[1].hidden, false);
	key(1, "ArrowLeft");
	assert.equal(selected(), 0);
	assert.equal(page.loc.hash, "#system");
	key(0, "ArrowLeft");
	assert.equal(selected(), 5);
	assert.equal(page.tabs[5].focused, true);
	assert.equal(page.tabs[5].tabIndex, 0);
	key(5, "ArrowRight");
	assert.equal(selected(), 0);
	key(0, "End");
	assert.equal(selected(), 5);
	key(5, "Home");
	assert.equal(selected(), 0);
	page.tabs[4].listeners.click();
	assert.equal(page.loc.hash, "#irrigation");
	assert.equal(page.panels[4].hidden, false);
	assert.equal(setupPage(page.loc.hash).panels[4].hidden, false);
	page.loc.hash = "#zones";
	page.listeners.hashchange();
	assert.equal(selected(), 1);
	page.loc.hash = "#unknown";
	page.listeners.hashchange();
	assert.equal(selected(), 0);
	assert.equal(setupPage("#unknown").panels[0].hidden, false);
	assert.equal(setupPage("").panels[0].hidden, false);
});

test("control locks refresh only in the visible zones tab or an open dialog", async () => {
	const page = setupPage("#irrigation");
	const dialog = page.controls.get("#setup-control-dialog");
	await page.tick();
	assert.equal(page.requests(), 0);
	page.tabs[1].listeners.click();
	await page.tick();
	assert.equal(page.requests(), 1);
	assert.equal(page.edit.disabled, true);
	page.doc.hidden = true;
	await page.tick();
	assert.equal(page.requests(), 1);
	page.doc.hidden = false;
	page.tabs[4].listeners.click();
	dialog.open = true;
	await page.tick();
	assert.equal(page.requests(), 2);
	dialog.open = false;
	await page.tick();
	assert.equal(page.requests(), 2);
});

test("weather payload follows 5.3 and sends no key for Open-Meteo (A10)", () => {
	assert.deepEqual(model.weatherPayload(weather).weather, {
		provider: "open-meteo", apiKey: "",
		location: { latitude: 48.7, longitude: 16.65 },
		rain: { thresholdMm: 2, forecastDays: 1 },
		temperature: { minimumCelsius: 5 },
	});
});

test("an empty OpenWeatherMap key stays empty, the backend keeps the stored one (A11)", () => {
	assert.equal(model.weatherPayload({ ...weather, provider: "openweathermap", apiKey: "  " }).weather.apiKey, "");
	assert.equal(model.weatherPayload({ ...weather, provider: "openweathermap", apiKey: " k " }).weather.apiKey, "k");
});

test("weather payload rejects values outside the backend test", () => {
	for (const change of [{ latitude: "91" }, { longitude: "-181" }, { latitude: "" }, { thresholdMm: "-1" },
		{ forecastDays: "6" }, { forecastDays: "1.5" }, { minimumCelsius: "" }]) {
		assert.equal(model.weatherPayload({ ...weather, ...change }).error, "weather", JSON.stringify(change));
	}
});

test("zone names and default duration are separate saves (A12)", () => {
	assert.deepEqual(model.zoneNamesPayload([{ id: "1", name: " Beet " }]).body, { zones: [{ id: 1, name: "Beet" }] });
	assert.equal(model.zoneNamesPayload([{ id: 1, name: "" }]).error, "zoneName");
	assert.equal("weather" in model.zoneNamesPayload([{ id: 1, name: "A" }]).body, false);
	assert.deepEqual(model.defaultDuration("15").body, { default_duration: 15 });
	for (const value of ["0", "121", "1.5", ""]) assert.equal(model.defaultDuration(value).error, "duration", value);
});

test("new zones include their selected control target (O-46)", () => {
	const result = model.zoneCreatePayload({ name: "Hecke", position: "", method: "loxone", loxoneOutput: "IrrigationValve4", defaultDuration: "10" });
	assert.deepEqual(result.body, {
		name: "Hecke", position: "unbekannt", control_method: "loxone",
		loxone_output: "IrrigationValve4", loxone_input: "", default_duration: 10,
	});
	assert.equal("id" in result.body, false);
	assert.equal(model.zoneCreatePayload({ name: "Hecke", method: "loxone", loxoneOutput: " ", defaultDuration: "10" }).error, "outputInvalid");
	assert.deepEqual(model.zoneCreatePayload({ name: " Beet ", method: "tasmota", topic: " valve-1 ", relay: "2", defaultDuration: "10" }).body, {
		name: "Beet", position: "unbekannt", control_method: "tasmota", tasmota_topic: "valve-1",
		tasmota_relay: 2, loxone_input: "", default_duration: 10,
	});
	assert.equal(model.suggestedOutput([{ id: 1 }, { id: 7 }]), "IrrigationValve8");
	assert.equal(model.suggestedOutput([]), "IrrigationValve1");
});

test("control payload validates both methods and Tasmota bounds", () => {
	assert.deepEqual(model.controlPayload({ method: "loxone", loxoneOutput: " Valve " }).body,
		{ control_method: "loxone", loxone_output: "Valve" });
	for (const relay of ["1", "32"]) {
		assert.deepEqual(model.controlPayload({ method: "tasmota", topic: "garden", relay }).body,
			{ control_method: "tasmota", tasmota_topic: "garden", tasmota_relay: Number(relay) });
	}
	for (const topic of ["", " ", "a/b", "a+b", "a#b"]) {
		assert.equal(model.controlPayload({ method: "tasmota", topic, relay: "1" }).error, "topicInvalid");
	}
	for (const relay of ["", "0", "33", "1.5", "-1"]) {
		assert.equal(model.controlPayload({ method: "tasmota", topic: "garden", relay }).error, "relayInvalid");
	}
	assert.equal(model.controlPayload({ method: "mqtt" }).error, "controlInvalid");
	assert.deepEqual(model.deviceTestPayload({ topic: " probe ", relay: "32" }).body, { topic: "probe", relay: 32 });
	assert.equal(model.deviceTestPayload({ topic: "a/#", relay: "1" }).error, "topicInvalid");
	assert.equal(model.deviceTestPayload({ topic: "probe", relay: "33" }).error, "relayInvalid");
});

test("running zones are locked for boolean and SQLite activity values (O-47)", () => {
	for (const is_active of [true, 1, "1"]) assert.equal(model.zoneRunning({ is_active }), true);
	for (const is_active of [false, 0, "0", null]) assert.equal(model.zoneRunning({ is_active }), false);
});

test("control save rechecks activity and never writes when active or cancelled", async () => {
	const calls = [];
	const send = async (id, body) => calls.push({ id, body });
	const body = model.controlPayload({ method: "tasmota", topic: "garden", relay: "2" }).body;
	assert.deepEqual(await model.updateControl(4, body, async () => ({ is_active: 1 }), send, () => true), { error: "stopFirst" });
	assert.deepEqual(await model.updateControl(4, body, async () => ({ is_active: 0 }), send, () => false), { cancelled: true });
	assert.equal(calls.length, 0);
	assert.deepEqual(await model.updateControl(4, body, async () => ({ is_active: 0 }), send, () => true), { saved: true });
	assert.deepEqual(calls, [{ id: 4, body }]);
});

test("backend control and device test errors map to translated messages", () => {
	const expected = [
		["MQTT nicht verbunden", "mqttUnavailable"],
		["Timeout - Keine Antwort", "deviceTimeout"],
		["Topic erforderlich", "topicInvalid"],
		["tasmota_topic fehlt für Steuerungsart tasmota", "topicInvalid"],
		["tasmota_topic darf weder / noch + oder # enthalten", "topicInvalid"],
		["tasmota_relay muss zwischen 1 und 32 liegen", "relayInvalid"],
		["relay muss eine positive Zahl sein", "relayInvalid"],
		["loxone_output fehlt für Steuerungsart loxone", "outputInvalid"],
		["control_method fehlt (loxone oder tasmota)", "controlInvalid"],
		["control_method muss eine Zeichenkette sein", "controlInvalid"],
		["Zone nicht gefunden", "zoneNotFound"],
	];
	for (const [message, key] of expected) assert.equal(model.backendMessageKey(message), key, message);
	assert.equal(model.backendMessageKey('Unbekannte Steuerungsart "mqtt" (loxone oder tasmota)'), "controlInvalid");
	assert.equal(model.backendMessageKey("Something else"), null);
	assert.equal(model.backendMessageKey(undefined), null);

	// The mapped texts must still exist in the Go backend; a changed message
	// would otherwise silently fall back to the untranslated German text.
	const root = path.join(__dirname, "..", "..", "internal");
	const sources = [];
	const walk = dir => {
		for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
			const file = path.join(dir, entry.name);
			if (entry.isDirectory()) { if (entry.name !== "viewer") walk(file); }
			else if (entry.name.endsWith(".go") && !entry.name.endsWith("_test.go")) sources.push(fs.readFileSync(file, "utf8"));
		}
	};
	walk(root);
	const backend = sources.join("\n");
	for (const [message] of expected) assert.ok(backend.includes(message), `backend message missing: ${message}`);
	assert.ok(backend.includes("Unbekannte Steuerungsart %q"));
});

test("seasonal factors are exactly twelve values from 0 to 1, January first (A15)", () => {
	const percentages = ["0", "0", "0", "60", "80", "90", "100", "100", "90", "70", "0", "0"];
	assert.deepEqual(model.seasonalPayload(percentages).body, { factors: [0, 0, 0, 0.6, 0.8, 0.9, 1, 1, 0.9, 0.7, 0, 0] });
	assert.equal(model.seasonalPayload(percentages.slice(1)).error, "seasonal");
	assert.equal(model.seasonalPayload([...percentages.slice(1), "101"]).error, "seasonal");
	assert.equal(model.seasonalPayload([...percentages.slice(1), ""]).error, "seasonal");
	assert.equal(model.seasonalPercent([{ month: 4, factor: 0.6 }], 4), 60);
	assert.equal(model.seasonalPercent([{ month: 4, factor: 0 }], 4), 0);
	assert.equal(model.seasonalPercent([], 4), 100);
});

test("daily check in both modes (A16)", () => {
	assert.deepEqual(model.dailyCheckPayload({ enabled: true, time: "04:00", mode: "sequence", sequenceId: "2" }).body,
		{ enabled: true, time: "04:00", mode: "sequence", sequence_id: "2" });
	assert.deepEqual(model.dailyCheckPayload({ enabled: true, time: "05:30", mode: "zones", sequenceId: "2" }).body,
		{ enabled: true, time: "05:30", mode: "zones", sequence_id: null });
	assert.equal(model.dailyCheckPayload({ enabled: true, time: "04:00", mode: "sequence", sequenceId: "" }).error, "sequence");
	assert.equal(model.dailyCheckPayload({ enabled: false, time: "04:00", mode: "sequence", sequenceId: "" }).body.sequence_id, null);
});

test("moisture settings send only the changed field (A17)", () => {
	assert.deepEqual(model.moisturePayload("moisture_threshold", "0").body, { moisture_threshold: 0 });
	assert.deepEqual(model.moisturePayload("moisture_optimal", "60").body, { moisture_optimal: 60 });
	assert.deepEqual(model.moisturePayload("auto_water_enabled", true).body, { auto_water_enabled: 1 });
	assert.deepEqual(model.moisturePayload("auto_water_enabled", false).body, { auto_water_enabled: 0 });
	assert.equal(model.moisturePayload("moisture_threshold", "101").error, "moisture");
	assert.equal(model.moisturePayload("moisture_threshold", "").error, "moisture");
});

test("a boosted navigation initializes each settings page once", () => {
	const { page, docListeners, timers } = setupPage();
	assert.equal(timers(), 1);
	docListeners["htmx:afterSettle"]();
	assert.equal(timers(), 1);
	page.root = null; // another page
	docListeners["htmx:afterSwap"]();
	assert.equal(timers(), 1);
	page.root = setupPage().page.root; // back on a new settings page
	docListeners["htmx:afterSwap"]();
	docListeners["htmx:afterSettle"]();
	assert.equal(timers(), 2);
});

test("the weather factor settings are checked and sent as numbers (O-58)", () => {
	const values = { enabled: true, days: "3", referenceMm: "4.8", maxPercent: "150" };
	assert.deepEqual(model.evapotranspirationPayload(values),
		{ body: { evapotranspiration: { enabled: true, days: 3, referenceMm: 4.8, maxPercent: 150 } } });
	for (const change of [{ days: "" }, { days: "0" }, { days: "8" }, { days: "1.5" }, { referenceMm: "" }, { referenceMm: "0.4" },
		{ referenceMm: "15.1" }, { maxPercent: "99" }, { maxPercent: "201" }, { maxPercent: "" }]) {
		assert.deepEqual(model.evapotranspirationPayload({ ...values, ...change }), { error: "evapotranspiration" }, JSON.stringify(change));
	}
	assert.equal(model.fill("{a} % in {b}, {c}", { a: 0, b: 3 }), "0 % in 3, {c}");
});

test("the expected PulseTime is a whole number of minutes", () => {
	assert.deepEqual(model.pulseTimePayload("15"), { body: { tasmota: { pulseTimeMinutes: 15 } } });
	assert.deepEqual(model.pulseTimePayload("1080"), { body: { tasmota: { pulseTimeMinutes: 1080 } } });
	for (const value of ["", "0", "-5", "1081", "1.5", "x"]) {
		assert.deepEqual(model.pulseTimePayload(value), { error: "pulseTime" }, value);
	}
});

test("the notification events are sent as booleans", () => {
	assert.deepEqual(model.notificationsPayload({ valveFailure: true, dailyCheck: false, other: true }), {
		body: { notifications: { valveFailure: true, weatherOutage: false, runInterrupted: false, dailyCheck: false } },
	});
});
