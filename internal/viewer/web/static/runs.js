// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Run history (O-55). The page arrives with its data; this script fetches
// the list again as HTML and replaces only runs that changed, so opened
// details, focus and scroll position stay. Filters are part of the URL.
(() => {
	const runningInterval = 10000;
	const idleInterval = 60000;
	const pendingRetry = 2000;
	const eventDelay = 2000;
	let active = null;

	function start(root) {
		const { base, labelError } = root.dataset;
		const el = selector => root.querySelector(selector);
		const section = el("[data-section]");
		const list = el("[data-run-list]");
		const feedback = el("[data-feedback]");
		let timer = null;
		let eventTimer = null;
		let request = 0; // the newest request; older answers are dropped
		let ended = false;

		function showError(message) {
			feedback.hidden = !message;
			feedback.textContent = message;
		}

		// setQuery changes the URL without a history entry.
		function setQuery(changes) {
			const query = new URLSearchParams(window.location.search);
			for (const [name, value] of Object.entries(changes)) {
				if (value) query.set(name, value);
				else query.delete(name);
			}
			const text = query.toString();
			const target = `${window.location.pathname}${text && `?${text}`}`;
			window.history.replaceState(window.history.state, "", target);
			// The language switch returns to the filtered page.
			for (const input of document.querySelectorAll('input[name="return"]')) input.value = target.slice(base.length);
		}

		// replace swaps an element unless it is the same, and keeps the focus.
		function replace(current, next, focusSelector) {
			if (current.isEqualNode(next)) return;
			const focused = current.contains(document.activeElement);
			current.replaceWith(next);
			if (focused) (next.querySelector(focusSelector) || list).focus({ preventScroll: true });
		}

		function patch(html) {
			const next = new DOMParser().parseFromString(html, "text/html").querySelector("[data-section]");
			if (!next) throw new Error(labelError);
			const current = new Map([...list.children].map(run => [run.dataset.run, run]));
			const runs = [...next.querySelector("[data-run-list]").children];
			const ids = new Set(runs.map(run => run.dataset.run));
			for (const [id, run] of current) {
				if (ids.has(id)) continue;
				const focused = run.contains(document.activeElement);
				run.remove();
				if (focused) list.focus({ preventScroll: true });
			}
			runs.forEach((run, i) => {
				const old = current.get(run.dataset.run);
				if (old) {
					if (old.open) run.open = true;
					replace(old, run, "summary");
				} else list.insertBefore(run, list.children[i] || null);
			});
			for (const name of ["status", "more"]) {
				replace(section.querySelector(`[data-part="${name}"]`), next.querySelector(`[data-part="${name}"]`), "button");
			}
			list.setAttribute("aria-busy", "false");
			section.dataset.state = next.dataset.state;
			section.dataset.running = next.dataset.running;
		}

		function schedule() {
			window.clearTimeout(timer);
			if (ended || document.hidden) return;
			const delay = section.dataset.state === "pending" ? pendingRetry : section.dataset.running === "true" ? runningInterval : idleInterval;
			timer = window.setTimeout(load, delay);
		}

		async function load() {
			if (ended) return;
			window.clearTimeout(timer);
			const number = ++request;
			try {
				const response = await fetch(`${base}/fragments/runs${window.location.search}`, { credentials: "same-origin", cache: "no-store" });
				if (ended || number !== request) return;
				if (response.status === 401) {
					stop();
					const target = encodeURIComponent(`${window.location.pathname.slice(base.length)}${window.location.search}`);
					window.location.assign(`${base}/auth/login?return=${target}`);
					return;
				}
				if (!response.ok) {
					const data = await response.json().catch(() => null);
					throw new Error(data?.error || `${labelError} (${response.status})`);
				}
				const html = await response.text();
				if (ended || number !== request) return;
				patch(html);
				showError("");
			} catch (error) {
				if (ended || number !== request) return;
				// A failed first answer stays "loading" no longer than that.
				if (section.dataset.state === "pending") section.dataset.state = "failed";
				showError(error.message || labelError);
			}
			schedule();
		}

		function onLive(event) {
			const { type, message } = event.detail;
			if (type === "message" && !["zone_update", "zone_error"].includes(message.type)) return;
			load();
			// The backend stores the end of a run after the valve event.
			window.clearTimeout(eventTimer);
			eventTimer = window.setTimeout(load, eventDelay);
		}

		function resume() {
			if (document.hidden) window.clearTimeout(timer);
			else load();
		}

		function onPageShow(event) {
			if (event.persisted) resume();
		}

		function stop() {
			ended = true;
			window.clearTimeout(timer);
			window.clearTimeout(eventTimer);
			document.removeEventListener("visibilitychange", resume);
			document.removeEventListener("viewer:live", onLive);
			window.removeEventListener("pageshow", onPageShow);
			window.removeEventListener("online", resume);
		}

		root.addEventListener("change", event => {
			const name = event.target.dataset?.filter;
			if (!name) return;
			setQuery({ [name]: event.target.value, limit: "" });
			load();
		});
		root.addEventListener("click", event => {
			const button = event.target instanceof Element ? event.target.closest("[data-runs-more]") : null;
			if (!button) return;
			setQuery({ limit: button.dataset.runsMore });
			load();
		});
		document.addEventListener("visibilitychange", resume);
		document.addEventListener("viewer:live", onLive);
		window.addEventListener("pageshow", onPageShow);
		window.addEventListener("online", resume);

		if (section.dataset.state === "ready") schedule();
		else load();
		return { root, stop };
	}

	function init() {
		const root = document.querySelector("[data-runs]");
		if (root === (active?.root ?? null)) return;
		active?.stop();
		active = root ? start(root) : null;
	}

	document.addEventListener("DOMContentLoaded", init);
	document.addEventListener("htmx:afterSettle", init);
	document.addEventListener("htmx:historyRestore", init);
})();
