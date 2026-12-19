// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"fmt"
	"io"

	"github.com/alexremn/fleet-bom/internal/model"
)

type jsonRules struct {
	SchemaVersion int        `json:"schema_version"`
	BuiltInAsOf   string     `json:"built_in_as_of"`
	Rules         []jsonRule `json:"rules"`
}

type jsonRule struct {
	ID       string         `json:"id"`
	Severity model.Severity `json:"severity"`
	Category model.Category `json:"category"`
	Source   string         `json:"source"`
	Title    string         `json:"title"`
}

// Rules writes the rule list of "catalog list"; format is "human" or "json" and
// asOf the date of the built-in rules.
func Rules(w io.Writer, format string, rules []*model.Rule, asOf string) error {
	var out bytes.Buffer
	switch format {
	case "human":
		rows := [][]string{{"ID", "SEVERITY", "CATEGORY", "SOURCE", "TITLE"}}
		for _, r := range rules {
			rows = append(rows, []string{
				Printable(r.ID), string(r.Severity), string(r.Category),
				Printable(r.Source), Printable(oneLine(r.Title)),
			})
		}
		for _, line := range align(rows) {
			writeLine(&out, line)
		}
		fmt.Fprintf(&out, "\nThe built-in rules state the facts as of %s.\n", asOf)
	case "json":
		list := jsonRules{SchemaVersion: schemaVersion, BuiltInAsOf: asOf, Rules: make([]jsonRule, len(rules))}
		for i, r := range rules {
			list.Rules[i] = jsonRule{r.ID, r.Severity, r.Category, r.Source, r.Title}
		}
		if err := encodeJSON(&out, list); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown output format %q; use human or json", format)
	}
	_, err := w.Write(out.Bytes())
	return err
}
