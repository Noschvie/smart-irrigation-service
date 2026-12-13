// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

"use strict";

(() => {
	function init() {
		const root = document.querySelector(".help-page[data-base]");
		if (!root || root.dataset.moistureInitialized) return;
		root.dataset.moistureInitialized = "true";
		fetch(`${root.dataset.base}/dashboard/weather-config`, { credentials: "same-origin", cache: "no-store" })
			.then(response => {
				if (!response.ok) throw new Error(`HTTP ${response.status}`);
				return response.json();
			})
			.then(config => { root.querySelector("[data-moisture-topic]").hidden = config.moistureEnabled === false; })
			.catch(error => console.error("Help configuration:", error));
	}
	init();
	document.addEventListener("htmx:afterSwap", init);
})();
