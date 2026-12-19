// SPDX-License-Identifier: Apache-2.0

package render

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexremn/fleet-bom/internal/model"
)

func writeMarkdown(out *bytes.Buffer, r model.Report) {
	title := "# " + toolName + " " + r.Command
	if r.Command == "query" {
		title += ": " + markdownCode(r.Query)
	}
	fmt.Fprintf(out, "%s\n\n%s\n", title, summaryLine(r))
	if incomplete := incompleteLine(r); incomplete != "" {
		fmt.Fprintf(out, "\n**%s**\n", incomplete)
	}
	for _, g := range groups(r.Findings) {
		writeMarkdownGroup(out, g)
	}
	writeMarkdownWarnings(out, r.Warnings)
}

func writeMarkdownGroup(out *bytes.Buffer, g group) {
	if g.severity == "" {
		// The title of a query is its expression.
		fmt.Fprintf(out, "\n## %s: %s\n", markdownText(g.rule.ID), markdownCode(g.rule.Title))
	} else {
		fmt.Fprintf(out, "\n## %s: %s: %s\n",
			strings.ToUpper(string(g.severity)), markdownText(g.rule.ID), markdownText(oneLine(g.rule.Title)))
	}
	if g.rule.Remediation != "" {
		fmt.Fprintf(out, "\n> %s\n", markdownText(oneLine(g.rule.Remediation)))
	}
	out.WriteString("\n| Match | Location | Component | Version | Owners | Notes |\n|---|---|---|---|---|---|\n")
	for _, f := range g.findings {
		c := f.Component
		version := cmp.Or(c.Version, gateValue(c))
		fmt.Fprintf(out, "| %s | %s | %s %s | %s | %s | %s |\n",
			f.Outcome, markdownCell(location(c.Repo, c.File, c.Line)), c.Kind, markdownCell(c.Name),
			markdownCell(version), markdownOwners(c.Owners), markdownNotes(f))
	}
	if len(g.rule.References) > 0 {
		out.WriteString("\nReferences:\n\n")
		for _, reference := range g.rule.References {
			fmt.Fprintf(out, "- %s\n", markdownURL(reference))
		}
	}
}

func markdownOwners(owners []string) string {
	if len(owners) == 0 {
		return "-"
	}
	cells := make([]string, len(owners))
	for i, owner := range owners {
		cells[i] = markdownCell(owner)
	}
	return strings.Join(cells, " ")
}

// markdownNotes sets what comes from a scanned file in code spans: in plain
// text a name such as @org/team would notify when the report is pasted.
func markdownNotes(f model.Finding) string {
	notes := []string{markdownText(oneLine(f.Note))}
	if f.Component.Via != "" {
		notes = slices.Insert(notes, 0, markdownCell(f.Component.Via))
	}
	if reason := readerReason(f); reason != "" {
		notes = append(notes, markdownCell(reason))
	}
	return orDash(strings.Join(nonEmpty(notes...), "; "))
}

func writeMarkdownWarnings(out *bytes.Buffer, all []model.Warning) {
	warnings, notes := splitWarnings(all)
	if len(warnings) > 0 {
		out.WriteString("\n## Warnings\n\n")
		for _, w := range warnings {
			fmt.Fprintf(out, "- %s: %s (%s)\n",
				markdownCode(location(w.Repo, w.File, w.Line)), markdownCode(w.Message), markdownText(w.Code))
		}
	}
	if len(notes) > 0 {
		out.WriteString("\n## Notes\n\n")
		counts := map[string]int{}
		for _, n := range notes {
			counts[n.Code]++
		}
		for _, code := range slices.Sorted(maps.Keys(counts)) {
			fmt.Fprintf(out, "- %s: %d\n", markdownText(code), counts[code])
		}
	}
}

// splitWarnings separates what makes a scan incomplete from the notes.
func splitWarnings(all []model.Warning) (warnings, notes []model.Warning) {
	for _, w := range all {
		if w.Incomplete() {
			warnings = append(warnings, w)
		} else {
			notes = append(notes, w)
		}
	}
	return warnings, notes
}
