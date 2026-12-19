// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/alexremn/fleet-bom/internal/model"
)

var severityColors = map[model.Severity]string{
	model.SeverityCritical: "\x1b[1;31m",
	model.SeverityHigh:     "\x1b[31m",
	model.SeverityMedium:   "\x1b[33m",
	model.SeverityLow:      "\x1b[36m",
}

const (
	bold       = "\x1b[1m"
	resetColor = "\x1b[0m"
)

func writeHuman(out *bytes.Buffer, r model.Report, opts Options) {
	fixed := map[string]bool{}
	for _, g := range groups(r.Findings) {
		writeLine(out, humanHeader(g, opts))
		writeHumanFindings(out, g.findings)
		if g.rule.Remediation != "" && !fixed[g.rule.ID] {
			fixed[g.rule.ID] = true
			writeLine(out, "  fix: "+Printable(oneLine(g.rule.Remediation)))
		}
		writeLine(out, "")
	}
	writeLine(out, summaryLine(r))
	if incomplete := incompleteLine(r); incomplete != "" {
		writeLine(out, incomplete)
	}
}

func writeLine(out *bytes.Buffer, line string) {
	out.WriteString(terminalLine(line))
	out.WriteByte('\n')
}

// humanHeader is "CRITICAL  ID  title", and "QUERY  expression" for a query,
// whose rule has no severity.
func humanHeader(g group, opts Options) string {
	label, color := strings.ToUpper(string(g.severity)), severityColors[g.severity]
	rest := "  " + Printable(g.rule.ID)
	if g.severity == "" {
		label, color, rest = Printable(g.rule.ID), bold, ""
	}
	if opts.Color {
		label = color + label + resetColor
	}
	return label + rest + "  " + Printable(oneLine(g.rule.Title))
}

func writeHumanFindings(out *bytes.Buffer, findings []model.Finding) {
	const indent = "             " // the width of "  confirmed  "
	rows := make([][]string, len(findings))
	for i, f := range findings {
		c := f.Component
		component := string(c.Kind) + " " + Printable(c.Name) + " " + orDash(Printable(c.Version))
		if value := gateValue(c); value != "" {
			component = string(c.Kind) + " " + Printable(c.Name+"="+value)
		}
		if c.Via != "" {
			component += " (" + Printable(c.Via) + ")"
		}
		rows[i] = []string{
			fmt.Sprintf("%-9s", f.Outcome), Printable(location(c.Repo, c.File, c.Line)), component,
			orDash(Printable(strings.Join(c.Owners, " "))),
		}
	}
	for i, line := range align(rows) {
		writeLine(out, "  "+line)
		for _, detail := range nonEmpty(oneLine(findings[i].Note), readerReason(findings[i])) {
			writeLine(out, indent+Printable(detail))
		}
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// align joins the cells of each row, padding every column but the last.
func align(rows [][]string) []string {
	widths := map[int]int{}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	lines := make([]string, len(rows))
	for i, row := range rows {
		var b strings.Builder
		for j, cell := range row {
			b.WriteString(cell)
			if j < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[j]-utf8.RuneCountInString(cell)+2))
			}
		}
		lines[i] = b.String()
	}
	return lines
}
