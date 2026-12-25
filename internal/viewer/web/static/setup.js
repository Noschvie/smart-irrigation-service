// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Settings for admins (plan step 7, specification 5.3 to 5.9).

// SetupModel holds the request contracts without DOM access, so the tests
// can check them (test/viewer/setup.test.js).
const SetupModel = (() => {
	const finite = value => value !== "" && value != null && Number.isFinite(Number(value));

	// weatherPayload builds the weather object of /api/weather/test and
	// /api/settings/config (5.3). An empty key is no order to delete the
	// stored one: the backend keeps it for the same provider.
	function weatherPayload(values) {
		const weather = {
			provider: values.provider === "openweathermap" ? "openweathermap" : "open-meteo",
			apiKey: values.provider === "openweathermap" ? String(values.apiKey ?? "").trim() : "",
			location: { latitude: Number(values.latitude), longitude: Number(values.longitude) },
			rain: { thresholdMm: Number(values.thresholdMm), forecastDays: Number(values.forecastDays) },
			temperature: { minimumCelsius: Number(values.minimumCelsius) },
		};
		const valid = finite(values.latitude) && weather.location.latitude >= -90 && weather.location.latitude <= 90 &&
			finite(values.longitude) && weather.location.longitude >= -180 && weather.location.longitude <= 180 &&
			finite(values.thresholdMm) && weather.rain.thresholdMm >= 0 &&
			Number.isInteger(weather.rain.forecastDays) && weather.rain.forecastDays >= 1 && weather.rain.forecastDays <= 5 &&
			finite(values.minimumCelsius);
		return valid ? { weather } : { error: "weather" };
	}

	// zoneNamesPayload saves the zone names alone through
	// /api/settings/config; without a weather object the backend leaves the
	// weather settings unchanged (O-41).
	function zoneNamesPayload(zones) {
		const list = zones.map(zone => ({ id: Number(zone.id), name: String(zone.name ?? "").trim() }));
		if (list.some(zone => !zone.name)) return { error: "zoneName" };
		return { body: { zones: list } };
	}

	// defaultDuration is the immediate PUT of a zone's default duration
	// (5.4): an integer of 1 to 120 minutes.
	function defaultDuration(value) {
		const minutes = Number(value);
		return Number.isInteger(minutes) && minutes >= 1 && minutes <= 120 ? { body: { default_duration: minutes } } : { error: "duration" };
	}

	function controlPayload(values) {
		if (values.method === "loxone") {
			const output = String(values.loxoneOutput ?? "").trim();
			return output ? { body: { control_method: "loxone", loxone_output: output } } : { error: "outputInvalid" };
		}
		if (values.method !== "tasmota") return { error: "controlInvalid" };
		const topic = String(values.topic ?? "").trim();
		if (!topic || /[/+#]/.test(topic)) return { error: "topicInvalid" };
		const relay = Number(values.relay);
		if (!finite(values.relay) || !Number.isInteger(relay) || relay < 1 || relay > 32) return { error: "relayInvalid" };
		return { body: { control_method: "tasmota", tasmota_topic: topic, tasmota_relay: relay } };
	}

	function zoneRunning(zone) {
		return zone.is_active === true || zone.is_active === 1 || zone.is_active === "1";
	}

	function tabFromHash(tabs, hash) {
		return tabs.find(tab => `#${tab.dataset.setupTab}` === hash);
	}

	async function updateControl(id, body, readZone, send, isOpen) {
		const zone = await readZone(id);
		if (!isOpen()) return { cancelled: true };
		if (zoneRunning(zone)) return { error: "stopFirst" };
		await send(id, body);
		return { saved: true };
	}

	function deviceTestPayload(values) {
		const result = controlPayload({ ...values, method: "tasmota" });
		return result.error ? result : { body: { topic: result.body.tasmota_topic, relay: result.body.tasmota_relay } };
	}

	// backendMessageKey maps the German backend messages of the control and
	// device test routes to translation keys, so both languages show them.
	const backendMessages = new Map([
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
	]);
	function backendMessageKey(message) {
		const text = String(message ?? "");
		if (backendMessages.has(text)) return backendMessages.get(text);
		return text.startsWith("Unbekannte Steuerungsart ") ? "controlInvalid" : null;
	}

	function zoneCreatePayload(values) {
		const name = String(values.name ?? "").trim();
		const duration = Number(values.defaultDuration);
		if (!name || !Number.isInteger(duration) || duration < 1 || duration > 120) return { error: "zone" };
		const control = controlPayload(values);
		if (control.error) return control;
		return {
			body: {
				name,
				position: String(values.position ?? "").trim() || "unbekannt",
				...control.body,
				loxone_input: "",
				default_duration: duration,
			},
		};
	}

	// suggestedOutput proposes the next valve name as the old GUI did; the
	// backend assigns the ID itself.
	function suggestedOutput(zones) {
		const max = (zones || []).reduce((value, zone) => Math.max(value, Number(zone.id) || 0), 0);
		return `IrrigationValve${max + 1}`;
	}

	// seasonalPayload divides twelve percentages by 100, January first (5.6).
	function seasonalPayload(percentages) {
		if (!Array.isArray(percentages) || percentages.length !== 12) return { error: "seasonal" };
		const factors = percentages.map(value => finite(value) ? Number(value) / 100 : NaN);
		if (factors.some(value => !Number.isFinite(value) || value < 0 || value > 1)) return { error: "seasonal" };
		return { body: { factors } };
	}

	// seasonalPercent shows a stored factor as a whole percentage.
	function seasonalPercent(rows, month) {
		const row = Array.isArray(rows) ? rows.find(item => Number(item.month) === month) : null;
		return row && row.factor != null && Number.isFinite(Number(row.factor)) ? Math.round(Number(row.factor) * 100) : 100;
	}

	// dailyCheckPayload (5.7): the sequence ID as a string in sequence
	// mode, null in zone mode; an enabled check in sequence mode needs one.
	function dailyCheckPayload({ enabled, time, mode, sequenceId }) {
		const sequenceMode = mode === "sequence";
		const sequence = String(sequenceId ?? "");
		if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(String(time ?? ""))) return { error: "time" };
		if (enabled && sequenceMode && !sequence) return { error: "sequence" };
		return {
			body: {
				enabled: Boolean(enabled),
				time: String(time),
				mode: sequenceMode ? "sequence" : "zones",
				sequence_id: sequenceMode && sequence ? sequence : null,
			},
		};
	}

	// moisturePayload is the single-field PUT of 5.8.
	function moisturePayload(key, value) {
		if (key === "auto_water_enabled") return { body: { auto_water_enabled: value ? 1 : 0 } };
		const number = Number(value);
		if (value === "" || !Number.isInteger(number) || number < 0 || number > 100) return { error: "moisture" };
		return { body: { [key]: number } };
	}

	const notificationEvents = ["valveFailure", "weatherOutage", "runInterrupted", "dailyCheck"];

	// pulseTimePayload is the expected PulseTime of the Tasmota relays (O-54).
	function pulseTimePayload(value) {
		const minutes = Number(value);
		if (value === "" || !Number.isInteger(minutes) || minutes < 1 || minutes > 1080) return { error: "pulseTime" };
		return { body: { tasmota: { pulseTimeMinutes: minutes } } };
	}

	// evapotranspirationPayload are the settings of the weather factor (O-58).
	function evapotranspirationPayload({ enabled, days, referenceMm, maxPercent }) {
		const body = { enabled: Boolean(enabled), days: Number(days), referenceMm: Number(referenceMm), maxPercent: Number(maxPercent) };
		const valid = finite(days) && Number.isInteger(body.days) && body.days >= 1 && body.days <= 7 &&
			finite(referenceMm) && body.referenceMm >= 0.5 && body.referenceMm <= 15 &&
			finite(maxPercent) && Number.isInteger(body.maxPercent) && body.maxPercent >= 100 && body.maxPercent <= 200;
		return valid ? { body: { evapotranspiration: body } } : { error: "evapotranspiration" };
	}

	// fill replaces {name} in a translated text.
	function fill(text, values) {
		return String(text).replace(/\{(\w+)\}/g, (match, name) => name in values ? String(values[name]) : match);
	}

	// notificationsPayload selects the events sent through Apprise (O-57).
	function notificationsPayload(values) {
		const notifications = {};
		for (const event of notificationEvents) notifications[event] = Boolean(values[event]);
		return { body: { notifications } };
	}

	return {
		evapotranspirationPayload, fill, notificationEvents, notificationsPayload, weatherPayload, zoneNamesPayload, defaultDuration, zoneCreatePayload, controlPayload, deviceTestPayload, zoneRunning, tabFromHash, updateControl, backendMessageKey, suggestedOutput,
		seasonalPayload, seasonalPercent, dailyCheckPayload, moisturePayload, pulseTimePayload,
	};
})();

if (typeof module !== "undefined" && module.exports) module.exports = SetupModel;

// The script is loaded once with the shell; a boosted navigation only replaces
// the body, so every new settings page is initialized on its own.
const initializedSetupPages = new WeakSet();

function initSetupPage() {
	const root = document.querySelector(".setup-page[data-base]");
	if (!root || initializedSetupPages.has(root)) return;
	initializedSetupPages.add(root);
	const t = key => root.dataset[key];
	const base = t("base");
	const csrf = t("csrf");
	const state = { config: null, zones: [], sequences: [], weatherTested: "" };
	const $ = selector => root.querySelector(selector);
	const weatherForm = $("[data-weather-form]");
	const weatherTestButton = $("[data-weather-test]");
	const weatherSaveButton = $("[data-weather-save]");
	const zoneNamesSaveButton = $("[data-zone-names-save]");
	const zoneCreateForm = $("[data-zone-create]");
	const winterCheckbox = $("[data-winter]");
	const moistureCheckbox = $("[data-moisture-enabled]");
	const seasonalSaveButton = $("[data-seasonal-save]");
	const dailySaveButton = $("[data-daily-save]");
	const tabs = [...root.querySelectorAll("[data-setup-tab]")];
	const panels = [...root.querySelectorAll("[data-setup-panel]")];
	function selectTab(tab, focus = false, updateURL = true) {
		for (const item of tabs) {
			const selected = item === tab;
			item.setAttribute("aria-selected", String(selected));
			item.tabIndex = selected ? 0 : -1;
		}
		for (const panel of panels) panel.hidden = panel.dataset.setupPanel !== tab.dataset.setupTab;
		if (focus) tab.focus();
		if (updateURL) window.history.replaceState(window.history.state, "", `#${tab.dataset.setupTab}`);
	}
	for (const [index, tab] of tabs.entries()) {
		tab.addEventListener("click", () => selectTab(tab));
		tab.addEventListener("keydown", event => {
			let next;
			if (event.key === "ArrowRight") next = (index + 1) % tabs.length;
			else if (event.key === "ArrowLeft") next = (index + tabs.length - 1) % tabs.length;
			else if (event.key === "Home") next = 0;
			else if (event.key === "End") next = tabs.length - 1;
			else return;
			event.preventDefault();
			selectTab(tabs[next], true);
		});
	}
	function selectLinkedTab() {
		selectTab(SetupModel.tabFromHash(tabs, window.location.hash) || tabs[0], false, false);
	}
	selectLinkedTab();
	const onHashChange = () => {
		if (!root.isConnected) { window.removeEventListener("hashchange", onHashChange); return; }
		selectLinkedTab();
	};
	window.addEventListener("hashchange", onHashChange);
	const confirmDialog = $("#setup-confirm-dialog");
	const controlDialog = $("#setup-control-dialog");
	const controlForm = $("[data-control-form]");
	let editingID = null;
	let editingTrigger = null;
	let openingControl = false;
	let lockRefreshFailed = false;
	const el = (tag, text, cls) => {
		const node = document.createElement(tag);
		if (text != null) node.textContent = text;
		if (cls) node.className = cls;
		return node;
	};
	const json = body => ({
		method: "POST",
		headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
		body: JSON.stringify(body),
	});

	async function request(path, options = {}) {
		if (!options.method) {
			const initial = globalThis.ViewerInitial?.take(path);
			if (initial !== undefined) return initial;
		}
		const response = await fetch(`${base}${path}`, {
			credentials: "same-origin", cache: "no-store",
			...options,
			headers: { ...(options.headers || {}) },
		});
		if (response.status === 401) {
			const target = encodeURIComponent(`${location.pathname.replace(base, "")}${location.search}`);
			location.assign(`${base}/auth/login?return=${target}`);
			throw new Error("session ended");
		}
		let data;
		try { data = await response.json(); } catch { if (response.ok) throw new Error(t("error")); }
		if (!response.ok || data?.success === false) {
			const message = data?.message || data?.error || `${t("error")} (${response.status})`;
			const key = SetupModel.backendMessageKey(message);
			throw new Error(key ? t(key) : message);
		}
		return data;
	}

	function notify(message, failed = false) {
		const box = $("[data-feedback]");
		box.hidden = false;
		box.className = `dashboard-feedback${failed ? " is-error" : ""}`;
		box.textContent = message;
	}

	// action disables the button while a write runs and shows its error;
	// nothing is repeated automatically.
	async function action(button, fn) {
		if (button.disabled) return;
		button.disabled = true;
		try { await fn(); }
		catch (error) { notify(`${t("error")}: ${error.message}`, true); }
		finally { if (button.isConnected) button.disabled = false; }
	}

	function inputField(form, key, title, type, value, attrs = {}) {
		const wrapper = el("div", null, "field");
		const id = `setup-${form.dataset.fieldPrefix || ""}${key}`;
		const label = el("label", title);
		label.htmlFor = id;
		const input = el("input");
		input.type = type;
		input.name = key;
		input.id = id;
		if (value != null) input.value = String(value);
		for (const [name, val] of Object.entries(attrs)) input.setAttribute(name, val);
		wrapper.append(label, input);
		form.append(wrapper);
		return input;
	}

	function selectField(form, key, title, options, value) {
		const wrapper = el("div", null, "field");
		const id = `setup-${form.dataset.fieldPrefix || ""}${key}`;
		const label = el("label", title);
		label.htmlFor = id;
		const select = el("select");
		select.name = key;
		select.id = id;
		for (const option of options) {
			const item = el("option", option.label);
			item.value = option.value;
			item.selected = option.value === value;
			select.append(item);
		}
		wrapper.append(label, select);
		form.append(wrapper);
		return select;
	}

	function checkboxField(form, key, title, checked) {
		const label = el("label", null, "setup-check");
		const input = el("input");
		input.type = "checkbox";
		input.name = key;
		input.checked = Boolean(checked);
		label.append(input, document.createTextNode(` ${title}`));
		form.append(label);
		return input;
	}

	// --- weather (5.3) ---

	function weatherValues() {
		const value = name => weatherForm.elements.namedItem(name).value;
		return {
			provider: value("provider"), apiKey: value("apiKey"), latitude: value("latitude"), longitude: value("longitude"),
			thresholdMm: value("thresholdMm"), forecastDays: value("forecastDays"), minimumCelsius: value("minimumCelsius"),
		};
	}

	function renderWeather(config) {
		const form = weatherForm;
		form.replaceChildren();
		const weather = config.weather || {};
		const provider = selectField(form, "provider", t("provider"), [
			{ value: "open-meteo", label: "Open-Meteo" },
			{ value: "openweathermap", label: "OpenWeatherMap" },
		], weather.provider === "openweathermap" ? "openweathermap" : "open-meteo");
		const keyInput = inputField(form, "apiKey", t("apiKey"), "password", "", { autocomplete: "new-password" });
		keyInput.placeholder = weather.apiKeyConfigured ? "••••••••" : "";
		const keyHint = el("p", t("apiKeyHint"), "field-hint");
		form.append(keyHint);
		const location = weather.location || {};
		const rain = weather.rain || {};
		const temperature = weather.temperature || {};
		inputField(form, "latitude", t("latitude"), "number", location.latitude ?? weather.lat ?? 50.1109, { min: "-90", max: "90", step: "any", required: "" });
		inputField(form, "longitude", t("longitude"), "number", location.longitude ?? weather.lon ?? 8.6821, { min: "-180", max: "180", step: "any", required: "" });
		inputField(form, "thresholdMm", t("threshold"), "number", rain.thresholdMm ?? weather.rainAmountThreshold ?? 2, { min: "0", step: "0.1", required: "" });
		inputField(form, "forecastDays", t("forecastDays"), "number", rain.forecastDays ?? 1, { min: "1", max: "5", step: "1", required: "" });
		inputField(form, "minimumCelsius", t("minTemperature"), "number", temperature.minimumCelsius ?? 5, { step: "0.1", required: "" });
		const toggleKey = () => {
			keyInput.closest(".field").hidden = provider.value !== "openweathermap";
			keyHint.hidden = provider.value !== "openweathermap";
		};
		provider.addEventListener("change", toggleKey);
		toggleKey();
	}

	async function testWeather() {
		if (!weatherForm.reportValidity()) return;
		const result = SetupModel.weatherPayload(weatherValues());
		if (result.error) { notify(t("error"), true); return; }
		await action(weatherTestButton, async () => {
			state.weatherTested = "";
			const data = await request("/api/weather/test", json({ weather: result.weather }));
			state.weatherTested = JSON.stringify(result.weather);
			notify(`${t("weatherOk")}: ${data.currentTemperature ?? "—"} °C · ${data.forecastRainMm ?? "—"} mm`);
		});
	}

	// saveWeather sends only values that passed the test unchanged; a failed
	// test therefore never leads to a configuration POST (A10).
	async function saveWeather() {
		if (!weatherForm.reportValidity()) return;
		const result = SetupModel.weatherPayload(weatherValues());
		if (result.error) { notify(t("error"), true); return; }
		if (state.weatherTested !== JSON.stringify(result.weather)) { notify(t("weatherRequired"), true); return; }
		await action(weatherSaveButton, async () => {
			await request("/api/settings/config", json({
				weather: result.weather,
				zones: state.zones.map(zone => ({ id: zone.id, name: zone.name })),
			}));
			state.weatherTested = "";
			const keyInput = weatherForm.elements.namedItem("apiKey");
			if (result.weather.apiKey) keyInput.placeholder = "••••••••";
			keyInput.value = "";
			notify(t("saveOk"));
		});
	}

	// --- zones (5.4) ---

	function drafts() {
		const values = new Map();
		for (const input of root.querySelectorAll("[data-zone-name]")) values.set(input.dataset.zoneName, input.value);
		return values;
	}

	async function readZones() {
		const zones = await request("/api/zones");
		if (!Array.isArray(zones)) throw new Error(t("error"));
		return zones;
	}

	async function loadZones() {
		const zones = await readZones();
		const unsaved = drafts();
		state.zones = zones;
		const target = $("[data-zones]");
		target.replaceChildren();
		if (!zones.length) target.append(el("p", t("noZones"), "dashboard-empty"));
		for (const zone of zones) {
			const row = el("div", null, "setup-zone-row");
			const id = String(zone.id);
			const targetText = zone.control_method === "tasmota"
				? `Tasmota · ${zone.tasmota_topic || "—"} · ${t("tasmotaRelay")} ${zone.tasmota_relay ?? 1}`
				: zone.control_method === "loxone"
					? `Loxone · ${zone.loxone_output || "—"}`
					: `${zone.control_method || "—"}`;
			row.append(el("p", targetText));
			if (!ZoneVisibility.hasValve(zone)) row.append(el("p", t("noValve"), "field-hint"));
			const name = inputField(row, `zone-name-${id}`, t("zoneName"), "text", unsaved.get(id) ?? zone.name ?? "", { maxlength: "120", required: "" });
			name.dataset.zoneName = id;
			const duration = inputField(row, `zone-duration-${id}`, t("defaultDuration"), "number", zone.default_duration ?? 10, { min: "1", max: "120", step: "1" });
			duration.addEventListener("change", async () => {
				const result = SetupModel.defaultDuration(duration.value);
				if (result.error || !duration.reportValidity()) { notify(t("durationInvalid"), true); return; }
				await action(duration, async () => {
					await request(`/api/zones/${encodeURIComponent(id)}`, {
						method: "PUT", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
						body: JSON.stringify(result.body),
					});
					zone.default_duration = result.body.default_duration;
					notify(t("saveOk"));
				});
			});
			const edit = el("button", t("editControl"), "button button-secondary");
			edit.type = "button";
			edit.dataset.controlEdit = id;
			edit.setAttribute("aria-label", `${t("editControl")}: ${zone.name || `${t("zone")} ${id}`}`);
			edit.disabled = SetupModel.zoneRunning(zone);
			edit.title = edit.disabled ? t("stopFirst") : "";
			edit.addEventListener("click", () => openControl(zone, edit));
			const hint = el("p", t("stopFirst"), "field-hint");
			hint.dataset.controlHint = id;
			hint.hidden = !edit.disabled;
			const remove = el("button", t("delete"), "button button-danger");
			remove.type = "button";
			remove.addEventListener("click", async () => {
				const ok = await ViewerConfirm.ask(confirmDialog, {
					title: t("deleteTitle"),
					message: `${t("deleteConfirm")} ${zone.name || `${t("zone")} ${id}`}`,
					hint: t("deleteNote"),
					confirmLabel: t("delete"),
					trigger: remove, fallback: $("[data-add-zone]"),
				});
				if (!ok) return;
				await action(remove, async () => {
					await request(`/api/zones/${encodeURIComponent(id)}`, { method: "DELETE", headers: { "X-CSRF-Token": csrf } });
					await loadZones();
					notify(t("saveOk"));
				});
			});
			row.append(edit, remove, hint);
			target.append(row);
		}
		target.setAttribute("aria-busy", "false");
		renderMoistureZones();
	}

	async function currentZone(id) {
		const zones = await readZones();
		const zone = zones.find(item => String(item.id) === String(id));
		if (!zone) throw new Error(t("zoneNotFound"));
		return zone;
	}

	async function refreshControlLocks() {
		if (!root.isConnected) { window.clearInterval(lockTimer); return; }
		if (document.hidden) return;
		if ($('[data-setup-panel="zones"]')?.hidden && !controlDialog.open) return;
		try {
			const zones = await readZones();
			for (const button of root.querySelectorAll("[data-control-edit]")) {
				const zone = zones.find(item => String(item.id) === button.dataset.controlEdit);
				const locked = !zone || SetupModel.zoneRunning(zone);
				button.disabled = locked;
				button.title = locked ? t("stopFirst") : "";
				const hint = $(`[data-control-hint="${CSS.escape(button.dataset.controlEdit)}"]`);
				if (hint) hint.hidden = !locked;
			}
			if (controlDialog.open && editingID != null) {
				const zone = zones.find(item => String(item.id) === String(editingID));
				const locked = !zone || SetupModel.zoneRunning(zone);
				const save = controlForm.querySelector('[type="submit"]');
				if (save && !save.dataset.pending) save.disabled = locked;
				if (locked) controlFeedback(t("stopFirst"), true);
			}
			lockRefreshFailed = false;
		} catch (error) {
			for (const button of root.querySelectorAll("[data-control-edit]")) button.disabled = true;
			const save = controlForm.querySelector('[type="submit"]');
			if (controlDialog.open && save) save.disabled = true;
			// Report a failing refresh once, not on every interval.
			if (!lockRefreshFailed) notify(`${t("error")}: ${error.message}`, true);
			lockRefreshFailed = true;
		}
	}

	function controlFields(form, zone) {
		const method = selectField(form, "control_method", t("controlMethod"), [
			{ value: "loxone", label: "Loxone" }, { value: "tasmota", label: "Tasmota" },
		], zone.control_method === "tasmota" ? "tasmota" : "loxone");
		const output = inputField(form, "loxone_output", t("loxoneOutput"), "text", zone.loxone_output || "", { maxlength: "120" });
		const topic = inputField(form, "tasmota_topic", t("tasmotaTopic"), "text", zone.tasmota_topic || "");
		const relay = inputField(form, "tasmota_relay", t("tasmotaRelay"), "number", zone.tasmota_relay ?? 1, { min: "1", max: "32", step: "1" });
		const update = () => {
			const tasmota = method.value === "tasmota";
			output.closest(".field").hidden = tasmota;
			topic.closest(".field").hidden = !tasmota;
			relay.closest(".field").hidden = !tasmota;
			output.disabled = tasmota;
			topic.disabled = relay.disabled = !tasmota;
			const test = form.querySelector("[data-device-test]");
			if (test) test.hidden = !tasmota;
		};
		method.addEventListener("change", update);
		update();
		return update;
	}

	function controlValues(form) {
		return {
			method: form.elements.control_method.value,
			loxoneOutput: form.elements.loxone_output.value,
			topic: form.elements.tasmota_topic.value,
			relay: form.elements.tasmota_relay.value,
		};
	}

	function controlFeedback(message, failed = false) {
		const feedback = $("[data-control-feedback]");
		feedback.hidden = !message;
		feedback.className = failed ? "field-error" : "";
		feedback.textContent = message;
	}

	async function openControl(zone, trigger) {
		if (openingControl || controlDialog.open) return;
		openingControl = true;
		try {
			const current = await currentZone(zone.id);
			if (SetupModel.zoneRunning(current)) {
				trigger.disabled = true;
				trigger.title = t("stopFirst");
				$(`[data-control-hint="${CSS.escape(String(zone.id))}"]`).hidden = false;
				notify(t("stopFirst"), true);
				return;
			}
			editingID = zone.id;
			editingTrigger = trigger;
			controlForm.replaceChildren();
			controlForm.dataset.fieldPrefix = "control-";
			controlForm.noValidate = true;
			const update = controlFields(controlForm, current);
			const buttons = el("div", null, "button-row");
			const test = el("button", t("testDevice"), "button button-secondary");
			test.type = "button";
			test.dataset.deviceTest = "";
			test.addEventListener("click", () => testDevice(test));
			const save = el("button", t("save"), "button button-primary");
			save.type = "submit";
			buttons.append(test, save);
			controlForm.append(buttons);
			update();
			controlFeedback("");
			controlDialog.showModal();
		} catch (error) { notify(`${t("error")}: ${error.message}`, true); }
		finally { openingControl = false; }
	}

	controlDialog.addEventListener("close", () => {
		editingID = null;
		if (editingTrigger?.isConnected) editingTrigger.focus();
		else $("[data-add-zone]").focus();
		editingTrigger = null;
	});

	async function testDevice(button) {
		const result = SetupModel.deviceTestPayload(controlValues(controlForm));
		if (result.error) { controlFeedback(t(result.error), true); return; }
		const id = editingID;
		const stillCurrent = () => controlDialog.open && editingID === id &&
			controlForm.elements.control_method.value === "tasmota" &&
			JSON.stringify(SetupModel.deviceTestPayload(controlValues(controlForm)).body) === JSON.stringify(result.body);
		button.disabled = true;
		try {
			const data = await request("/api/tasmota/test", json(result.body));
			if (data.current_state !== "ON" && data.current_state !== "OFF") {
				if (stillCurrent()) controlFeedback(t("error"), true);
				return;
			}
			if (stillCurrent()) controlFeedback(data.current_state === "ON" ? t("deviceOn") : t("deviceOff"));
		} catch (error) { if (stillCurrent()) controlFeedback(error.message, true); }
		finally { button.disabled = false; }
	}

	controlForm.addEventListener("input", () => controlFeedback(""));
	controlForm.addEventListener("change", () => controlFeedback(""));
	controlForm.addEventListener("submit", async event => {
		event.preventDefault();
		const result = SetupModel.controlPayload(controlValues(controlForm));
		if (result.error) { controlFeedback(t(result.error), true); return; }
		const button = controlForm.querySelector('[type="submit"]');
		if (button.disabled) return;
		const id = editingID;
		button.disabled = true;
		button.dataset.pending = "true";
		let locked = false;
		try {
			const outcome = await SetupModel.updateControl(id, result.body, currentZone,
				(zoneID, body) => request(`/api/zones/${encodeURIComponent(zoneID)}/control`, { ...json(body), method: "PUT" }),
				() => controlDialog.open && editingID === id);
			if (outcome.cancelled) return;
			if (outcome.error) { locked = true; controlFeedback(t(outcome.error), true); return; }
			if (controlDialog.open && editingID === id) controlDialog.close();
			await loadZones();
			notify(t("saveOk"));
		} catch (error) {
			if (controlDialog.open && editingID === id) controlFeedback(error.message, true);
			else notify(`${t("error")}: ${error.message}`, true);
		} finally {
			delete button.dataset.pending;
			button.disabled = locked;
		}
	});

	async function saveZoneNames() {
		const names = state.zones.map(zone => ({ id: zone.id, name: $(`[data-zone-name="${CSS.escape(String(zone.id))}"]`)?.value ?? zone.name }));
		const result = SetupModel.zoneNamesPayload(names);
		if (result.error) { notify(t("zoneNameRequired"), true); return; }
		await action(zoneNamesSaveButton, async () => {
			await request("/api/settings/config", json(result.body));
			for (const zone of state.zones) zone.name = result.body.zones.find(item => String(item.id) === String(zone.id))?.name ?? zone.name;
			renderMoistureZones();
			notify(t("saveOk"));
		});
	}

	function renderZoneCreate() {
		const form = zoneCreateForm;
		form.replaceChildren();
		inputField(form, "name", t("zoneName"), "text", "", { required: "", maxlength: "120" });
		inputField(form, "position", t("position"), "text", "unbekannt");
		controlFields(form, { control_method: "loxone", loxone_output: SetupModel.suggestedOutput(state.zones) });
		inputField(form, "default_duration", t("defaultDuration"), "number", 10, { min: "1", max: "120", step: "1", required: "" });
		const actions = el("div", null, "button-row");
		const submit = el("button", t("createZone"), "button button-primary");
		submit.type = "submit";
		const cancel = el("button", t("cancel"), "button button-secondary");
		cancel.type = "button";
		cancel.addEventListener("click", () => {
			form.hidden = true;
			$("[data-add-zone]").focus();
		});
		actions.append(submit, cancel);
		form.append(actions);
	}

	async function createZone(event) {
		event.preventDefault();
		const form = event.currentTarget;
		const data = new FormData(form);
		const result = SetupModel.zoneCreatePayload({
			name: data.get("name"), position: data.get("position"),
			...controlValues(form), defaultDuration: data.get("default_duration"),
		});
		if (result.error) { notify(t(result.error === "zone" ? "error" : result.error), true); return; }
		if (!form.reportValidity()) return;
		await action(form.querySelector('[type="submit"]'), async () => {
			const created = await request("/api/zones", json(result.body));
			form.hidden = true;
			await loadZones();
			renderZoneCreate();
			notify(created?.id != null ? `${t("addSuccess")} (ID ${created.id})` : t("addSuccess"));
		});
	}

	// --- seasonal factors (5.6) ---

	function renderSeasonal(rows) {
		const form = $("[data-seasonal-form]");
		form.replaceChildren();
		for (let month = 1; month <= 12; month++) {
			const input = inputField(form, `factor-${month}`, t(`month-${month}`), "number", SetupModel.seasonalPercent(rows, month), { min: "0", max: "100", step: "1", required: "" });
			input.dataset.factor = String(month);
		}
	}

	async function saveSeasonal() {
		const form = $("[data-seasonal-form]");
		if (!form.reportValidity()) return;
		const result = SetupModel.seasonalPayload([...form.querySelectorAll("[data-factor]")].map(input => input.value));
		if (result.error) { notify(t("error"), true); return; }
		await action(seasonalSaveButton, async () => {
			await request("/api/seasonal-factors/bulk", json(result.body));
			notify(t("saveOk"));
		});
	}

	// --- daily check (5.7) ---

	function renderDaily(config) {
		const form = $("[data-daily-form]");
		form.replaceChildren();
		checkboxField(form, "enabled", t("enabled"), config.enabled);
		const time = inputField(form, "time", t("time"), "time", config.time || "04:00", { required: "" });
		const mode = selectField(form, "mode", t("mode"), [
			{ value: "zones", label: t("zonesMode") },
			{ value: "sequence", label: t("sequenceMode") },
		], config.mode === "sequence" ? "sequence" : "zones");
		const sequence = selectField(form, "sequence_id", t("sequence"),
			[{ value: "", label: t("notConfigured") }, ...state.sequences.map(item => ({ value: String(item.id), label: item.name }))],
			config.sequence_id == null ? "" : String(config.sequence_id));
		const update = () => {
			const enabled = form.elements.enabled.checked;
			const isSequence = mode.value === "sequence";
			time.closest(".field").hidden = !enabled;
			mode.closest(".field").hidden = !enabled;
			sequence.closest(".field").hidden = !enabled || !isSequence;
			sequence.required = enabled && isSequence;
		};
		mode.addEventListener("change", update);
		form.elements.enabled.addEventListener("change", update);
		update();
	}

	async function saveDaily() {
		const form = $("[data-daily-form]");
		if (!form.reportValidity()) return;
		const result = SetupModel.dailyCheckPayload({
			enabled: form.elements.enabled.checked, time: form.elements.time.value,
			mode: form.elements.mode.value, sequenceId: form.elements.sequence_id.value,
		});
		if (result.error) { notify(t(result.error === "sequence" ? "sequenceRequired" : "error"), true); return; }
		await action(dailySaveButton, async () => {
			await request("/api/settings/daily-check", json(result.body));
			notify(t("saveOk"));
		});
	}

	// --- MQTT and moisture (5.8) ---

	function renderMqttStatus(status) {
		$("[data-mqtt-status]").textContent = `${t("mqttStatus")}: ${status.connected ? t("connected") : t("disconnected")} · ${t("baseTopic")}: ${status.baseTopic || "—"}`;
	}

	function renderMqtt(status) {
		renderMqttStatus(status);
	}

	function moistureText(zone) {
		if (zone.moisture == null || zone.moisture_status === "missing" || zone.moisture_status === "invalid") return t("notReported");
		return `${zone.moisture} %${zone.moisture_status === "stale" ? ` · ${t("stale")}` : ""}`;
	}

	// renderMoistureZones saves single fields without reloading the zones,
	// so the input focus stays (5.8).
	function renderMoistureZones() {
		const target = $("[data-moisture-zones]");
		target.hidden = state.config?.moisture?.enabled === false;
		if (target.hidden) { target.replaceChildren(); return; }
		target.replaceChildren(el("h3", t("moisture")));
		for (const zone of state.zones) {
			const row = el("div", null, "setup-zone-row");
			const title = el("strong", zone.name || `${t("zone")} ${zone.id}`);
			const detail = el("p", `${t("moisture")}: ${moistureText(zone)} · ${zone.loxone_input || t("noSensor")}`);
			const threshold = inputField(row, `threshold-${zone.id}`, t("thresholdMoisture"), "number", zone.moisture_threshold ?? 30, { min: "0", max: "100", step: "1" });
			const optimal = inputField(row, `optimal-${zone.id}`, t("optimalMoisture"), "number", zone.moisture_optimal ?? 60, { min: "0", max: "100", step: "1" });
			const auto = checkboxField(row, `auto-${zone.id}`, t("autoWater"), zone.auto_water_enabled);
			const saveField = async (input, key, value) => {
				const result = SetupModel.moisturePayload(key, value);
				if (result.error || !input.reportValidity()) { notify(t("moistureInvalid"), true); return; }
				await action(input, async () => {
					await request(`/api/zones/${encodeURIComponent(zone.id)}`, {
						method: "PUT", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
						body: JSON.stringify(result.body),
					});
					Object.assign(zone, result.body);
					notify(t("saveOk"));
				});
			};
			threshold.addEventListener("change", () => saveField(threshold, "moisture_threshold", threshold.value));
			optimal.addEventListener("change", () => saveField(optimal, "moisture_optimal", optimal.value));
			auto.addEventListener("change", () => saveField(auto, "auto_water_enabled", auto.checked));
			row.prepend(title, detail);
			target.append(row);
		}
		target.append(el("p", t("moistureHint"), "field-hint"));
	}

	// --- Expected PulseTime (O-54) ---

	const pulseTimeForm = $("[data-pulse-time-form]");
	const pulseTimeSaveButton = $("[data-pulse-time-save]");

	function renderPulseTime(config) {
		pulseTimeForm.replaceChildren();
		inputField(pulseTimeForm, "pulse_time", t("pulseTime"), "number", config.tasmota?.pulseTimeMinutes ?? 15, { min: "1", max: "1080", step: "1", required: "" });
	}

	async function savePulseTime() {
		const result = SetupModel.pulseTimePayload(pulseTimeForm.elements.pulse_time?.value ?? "");
		if (result.error) { notify(t("pulseTimeInvalid"), true); return; }
		await action(pulseTimeSaveButton, async () => {
			await request("/api/settings/config", json(result.body));
			notify(t("saveOk"));
		});
	}

	// --- weather factor (O-58) ---

	const etForm = $("[data-et-form]");
	const etSaveButton = $("[data-et-save]");
	const etSuggestButton = $("[data-et-suggest]");
	const etStatus = $("[data-et-status]");
	const number = value => Number(value).toLocaleString(document.documentElement.lang || undefined, { maximumFractionDigits: 1 });

	function renderEvapotranspiration(config) {
		const et = config.evapotranspiration || {};
		etForm.replaceChildren();
		checkboxField(etForm, "et_enabled", t("etEnabled"), Boolean(et.enabled));
		inputField(etForm, "et_days", t("etDays"), "number", et.days ?? 3, { min: "1", max: "7", step: "1", required: "" });
		inputField(etForm, "et_reference", t("etReference"), "number", et.referenceMm ?? 5, { min: "0.5", max: "15", step: "0.1", required: "" });
		inputField(etForm, "et_max", t("etMax"), "number", et.maxPercent ?? 150, { min: "100", max: "200", step: "1", required: "" });
	}

	// The current value is only information: without it the settings stay
	// usable.
	async function loadFactor() {
		try {
			const { balance } = await request("/api/weather/irrigation-factor");
			const reasons = { provider: "etReasonProvider", no_data: "etReasonNoData", stale_data: "etReasonStaleData", incomplete: "etReasonIncomplete" };
			etStatus.textContent = balance.available
				? SetupModel.fill(t("etCurrent"), { percent: Math.round(balance.factor * 100), et: number(balance.evapotranspirationMm), rain: number(balance.rainMm), days: balance.days })
				: `${t("etUnavailable")} ${t(reasons[balance.reason]) || ""}`;
		} catch { etStatus.textContent = t("etUnavailable"); }
	}

	async function saveEvapotranspiration() {
		const value = name => etForm.elements.namedItem(name)?.value ?? "";
		const result = SetupModel.evapotranspirationPayload({
			enabled: etForm.elements.namedItem("et_enabled")?.checked,
			days: value("et_days"), referenceMm: value("et_reference"), maxPercent: value("et_max"),
		});
		if (result.error) { notify(t("etInvalid"), true); return; }
		await action(etSaveButton, async () => {
			await request("/api/settings/config", json(result.body));
			notify(t("saveOk"));
			await loadFactor();
		});
	}

	// The suggestion is for the saved location and only fills the field.
	async function suggestReference() {
		await action(etSuggestButton, async () => {
			const data = await request("/api/weather/reference-evapotranspiration");
			etForm.elements.namedItem("et_reference").value = String(data.referenceMm);
			notify(SetupModel.fill(t("etSuggested"), { mm: number(data.referenceMm), from: data.fromYear, to: data.toYear }));
		});
	}

	// --- Notifications (O-57) ---

	const notificationsForm = $("[data-notifications-form]");
	const notificationsSaveButton = $("[data-notifications-save]");
	const notificationsTestButton = $("[data-notifications-test]");

	function renderNotifications(config) {
		const settings = config.notifications;
		$("[data-notifications-status]").textContent = t(settings?.configured ? "notificationsOn" : "notificationsOff");
		for (const event of SetupModel.notificationEvents) {
			const input = notificationsForm.elements[event];
			input.checked = Boolean(settings?.[event]);
			input.disabled = !settings;
		}
		notificationsSaveButton.disabled = !settings;
		notificationsTestButton.disabled = !settings?.configured;
	}

	async function saveNotifications() {
		const values = Object.fromEntries(SetupModel.notificationEvents.map(event => [event, notificationsForm.elements[event].checked]));
		await action(notificationsSaveButton, async () => {
			await request("/api/settings/config", json(SetupModel.notificationsPayload(values).body));
			notify(t("saveOk"));
		});
	}

	async function load() {
		try {
			const [config, sequences, winter, daily, seasonal, mqtt] = await Promise.all([
				request("/api/settings/config"), request("/api/sequences"),
				request("/api/settings/winter-mode"), request("/api/settings/daily-check"),
				request("/api/seasonal-factors"), request("/api/mqtt/status"),
			]);
			state.config = config;
			moistureCheckbox.checked = config.moisture?.enabled !== false;
			moistureCheckbox.disabled = false;
			state.sequences = Array.isArray(sequences) ? sequences : [];
			renderWeather(config);
			renderPulseTime(config);
			renderEvapotranspiration(config);
			loadFactor();
			renderNotifications(config);
			$("[data-loxone-host]").textContent = `${t("host")}: ${config.loxone?.host || t("notConfigured")}`;
			winterCheckbox.checked = Boolean(winter.enabled);
			renderSeasonal(seasonal);
			renderDaily(daily);
			renderMqtt(mqtt);
			await loadZones();
			renderZoneCreate();
		} catch (error) {
			notify(`${t("error")}: ${error.message}`, true);
			$("[data-zones]").setAttribute("aria-busy", "false");
		}
	}

	weatherTestButton.addEventListener("click", testWeather);
	moistureCheckbox.addEventListener("change", async event => {
		const checkbox = event.currentTarget;
		const enabled = checkbox.checked;
		await action(checkbox, async () => {
			try {
				await request("/api/settings/config", json({ moisture: { enabled } }));
			} catch (error) {
				checkbox.checked = !enabled;
				throw error;
			}
			state.config.moisture = { enabled };
			renderMoistureZones();
			await loadZones();
			notify(t("saveOk"));
		});
	});
	weatherSaveButton.addEventListener("click", saveWeather);
	pulseTimeSaveButton.addEventListener("click", savePulseTime);
	pulseTimeForm.addEventListener("submit", event => { event.preventDefault(); savePulseTime(); });
	notificationsSaveButton.addEventListener("click", saveNotifications);
	notificationsForm.addEventListener("submit", event => { event.preventDefault(); saveNotifications(); });
	notificationsTestButton.addEventListener("click", event => action(event.currentTarget, async () => {
		await request("/api/notifications/test", { method: "POST", headers: { "X-CSRF-Token": csrf } });
		notify(t("notificationsTestOk"));
	}));
	zoneNamesSaveButton.addEventListener("click", saveZoneNames);
	$("[data-add-zone]").addEventListener("click", () => {
		renderZoneCreate();
		zoneCreateForm.hidden = false;
		zoneCreateForm.elements.name.focus();
	});
	zoneCreateForm.addEventListener("submit", createZone);
	// The winter lock is saved at once and is no global stop (5.5, A14).
	winterCheckbox.addEventListener("change", async event => {
		const checkbox = event.currentTarget;
		const enabled = checkbox.checked;
		await action(checkbox, async () => {
			try {
				await request("/api/settings/winter-mode", json({ enabled }));
				notify(t("saveOk"));
			} catch (error) {
				checkbox.checked = !enabled;
				throw error;
			}
		});
	});
	seasonalSaveButton.addEventListener("click", saveSeasonal);
	etSaveButton.addEventListener("click", saveEvapotranspiration);
	etSuggestButton.addEventListener("click", suggestReference);
	etForm.addEventListener("submit", event => { event.preventDefault(); saveEvapotranspiration(); });
	dailySaveButton.addEventListener("click", saveDaily);
	$("[data-loxone-test]").addEventListener("click", event => action(event.currentTarget, async () => {
		await request("/api/setup/test-connection", { method: "POST", headers: { "X-CSRF-Token": csrf } });
		notify(t("connectionOk"));
	}));
	// The export stays on the server; the view shows its path (5.9, A18).
	$("[data-export]").addEventListener("click", event => action(event.currentTarget, async () => {
		const result = await request("/api/backup/export", { method: "POST", headers: { "X-CSRF-Token": csrf } });
		$("[data-export-result]").textContent = result.saved_to ? `${t("exportSaved")}: ${result.saved_to}` : t("saveOk");
	}));
	const lockTimer = window.setInterval(refreshControlLocks, 10000);
	load();
}

if (typeof document !== "undefined") {
	initSetupPage();
	document.addEventListener("htmx:afterSwap", initSetupPage);
	document.addEventListener("htmx:afterSettle", initSetupPage);
}
