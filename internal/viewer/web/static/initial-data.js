// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

// Backend answers that the page brought along (O-53, initial.go). take
// returns each of them once; afterwards, and for everything else, it returns
// undefined and the script asks the backend.
(() => {
	let source = null;
	let answers = {};

	function take(path) {
		const script = document.getElementById("initial-data");
		if (script !== source) {
			source = script;
			answers = script ? JSON.parse(script.textContent) : {};
		}
		const answer = answers[path];
		delete answers[path];
		return answer;
	}

	globalThis.ViewerInitial = { take };
})();
