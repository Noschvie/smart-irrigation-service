// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

const scheduleTime = typeof module !== "undefined" && module.exports
	? require("./schedule-time.js")
	: globalThis.ScheduleTime;
const wallScheduleDays = scheduleTime.scheduleDays;
const wallNextSchedule = scheduleTime.nextSchedule;
const wallInstant = scheduleTime.zonedInstant;
const wallTimeZone = scheduleTime.validTimeZone;

function wallWeek(date) {
	const d = new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()));
	d.setUTCDate(d.getUTCDate() + 4 - (d.getUTCDay() || 7));
	return Math.ceil((((d - new Date(Date.UTC(d.getUTCFullYear(), 0, 1))) / 86400000) + 1) / 7);
}

function wallEmoji(value) {
	if (value == null || value === "" || !Number.isFinite(Number(value))) return "—";
	const code = Number(value);
	if (code === 0) return "☀️";
	if (code <= 2) return "🌤️";
	if (code === 3) return "☁️";
	if (code <= 49) return "🌫️";
	if (code <= 59) return "🌦️";
	if (code <= 69) return "🌧️";
	if (code <= 79) return "❄️";
	if (code <= 82) return "🌦️";
	if (code <= 84) return "🌨️";
	if (code <= 99) return "⛈️";
	return "—";
}

if (typeof module !== "undefined" && module.exports) {
	module.exports = { wallScheduleDays, wallNextSchedule, wallInstant, wallTimeZone, wallWeek, wallEmoji };
}

if (typeof document !== "undefined") {
	(() => {
		const labels = document.body.dataset;
		const base = labels.base;
		const locale = document.documentElement.lang === "en" ? "en-GB" : "de-AT";
		const el = id => document.getElementById(id);
		const text = (id, value) => { el(id).textContent = value; };
		const value = (v, suffix = "") => v == null ? "—" : `${v}${suffix}`;
		const time = d => d.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
		const node = (tag, cls, content) => {
			const n = document.createElement(tag);
			n.className = cls;
			n.textContent = content;
			return n;
		};
		let ended = false;
		let socket = null;
		let retry = null;
		let live = false;
		let zones = [];
		let events = [];
		let eventNumber = 0;
		const state = { weather: null, forecast: null, irrigation: null };
		const busy = new Set();
		const repeat = new Set();

		function clock() {
			const now = new Date();
			text("clockTime", time(now));
			text("clockSeconds", `:${String(now.getSeconds()).padStart(2, "0")}`);
			text("dateDay", now.toLocaleDateString(locale, { weekday: "long" }));
			text("dateFull", now.toLocaleDateString(locale, { day: "numeric", month: "long", year: "numeric" }));
			text("dateKW", `${labels.week} ${wallWeek(now)}`);
		}

		function status() {
			let message = labels.loading;
			if (ended) message = labels.session;
			else if (Object.values(state).some(v => v === false)) message = labels.stale;
			else if (Object.values(state).every(v => v === true)) message = live ? labels.connected : labels.disconnected;
			text("statusText", message);
			el("statusDot").className = `status-dot${!live || ended || Object.values(state).some(v => v === false) ? " error" : ""}`;
		}

		// endSession hides the data. After 401 or close code 1008 the session
		// is gone; like the other views (O-25) the panel then goes to the
		// normal Keycloak sign-in and returns here (O-27). A missing role
		// (403) only shows the notice, because signing in again cannot help.
		function endSession(signIn) {
			if (ended) return;
			ended = true;
			clearTimeout(retry);
			if (socket) socket.close();
			zones = [];
			events = [];
			el("panelData").hidden = true;
			text("locationLabel", "—");
			text("timestampLabel", "—");
			el("signIn").hidden = false;
			status();
			if (signIn) window.location.assign(el("signIn").href);
		}

		async function get(path) {
			const response = await fetch(`${base}${path}`, { credentials: "same-origin", cache: "no-store" });
			if (response.status === 401 || response.status === 403) {
				endSession(response.status === 401);
				throw new Error(`access ${response.status}`);
			}
			if (!response.ok) throw new Error(`HTTP ${response.status}`);
			return response.json();
		}

		// schedulerZone reads the zone of the weekly schedules (BE-10, O-26).
		// null, 404 (frozen Node backend) or any error leaves it unknown.
		async function schedulerZone() {
			let response;
			try {
				response = await fetch(`${base}/api/scheduler/timezones`, { credentials: "same-origin", cache: "no-store" });
			} catch {
				return null;
			}
			if (response.status === 401) {
				endSession(true);
				throw new Error("access 401");
			}
			if (!response.ok) return null;
			try {
				const data = await response.json();
				return wallTimeZone(data && data.weekly_schedules);
			} catch {
				return null;
			}
		}

		// readPause reads the pause of the automations (#117). An unknown
		// pause must not hide zones and schedules.
		async function readPause() {
			try {
				return await get("/api/settings/pause");
			} catch (error) {
				if (ended) throw error;
				return null;
			}
		}

		// drawPause shows the times in the zone of the scheduler if known.
		function drawPause(pause, zone) {
			const at = value => new Date(value).toLocaleString(locale, {
				day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit", timeZone: zone || undefined,
			});
			let note = "";
			if (pause?.end) {
				note = pause.active
					? labels.pauseActive.replace("%s", at(pause.end))
					: labels.pausePlanned.replace("%s", at(pause.start)).replace("%s", at(pause.end));
			}
			text("pauseNote", note);
			el("pauseNote").hidden = !note;
		}

		async function load(key, work) {
			if (ended || document.hidden) return;
			if (busy.has(key)) { repeat.add(key); return; }
			busy.add(key);
			try {
				await work();
				if (!ended) state[key] = true;
			} catch (error) {
				if (!ended) {
					console.error(`Wall panel ${key}:`, error);
					state[key] = false;
					if (key === "weather") text("weatherDesc", labels.unavailable);
					if (key === "forecast") {
						text("hourlyStrip", labels.unavailable);
						text("dailyList", labels.unavailable);
					}
					if (key === "irrigation") text("irrStatus", labels.stale);
				}
			} finally {
				busy.delete(key);
				status();
				if (repeat.delete(key) && !ended) load(key, work);
			}
		}

		function weather() {
			return load("weather", async () => {
				const data = await get("/api/weather/current");
				if (ended) return;
				const cur = data.current || {};
				const history = data.history || {};
				text("weatherIcon", cur.emoji || cur.icon || "—");
				text("weatherTemp", value(cur.temperature, "°C"));
				const conditionKey = `condition${String(cur.condition || "").split("_").map(s => s ? s[0].toUpperCase() + s.slice(1) : "").join("")}`;
				text("weatherDesc", labels[conditionKey] || labels.conditionUnknown);
				text("weatherExtra", `💧 ${value(cur.humidity, "%")} · 💨 ${value(cur.windSpeed, " km/h")}`);
				el("rainInline").replaceChildren(...[
					["24 h", history.rainLast24h], ["48 h", history.rainLast48h]
				].map(([label, amount]) => {
					const chip = node("div", "rain-chip", "");
					chip.append(node("span", "rc-val", value(amount, " mm")), node("span", "rc-lbl", label));
					return chip;
				}));
				text("locationLabel", data.location ? `📍 ${data.location}` : "—");
				const stamp = new Date(data.timestamp || "");
				text("timestampLabel", Number.isNaN(stamp.getTime()) ? "—" : `${labels.updated} ${time(stamp)}`);
			});
		}

		function forecast() {
			return load("forecast", async () => {
				const data = await get("/api/weather/forecast");
				if (ended) return;
				const hourly = data.forecastHourly || {};
				const now = new Date();
				const hours = (hourly.time || []).map((t, i) => ({ date: new Date(t), i }))
					.filter(item => !Number.isNaN(item.date.getTime()) && item.date >= now).slice(0, 6);
				el("hourlyStrip").replaceChildren(...hours.map(({ date, i }, index) => {
					const row = node("div", `h-item${index === 0 ? " next" : ""}`, "");
					row.append(node("span", "h-time", time(date)),
						node("span", "h-icon", wallEmoji(hourly.weatherCode?.[i])),
						node("span", "h-temp", value(hourly.temperature?.[i], "°")),
						node("span", "h-rain", value(hourly.precipitation?.[i], " mm")),
						node("span", "h-wind", value(hourly.windSpeed?.[i], " km/h")));
					return row;
				}));
				if (!hours.length) text("hourlyStrip", labels.unavailable);
				const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
				const days = (data.dailyForecast || []).filter(d => typeof d.date === "string" && d.date.slice(0, 10) >= today);
				el("dailyList").replaceChildren(...days.map(day => {
					const date = day.date.slice(0, 10);
					const [y, m, d] = date.split("-").map(Number);
					const row = node("div", `d-item${date === today ? " today" : ""}`, "");
					row.append(node("span", "d-icon", day.emoji || wallEmoji(day.weatherCode)),
						node("span", "d-date", date === today ? labels.today : new Date(y, m - 1, d).toLocaleDateString(locale, { weekday: "short" })),
						node("span", "d-temps", `${value(day.tempMax, "°")} / ${value(day.tempMin, "°")}`),
						node("span", "d-precip", value(day.precipitation, " mm")),
						node("span", "d-wind", value(day.windSpeedMax, " km/h")));
					return row;
				}));
				if (!days.length) text("dailyList", labels.unavailable);
			});
		}

		function drawZones() {
			el("zoneList").replaceChildren(...zones.filter(ZoneVisibility.visible).slice(0, 9).map(zone => {
				const row = node("div", "zone-item", "");
				const moisture = zone.moisture == null || zone.moisture_status === "missing" || zone.moisture_status === "invalid"
					? "—" : `💧 ${zone.moisture}%${zone.moisture_status === "stale" ? ` (${labels.stale})` : ""}`;
				row.append(node("span", `zone-dot${ZoneVisibility.isActive(zone) ? " active" : ""}`, ""),
					node("span", "zone-name", zone.name || `${labels.zone} ${zone.id}`));
				if (zone.moisture_status !== "disabled") row.append(node("span", "zone-moisture", moisture));
				return row;
			}));
			text("irrStatus", `${zones.filter(ZoneVisibility.isActive).length} ${labels.active} · ${labels.updated} ${time(new Date())}`);
		}

		function applyEvent(zoneList, message) {
			const data = message.data || {};
			const zone = zoneList.find(z => String(z.id) === String(data.zone_id));
			if (!zone) return;
			if (message.type === "zone_update" && data.is_active != null) zone.is_active = data.is_active;
			if (message.type === "moisture_update" && zone.moisture_status !== "disabled" && data.moisture != null) {
				zone.moisture = data.moisture;
				zone.moisture_status = "valid";
			}
		}

		function irrigation() {
			return load("irrigation", async () => {
				const started = eventNumber;
				const [loadedZones, schedules, zone, pause] = await Promise.all([
					get("/api/zones"), get("/api/schedules"), schedulerZone(), readPause(),
				]);
				if (ended) return;
				if (!Array.isArray(loadedZones) || !Array.isArray(schedules)) throw new Error("Invalid irrigation response");
				zones = loadedZones;
				for (const event of events) if (event.number > started) applyEvent(zones, event.message);
				events = [];
				drawZones();
				const now = new Date();
				const next = schedules.filter(s => s.enabled === 1 || s.enabled === true)
					.map(s => ({ schedule: s, date: wallNextSchedule(s, now, zone) }))
					.filter(s => s.date).sort((a, b) => a.date - b.date).slice(0, 3);
				el("scheduleList").replaceChildren(...next.map(({ schedule, date }, index) => {
					const row = node("div", `schedule-item${index === 0 ? " next" : ""}`, "");
					const day = date.toDateString() === now.toDateString() ? "" : ` ${date.toLocaleDateString(locale, { weekday: "short" })}`;
					row.append(node("span", "schedule-time", `${zone ? time(date) : schedule.time}${day}`),
						node("span", "schedule-name", schedule.sequence_name || schedule.name || "—"),
						node("span", "schedule-dur", schedule.total_duration == null ? "" : `${schedule.total_duration} min`));
					return row;
				}));
				if (!next.length) text("scheduleList", labels.noSchedules);
				drawPause(pause, zone);
				text("scheduleNote", zone ? "" : labels.scheduleTimezone);
			});
		}

		function connect() {
			if (ended || document.hidden || (socket && socket.readyState <= WebSocket.OPEN)) return;
			clearTimeout(retry);
			retry = null;
			const url = new URL(`${base}/ws`, window.location.href);
			url.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
			const current = new WebSocket(url);
			socket = current;
			current.addEventListener("open", () => {
				if (current !== socket || ended) return;
				live = true;
				status();
				irrigation();
			});
			current.addEventListener("message", event => {
				if (ended || current !== socket) return;
				try {
					const message = JSON.parse(event.data);
					if (message.type === "zone_update" || message.type === "moisture_update") {
						eventNumber++;
						if (busy.has("irrigation")) events.push({ number: eventNumber, message });
						applyEvent(zones, message);
						drawZones();
					} else if (message.type === "zone_error") {
						const data = message.data || {};
						const zone = zones.find(z => String(z.id) === String(data.zone_id));
						text("zoneError", `${labels.zoneError}: ${data.zone_name || zone?.name || `${labels.zone} ${data.zone_id ?? "—"}`}`);
						irrigation();
					}
				} catch (error) {
					console.error("Wall panel WebSocket message:", error);
				}
			});
			current.addEventListener("close", event => {
				if (current !== socket) return;
				if (event.code === 1008) {
					socket = null;
					live = false;
					endSession(true);
					return;
				}
				socket = null;
				live = false;
				status();
				if (!ended && !document.hidden) {
					irrigation();
					retry = setTimeout(connect, 5000);
				}
			});
		}

		function resume() {
			if (ended || document.hidden) return;
			if (socket) {
				const previous = socket;
				socket = null;
				live = false;
				previous.close();
			}
			clock();
			weather();
			forecast();
			irrigation();
			connect();
		}

		clock();
		resume();
		setInterval(clock, 1000);
		setInterval(weather, 300000);
		setInterval(forecast, 300000);
		setInterval(irrigation, 30000);
		document.addEventListener("visibilitychange", resume);
		window.addEventListener("pageshow", event => { if (event.persisted) resume(); });
		window.addEventListener("online", resume);
	})();
}
