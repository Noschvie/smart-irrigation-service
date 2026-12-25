// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Dashboard and 24-hour rain forecast (O-52). The page arrives with its data. This script fetches the
// same sections again as HTML and replaces only the parts that changed, so
// nothing flickers, and buttons, focus and opened forecasts stay. Live
// events come from the connection of the status bar (services.js).
(() => {
	const zonesInterval = 30000;
	const weatherInterval = 300000;
	const pendingRetry = 2000;
	let active = null;

	function start(root) {
		const labels = root.dataset;
		const base = labels.base;
		const el = selector => root.querySelector(selector);
		const pending = new Map(); // zone ID -> "start" or "stop"
		const loading = {};
		const again = {};
		const timers = [];
		let feedbackTimer = null;
		let stopPending = false;
		let pausePending = false;
		let ended = false;

		async function request(path, options = {}) {
			const response = await fetch(`${base}${path}`, {
				credentials: "same-origin",
				cache: "no-store",
				...options,
			});
			if (response.status === 401) {
				if (!ended) {
					stop();
					const target = encodeURIComponent(`${window.location.pathname.slice(base.length)}${window.location.search}`);
					window.location.assign(`${base}/auth/login?return=${target}`);
				}
				throw new Error("session ended");
			}
			return response;
		}

		async function failure(response) {
			let data = null;
			try {
				data = await response.json();
			} catch {
				// no JSON: the status has to do
			}
			const error = new Error(data?.message || data?.error || `${labels.labelError} (${response.status})`);
			error.status = response.status;
			error.data = data;
			return error;
		}

		async function post(path, body, method = "POST") {
			const headers = { "X-CSRF-Token": labels.csrf };
			if (body !== undefined) headers["Content-Type"] = "application/json";
			const response = await request(path, { method, headers, body });
			if (!response.ok) throw await failure(response);
			const data = await response.json();
			if (data?.success === false) throw new Error(data.message || data.error || labels.labelError);
			return data;
		}

		function showFeedback(message, isError = false) {
			const feedback = el("[data-feedback]");
			window.clearTimeout(feedbackTimer);
			feedback.hidden = false;
			feedback.className = `dashboard-feedback${isError ? " is-error" : ""}`;
			feedback.textContent = message;
			feedbackTimer = window.setTimeout(() => { feedback.hidden = true; }, 8000);
		}

		// markPending shows a sent start or stop on its button. The button
		// stays focusable, so the keyboard focus is not lost.
		function markPending() {
			for (const button of root.querySelectorAll("[data-zone-action]")) {
				const action = pending.get(button.dataset.zoneId);
				if (!action) continue;
				button.setAttribute("aria-disabled", "true");
				button.textContent = action === "stop" ? labels.labelStopping : labels.labelStarting;
			}
		}

		// patch takes over the changed parts of a section.
		function patch(name, html) {
			const section = el(`[data-section="${name}"]`);
			const next = new DOMParser().parseFromString(html, "text/html").querySelector(`[data-section="${name}"]`);
			if (!section || !next) throw new Error(labels.labelError);
			for (const part of next.querySelectorAll("[data-part]")) {
				const current = section.querySelector(`[data-part="${part.dataset.part}"]`);
				if (!current || current.isEqualNode(part)) continue;
				const focused = current.contains(document.activeElement) ? document.activeElement : null;
				const zone = focused?.dataset.zoneId;
				current.replaceWith(part);
				if (!focused) continue;
				const replacement = zone && [...part.querySelectorAll("[data-zone-action]")].find(button => button.dataset.zoneId === zone);
				(replacement || part).focus({ preventScroll: true });
			}
			section.dataset.state = next.dataset.state;
			markPending();
		}

		// load fetches a section. A call while one is running is repeated
		// once afterwards: its answer may be older than the event.
		async function load(name) {
			if (ended) return;
			if (loading[name]) {
				again[name] = true;
				return;
			}
			loading[name] = true;
			try {
				const response = await request(`/fragments/dashboard/${name}`);
				if (!response.ok) throw await failure(response);
				const html = await response.text();
				if (ended) return;
				patch(name, html);
				if (el(`[data-section="${name}"]`).dataset.state === "pending") window.setTimeout(() => load(name), pendingRetry);
			} catch (error) {
				if (!ended) showFeedback(error.message || labels.labelError, true);
			} finally {
				loading[name] = false;
				if (again[name]) {
					again[name] = false;
					load(name);
				}
			}
		}

		// The rain forecast page has a section "rain" and no zones.
		const has = name => Boolean(el(`[data-section="${name}"]`));
		const weather = has("rain") ? "rain" : "weather";
		const loadZones = () => { if (has("zones")) load("zones"); };
		const loadWeather = () => load(weather);

		async function refreshWeather(button) {
			button.disabled = true;
			try {
				// The backend may answer from its cache (4.4): no promise of
				// a new provider request.
				await post("/api/weather/refresh");
				await loadWeather();
				if (!ended) showFeedback(labels.labelWeatherRefreshed);
			} catch (error) {
				if (!ended) showFeedback(`${labels.labelWeatherRefreshFailed}: ${error.message || labels.labelError}`, true);
			} finally {
				button.disabled = false;
			}
		}

		function deviceNote(result) {
			if (result?.confirmed === true) return ` ${labels.labelDeviceConfirmed}`;
			if (result?.confirmed === false) return ` ${labels.labelDeviceUnconfirmed}`;
			return "";
		}

		async function zoneAction(button) {
			const { zoneId: id, zoneAction: action, zoneName: name } = button.dataset;
			if (!id || pending.has(id)) return;
			const label = button.textContent;
			pending.set(id, action);
			markPending();
			try {
				const result = await post(`/api/zones/${encodeURIComponent(id)}/${action}`, action === "start" ? "{}" : undefined);
				const accepted = action === "start" ? labels.labelStartAccepted : labels.labelStopAccepted;
				if (!ended) showFeedback(`${accepted.replace("%s", () => name)}${deviceNote(result)}`, result?.confirmed === false);
			} catch (error) {
				if (ended) return;
				if (error.status === 423) showFeedback(labels.labelWinterLocked, true);
				else showFeedback(`${labels.labelZoneFailed}: ${error.message || labels.labelError}`, true);
			} finally {
				pending.delete(id);
				// Still the button of before unless an update replaced it.
				for (const current of root.querySelectorAll("[data-zone-action]")) {
					if (current.dataset.zoneId !== id || !current.hasAttribute("aria-disabled")) continue;
					current.removeAttribute("aria-disabled");
					current.textContent = label;
				}
				loadZones();
				window.setTimeout(loadZones, 2000);
			}
		}

		function stopDetails(result) {
			const ids = list => Array.isArray(list)
				? list.map(item => item && typeof item === "object" ? item.zone_id : item).filter(item => item != null).join(", ")
				: "";
			const unconfirmed = ids(result?.unconfirmed_zones);
			const failed = ids(result?.failed_zones);
			return [
				unconfirmed && ` ${labels.labelStopUnconfirmed.replace("%s", unconfirmed)}`,
				failed && ` ${labels.labelStopFailedZones.replace("%s", failed)}`,
			].filter(Boolean).join("");
		}

		function stopCounts(result) {
			const zones = Number(result?.zones_stopped) || 0;
			const sequences = Number(result?.sequences_stopped) || 0;
			return zones || sequences
				? labels.labelStopResult.replace("%d", String(zones)).replace("%d", String(sequences))
				: "";
		}

		async function stopAll(button) {
			if (stopPending) return;
			stopPending = true;
			button.disabled = true;
			try {
				const result = await post("/api/operations/stop-all");
				const details = stopDetails(result);
				showFeedback(`${stopCounts(result) || labels.labelStopNone}${details}`, Boolean(details));
				el("#stop-all-dialog").close();
			} catch (error) {
				if (ended) return;
				const counts = stopCounts(error.data);
				showFeedback(`${labels.labelStopFailed}: ${error.message || labels.labelError}${counts && ` ${counts}`}${stopDetails(error.data)}`, true);
			} finally {
				stopPending = false;
				button.disabled = false;
				loadZones();
				window.setTimeout(loadZones, 2000);
			}
		}

		// setPause sends { hours } or { start, end }. The dialog covers the
		// page, so its errors appear inside it.
		async function setPause(pause) {
			if (pausePending) return;
			pausePending = true;
			const note = el("[data-pause-error]");
			note.hidden = true;
			try {
				await post("/api/settings/pause", JSON.stringify(pause));
				if (ended) return;
				showFeedback(labels.labelPauseSet);
				el("#pause-dialog").close();
			} catch (error) {
				if (ended) return;
				note.textContent = error.status === 400 ? labels.labelPauseInvalid : `${labels.labelPauseFailed}: ${error.message || labels.labelError}`;
				note.hidden = false;
			} finally {
				pausePending = false;
				loadZones();
			}
		}

		async function endPause() {
			if (pausePending) return;
			pausePending = true;
			try {
				await post("/api/settings/pause", undefined, "DELETE");
				if (ended) return;
				showFeedback(labels.labelPauseEnded);
				// The pressed button disappears with the pause.
				el('[data-dialog-open="pause-dialog"]').focus();
			} catch (error) {
				if (!ended) showFeedback(`${labels.labelPauseFailed}: ${error.message || labels.labelError}`, true);
			} finally {
				pausePending = false;
				loadZones();
			}
		}

		function onLive(event) {
			const { type, message } = event.detail;
			if (type !== "message") {
				// Connected or disconnected: events may have been missed.
				loadZones();
				return;
			}
			if (message.type === "zone_error") {
				const data = message.data || {};
				showFeedback(`${labels.labelZoneFailed}: ${data.error || data.zone_name || labels.labelError}`, true);
			}
			if (["zone_update", "moisture_update", "zone_error"].includes(message.type)) loadZones();
		}

		function resume() {
			if (document.hidden) return;
			loadZones();
			loadWeather();
		}

		function onPageShow(event) {
			if (event.persisted) resume();
		}

		function stop() {
			ended = true;
			for (const timer of timers) window.clearInterval(timer);
			window.clearTimeout(feedbackTimer);
			document.removeEventListener("visibilitychange", resume);
			document.removeEventListener("viewer:live", onLive);
			window.removeEventListener("pageshow", onPageShow);
			window.removeEventListener("online", resume);
		}

		root.addEventListener("click", event => {
			const button = event.target instanceof Element ? event.target.closest("button") : null;
			if (!button || ended) return;
			if (button.matches("[data-zone-action]")) zoneAction(button);
			else if (button.matches("[data-global-stop-confirm]")) stopAll(button);
			else if (button.matches("[data-weather-refresh]")) refreshWeather(button);
			else if (button.matches("[data-pause-hours]")) setPause({ hours: Number(button.dataset.pauseHours) });
			else if (button.matches("[data-pause-end]")) endPause();
		});
		root.addEventListener("submit", event => {
			if (!event.target.matches("[data-pause-form]")) return;
			event.preventDefault();
			if (!ended) setPause({ start: el("#pause-start").value || null, end: el("#pause-end").value });
		});
		document.addEventListener("visibilitychange", resume);
		document.addEventListener("viewer:live", onLive);
		window.addEventListener("pageshow", onPageShow);
		window.addEventListener("online", resume);
		// The rain forecast has no periodic update (6.1).
		if (has("zones")) timers.push(window.setInterval(loadZones, zonesInterval), window.setInterval(loadWeather, weatherInterval));

		// Zones may have changed between rendering and now; the weather is
		// only fetched again if it was missing.
		loadZones();
		if (el(`[data-section="${weather}"]`).dataset.state !== "ready") loadWeather();
		return { root, stop };
	}

	function init() {
		const root = document.querySelector("[data-dashboard]");
		if (root === (active?.root ?? null)) return;
		active?.stop();
		active = root ? start(root) : null;
	}

	document.addEventListener("DOMContentLoaded", init);
	document.addEventListener("htmx:afterSettle", init);
	document.addEventListener("htmx:historyRestore", init);
})();
