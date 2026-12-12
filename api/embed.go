// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (c) 2026 Noschvie
// Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

// Package api provides the canonical REST API specification.
package api

import "embed"

// Specification contains the OpenAPI document.
//
//go:embed openapi.yaml
var Specification embed.FS
