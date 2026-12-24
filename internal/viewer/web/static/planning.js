// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Sequences and schedules (plan step 7, specification 5.1 and 5.2).

// PlanningModel holds the request contracts without DOM access, so the
// tests can check them (test/viewer/planning.test.js).
const PlanningModel = (() => {
	// sequencePayload builds POST/PUT /api/sequences: a name and at least
	// one step, integer zone and duration (1 to 60 minutes), each zone once
	// (5.1). The order of the steps is the execution order.
	function sequencePayload(name, steps) {
		const trimmed = String(name ?? "").trim();
		if (!trimmed) return { error: "name" };
		if (!Array.isArray(steps) || !steps.length) return { error: "stepsRequired" };
		const zones = steps.map(step => ({ zone_id: Number(step.zone_id), duration: Number(step.duration) }));
		if (zones.some(step => !Number.isInteger(step.zone_id) || step.zone_id < 1 ||
			!Number.isInteger(step.duration) || step.duration < 1 || step.duration > 60)) {
			return { error: "invalidStep" };
		}
		if (new Set(zones.map(step => step.zone_id)).size !== zones.length) return { error: "duplicateZone" };
		return { body: { name: trimmed, zones } };
	}

	// schedulePayload builds POST/PUT /api/schedules: days as a JSON array
	// inside a string, enabled as 0/1 (5.2). An edit sends the active flag
	// of the form, so it does not switch a schedule on as the old GUI did.
	function schedulePayload({ name, sequenceId, days, time, enabled }) {
		const sequence = Number(sequenceId);
		if (!Number.isInteger(sequence) || sequence < 1) return { error: "sequence" };
		if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(String(time ?? ""))) return { error: "time" };
		const list = [...new Set((days || []).map(Number))].filter(day => Number.isInteger(day) && day >= 0 && day <= 6).sort((a, b) => a - b);
		if (!list.length) return { error: "daysRequired" };
		const trimmed = String(name ?? "").trim();
		return {
			body: {
				name: trimmed || null,
				sequence_id: sequence,
				days: JSON.stringify(list),
				time: String(time),
				enabled: enabled ? 1 : 0,
			},
		};
	}

	// togglePayload is the partial PUT of the active flag (5.2, A09).
	function togglePayload(schedule) {
		return { enabled: Number(schedule?.enabled) ? 0 : 1 };
	}

	function totalDuration(steps) {
		return (Array.isArray(steps) ? steps : []).reduce((sum, step) => sum + (Number(step.duration) || 0), 0);
	}

	// nextZone proposes the first zone that the sequence does not use yet.
	function nextZone(zones, used) {
		const taken = new Set((used || []).map(String));
		return (zones || []).find(zone => !taken.has(String(zone.id)))?.id ?? zones?.[0]?.id;
	}

	return { sequencePayload, schedulePayload, togglePayload, totalDuration, nextZone };
})();

if (typeof module !== "undefined" && module.exports) module.exports = PlanningModel;

if (typeof document !== "undefined") {
const initialized = new WeakSet();
function initPlanning() {
	const root = document.querySelector(".planning-page[data-base]");
	if (!root || initialized.has(root)) return;
	initialized.add(root);
	const label = key => root.dataset[key];
	const base = label("base");
	const csrf = label("csrf");
	const locale = label("locale") === "en" ? "en-GB" : "de-AT";
	const isAdmin = label("admin") === "true";
	const isSequence = label("kind") === "sequences";
	const state = { zones: [], sequences: [], schedules: [], timeZone: null, editing: null, trigger: null, busy: false };
	const list = root.querySelector("[data-list]");
	const editor = root.querySelector("[data-editor]");
	const form = root.querySelector("[data-form]");
	const feedback = root.querySelector("[data-feedback]");
	const confirmDialog = root.querySelector("#planning-confirm-dialog");
	const createButton = root.querySelector("[data-create]");
	const dayLabels = ["sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"].map(label);
	const el = (tag, text, cls) => {
		const node = document.createElement(tag);
		if (text != null) node.textContent = text;
		if (cls) node.className = cls;
		return node;
	};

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
		try { data = await response.json(); } catch { if (response.ok) throw new Error(label("error")); }
		if (!response.ok || data?.success === false) throw new Error(data?.message || data?.error || `${label("error")} (${response.status})`);
		return data;
	}

	function show(message, failed = false) {
		feedback.hidden = false;
		feedback.className = `dashboard-feedback${failed ? " is-error" : ""}`;
		feedback.textContent = message;
	}

	function actionButton(text, action, id, variant = "button-secondary") {
		const button = el("button", text, `button ${variant}`);
		button.type = "button";
		button.dataset.action = action;
		button.dataset.id = String(id);
		return button;
	}

	const zoneName = id => state.zones.find(zone => String(zone.id) === String(id))?.name || `${label("zone")} ${id}`;
	const sequenceName = id => state.sequences.find(sequence => String(sequence.id) === String(id))?.name || label("unknown");
	const itemName = item => item.name || `#${item.id}`;

	// nextTime reads time and weekdays in the scheduler's zone (BE-10); with
	// an unknown zone no date is claimed (O-40).
	function nextTime(schedule) {
		if (!state.timeZone) return label("nextUnknown");
		const candidate = ScheduleTime.nextSchedule(schedule, new Date(), state.timeZone);
		return candidate
			? `${candidate.toLocaleString(locale, { timeZone: state.timeZone, dateStyle: "medium", timeStyle: "short" })} (${label("timeZone")} ${state.timeZone})`
			: label("nextUnknown");
	}

	function render() {
		list.replaceChildren();
		const items = isSequence ? state.sequences : state.schedules;
		if (!items.length) {
			list.append(el("p", label(isSequence ? "emptySequences" : "empty"), "dashboard-empty"));
			return;
		}
		const grid = el("div", null, "component-grid");
		for (const item of items) {
			const card = el("article", null, "card planning-card");
			const heading = el("div", null, "section-heading");
			heading.append(el("h3", item.name || `${label("sequence")} ${item.id}`));
			if (!isSequence) heading.append(el("span", item.enabled ? label("enabled") : label("disabled"),
				`status ${item.enabled ? "status-good" : "status-neutral"}`));
			card.append(heading);
			const buttons = el("div", null, "button-row");
			if (isSequence) {
				const steps = Array.isArray(item.zones) ? item.zones : [];
				const listSteps = el("ol", null, "planning-steps");
				for (const step of steps) listSteps.append(el("li", `${zoneName(step.zone_id)} · ${step.duration} ${label("minutes")}`));
				card.append(listSteps);
				card.append(el("p", `${label("steps")}: ${steps.length} · ${label("total")}: ${PlanningModel.totalDuration(steps)} ${label("minutes")}`));
				buttons.append(actionButton(label("start"), "start", item.id, "button-primary"));
			} else {
				const days = ScheduleTime.scheduleDays(item.days);
				const daysText = days.length ? days.map(day => dayLabels[day]).join(", ") : label("unknown");
				card.append(el("p", `${item.time || "—"} · ${daysText}`));
				card.append(el("p", `${label("sequence")}: ${item.sequence_name || sequenceName(item.sequence_id)} · ${label("total")}: ${Number(item.total_duration) || 0} ${label("minutes")}`));
				if (item.enabled) card.append(el("p", `${label("next")}: ${nextTime(item)}`));
				if (isAdmin) buttons.append(actionButton(item.enabled ? label("deactivate") : label("activate"), "toggle", item.id));
			}
			if (isAdmin) {
				buttons.append(actionButton(label("edit"), "edit", item.id));
				buttons.append(actionButton(label("delete"), "delete", item.id, "button-danger"));
			}
			if (buttons.childElementCount) card.append(buttons);
			grid.append(card);
		}
		list.append(grid);
	}

	function field(name, title, type = "text", value = "", attrs = {}) {
		const wrapper = el("div", null, "field");
		const inputId = `planning-${name}-${field.count = (field.count || 0) + 1}`;
		const labelNode = el("label", title);
		labelNode.htmlFor = inputId;
		const input = el(type === "select" ? "select" : "input");
		input.id = inputId;
		input.name = name;
		if (type !== "select") input.type = type;
		if (value != null && type !== "select") input.value = String(value);
		for (const [key, val] of Object.entries(attrs)) input.setAttribute(key, val);
		wrapper.append(labelNode, input);
		return { wrapper, input };
	}

	function addSelectOptions(select, options, selected) {
		for (const option of options) {
			const item = el("option", option.label);
			item.value = String(option.value);
			item.selected = String(option.value) === String(selected);
			select.append(item);
		}
	}

	function openEditor(item, trigger) {
		state.editing = item;
		state.trigger = trigger;
		form.replaceChildren();
		editor.querySelector("h2").textContent = item ? `${label("edit")}: ${itemName(item)}` : label("createLabel");
		const nameField = field("name", label("name"), "text", item?.name || "", { maxlength: "120", ...(isSequence ? { required: "" } : {}) });
		form.append(nameField.wrapper);
		if (isSequence) {
			form.append(el("p", label("orderHint"), "field-hint"));
			const stepsWrap = el("div", null, "planning-step-editor");
			form.append(stepsWrap);
			const used = () => [...stepsWrap.querySelectorAll('[name="zone_id"]')].map(select => select.value);
			const addStep = step => {
				const row = el("div", null, "planning-step-row");
				const zoneField = field("zone_id", label("zone"), "select", "", { required: "" });
				addSelectOptions(zoneField.input, state.zones.map(zone => ({ value: zone.id, label: zone.name || `${label("zone")} ${zone.id}` })),
					step?.zone_id ?? PlanningModel.nextZone(state.zones, used()));
				const durationField = field("duration", label("duration"), "number", step?.duration ?? 10, { min: "1", max: "60", step: "1", required: "" });
				const remove = el("button", label("delete"), "button button-danger");
				remove.type = "button";
				remove.addEventListener("click", () => row.remove());
				row.append(zoneField.wrapper, durationField.wrapper, remove);
				stepsWrap.append(row);
			};
			const steps = Array.isArray(item?.zones) ? item.zones : [];
			steps.forEach(addStep);
			if (!steps.length) addStep(null);
			const add = el("button", label("addStep"), "button button-secondary");
			add.type = "button";
			add.addEventListener("click", () => addStep(null));
			form.append(add);
		} else {
			const seqField = field("sequence_id", label("sequence"), "select", "", { required: "" });
			addSelectOptions(seqField.input, state.sequences.map(sequence => ({ value: sequence.id, label: sequence.name })), item?.sequence_id ?? state.sequences[0]?.id);
			form.append(seqField.wrapper);
			form.append(field("time", label("time"), "time", item?.time || "06:00", { required: "" }).wrapper);
			const selectedDays = item ? ScheduleTime.scheduleDays(item.days) : [];
			const dayBox = el("fieldset", null, "planning-days");
			dayBox.append(el("legend", label("days")));
			dayLabels.forEach((day, index) => {
				const option = el("label", null, "planning-day");
				const checkbox = el("input");
				checkbox.type = "checkbox";
				checkbox.name = "days";
				checkbox.value = String(index);
				checkbox.checked = selectedDays.includes(index);
				option.append(checkbox, document.createTextNode(day));
				dayBox.append(option);
			});
			form.append(dayBox);
			const enabled = field("enabled", label("enabled"), "select");
			addSelectOptions(enabled.input, [{ value: "1", label: label("enabled") }, { value: "0", label: label("disabled") }], item ? (item.enabled ? "1" : "0") : "1");
			form.append(enabled.wrapper);
		}
		const actions = el("div", null, "dialog-actions");
		const cancel = el("button", label("cancel"), "button button-secondary");
		cancel.type = "button";
		cancel.addEventListener("click", () => editor.close());
		const save = el("button", label("save"), "button button-primary");
		save.type = "submit";
		actions.append(cancel, save);
		form.append(actions);
		editor.showModal();
		nameField.input.focus();
	}

	editor.addEventListener("close", () => {
		const trigger = state.trigger;
		state.trigger = null;
		if (trigger?.isConnected) trigger.focus();
		else (createButton || list).focus?.();
	});

	async function saveForm(event) {
		event.preventDefault();
		if (state.busy || !form.reportValidity()) return;
		let result;
		if (isSequence) {
			result = PlanningModel.sequencePayload(form.elements.namedItem("name").value,
				[...form.querySelectorAll(".planning-step-row")].map(row => ({
					zone_id: row.querySelector('[name="zone_id"]').value,
					duration: row.querySelector('[name="duration"]').value,
				})));
		} else {
			result = PlanningModel.schedulePayload({
				name: form.elements.namedItem("name").value,
				sequenceId: form.elements.namedItem("sequence_id").value,
				days: [...form.querySelectorAll('[name="days"]:checked')].map(input => input.value),
				time: form.elements.namedItem("time").value,
				enabled: form.elements.namedItem("enabled").value === "1",
			});
		}
		if (result.error) {
			const messages = { duplicateZone: "duplicateZone", daysRequired: "daysRequired", stepsRequired: "stepsRequired" };
			show(label(messages[result.error] || "failed"), true);
			return;
		}
		const id = state.editing?.id;
		const collection = isSequence ? "sequences" : "schedules";
		const submit = form.querySelector('[type="submit"]');
		state.busy = true;
		submit.disabled = true;
		try {
			await request(`/api/${collection}${id ? `/${encodeURIComponent(id)}` : ""}`, {
				method: id ? "PUT" : "POST",
				headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
				body: JSON.stringify(result.body),
			});
			editor.close();
			show(label("saveOk"));
			await load();
		} catch (error) {
			show(`${label("failed")}: ${error.message}`, true);
		} finally {
			state.busy = false;
			submit.disabled = false;
		}
	}

	async function perform(action, id, button) {
		const item = (isSequence ? state.sequences : state.schedules).find(value => String(value.id) === id);
		if (!item || state.busy) return;
		if (action === "edit") { openEditor(item, button); return; }
		if (action === "start") {
			const total = PlanningModel.totalDuration(item.zones);
			const ok = await ViewerConfirm.ask(confirmDialog, {
				title: label("startTitle"),
				message: `${label("startConfirm")} ${itemName(item)} · ${label("total")}: ${total} ${label("minutes")}`,
				hint: label("startNote"),
				confirmLabel: label("start"),
				trigger: button, fallback: list,
			});
			if (!ok) return;
			await busy(button, async () => {
				const result = await request(`/api/sequences/${encodeURIComponent(id)}/start`, {
					method: "POST", headers: { "X-CSRF-Token": csrf },
				});
				const run = result?.run_id != null ? ` · ${label("run")} ${result.run_id}` : "";
				show(`${label("startOk")}: ${itemName(item)}${run}. ${label("startNote")}`);
			});
			return;
		}
		if (action === "delete") {
			const ok = await ViewerConfirm.ask(confirmDialog, {
				title: label("deleteTitle"),
				message: `${label("deleteConfirm")} ${itemName(item)}`,
				confirmLabel: label("delete"),
				trigger: button, fallback: createButton || list,
			});
			if (!ok) return;
			await busy(button, async () => {
				await request(`/api/${isSequence ? "sequences" : "schedules"}/${encodeURIComponent(id)}`, {
					method: "DELETE", headers: { "X-CSRF-Token": csrf },
				});
				show(label("saveOk"));
				await load();
			});
			return;
		}
		if (action === "toggle") {
			await busy(button, async () => {
				await request(`/api/schedules/${encodeURIComponent(id)}`, {
					method: "PUT",
					headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
					body: JSON.stringify(PlanningModel.togglePayload(item)),
				});
				show(label("saveOk"));
				await load();
			});
		}
	}

	// busy runs one write at a time and shows its error; it is never
	// repeated automatically.
	async function busy(button, fn) {
		state.busy = true;
		button.disabled = true;
		try { await fn(); }
		catch (error) { show(`${label("failed")}: ${error.message}`, true); }
		finally {
			state.busy = false;
			if (button.isConnected) button.disabled = false;
		}
	}

	async function load() {
		list.setAttribute("aria-busy", "true");
		try {
			if (isSequence) {
				const [sequences, zones] = await Promise.all([request("/api/sequences"), request("/api/zones")]);
				state.sequences = Array.isArray(sequences) ? sequences : [];
				state.zones = Array.isArray(zones) ? zones : [];
			} else {
				const [schedules, sequences, timezones] = await Promise.all([
					request("/api/schedules"), request("/api/sequences"),
					request("/api/scheduler/timezones").catch(() => null),
				]);
				state.schedules = Array.isArray(schedules) ? schedules : [];
				state.sequences = Array.isArray(sequences) ? sequences : [];
				state.timeZone = ScheduleTime.validTimeZone(timezones?.weekly_schedules);
			}
			render();
		} catch (error) {
			show(`${label("failed")}: ${error.message}`, true);
			list.replaceChildren(el("p", label("error"), "dashboard-empty"));
		} finally { list.setAttribute("aria-busy", "false"); }
	}

	createButton?.addEventListener("click", () => {
		if (isSequence && !state.zones.length) {
			show(label("noZones"), true);
			return;
		}
		if (!isSequence && !state.sequences.length) {
			show(label("emptySequences"), true);
			return;
		}
		openEditor(null, createButton);
	});
	form.addEventListener("submit", saveForm);
	list.addEventListener("click", event => {
		const button = event.target.closest("[data-action]");
		if (button) perform(button.dataset.action, button.dataset.id, button);
	});
	load();
}
document.addEventListener("DOMContentLoaded", initPlanning);
// after a boosted navigation, before the browser paints the new page
document.addEventListener("htmx:afterSwap", initPlanning);
document.addEventListener("htmx:afterSettle", initPlanning);
}
