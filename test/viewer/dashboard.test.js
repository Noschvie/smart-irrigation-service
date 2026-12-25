// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// The server renders zones and weather (dashboard_render_test.go); these
// tests cover what dashboard.js does with the sections: replacing changed
// parts, actions, live events and the life cycle.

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
	dispatch(type, event = {}) { for (const fn of [...(this.listeners[type] || [])]) fn(event); }
}

const camel = name => name.slice(5).replace(/-(\w)/g, (_, char) => char.toUpperCase());
let page; // the document of the running test

// Element is a DOM element as far as dashboard.js uses it.
class Element extends Events {
	constructor(tag, attributes = {}) {
		super();
		this.tag = tag;
		this.attributes = attributes;
		this.children = [];
		this.text = "";
		this.parent = null;
		const element = this;
		this.dataset = new Proxy({}, {
			get: (_, key) => element.attributes[Object.keys(element.attributes).find(name => name.startsWith("data-") && camel(name) === key)],
			set: (_, key, value) => {
				element.attributes[`data-${key.replace(/[A-Z]/g, char => `-${char.toLowerCase()}`)}`] = String(value);
				return true;
			},
		});
	}
	get hidden() { return "hidden" in this.attributes; }
	set hidden(value) { if (value) this.attributes.hidden = ""; else delete this.attributes.hidden; }
	setAttribute(name, value) { this.attributes[name] = String(value); }
	removeAttribute(name) { delete this.attributes[name]; }
	hasAttribute(name) { return name in this.attributes; }
	append(child) { child.parent = this; this.children.push(child); }
	get textContent() { return this.text + this.children.map(child => child.textContent).join(""); }
	set textContent(value) { this.text = String(value); this.children = []; }
	matches(selector) {
		const [, id, tag, name, value] = selector.match(/^(?:#([\w-]+)|(\w+)|\[([\w-]+)(?:="([^"]*)")?\])$/);
		if (id) return this.attributes.id === id;
		if (tag) return this.tag === tag;
		return name in this.attributes && (value === undefined || this.attributes[name] === value);
	}
	closest(selector) { return this.matches(selector) ? this : this.parent?.closest(selector) ?? null; }
	contains(target) { return this === target || this.children.some(child => child.contains(target)); }
	querySelectorAll(selector) {
		return this.children.flatMap(child => [...(child.matches(selector) ? [child] : []), ...child.querySelectorAll(selector)]);
	}
	querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
	replaceWith(next) {
		next.parent = this.parent;
		this.parent.children[this.parent.children.indexOf(this)] = next;
		this.parent = null;
	}
	outer() { return JSON.stringify([this.tag, Object.entries(this.attributes).sort(), this.text, this.children.map(child => child.outer())]); }
	isEqualNode(other) { return this.outer() === other.outer(); }
	focus() { page.activeElement = this; }
}

// parse reads the small HTML of the tests: elements, attributes and text,
// without ">" in values. It is no general HTML parser.
function parse(html) {
	const root = new Element("body");
	let current = root;
	for (const piece of html.split("<").slice(1)) {
		const end = piece.indexOf(">");
		const inside = piece.slice(0, end);
		if (inside.startsWith("/")) current = current.parent;
		else {
			const [tag] = inside.split(" ", 1);
			const attributes = [...inside.slice(tag.length).matchAll(/([\w-]+)(?:="([^"]*)")?/g)];
			const element = new Element(tag, Object.fromEntries(attributes.map(([, name, value = ""]) => [name, value])));
			current.append(element);
			current = element;
		}
		current.text += piece.slice(end + 1);
	}
	return root;
}

const card = (id, name, action, label) =>
	`<article><h3>${name}</h3><button data-zone-action="${action}" data-zone-id="${id}" data-zone-name="${name}">${label}</button></article>`;
const zonesHTML = (cards = card(1, "Bed", "start", "Start"), updated = "12:00") =>
	`<section data-section="zones" data-state="ready"><p data-part="zones-updated">${updated}</p><div data-part="zones" tabindex="-1">${cards}</div></section>`;
const weatherHTML = (state = "ready", text = "18 °C") =>
	`<section data-section="weather" data-state="${state}"><button data-weather-refresh>Refresh</button><div data-part="weather">${text}</div><details><p data-part="hourly">rain</p></details></section>`;

const labels = {
	csrf: "csrf-test", base: "/irrigation", "label-error": "Request failed", "label-starting": "Starting", "label-stopping": "Stopping",
	"label-stop-result": "%d zones and %d sequences stopped", "label-stop-none": "Nothing was active", "label-stop-failed": "Stop failed",
	"label-zone-failed": "Zone action failed", "label-weather-refreshed": "Weather reloaded", "label-weather-refresh-failed": "Weather refresh failed",
	"label-start-accepted": "Start request for %s accepted.", "label-stop-accepted": "Stop request for %s accepted.",
	"label-device-confirmed": "Device confirmed.", "label-device-unconfirmed": "Device did not confirm.",
	"label-winter-locked": "Start blocked by winter lock.", "label-stop-unconfirmed": "Unconfirmed: zones %s.",
	"label-stop-failed-zones": "Not switched off: zones %s.",
	"label-pause-set": "Pause saved.", "label-pause-ended": "Pause over.", "label-pause-invalid": "Invalid period.", "label-pause-failed": "Pause unchanged",
};

const json = (data, status = 200) => ({ status, ok: status < 300, json: async () => data, text: async () => JSON.stringify(data) });
const fragment = html => ({ status: 200, ok: true, json: async () => { throw new Error("HTML"); }, text: async () => html });

const pauseHTML = '<button data-dialog-open="pause-dialog">Pause</button><dialog id="pause-dialog"><button data-pause-hours="48">48 h</button>' +
	'<form data-pause-form><input id="pause-start"></input><input id="pause-end"></input><p data-pause-error hidden></p></form></dialog>';

function dashboard(zones, weather) {
	const attributes = Object.entries(labels).map(([key, value]) => `data-${key}="${value}"`).join(" ");
	return parse(`<div data-dashboard ${attributes}><div data-feedback hidden></div>${zones}${weather}<dialog id="stop-all-dialog"><button data-global-stop-confirm>Stop all</button></dialog>${pauseHTML}</div>`);
}

function setup({ zones = zonesHTML(), weather = weatherHTML(), routes = {} } = {}) {
	const document = new Events();
	page = document;
	document.hidden = false;
	document.body = dashboard(zones, weather);
	document.activeElement = document.body;
	document.querySelector = selector => document.body.querySelector(selector);
	const env = { document, calls: [], timeouts: [], intervals: new Map() };
	env.routes = {
		"GET /fragments/dashboard/zones": () => fragment(zones),
		"GET /fragments/dashboard/weather": () => fragment(weatherHTML()),
		"POST /api/zones/1/start": () => json({ success: true, confirmed: true }),
		"POST /api/zones/1/stop": () => json({ success: true }),
		"POST /api/weather/refresh": () => json({ success: true }),
		"POST /api/operations/stop-all": () => json({ success: true, zones_stopped: 1, sequences_stopped: 0 }),
		...routes,
	};
	const fetch = async (url, options = {}) => {
		const key = `${options.method || "GET"} ${url.replace(/^\/irrigation/, "")}`;
		env.calls.push({ key, options });
		return env.routes[key]();
	};
	let timer = 0;
	const location = { pathname: "/irrigation/", search: "", assign(url) { env.redirect = url; } };
	env.window = Object.assign(new Events(), {
		location,
		setInterval: (fn, delay) => { env.intervals.set(++timer, { fn, delay }); return timer; },
		clearInterval: id => env.intervals.delete(id),
		setTimeout: (fn, delay) => { env.timeouts.push({ fn, delay }); return ++timer; },
		clearTimeout() {},
	});
	class DOMParser { parseFromString(html) { return parse(html); } }
	env.dialog = () => document.querySelector("#stop-all-dialog");
	env.dialog().close = () => { env.closed = true; };
	document.querySelector("#pause-dialog").close = () => { env.pauseClosed = true; };
	env.part = name => document.querySelector(`[data-part="${name}"]`);
	env.button = () => document.querySelector("[data-zone-action]");
	env.feedback = () => document.querySelector("[data-feedback]");
	env.count = key => env.calls.filter(call => call.key === key).length;
	env.click = target => document.querySelector("[data-dashboard]").dispatch("click", { target });
	env.live = (type, message) => document.dispatch("viewer:live", { detail: { type, message } });
	vm.runInNewContext(source, { document, window: env.window, fetch, DOMParser, Element, Error, String, Number, Boolean, Array, Map, encodeURIComponent });
	document.dispatch("DOMContentLoaded");
	return env;
}

async function settle() {
	for (let i = 0; i < 30; i++) await new Promise(resolve => setImmediate(resolve));
}

const zonesPath = "GET /fragments/dashboard/zones";
const weatherPath = "GET /fragments/dashboard/weather";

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

test("a page that arrived complete is checked for new zones and not redrawn", async () => {
	const env = setup();
	const before = [env.part("zones"), env.part("zones-updated"), env.part("weather")];
	await settle();
	assert.equal(env.count(zonesPath), 1);
	assert.equal(env.count(weatherPath), 0);
	assert.deepEqual([env.part("zones"), env.part("zones-updated"), env.part("weather")].map((part, i) => part === before[i]), [true, true, true]);
	assert.equal(env.feedback().hidden, true);
	assert.deepEqual([...env.intervals.values()].map(item => item.delay), [30000, 300000]);
});

test("missing weather is fetched at once and again while it is pending", async () => {
	let state = "pending";
	const env = setup({ weather: weatherHTML("pending", "Loading"), routes: { [weatherPath]: () => fragment(weatherHTML(state)) } });
	await settle();
	assert.equal(env.count(weatherPath), 1);
	state = "ready";
	env.timeouts.find(item => item.delay === 2000).fn();
	await settle();
	assert.equal(env.part("weather").textContent, "18 °C");
	assert.equal(env.count(weatherPath), 2);
	assert.equal(env.timeouts.filter(item => item.delay === 2000).length, 1);
});

test("live events reload the zones and replace only changed parts", async () => {
	const env = setup();
	await settle();
	const [updated, hourly] = [env.part("zones-updated"), env.part("hourly")];
	env.routes[zonesPath] = () => fragment(zonesHTML(card(1, "Bed", "stop", "Stop")));
	env.live("message", { type: "zone_update", data: { zone_id: 1, is_active: true } });
	await settle();
	assert.equal(env.button().dataset.zoneAction, "stop");
	assert.equal(env.part("zones-updated"), updated);
	assert.equal(env.part("hourly"), hourly);
	const count = env.count(zonesPath);
	env.live("message", { type: "mqtt_status", connected: true });
	await settle();
	assert.equal(env.count(zonesPath), count);
	for (const type of ["open", "close"]) env.live(type);
	await settle();
	assert.equal(env.count(zonesPath), count + 2, "a new or lost connection syncs the zones");
});

test("events during a request cause exactly one more", async () => {
	const answers = [];
	const env = setup({ routes: { [zonesPath]: () => new Promise(resolve => answers.push(resolve)) } });
	for (let i = 0; i < 3; i++) env.live("message", { type: "moisture_update" });
	assert.equal(answers.length, 1);
	answers[0](fragment(zonesHTML()));
	await settle();
	assert.equal(answers.length, 2);
	answers[1](fragment(zonesHTML()));
	await settle();
	assert.equal(answers.length, 2);
});

test("the keyboard focus survives an update and moves to the list if the zone disappears", async () => {
	const env = setup();
	await settle();
	env.button().focus();
	env.routes[zonesPath] = () => fragment(zonesHTML(card(2, "Lawn", "start", "Start") + card(1, "Bed", "stop", "Stop")));
	env.live("message", { type: "zone_update" });
	await settle();
	assert.equal(env.document.activeElement.dataset.zoneId, "1");
	assert.equal(env.document.activeElement.dataset.zoneAction, "stop");
	env.routes[zonesPath] = () => fragment(zonesHTML(card(2, "Lawn", "start", "Start")));
	env.live("message", { type: "zone_update" });
	await settle();
	assert.equal(env.document.activeElement, env.part("zones"));
});

test("a pending action keeps the focus, survives updates and is not sent twice", async () => {
	let finish;
	const env = setup({ routes: { "POST /api/zones/1/start": () => new Promise(resolve => { finish = resolve; }) } });
	await settle();
	env.button().focus();
	env.click(env.button());
	env.routes[zonesPath] = () => fragment(zonesHTML(undefined, "12:01"));
	env.live("message", { type: "moisture_update" });
	await settle();
	assert.equal(env.button().textContent, "Starting");
	assert.equal(env.button().attributes["aria-disabled"], "true");
	assert.equal(env.document.activeElement, env.button());
	env.click(env.button());
	assert.equal(env.count("POST /api/zones/1/start"), 1);
	finish(json({ success: true }));
	await settle();
	assert.equal(env.button().textContent, "Start");
	assert.equal(env.button().hasAttribute("aria-disabled"), false);
});

test("zone and global stop actions use CSRF and the specified endpoints", async () => {
	const env = setup();
	await settle();
	env.click(env.button());
	await settle();
	const start = env.calls.find(call => call.key === "POST /api/zones/1/start");
	assert.equal(start.options.body, "{}");
	assert.equal(start.options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(start.options.headers["Content-Type"], "application/json");
	assert.ok(env.timeouts.some(item => item.delay === 2000), "zones are loaded again after 2 s");

	env.click(env.document.querySelector("[data-global-stop-confirm]"));
	await settle();
	const stop = env.calls.find(call => call.key === "POST /api/operations/stop-all");
	assert.equal(stop.options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(stop.options.body, undefined);
	assert.equal(env.closed, true);
	assert.equal(env.feedback().textContent, "1 zones and 0 sequences stopped");
});

test("start feedback: accepted is not confirmed, winter lock 423 is no success", async () => {
	const env = setup({ routes: { "POST /api/zones/1/start": () => json({ success: true, confirmed: false }) } });
	await settle();
	env.click(env.button());
	await settle();
	assert.equal(env.feedback().textContent, "Start request for Bed accepted. Device did not confirm.");
	assert.match(env.feedback().className, /is-error/);

	env.routes["POST /api/zones/1/start"] = () => json({ success: false, error: "Wintersperre aktiv" }, 423);
	env.click(env.button());
	await settle();
	assert.equal(env.feedback().textContent, "Start blocked by winter lock.");
	assert.equal(env.count("POST /api/zones/1/start"), 2, "no automatic retry");
});

test("a pause is set for hours or a period and ended; the zones follow", async () => {
	const env = setup({ routes: {
		"POST /api/settings/pause": () => json({ success: true }),
		"DELETE /api/settings/pause": () => json({ success: true }),
	} });
	await settle();
	const root = env.document.querySelector("[data-dashboard]");
	const note = env.document.querySelector("[data-pause-error]");
	const sent = () => JSON.parse(env.calls.filter(call => call.key === "POST /api/settings/pause").at(-1).options.body);
	env.click(env.document.querySelector("[data-pause-hours]"));
	await settle();
	assert.deepEqual(sent(), { hours: 48 });
	assert.equal(env.calls.find(call => call.key === "POST /api/settings/pause").options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(env.pauseClosed, true);
	assert.equal(env.feedback().textContent, "Pause saved.");
	assert.equal(env.count(zonesPath), 2);

	const submit = async (start, end) => {
		env.pauseClosed = false;
		env.document.querySelector("#pause-start").value = start;
		env.document.querySelector("#pause-end").value = end;
		let prevented = false;
		root.dispatch("submit", { target: env.document.querySelector("[data-pause-form]"), preventDefault() { prevented = true; } });
		assert.equal(prevented, true);
		await settle();
	};
	await submit("", "2027-08-10T06:00");
	assert.deepEqual(sent(), { start: null, end: "2027-08-10T06:00" });
	env.routes["POST /api/settings/pause"] = () => json({ success: false, error: "deutsch" }, 400);
	await submit("2027-08-11T06:00", "2027-08-10T06:00");
	assert.deepEqual(sent(), { start: "2027-08-11T06:00", end: "2027-08-10T06:00" });
	assert.equal(env.pauseClosed, false, "the dialog stays open");
	assert.equal(note.hidden, false);
	assert.equal(note.textContent, "Invalid period.");
	env.routes["POST /api/settings/pause"] = () => json({ success: false, error: "disk full" }, 500);
	await submit("", "2027-08-10T06:00");
	assert.equal(note.textContent, "Pause unchanged: disk full");

	const end = parse("<button data-pause-end>End</button>").children[0];
	env.click(end);
	await settle();
	const call = env.calls.find(item => item.key === "DELETE /api/settings/pause");
	assert.equal(call.options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(env.feedback().textContent, "Pause over.");
	assert.equal(env.document.activeElement.dataset.dialogOpen, "pause-dialog");
});

test("global stop reports unconfirmed and failed zones", async () => {
	const env = setup({ routes: { "POST /api/operations/stop-all": () => json({ success: true, zones_stopped: 2, sequences_stopped: 1, unconfirmed_zones: [3] }) } });
	await settle();
	const stop = env.document.querySelector("[data-global-stop-confirm]");
	env.click(stop);
	await settle();
	assert.equal(env.feedback().textContent, "2 zones and 1 sequences stopped Unconfirmed: zones 3.");

	env.routes["POST /api/operations/stop-all"] = () => json({ success: false, error: "1 Zonen", zones_stopped: 1, sequences_stopped: 0, failed_zones: [{ zone_id: 5, error: "timeout" }] }, 502);
	env.click(stop);
	await settle();
	assert.equal(env.feedback().textContent, "Stop failed: 1 Zonen 1 zones and 0 sequences stopped Not switched off: zones 5.");

	env.routes["POST /api/operations/stop-all"] = () => json({ success: true, zones_stopped: 0, sequences_stopped: 0 });
	env.click(stop);
	await settle();
	assert.equal(env.feedback().textContent, "Nothing was active");
});

test("manual weather refresh posts with CSRF and reloads the weather", async () => {
	const env = setup();
	await settle();
	env.routes[weatherPath] = () => fragment(weatherHTML("ready", "19 °C"));
	const button = env.document.querySelector("[data-weather-refresh]");
	env.click(button);
	await settle();
	assert.equal(env.calls.find(call => call.key === "POST /api/weather/refresh").options.headers["X-CSRF-Token"], "csrf-test");
	assert.equal(env.part("weather").textContent, "19 °C");
	assert.equal(env.feedback().textContent, "Weather reloaded");
	assert.equal(button.disabled, false);
});

test("a failed update keeps the last state and says so; zone errors are shown", async () => {
	const env = setup();
	await settle();
	const zones = env.part("zones");
	env.routes[zonesPath] = () => json({ success: false, error: "Backend unreachable" }, 502);
	env.live("close");
	await settle();
	assert.equal(env.part("zones"), zones);
	assert.equal(env.feedback().textContent, "Backend unreachable");
	assert.match(env.feedback().className, /is-error/);
	env.routes[zonesPath] = () => fragment(zonesHTML());
	env.live("message", { type: "zone_error", data: { error: "timeout" } });
	await settle();
	assert.equal(env.feedback().textContent, "Zone action failed: timeout");
});

test("an ended session leads to the sign-in once", async () => {
	const env = setup({ routes: { [zonesPath]: () => json({ success: false }, 401) } });
	await settle();
	assert.equal(env.redirect, "/irrigation/auth/login?return=%2F");
	assert.equal(env.intervals.size, 0);
	assert.equal(env.feedback().hidden, true);
});

test("boosted navigation stops the old dashboard and starts the new one", async () => {
	const env = setup();
	await settle();
	env.document.body = parse("<div></div>");
	env.document.dispatch("htmx:afterSettle");
	assert.equal(env.intervals.size, 0);
	const count = env.calls.length;
	env.live("message", { type: "zone_update" });
	env.window.dispatch("online");
	env.document.dispatch("visibilitychange");
	await settle();
	assert.equal(env.calls.length, count);

	env.document.body = dashboard(zonesHTML(), weatherHTML());
	env.document.dispatch("htmx:afterSettle");
	env.document.dispatch("htmx:afterSettle");
	await settle();
	assert.equal(env.intervals.size, 2);
	assert.equal(env.count(zonesPath), 2);
});

test("the rain forecast page refreshes its section on request only", async () => {
	const rainPath = "GET /fragments/dashboard/rain";
	const rain = (state, text) => `<section data-section="rain" data-state="${state}"><button data-weather-refresh>Refresh</button><p data-part="rain-analysis">${text}</p></section>`;
	const env = setup({ zones: "", weather: rain("ready", "Dry"), routes: { [rainPath]: () => fragment(rain("ready", "Light rain")) } });
	await settle();
	env.live("message", { type: "zone_update" });
	await settle();
	assert.deepEqual([env.calls.length, env.intervals.size], [0, 0]);
	env.click(env.document.querySelector("[data-weather-refresh]"));
	await settle();
	assert.deepEqual(env.calls.map(call => call.key), ["POST /api/weather/refresh", rainPath]);
	assert.equal(env.part("rain-analysis").textContent, "Light rain");
	assert.equal(env.feedback().textContent, "Weather reloaded");
});

test("a visible page after standby reloads zones and weather", async () => {
	const env = setup();
	await settle();
	env.document.hidden = true;
	env.document.dispatch("visibilitychange");
	await settle();
	assert.equal(env.calls.length, 1);
	env.document.hidden = false;
	env.document.dispatch("visibilitychange");
	await settle();
	assert.equal(env.count(zonesPath), 2);
	assert.equal(env.count(weatherPath), 1);
});
