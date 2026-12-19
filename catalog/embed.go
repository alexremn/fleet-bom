// SPDX-License-Identifier: Apache-2.0

// Package catalog embeds the seed rules and their JSON schema.
package catalog

import "embed"

// FS holds the embedded rule files and schema.json.
//
//go:embed *.yaml schema.json
var FS embed.FS
