// SPDX-License-Identifier: Apache-2.0

// Package catalog embeds the seed rules and their JSON schema.
package catalog

import "embed"

// AsOf is the day on which the facts in the rules were last checked.
const AsOf = "2026-12-19"

// FS holds the embedded rule files and schema.json.
//
//go:embed *.yaml schema.json
var FS embed.FS
