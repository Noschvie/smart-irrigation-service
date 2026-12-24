// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Request contracts of sequences and schedules (plan step 7, A07 to A09).

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const model = require("../../internal/viewer/web/static/planning.js");
const confirm = require("../../internal/viewer/web/static/confirm-dialog.js");
const scheduleTime = require("../../internal/viewer/web/static/schedule-time.js");

test("sequence payload keeps the step order and integer values (A07)", () => {
	const result = model.sequencePayload(" Morgenrunde ", [
		{ zone_id: "3", duration: "5" }, { zone_id: "1", duration: "10" },
	]);
	assert.deepEqual(result.body, { name: "Morgenrunde", zones: [{ zone_id: 3, duration: 5 }, { zone_id: 1, duration: 10 }] });
});

test("sequence payload needs a name, a step, valid durations and distinct zones", () => {
	assert.equal(model.sequencePayload("", [{ zone_id: 1, duration: 10 }]).error, "name");
	assert.equal(model.sequencePayload("A", []).error, "stepsRequired");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 0 }]).error, "invalidStep");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 61 }]).error, "invalidStep");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 1.5 }]).error, "invalidStep");
	assert.equal(model.sequencePayload("A", [{ zone_id: 1, duration: 5 }, { zone_id: 1, duration: 5 }]).error, "duplicateZone");
});

test("schedule payload sends days as a JSON string and enabled as a number (A09)", () => {
	const result = model.schedulePayload({ name: "", sequenceId: "2", days: ["5", "1", "3", "1"], time: "06:00", enabled: true });
	assert.deepEqual(result.body, { name: null, sequence_id: 2, days: "[1,3,5]", time: "06:00", enabled: 1 });
	assert.equal(typeof result.body.days, "string");
});

test("editing a disabled schedule keeps it disabled", () => {
	const result = model.schedulePayload({ name: "Abend", sequenceId: 1, days: [0], time: "20:30", enabled: false });
	assert.equal(result.body.enabled, 0);
	assert.equal(result.body.name, "Abend");
});

test("schedule payload needs a sequence, a time and a weekday", () => {
	assert.equal(model.schedulePayload({ sequenceId: "", days: [1], time: "06:00" }).error, "sequence");
	assert.equal(model.schedulePayload({ sequenceId: 1, days: [1], time: "6:00" }).error, "time");
	assert.equal(model.schedulePayload({ sequenceId: 1, days: [], time: "06:00" }).error, "daysRequired");
	assert.equal(model.schedulePayload({ sequenceId: 1, days: [7], time: "06:00" }).error, "daysRequired");
});

test("toggle is a partial update of the active flag", () => {
	assert.deepEqual(model.togglePayload({ id: 1, enabled: 1, time: "06:00" }), { enabled: 0 });
	assert.deepEqual(model.togglePayload({ id: 1, enabled: 0 }), { enabled: 1 });
	assert.deepEqual(model.togglePayload({ id: 1, enabled: true }), { enabled: 0 });
});

test("total and proposed zone", () => {
	assert.equal(model.totalDuration([{ duration: 10 }, { duration: "5" }, { duration: null }]), 15);
	assert.equal(model.totalDuration(undefined), 0);
	const zones = [{ id: 1 }, { id: 2 }, { id: 3 }];
	assert.equal(model.nextZone(zones, ["1", "2"]), 3);
	assert.equal(model.nextZone(zones, ["1", "2", "3"]), 1);
});

class FakeElement {
	constructor() { this.children = []; this.listeners = {}; this.dataset = {}; this.attributes = {}; }
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	setAttribute(name, value) { this.attributes[name] = value; }
	append(...children) { this.children.push(...children); }
	replaceChildren(...children) { this.children = children; }
	get childElementCount() { return this.children.length; }
}

function planningPage(kind) {
	const root = new FakeElement();
	root.dataset = {
		base: "/irrigation", kind, admin: "true", locale: "de", empty: "Keine Zeitplaene",
		emptySequences: "Keine Sequenzen", failed: "Fehler", error: "Ladefehler",
	};
	const parts = {
		"[data-list]": new FakeElement(), "[data-editor]": new FakeElement(),
		"[data-form]": new FakeElement(), "[data-feedback]": new FakeElement(),
		"#planning-confirm-dialog": new FakeElement(), "[data-create]": new FakeElement(),
	};
	root.querySelector = selector => parts[selector];
	return { root, ...parts };
}

function navigationEnvironment(initialPage = null, initial = {}) {
	const listeners = {};
	let page = initialPage;
	const document = {
		addEventListener(type, fn) { (listeners[type] ||= []).push(fn); },
		querySelector() { return page?.root || null; },
		createElement() { return new FakeElement(); },
	};
	const calls = [];
	const replies = {
		"/api/sequences": [], "/api/zones": [], "/api/schedules": [],
		"/api/scheduler/timezones": { weekly_schedules: "Europe/Vienna" },
	};
	const fetch = async url => {
		const endpoint = url.slice("/irrigation".length);
		calls.push(endpoint);
		if (replies[endpoint] instanceof Error) throw replies[endpoint];
		return { status: 200, ok: true, json: async () => replies[endpoint] };
	};
	const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/planning.js"), "utf8");
	const ViewerInitial = { take(path) { const answer = initial[path]; delete initial[path]; return answer; } };
	vm.runInNewContext(source, { document, fetch, ScheduleTime: scheduleTime, ViewerInitial });
	return {
		calls, replies,
		navigate(next) { page = next; },
		dispatch(type) { for (const fn of listeners[type] || []) fn(); },
	};
}

const settlePlanning = () => new Promise(resolve => setImmediate(resolve));

test("direct and boosted planning navigation initializes each page exactly once", async () => {
	const sequences = planningPage("sequences");
	const env = navigationEnvironment(sequences);
	env.dispatch("DOMContentLoaded");
	await settlePlanning();
	assert.deepEqual(env.calls, ["/api/sequences", "/api/zones"]);
	assert.equal(sequences["[data-list]"].attributes["aria-busy"], "false");
	assert.equal(sequences["[data-list]"].children[0].textContent, "Keine Sequenzen");

	env.dispatch("htmx:afterSettle");
	assert.equal(env.calls.length, 2);
	assert.equal(sequences["[data-form]"].listeners.submit.length, 1);

	const schedules = planningPage("schedules");
	env.navigate(schedules);
	env.dispatch("htmx:afterSettle");
	await settlePlanning();
	assert.deepEqual(env.calls.slice(2), ["/api/schedules", "/api/sequences", "/api/scheduler/timezones"]);
	assert.equal(schedules["[data-list]"].children[0].textContent, "Keine Zeitplaene");
	assert.equal(schedules["[data-list]"].attributes["aria-busy"], "false");

	env.navigate(null);
	env.dispatch("htmx:afterSettle");
	const again = planningPage("sequences");
	env.navigate(again);
	env.dispatch("htmx:afterSettle");
	await settlePlanning();
	assert.equal(env.calls.length, 7);
	assert.equal(again["[data-list]"].children[0].textContent, "Keine Sequenzen");
});

test("planning navigation reports loading errors instead of remaining busy", async () => {
	const env = navigationEnvironment();
	env.dispatch("DOMContentLoaded");
	env.replies["/api/zones"] = new Error("offline");
	const page = planningPage("sequences");
	env.navigate(page);
	env.dispatch("htmx:afterSettle");
	await settlePlanning();
	assert.equal(page["[data-list]"].attributes["aria-busy"], "false");
	assert.equal(page["[data-list]"].children[0].textContent, "Ladefehler");
	assert.match(page["[data-feedback]"].textContent, /offline/);
});

test("boosted schedules render entries using the time helpers", async () => {
	const env = navigationEnvironment();
	env.dispatch("DOMContentLoaded");
	env.replies["/api/schedules"] = [{ id: 2, name: "Morgen", sequence_id: 1, days: "[1]", time: "06:00", enabled: 0 }];
	env.replies["/api/sequences"] = [{ id: 1, name: "Garten" }];
	const page = planningPage("schedules");
	page.root.dataset.monday = "Montag";
	page.root.dataset.sequence = "Sequenz";
	env.navigate(page);
	env.dispatch("htmx:afterSettle");
	await settlePlanning();
	const card = page["[data-list]"].children[0].children[0];
	assert.equal(card.children[0].children[0].textContent, "Morgen");
	assert.equal(card.children[1].textContent, "06:00 · Montag");
	assert.match(card.children[2].textContent, /Garten/);
	assert.equal(page["[data-list]"].attributes["aria-busy"], "false");
});

class FakeDialog {
	constructor() {
		this.listeners = {};
		this.open = false;
		const node = () => ({ textContent: "", hidden: false });
		this.parts = { h2: node(), "[data-confirm-message]": node(), "[data-confirm-hint]": node() };
		this.accept = { textContent: "", listeners: {}, addEventListener(type, fn) { this.listeners[type] = fn; },
			removeEventListener(type) { delete this.listeners[type]; }, click() { this.listeners.click?.(); } };
		this.parts["[data-confirm-accept]"] = this.accept;
	}
	querySelector(selector) { return this.parts[selector]; }
	addEventListener(type, fn) { this.listeners[type] = fn; }
	showModal() { this.open = true; }
	close() { this.open = false; this.listeners.close?.(); }
}

test("confirmation resolves true only by the confirm button and returns the focus", async () => {
	const dialog = new FakeDialog();
	let focused = false;
	const trigger = { isConnected: true, focus() { focused = true; } };
	const accepted = confirm.ask(dialog, { title: "Start", message: "Start A?", hint: "only accepted", confirmLabel: "Start", trigger });
	assert.equal(dialog.open, true);
	assert.equal(dialog.parts["[data-confirm-message]"].textContent, "Start A?");
	assert.equal(dialog.parts["[data-confirm-hint]"].hidden, false);
	dialog.accept.click();
	assert.equal(await accepted, true);
	await new Promise(resolve => setTimeout(resolve, 1));
	assert.equal(focused, true);

	const second = new FakeDialog();
	const cancelled = confirm.ask(second, { title: "Delete", message: "Delete A?", trigger });
	assert.equal(second.parts["[data-confirm-hint]"].hidden, true);
	second.close(); // Escape or the cancel button
	assert.equal(await cancelled, false);
});

test("answers that came with the page are not requested again", async () => {
	const sequences = planningPage("sequences");
	const env = navigationEnvironment(sequences, { "/api/sequences": [] });
	env.dispatch("htmx:afterSwap");
	await settlePlanning();
	assert.deepEqual(env.calls, ["/api/zones"]);
	assert.equal(sequences["[data-list]"].children[0].textContent, "Keine Sequenzen");
});
