// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

var csvHeader = []string{
	"rule_id", "severity", "category", "match", "repo", "file", "line", "kind", "name", "version", "raw", "via",
	"source", "owners", "note", "reason", "title", "remediation",
}

func writeCSV(out *bytes.Buffer, r model.Report) error {
	records := [][]string{csvHeader}
	for _, f := range r.Findings {
		c := f.Component
		record := []string{
			f.Rule.ID, string(f.Severity), string(f.Rule.Category), f.Outcome.String(), c.Repo, c.File,
			strconv.Itoa(c.Line), string(c.Kind), c.Name, c.Version, c.Raw, c.Via,
			c.Source, strings.Join(c.Owners, " "), f.Note, f.Reason, f.Rule.Title, f.Rule.Remediation,
		}
		for i, cell := range record {
			record[i] = csvCell(cell)
		}
		records = append(records, record)
	}
	return csv.NewWriter(out).WriteAll(records)
}
