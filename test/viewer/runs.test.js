// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// The server renders and filters the runs (runs_test.go); these tests cover
// what runs.js does: replacing changed runs, filters in the URL, refresh
// cycles and the life cycle.

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/runs.js"), "utf8");

class Events {
	constructor() { this.listeners = {}; }
	addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
	removeEventListener(type, fn) { this.listeners[type] = (this.listeners[type] || []).filter(item => item !== fn); }
	dispatch(type, event = {}) { for (const fn of [...(this.listeners[type] || [])]) fn(event); }
}

let page; // the document of the running test

// Element is a DOM element as far as runs.js uses it.
class Element extends Events {
	constructor(dataset = {}, children = [], textContent = "") {
		super();
		Object.assign(this, { dataset, children: [], textContent, parent: null, open: false, hidden: false });
		for (const child of children) this.insertBefore(child, null);
	}
	setAttribute() {}
	insertBefore(child, before) {
		child.remove();
		child.parent = this;
		this.children.splice(before ? this.children.indexOf(before) : this.children.length, 0, child);
	}
	remove() {
		if (this.parent) this.parent.children.splice(this.parent.children.indexOf(this), 1);
		this.parent = null;
	}
	replaceWith(next) { this.parent.insertBefore(next, this); this.remove(); }
	contains(target) { return this === target || this.children.some(child => child.contains(target)); }
	matches(selector) {
		const [, name, value] = selector.match(/^\[data-([\w-]+)(?:="([^"]*)")?\]$/) || [, selector];
		const key = name.replace(/-(\w)/g, (_, char) => char.toUpperCase());
		return key in this.dataset && (value === undefined || this.dataset[key] === value);
	}
	closest(selector) { return this.matches(selector) ? this : this.parent?.closest(selector) ?? null; }
	querySelector(selector) {
		for (const child of this.children) {
			const found = child.matches(selector) ? child : child.querySelector(selector);
			if (found) return found;
		}
		return null;
	}
	outer() { return JSON.stringify([this.dataset, this.open, this.textContent, this.children.map(child => child.outer())]); }
	isEqualNode(other) { return this.outer() === other.outer(); }
	focus() { page.activeElement = this; }
}

const run = (id, text = "done") => new Element({ run: id }, [new Element({ summary: "" })], text);
function section(runs, { state = "ready", running = "false", more = "", status = "12:00" } = {}) {
	return new Element({ section: "runs", state, running }, [
		new Element({ part: "status" }, [], status),
		new Element({ runList: "" }, runs),
		new Element({ part: "more" }, more ? [new Element({ runsMore: more, button: "" })] : []),
	]);
}

const answer = content => ({ status: 200, ok: true, text: async () => content });
const failure = (status, error) => ({ status, ok: false, json: async () => ({ success: false, error }) });

function setup(first, search = "", next = () => answer(section([]))) {
	const document = new Events();
	page = document;
	const root = new Element({ runs: "", base: "/irrigation", labelError: "Request failed" }, [new Element({ feedback: "" }), first]);
	const returned = { value: "/runs" };
	const env = { document, root, returned, requests: [], timers: new Map(), next };
	env.current = root;
	Object.assign(document, {
		hidden: false,
		activeElement: null,
		querySelector: () => env.current,
		querySelectorAll: () => [returned],
	});
	const location = { pathname: "/irrigation/runs", search, assign: url => { env.redirect = url; } };
	let id = 0;
	env.window = Object.assign(new Events(), {
		location,
		history: { state: { htmx: true }, replaceState: (state, _, url) => { env.state = state; location.search = url.slice(location.pathname.length); } },
		setTimeout: (fn, delay) => { env.timers.set(++id, { fn, delay }); return id; },
		clearTimeout: timer => env.timers.delete(timer),
	});
	const fetch = async url => { env.requests.push(url); return env.next(); };
	class DOMParser { parseFromString(content) { return new Element({}, [content]); } }
	env.list = () => root.querySelector("[data-run-list]");
	env.ids = () => env.list().children.map(item => item.dataset.run).join(" ");
	env.delays = () => [...env.timers.values()].map(timer => timer.delay);
	env.live = (type, message) => document.dispatch("viewer:live", { detail: { type, message } });
	vm.runInNewContext(source, { document, window: env.window, fetch, DOMParser, Element, URLSearchParams, encodeURIComponent });
	document.dispatch("DOMContentLoaded");
	return env;
}

async function settle() {
	for (let i = 0; i < 20; i++) await new Promise(resolve => setImmediate(resolve));
}

async function tick(env) {
	const timers = [...env.timers.values()];
	env.timers.clear();
	for (const timer of timers) timer.fn();
	await settle();
}

test("a complete page asks again after a minute, with a running run after ten seconds", async () => {
	const env = setup(section([run("a")]));
	assert.deepEqual([env.requests.length, env.delays()], [0, [60000]]);
	env.next = () => answer(section([run("b", "running"), run("a")], { running: "true" }));
	await tick(env);
	assert.deepEqual(env.requests, ["/irrigation/fragments/runs"]);
	assert.deepEqual([env.ids(), env.delays()], ["b a", [10000]]);
});

test("an update keeps unchanged runs, opened details and the focus", async () => {
	const env = setup(section([run("a", "running"), run("b"), run("c")]));
	const [a, b] = env.list().children;
	a.open = b.open = true;
	a.children[0].focus();
	env.next = () => answer(section([run("n", "new"), run("a", "done"), run("b")]));
	await tick(env);
	assert.equal(env.ids(), "n a b");
	const [, changed, same] = env.list().children;
	assert.equal(same, b);
	assert.notEqual(changed, a);
	assert.deepEqual([changed.open, changed.textContent, env.list().children[0].open], [true, "done", false]);
	assert.equal(env.document.activeElement, changed.children[0]);
});

test("filters go into the URL and reset the number of runs", async () => {
	const env = setup(section([run("a")], { more: "100" }), "?zone=2&limit=100");
	const select = new Element({ filter: "result" });
	select.value = "failed";
	env.root.dispatch("change", { target: select });
	await settle();
	assert.equal(env.requests.at(-1), "/irrigation/fragments/runs?zone=2&result=failed");
	assert.equal(env.returned.value, "/runs?zone=2&result=failed");
	assert.deepEqual(env.state, { htmx: true });
	select.value = "";
	env.root.dispatch("change", { target: select });
	assert.equal(env.window.location.search, "?zone=2");
});

test("the button shows more runs", async () => {
	const env = setup(section([run("a")], { more: "100" }));
	env.next = () => answer(section([run("a"), run("b")]));
	env.root.dispatch("click", { target: env.root.querySelector("[data-runs-more]") });
	await settle();
	assert.deepEqual([env.requests, env.ids()], [["/irrigation/fragments/runs?limit=100"], "a b"]);
	assert.equal(env.root.querySelector("[data-runs-more]"), null);
});

test("an answer to an older filter is dropped", async () => {
	const env = setup(section([run("a")]));
	const pending = [];
	env.next = () => new Promise(resolve => pending.push(resolve));
	const select = new Element({ filter: "zone" });
	for (select.value of ["1", "2"]) env.root.dispatch("change", { target: select });
	pending[1](answer(section([run("new")])));
	await settle();
	pending[0](answer(section([run("old")])));
	await settle();
	assert.equal(env.ids(), "new");
	assert.equal(env.timers.size, 1);
});

test("valve events load at once and again after the end was stored", async () => {
	const env = setup(section([run("a")]));
	env.live("message", { type: "moisture_update" });
	assert.equal(env.requests.length, 0);
	env.live("message", { type: "zone_update" });
	await settle();
	assert.equal(env.requests.length, 1);
	assert.ok(env.delays().includes(2000));
	env.live("open");
	await settle();
	assert.equal(env.requests.length, 2);
});

test("a failure keeps the runs, shows the error and asks again", async () => {
	const env = setup(section([run("a")]));
	const feedback = env.root.querySelector("[data-feedback]");
	env.next = () => failure(502, "Backend unavailable");
	await tick(env);
	assert.deepEqual([env.ids(), feedback.hidden, feedback.textContent, env.delays()], ["a", false, "Backend unavailable", [60000]]);
	env.next = () => answer(section([run("a")]));
	await tick(env);
	assert.equal(feedback.hidden, true);
});

test("a page without data loads at once", async () => {
	const env = setup(section([run("empty")], { state: "pending" }), "", () => answer(section([run("a")])));
	await settle();
	assert.deepEqual([env.requests.length, env.ids()], [1, "a"]);
});

test("an ended session leads to the sign-in and back to the filtered page", async () => {
	const env = setup(section([run("a")]), "?zone=2");
	env.next = () => failure(401, "");
	await tick(env);
	assert.equal(env.redirect, "/irrigation/auth/login?return=%2Fruns%3Fzone%3D2");
	assert.equal(env.timers.size, 0);
});

test("a hidden or left page does not ask", async () => {
	const env = setup(section([run("a")]));
	env.document.hidden = true;
	env.document.dispatch("visibilitychange");
	assert.equal(env.timers.size, 0);
	env.document.hidden = false;
	env.document.dispatch("visibilitychange");
	await settle();
	assert.equal(env.requests.length, 1);
	env.current = null;
	env.document.dispatch("htmx:afterSettle");
	assert.equal(env.timers.size, 0);
	env.live("open");
	env.document.dispatch("visibilitychange");
	await settle();
	assert.equal(env.requests.length, 1);
});
