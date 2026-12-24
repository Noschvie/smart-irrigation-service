// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	let socket = null;
	let retry = null;
	let timer = null;
	let activeServices = null;
	let liveState = "loading";
	let ended = false;

	function badge(root, name, kind, value) {
		const item = root.querySelector(`[data-status="${name}"]`);
		if (!item) return;
		item.className = `status status-${kind}`;
		item.textContent = value;
	}

	// The dashboard follows the same connection (O-52).
	function publish(type, message) {
		document.dispatchEvent(new CustomEvent("viewer:live", { detail: { type, message } }));
	}

	function renderLive() {
		const footer = document.querySelector("[data-live-status]");
		if (footer) {
			footer.dataset.state = liveState;
			footer.querySelector("[data-live-text]").textContent = footer.dataset[liveState];
		}
		const root = document.querySelector("[data-services]");
		if (root) {
			const kind = liveState === "connected" ? "good" : liveState === "disconnected" ? "warning" : "neutral";
			badge(root, "websocket", kind, (footer || root).dataset[liveState]);
		}
	}

	function signIn(base) {
		if (ended) return;
		ended = true;
		const target = encodeURIComponent(`${window.location.pathname.slice(base.length)}${window.location.search}`);
		window.location.assign(`${base}/auth/login?return=${target}`);
	}

	function connect() {
		const footer = document.querySelector("[data-live-status]");
		if (!footer || ended || document.hidden || socket) return;
		window.clearTimeout(retry);
		const url = new URL(`${footer.dataset.base}/ws`, window.location.href);
		url.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
		const current = new WebSocket(url);
		socket = current;
		current.addEventListener("open", () => {
			if (socket !== current) return;
			liveState = "connected";
			renderLive();
			publish("open");
		});
		current.addEventListener("message", event => {
			if (socket !== current) return;
			let message;
			try {
				message = JSON.parse(event.data);
			} catch (error) {
				console.error("Invalid live status message", error);
				return;
			}
			if (!message || typeof message !== "object") return;
			if (message.type === "mqtt_status") refreshServices();
			publish("message", message);
		});
		current.addEventListener("close", event => {
			if (socket !== current) return;
			socket = null;
			liveState = "disconnected";
			renderLive();
			if (event.code === 1008) {
				signIn(footer.dataset.base);
				return;
			}
			publish("close");
			if (!ended && !document.hidden) {
				retry = window.setTimeout(connect, 5000);
			}
		});
		current.addEventListener("error", () => {
			if (socket !== current) return;
			liveState = "disconnected";
			renderLive();
		});
	}

	// reconnect replaces the connection: after standby it may be dead without
	// a close event. The shown state only changes if the new one fails.
	function reconnect() {
		if (ended || document.hidden) return;
		const previous = socket;
		socket = null;
		previous?.close();
		connect();
	}

	async function refreshServices() {
		const root = document.querySelector("[data-services]");
		if (!root || root !== activeServices || root.loading || ended) return;
		root.loading = true;
		const labels = root.dataset;
		async function request(path) {
			const initial = globalThis.ViewerInitial?.take(path);
			if (initial !== undefined) return initial;
			const response = await fetch(`${labels.base}${path}`, { credentials: "same-origin", cache: "no-store" });
			if (response.status === 401) {
				signIn(labels.base);
				throw new Error("session ended");
			}
			if (!response.ok) throw new Error(`HTTP ${response.status}`);
			const data = await response.json();
			if (data && data.success === false) throw new Error(data.message || data.error || "Request failed");
			return data;
		}
		const [rest, weather, mqtt, winter] = await Promise.allSettled([
			request("/api/zones"), request("/api/weather/status"), request("/api/mqtt/status"), request("/api/settings/winter-mode"),
		]);
		root.loading = false;
		if (root !== activeServices || ended) return;
		badge(root, "rest", rest.status === "fulfilled" && Array.isArray(rest.value) ? "good" : "bad",
			rest.status === "fulfilled" && Array.isArray(rest.value) ? labels.connected : labels.unavailable);
		const weatherStatus = weather.status === "fulfilled" ? weather.value?.status : null;
		const weatherStates = {
			healthy: ["good", labels.weatherOk],
			degraded: ["warning", labels.weatherDegraded],
			unavailable: ["bad", labels.weatherUnavailable],
			suspended: ["bad", labels.weatherSuspended],
		};
		const weatherState = Object.hasOwn(weatherStates, weatherStatus)
			? weatherStates[weatherStatus]
			: weather.status === "rejected" ? ["bad", labels.weatherUnavailable] : ["neutral", labels.weatherUnknown];
		badge(root, "weather", ...weatherState);
		const bool = value => value === true || value === 1 || value === "1";
		if (mqtt.status === "fulfilled" && mqtt.value) {
			const enabled = bool(mqtt.value.enabled);
			const connected = bool(mqtt.value.connected);
			badge(root, "mqtt", !enabled ? "neutral" : connected ? "good" : "warning",
				!enabled ? labels.mqttDisabled : connected ? labels.mqttConnected : labels.mqttDisconnected);
		} else badge(root, "mqtt", "neutral", labels.unavailable);
		if (winter.status === "fulfilled" && winter.value) {
			const enabled = bool(winter.value.enabled);
			badge(root, "winter", enabled ? "warning" : "good", enabled ? labels.winterEnabled : labels.winterDisabled);
		} else badge(root, "winter", "neutral", labels.unavailable);
	}

	function init() {
		const root = document.querySelector("[data-services]");
		if (root !== activeServices) {
			window.clearInterval(timer);
			activeServices = root;
			if (root) {
				refreshServices();
				timer = window.setInterval(refreshServices, 30000);
			}
		}
		renderLive();
		if (!document.querySelector("[data-live-status]") && socket) {
			const previous = socket;
			socket = null;
			previous.close();
			window.clearTimeout(retry);
			liveState = "loading";
			return;
		}
		connect();
	}

	document.addEventListener("DOMContentLoaded", init);
	document.addEventListener("htmx:afterSettle", init);
	document.addEventListener("visibilitychange", () => {
		if (!document.hidden) {
			refreshServices();
			reconnect();
		}
	});
	// The status bar arrives as "loading"; show the known state before the
	// browser paints the new page.
	document.addEventListener("htmx:afterSwap", init);
	window.addEventListener("online", () => { refreshServices(); reconnect(); });
	window.addEventListener("pageshow", event => {
		if (!event.persisted) return;
		init();
		reconnect();
	});
})();
