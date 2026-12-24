// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/services.js"), "utf8");

class Events {
	constructor() { this.listeners = {}; }
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	dispatch(type, event = {}) { for (const fn of this.listeners[type] || []) fn(event); }
}

function setup() {
	const document = new Events();
	document.hidden = false;
	const liveText = { textContent: "" };
	const footer = {
		dataset: { base: "/irrigation", connected: "Connected", disconnected: "Disconnected", loading: "Loading" },
		querySelector: () => liveText,
	};
	const badges = Object.fromEntries(["rest", "websocket", "weather", "mqtt", "winter"].map(name => [name, {}]));
	const root = {
		dataset: {
			base: "/irrigation", connected: "Connected", disconnected: "Disconnected", unavailable: "Unavailable",
			weatherOk: "Available", weatherDegraded: "Degraded", weatherUnavailable: "Weather unavailable",
			weatherSuspended: "Suspended", weatherUnknown: "Unknown", mqttConnected: "Connected",
			mqttDisconnected: "Disconnected", mqttDisabled: "Disabled", winterEnabled: "Active", winterDisabled: "Inactive",
		},
		querySelector: selector => badges[selector.match(/"([^"]+)"/)[1]],
	};
	let serviceRoot = root;
	let statusFooter = footer;
	document.querySelector = selector => selector === "[data-services]" ? serviceRoot : statusFooter;
	const live = [];
	document.dispatchEvent = event => { live.push(event); };
	class CustomEvent { constructor(type, { detail }) { Object.assign(this, { type, detail }); } }
	const timeouts = [];
	const intervals = [];
	const location = { href: "https://example.test/irrigation/services", protocol: "https:", pathname: "/irrigation/services", search: "", assign(url) { this.redirect = url; } };
	const window = Object.assign(new Events(), {
		location, setTimeout: (fn, delay) => { timeouts.push({ fn, delay }); return timeouts.length; },
		clearTimeout() {}, setInterval: (fn, delay) => { intervals.push({ fn, delay }); return intervals.length; }, clearInterval() {},
	});
	const sockets = [];
	class WebSocket extends Events {
		constructor(url) { super(); this.url = String(url); sockets.push(this); }
		close() { this.dispatch("close", { code: 1000 }); }
	}
	const replies = {
		"/api/zones": [],
		"/api/weather/status": { status: "healthy" },
		"/api/mqtt/status": { enabled: true, connected: true },
		"/api/settings/winter-mode": { enabled: false },
	};
	const calls = [];
	const fetch = async url => {
		const key = url.slice("/irrigation".length);
		calls.push(key);
		const result = replies[key];
		if (result instanceof Error) throw result;
		const status = result?.httpStatus || 200;
		return { status, ok: status === 200, json: async () => result };
	};
	vm.runInNewContext(source, { document, window, WebSocket, CustomEvent, URL, fetch, console, Promise, Array, JSON, Error, Object });
	document.dispatch("DOMContentLoaded");
	return { document, window, root, footer, badges, liveText, sockets, timeouts, intervals, replies, calls, live,
		setRoot(value) { serviceRoot = value; }, setFooter(value) { statusFooter = value; } };
}

async function settle() {
	for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve));
}

test("services load separate states and footer follows the live connection", async () => {
	const env = setup();
	await settle();
	assert.equal(env.sockets[0].url, "wss://example.test/irrigation/ws");
	assert.equal(env.liveText.textContent, "Loading");
	assert.equal(env.badges.rest.textContent, "Connected");
	assert.equal(env.badges.weather.textContent, "Available");
	assert.equal(env.badges.mqtt.textContent, "Connected");
	assert.equal(env.badges.winter.textContent, "Inactive");
	assert.equal(env.intervals[0].delay, 30000);
	env.sockets[0].dispatch("open");
	assert.equal(env.liveText.textContent, "Connected");
	assert.equal(env.badges.websocket.className, "status status-good");
	env.sockets[0].dispatch("close", { code: 1013 });
	assert.equal(env.liveText.textContent, "Disconnected");
	assert.equal(env.badges.websocket.className, "status status-warning");
	assert.equal(env.timeouts[0].delay, 5000);
	env.timeouts[0].fn();
	assert.equal(env.sockets.length, 2);
});

test("failures, MQTT events and winter lock update independently", async () => {
	const env = setup();
	await settle();
	env.replies["/api/zones"] = new Error("offline");
	env.replies["/api/weather/status"] = { status: "degraded" };
	env.replies["/api/mqtt/status"] = { enabled: true, connected: false };
	env.replies["/api/settings/winter-mode"] = { enabled: true };
	env.sockets[0].dispatch("message", { data: '{"type":"mqtt_status"}' });
	await settle();
	assert.equal(env.badges.rest.textContent, "Unavailable");
	assert.equal(env.badges.weather.textContent, "Degraded");
	assert.equal(env.badges.mqtt.textContent, "Disconnected");
	assert.equal(env.badges.winter.textContent, "Active");
	assert.equal(env.badges.winter.className, "status status-warning");
});

test("boosted navigation preserves live state and stops service polling", async () => {
	const env = setup();
	await settle();
	env.sockets[0].dispatch("open");
	env.setRoot(null);
	env.document.dispatch("htmx:afterSettle");
	const count = env.calls.length;
	env.intervals[0].fn();
	await settle();
	assert.equal(env.calls.length, count);
	assert.equal(env.sockets.length, 1);
	assert.equal(env.liveText.textContent, "Connected");
	env.setFooter(null);
	env.document.dispatch("htmx:afterSettle");
});

test("session expiry redirects once under the configured base path", async () => {
	const env = setup();
	await settle();
	env.sockets[0].dispatch("close", { code: 1008 });
	assert.equal(env.window.location.redirect, "/irrigation/auth/login?return=%2Fservices");
	assert.equal(env.timeouts.length, 0);
});

test("the new page shows the known state before it is painted", async () => {
	const env = setup();
	await settle();
	env.sockets[0].dispatch("open");
	env.liveText.textContent = "Loading"; // as the server renders it
	env.document.dispatch("htmx:afterSwap");
	assert.equal(env.liveText.textContent, "Connected");
});

test("the dashboard receives connection changes and messages", async () => {
	const env = setup();
	await settle();
	env.sockets[0].dispatch("open");
	env.sockets[0].dispatch("message", { data: '{"type":"zone_update","data":{"zone_id":1}}' });
	env.sockets[0].dispatch("close", { code: 1013 });
	assert.deepEqual(env.live.map(event => [event.type, event.detail.type, event.detail.message?.type]), [
		["viewer:live", "open", undefined], ["viewer:live", "message", "zone_update"], ["viewer:live", "close", undefined],
	]);
});

test("a visible page after standby replaces the connection without showing it as lost", async () => {
	const env = setup();
	await settle();
	env.sockets[0].dispatch("open");
	env.document.dispatch("visibilitychange");
	assert.equal(env.sockets.length, 2);
	assert.equal(env.liveText.textContent, "Connected");
	assert.equal(env.timeouts.length, 0);
	env.sockets[0].dispatch("message", { data: '{"type":"zone_update"}' });
	assert.equal(env.live.length, 1, "nothing from the old connection");
});
