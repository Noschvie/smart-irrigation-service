// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../../internal/viewer/web/static/initial-data.js"), "utf8");

function load() {
	const page = { script: null };
	const context = { document: { getElementById: id => id === "initial-data" ? page.script : null } };
	vm.runInNewContext(source, context);
	return { page, take: requested => context.ViewerInitial.take(requested) };
}

test("each answer of a page is used once", () => {
	const { page, take } = load();
	page.script = { textContent: '{"/api/zones":[],"/api/sequences":[{"id":1}]}' };
	assert.equal(take("/api/zones").length, 0);
	assert.equal(take("/api/zones"), undefined);
	assert.equal(take("/api/sequences")[0].id, 1);
	assert.equal(take("/api/schedules"), undefined);
});

test("a navigation replaces the answers of the previous page", () => {
	const { page, take } = load();
	assert.equal(take("/api/zones"), undefined);
	page.script = { textContent: '{"/api/zones":[1]}' };
	page.script = { textContent: '{"/api/sequences":[2]}' };
	assert.equal(take("/api/zones"), undefined);
	assert.equal(take("/api/sequences")[0], 2);
	page.script = null;
	assert.equal(take("/api/sequences"), undefined);
});
